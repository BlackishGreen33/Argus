package backend

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	invalidCVEFields       = "Invalid CVE fields"
	invalidComponentFields = "Invalid component fields"
	cveNotFound            = "CVE not found"
	componentNotFound      = "Component not found"
)

var (
	ecosystemFilter = regexp.MustCompile(`^[a-zA-Z0-9.+-]+$`)
	pageNumber      = regexp.MustCompile(`^[+-]?([0-9]+\.?[0-9]*|\.[0-9]+)([eE][+-]?[0-9]+)?$`)
)

func (a *publicAPI) registerResources(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/cves", a.listCVEs)
	mux.HandleFunc("GET /api/cves/{cveId}", a.getCVE)
	mux.HandleFunc("PATCH /api/cves/{cveId}", a.resourceAdmin("cveId", a.patchCVE))
	mux.HandleFunc("PATCH /api/cves/{cveId}/status", a.resourceAdmin("cveId", a.patchCVEStatus))
	mux.HandleFunc("POST /api/cves/batch-status", a.resourceAdmin("", a.batchCVEStatus))
	mux.HandleFunc("DELETE /api/cves/{cveId}", a.resourceAdmin("cveId", a.deleteCVE))
	mux.HandleFunc("GET /api/search", a.search)

	mux.HandleFunc("GET /api/components", a.listComponents)
	mux.HandleFunc("POST /api/components", a.resourceAdmin("", a.createComponent))
	mux.HandleFunc("PATCH /api/components/{purl...}", a.resourceAdmin("purl", a.patchComponent))
	mux.HandleFunc("DELETE /api/components/{purl...}", a.resourceAdmin("purl", a.deleteComponent))
	mux.HandleFunc("PATCH /api/cpe-candidates/{id}", a.resourceAdmin("id", a.patchCandidate))
}

func (a *publicAPI) listCVEs(w http.ResponseWriter, r *http.Request) {
	query, err := url.ParseQuery(strings.ReplaceAll(r.URL.RawQuery, ";", "%3B"))
	if err != nil {
		writeError(w, http.StatusBadRequest, invalidCVEFields)
		return
	}
	filters := cveFilters{
		Query:     query.Get("query"),
		Severity:  query.Get("severity"),
		Status:    query.Get("status"),
		Ecosystem: query.Get("ecosystem"),
	}
	page, validPage := resourcePage(query, "page", 1, min(1<<53-1, int64(math.MaxInt)))
	pageSize, validPageSize := resourcePage(query, "pageSize", 10, 5000)
	if !validPage || !validPageSize ||
		(query.Has("severity") && !slices.Contains(severities, filters.Severity)) ||
		(query.Has("status") && !slices.Contains(triageStatuses, filters.Status)) ||
		(query.Has("ecosystem") && !ecosystemFilter.MatchString(filters.Ecosystem)) {
		writeError(w, http.StatusBadRequest, invalidCVEFields)
		return
	}
	filters.Page, filters.PageSize = page, pageSize
	ctx := r.Context()
	result, err := cached(ctx, a.cache, "cves:"+url.QueryEscape(r.URL.RawQuery), 10, func() (cvePage, error) {
		return a.store.listCves(ctx, filters)
	})
	if operationError(w, r, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"data": result.Data,
		"meta": map[string]int{"total": result.Total, "page": result.Page, "pageSize": result.PageSize},
	})
}

