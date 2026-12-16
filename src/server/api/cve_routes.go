package api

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

	"argus/src/server/cache"
	"argus/src/server/httpjson"
	"argus/src/server/store"
)

const (
	invalidCVEFields = "Invalid CVE fields"
	cveNotFound      = "CVE not found"
)

var (
	ecosystemFilter = regexp.MustCompile(`^[a-zA-Z0-9.+-]+$`)
	pageNumber      = regexp.MustCompile(`^[+-]?([0-9]+\.?[0-9]*|\.[0-9]+)([eE][+-]?[0-9]+)?$`)
)

func (a *publicAPI) registerCVEs(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/cves", a.listCVEs)
	mux.HandleFunc("GET /api/cves/{cveId}", a.getCVE)
	mux.HandleFunc("PATCH /api/cves/{cveId}", a.resourceAdmin("cveId", a.patchCVE))
	mux.HandleFunc("PATCH /api/cves/{cveId}/status", a.resourceAdmin("cveId", a.patchCVEStatus))
	mux.HandleFunc("POST /api/cves/batch-status", a.resourceAdmin("", a.batchCVEStatus))
	mux.HandleFunc("DELETE /api/cves/{cveId}", a.resourceAdmin("cveId", a.deleteCVE))
}

func (a *publicAPI) listCVEs(w http.ResponseWriter, r *http.Request) {
	query, err := url.ParseQuery(strings.ReplaceAll(r.URL.RawQuery, ";", "%3B"))
	if err != nil {
		httpjson.Error(w, http.StatusBadRequest, invalidCVEFields)
		return
	}
	filters := store.CVEFilters{
		Query:     query.Get("query"),
		Severity:  query.Get("severity"),
		Status:    query.Get("status"),
		Ecosystem: query.Get("ecosystem"),
	}
	page, validPage := resourcePage(query, "page", 1, min(1<<53-1, int64(math.MaxInt)))
	pageSize, validPageSize := resourcePage(query, "pageSize", 10, 5000)
	if !validPage || !validPageSize ||
		(query.Has("severity") && !store.ValidSeverity(filters.Severity)) ||
		(query.Has("status") && !store.ValidTriageStatus(filters.Status)) ||
		(query.Has("ecosystem") && !ecosystemFilter.MatchString(filters.Ecosystem)) {
		httpjson.Error(w, http.StatusBadRequest, invalidCVEFields)
		return
	}
	filters.Page, filters.PageSize = page, pageSize
	ctx := r.Context()
	result, err := cache.Read(ctx, a.cache, "cves:"+url.QueryEscape(r.URL.RawQuery), 10, func() (store.CVEPage, error) {
		return a.store.ListCVEs(ctx, filters)
	})
	if operationError(w, r, err) {
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]any{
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
	item, err := a.store.GetCVE(r.Context(), r.PathValue("cveId"))
	if operationError(w, r, err) {
		return
	}
	if item == nil {
		httpjson.Error(w, http.StatusNotFound, cveNotFound)
		return
	}
	httpjson.Data(w, http.StatusOK, item)
}

func (a *publicAPI) patchCVE(w http.ResponseWriter, r *http.Request, input store.Mutation) {
	rules := store.CVEFields()
	fields := resourceFields(w, r, invalidCVEFields, rules)
	if fields == nil {
		return
	}
	item, err := a.store.UpdateCVE(r.Context(), input, fields)
	if errors.Is(err, store.ErrInvalidMutation) {
		writeInvalidResourceFields(w, invalidCVEFields, fields, rules)
		return
	}
	a.resourceMutationResult(w, r, item != nil, item, err, cveNotFound)
}

func (a *publicAPI) patchCVEStatus(w http.ResponseWriter, r *http.Request, input store.Mutation) {
	status, ok := resourceStatus(w, r, store.ValidTriageStatus, "Invalid triage status")
	if !ok {
		return
	}
	item, err := a.store.UpdateCVEStatus(r.Context(), input, status)
	a.resourceMutationResult(w, r, item != nil, item, err, cveNotFound)
}

func (a *publicAPI) batchCVEStatus(w http.ResponseWriter, r *http.Request, input store.Mutation) {
	var body map[string]json.RawMessage
	var status string
	var ids []string
	if !httpjson.Read(w, r, &body) ||
		json.Unmarshal(body["status"], &status) != nil || !store.ValidTriageStatus(status) ||
		json.Unmarshal(body["cveIds"], &ids) != nil || len(ids) == 0 || slices.Contains(ids, "") {
		httpjson.Error(w, http.StatusBadRequest, "cveIds and status are required")
		return
	}
	items, err := a.store.BatchCVEStatus(r.Context(), input.ActorEmail, ids, status)
	if !operationError(w, r, err) {
		a.cache.Invalidate(r.Context())
		httpjson.Data(w, http.StatusOK, items)
	}
}

func (a *publicAPI) deleteCVE(w http.ResponseWriter, r *http.Request, input store.Mutation) {
	deleted, err := a.store.DeleteCVE(r.Context(), input)
	a.resourceMutationResult(w, r, deleted, map[string]bool{"deleted": true}, err, cveNotFound)
}
