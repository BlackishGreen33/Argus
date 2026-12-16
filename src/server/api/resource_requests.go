package api

import (
	"encoding/json"
	"net/http"

	"argus/src/server/httpjson"
	"argus/src/server/store"
)

func (a *publicAPI) resourceAdmin(key string, handler func(http.ResponseWriter, *http.Request, store.Mutation)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		email, ok := a.admin(w, r)
		if ok {
			handler(w, r, store.Mutation{ID: r.PathValue(key), ActorEmail: email})
		}
	}
}

func (a *publicAPI) resourceMutationResult(w http.ResponseWriter, r *http.Request, found bool, value any, err error, missing string) {
	if operationError(w, r, err) {
		return
	}
	if !found {
		httpjson.Error(w, http.StatusNotFound, missing)
		return
	}
	a.cache.Invalidate(r.Context())
	httpjson.Data(w, http.StatusOK, value)
}

func resourceStatus(w http.ResponseWriter, r *http.Request, valid func(string) bool, message string) (string, bool) {
	var fields map[string]json.RawMessage
	var status string
	if !httpjson.Read(w, r, &fields) || json.Unmarshal(fields["status"], &status) != nil || !valid(status) {
		httpjson.Error(w, http.StatusBadRequest, message)
		return "", false
	}
	return status, true
}

func resourceFields(w http.ResponseWriter, r *http.Request, message string, rules store.FieldRules) map[string]json.RawMessage {
	var body map[string]json.RawMessage
	if !httpjson.Read(w, r, &body) || body == nil {
		writeInvalidResourceFields(w, message, nil, store.FieldRules{})
		return nil
	}
	return rules.Select(body)
}

func writeInvalidResourceFields(w http.ResponseWriter, message string, fields map[string]json.RawMessage, rules store.FieldRules, required ...string) {
	fieldErrors := rules.Errors(fields, required...)
	formErrors := []string{}
	if fields == nil {
		formErrors = append(formErrors, "Expected a JSON object")
	} else if len(fieldErrors) == 0 {
		formErrors = append(formErrors, "Invalid value")
	}
	httpjson.Write(w, http.StatusBadRequest, map[string]any{
		"ok": false,
		"error": map[string]any{
			"message": message,
			"details": map[string]any{"formErrors": formErrors, "fieldErrors": fieldErrors},
		},
	})
}