func resourcePage(query url.Values, key string, fallback int, maxValue int64) (int, bool) {
	if !query.Has(key) {
		return fallback, true
	}
	text := strings.TrimSpace(query.Get(key))
	if len(text) > 2 && text[0] == '0' {
		base := 0
		switch text[1] {
		case 'x', 'X':
			base = 16
		case 'b', 'B':
			base = 2
		case 'o', 'O':
			base = 8
		}
		if base != 0 {
			value, err := strconv.ParseUint(text[2:], base, 64)
			return int(value), err == nil && value >= 1 && value <= uint64(maxValue)
		}
	}
	if !pageNumber.MatchString(text) {
		return 0, false
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || value < 1 || value > float64(maxValue) || value != math.Trunc(value) {
		return 0, false
	}
	return int(value), true
}

func (a *publicAPI) getCVE(w http.ResponseWriter, r *http.Request) {
	item, err := a.store.getCve(r.Context(), idRequest{ID: r.PathValue("cveId")})
	if operationError(w, r, err) {
		return
	}
	if item == nil {
		writeError(w, http.StatusNotFound, cveNotFound)
		return
	}
	writeData(w, http.StatusOK, item)
}

type searchResult struct {
	Type     string `json:"type"`
	Label    string `json:"label"`
	Sublabel string `json:"sublabel"`
	Target   string `json:"target"`
}

type searchResponse struct {
	Data []searchResult `json:"data"`
}

func (a *publicAPI) search(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("query"))
	if query == "" {
		writeData(w, http.StatusOK, []searchResult{})
		return
	}
	ctx := r.Context()
	result, err := cached(ctx, a.cache, "search:"+url.QueryEscape(query), 10, func() (searchResponse, error) {
		cves, err := a.store.listCves(ctx, cveFilters{Query: query, Page: 1, PageSize: 8})
		if err != nil {
			return searchResponse{}, err
		}
		components, err := a.store.listComponents(ctx, queryRequest{Query: query})
		if err != nil {
			return searchResponse{}, err
		}
		hits := make([]searchResult, 0, len(cves.Data)+min(len(components), 8))
		for _, item := range cves.Data {
			hits = append(hits, searchResult{
				Type: "CVE", Label: item.CVEID, Sublabel: valueOr(item.Title, valueOr(item.Description, "")), Target: item.CVEID,
			})
		}
		for _, item := range components[:min(len(components), 8)] {
			hits = append(hits, searchResult{Type: "Component", Label: item.Name, Sublabel: item.PURL, Target: item.PURL})
		}
		return searchResponse{Data: hits}, nil
	})
	if !operationError(w, r, err) {
		writeJSON(w, http.StatusOK, result)
	}
}

func (a *publicAPI) listComponents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	query := r.URL.Query().Get("query")
	items, err := cached(ctx, a.cache, "components:"+url.QueryEscape(query), 30, func() ([]component, error) {
		return a.store.listComponents(ctx, queryRequest{Query: query})
	})
	if !operationError(w, r, err) {
		writeData(w, http.StatusOK, items)
	}
}

func (a *publicAPI) resourceAdmin(key string, handler func(http.ResponseWriter, *http.Request, mutationRequest)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		email, ok := a.admin(w, r)
		if ok {
			handler(w, r, mutationRequest{idRequest: idRequest{ID: r.PathValue(key)}, actorRequest: actorRequest{ActorEmail: email}})
		}
	}
}

func (a *publicAPI) patchCVE(w http.ResponseWriter, r *http.Request, input mutationRequest) {
	fields := resourceFields(w, r, invalidCVEFields, cveFieldRules)
	if fields == nil {
		return
	}
	item, err := a.store.updateCve(r.Context(), patchRequest{mutationRequest: input, Patch: fields})
	if errors.Is(err, errInvalidMutation) {
		writeInvalidResourceFields(w, invalidCVEFields, fields, cveFieldRules)
		return
	}
	a.resourceMutationResult(w, r, item != nil, item, err, cveNotFound)
}

func (a *publicAPI) patchCVEStatus(w http.ResponseWriter, r *http.Request, input mutationRequest) {
	status, ok := resourceStatus(w, r, triageStatuses, "Invalid triage status")
	if !ok {
		return
	}
	item, err := a.store.updateStatus(r.Context(), statusRequest{mutationRequest: input, Status: status})
	a.resourceMutationResult(w, r, item != nil, item, err, cveNotFound)
}

func (a *publicAPI) batchCVEStatus(w http.ResponseWriter, r *http.Request, input mutationRequest) {
	var body map[string]json.RawMessage
	var status string
	var ids []string
	if !readJSON(w, r, &body) ||
		json.Unmarshal(body["status"], &status) != nil || !slices.Contains(triageStatuses, status) ||
		json.Unmarshal(body["cveIds"], &ids) != nil || len(ids) == 0 || slices.Contains(ids, "") {
		writeError(w, http.StatusBadRequest, "cveIds and status are required")
		return
	}
	items, err := a.store.batchUpdateStatus(r.Context(), batchRequest{actorRequest: input.actorRequest, IDs: ids, Status: status})
	if !operationError(w, r, err) {
		a.invalidate(r.Context())
		writeData(w, http.StatusOK, items)
	}
}

func (a *publicAPI) deleteCVE(w http.ResponseWriter, r *http.Request, input mutationRequest) {
	deleted, err := a.store.deleteCve(r.Context(), input)
	a.resourceMutationResult(w, r, deleted, map[string]bool{"deleted": true}, err, cveNotFound)
}

