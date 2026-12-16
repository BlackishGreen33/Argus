package api

import (
	"errors"
	"net/http"
	"net/url"

	"argus/src/server/cache"
	"argus/src/server/httpjson"
	"argus/src/server/store"
)

const (
	invalidComponentFields = "Invalid component fields"
	componentNotFound      = "Component not found"
)

func (a *publicAPI) registerComponents(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/components", a.listComponents)
	mux.HandleFunc("POST /api/components", a.resourceAdmin("", a.createComponent))
	mux.HandleFunc("PATCH /api/components/{purl...}", a.resourceAdmin("purl", a.patchComponent))
	mux.HandleFunc("DELETE /api/components/{purl...}", a.resourceAdmin("purl", a.deleteComponent))
	mux.HandleFunc("PATCH /api/cpe-candidates/{id}", a.resourceAdmin("id", a.patchCandidate))
}

func (a *publicAPI) listComponents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	query := r.URL.Query().Get("query")
	items, err := cache.Read(ctx, a.cache, "components:"+url.QueryEscape(query), 30, func() ([]store.Component, error) {
		return a.store.ListComponents(ctx, query)
	})
	if !operationError(w, r, err) {
		httpjson.Data(w, http.StatusOK, items)
	}
}

func (a *publicAPI) createComponent(w http.ResponseWriter, r *http.Request, input store.Mutation) {
	rules := store.ComponentCreateFields()
	fields := resourceFields(w, r, invalidComponentFields, rules)
	if fields == nil {
		return
	}
	item, err := a.store.CreateComponent(r.Context(), input.ActorEmail, fields)
	switch {
	case errors.Is(err, store.ErrInvalidMutation):
		writeInvalidResourceFields(w, invalidComponentFields, fields, rules, "purl", "name", "version")
		return
	case errors.Is(err, store.ErrConflict):
		httpjson.Error(w, http.StatusConflict, "Component already exists")
		return
	}
	if !operationError(w, r, err) {
		a.cache.Invalidate(r.Context())
		httpjson.Data(w, http.StatusCreated, item)
	}
}

func (a *publicAPI) patchComponent(w http.ResponseWriter, r *http.Request, input store.Mutation) {
	if input.ID == "" {
		httpjson.Error(w, http.StatusNotFound, componentNotFound)
		return
	}
	rules := store.ComponentPatchFields()
	fields := resourceFields(w, r, invalidComponentFields, rules)
	if fields == nil {
		return
	}
	item, err := a.store.UpdateComponent(r.Context(), input, fields)
	if errors.Is(err, store.ErrInvalidMutation) {
		writeInvalidResourceFields(w, invalidComponentFields, fields, rules)
		return
	}
	a.resourceMutationResult(w, r, item != nil, item, err, componentNotFound)
}

func (a *publicAPI) deleteComponent(w http.ResponseWriter, r *http.Request, input store.Mutation) {
	if input.ID == "" {
		httpjson.Error(w, http.StatusNotFound, componentNotFound)
		return
	}
	deleted, err := a.store.DeleteComponent(r.Context(), input)
	a.resourceMutationResult(w, r, deleted, map[string]bool{"deleted": true}, err, componentNotFound)
}

func (a *publicAPI) patchCandidate(w http.ResponseWriter, r *http.Request, input store.Mutation) {
	status, ok := resourceStatus(w, r, store.ValidCandidateStatus, "Invalid candidate status")
	if !ok {
		return
	}
	item, err := a.store.UpdateCandidateStatus(r.Context(), input, status)
	a.resourceMutationResult(w, r, item != nil, item, err, "Candidate not found")
}