func (a *publicAPI) createComponent(w http.ResponseWriter, r *http.Request, input mutationRequest) {
	fields := resourceFields(w, r, invalidComponentFields, componentFieldRules)
	if fields == nil {
		return
	}
	item, err := a.store.createComponent(r.Context(), componentRequest{actorRequest: input.actorRequest, Component: fields})
	switch {
	case errors.Is(err, errInvalidMutation):
		writeInvalidResourceFields(w, invalidComponentFields, fields, componentFieldRules, "purl", "name", "version")
		return
	case errors.Is(err, errConflict):
		writeError(w, http.StatusConflict, "Component already exists")
		return
	}
	if !operationError(w, r, err) {
		a.invalidate(r.Context())
		writeData(w, http.StatusCreated, item)
	}
}

func (a *publicAPI) patchComponent(w http.ResponseWriter, r *http.Request, input mutationRequest) {
	if input.ID == "" {
		writeError(w, http.StatusNotFound, componentNotFound)
		return
	}
	rules := componentFieldRules[1:]
	fields := resourceFields(w, r, invalidComponentFields, rules)
	if fields == nil {
		return
	}
	item, err := a.store.updateComponent(r.Context(), patchRequest{mutationRequest: input, Patch: fields})
	if errors.Is(err, errInvalidMutation) {
		writeInvalidResourceFields(w, invalidComponentFields, fields, rules)
		return
	}
	a.resourceMutationResult(w, r, item != nil, item, err, componentNotFound)
}

func (a *publicAPI) deleteComponent(w http.ResponseWriter, r *http.Request, input mutationRequest) {
	if input.ID == "" {
		writeError(w, http.StatusNotFound, componentNotFound)
		return
	}
	deleted, err := a.store.deleteComponent(r.Context(), input)
	a.resourceMutationResult(w, r, deleted, map[string]bool{"deleted": true}, err, componentNotFound)
}

func (a *publicAPI) patchCandidate(w http.ResponseWriter, r *http.Request, input mutationRequest) {
	status, ok := resourceStatus(w, r, []string{"CONFIRMED", "REJECTED"}, "Invalid candidate status")
	if !ok {
		return
	}
	item, err := a.store.updateCandidate(r.Context(), statusRequest{mutationRequest: input, Status: status})
	a.resourceMutationResult(w, r, item != nil, item, err, "Candidate not found")
}

func (a *publicAPI) resourceMutationResult(w http.ResponseWriter, r *http.Request, found bool, value any, err error, missing string) {
	if operationError(w, r, err) {
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, missing)
		return
	}
	a.invalidate(r.Context())
	writeData(w, http.StatusOK, value)
}

func resourceStatus(w http.ResponseWriter, r *http.Request, allowed []string, message string) (string, bool) {
	var fields map[string]json.RawMessage
	var status string
	if !readJSON(w, r, &fields) || json.Unmarshal(fields["status"], &status) != nil || !slices.Contains(allowed, status) {
		writeError(w, http.StatusBadRequest, message)
		return "", false
	}
	return status, true
}

func resourceFields(w http.ResponseWriter, r *http.Request, message string, rules []fieldRule) map[string]json.RawMessage {
	var body map[string]json.RawMessage
	if !readJSON(w, r, &body) || body == nil {
		writeInvalidResourceFields(w, message, nil, nil)
		return nil
	}
	fields := make(map[string]json.RawMessage, len(rules))
	for _, rule := range rules {
		if raw, found := body[rule.name]; found {
			fields[rule.name] = raw
		}
	}
	return fields
}

func writeInvalidResourceFields(w http.ResponseWriter, message string, fields map[string]json.RawMessage, rules []fieldRule, required ...string) {
	fieldErrors := map[string][]string{}
	for _, rule := range rules {
		raw, found := fields[rule.name]
		if !found {
			if slices.Contains(required, rule.name) {
				fieldErrors[rule.name] = []string{"Required"}
			}
			continue
		}
		if _, err := rule.decode(raw); err != nil {
			fieldErrors[rule.name] = []string{"Invalid value"}
		}
	}
	formErrors := []string{}
	if fields == nil {
		formErrors = append(formErrors, "Expected a JSON object")
	} else if len(fieldErrors) == 0 {
		formErrors = append(formErrors, "Invalid value")
	}
	writeJSON(w, http.StatusBadRequest, map[string]any{
		"ok": false,
		"error": map[string]any{
			"message": message,
			"details": map[string]any{"formErrors": formErrors, "fieldErrors": fieldErrors},
		},
	})
}
