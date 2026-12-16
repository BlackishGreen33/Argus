package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"argus/src/server/auth"
	"argus/src/server/httpjson"
	"argus/src/server/jobs"
	"argus/src/server/store"
)

func (a *publicAPI) registerImports(mux *http.ServeMux) {
	queue := jobs.Load()

	mux.HandleFunc("POST /api/imports", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := a.admin(w, r)
		if !ok {
			return
		}
		ctx := r.Context()
		job, err := a.store.CreateImportJob(ctx, actor)
		if operationError(w, r, err) {
			return
		}
		prepared, err := a.dispatchImport(ctx, queue, job, actor)
		if operationError(w, r, err) {
			return
		}
		if !a.store.Persistent() {
			job = prepared
		}
		a.cache.Invalidate(ctx)
		httpjson.Data(w, http.StatusAccepted, job)
	})

	mux.HandleFunc("GET /api/imports/{id}", func(w http.ResponseWriter, r *http.Request) {
		job, err := a.store.GetImportJob(r.Context(), r.PathValue("id"))
		writeImportJob(w, r, job, err)
	})

	mux.HandleFunc("POST /api/imports/{id}/merge", a.importMutation(a.store.MergeImportJob))
	mux.HandleFunc("POST /api/imports/{id}/retry", a.importMutation(func(ctx context.Context, request store.Mutation) (*store.ImportJob, error) {
		job, err := a.store.RetryImportJob(ctx, request)
		if err != nil || job == nil || job.Status != "QUEUED" {
			return job, err
		}
		return a.dispatchImport(ctx, queue, job, request.ActorEmail)
	}))

	mux.HandleFunc("POST "+jobs.ImportWorkerPath, func(w http.ResponseWriter, r *http.Request) {
		a.importWorker(w, r, queue)
	})
}

func (a *publicAPI) importMutation(operation func(context.Context, store.Mutation) (*store.ImportJob, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := a.admin(w, r)
		if !ok {
			return
		}
		request := store.Mutation{ID: r.PathValue("id"), ActorEmail: actor}
		job, err := operation(r.Context(), request)
		if err == nil && job != nil {
			a.cache.Invalidate(r.Context())
		}
		writeImportJob(w, r, job, err)
	}
}

func (a *publicAPI) dispatchImport(ctx context.Context, queue jobs.Queue, job *store.ImportJob, actor string) (*store.ImportJob, error) {
	if a.store.Persistent() && queue.Publish(ctx, job.ID, actor) {
		return job, nil
	}
	request := store.Mutation{ID: job.ID, ActorEmail: actor}
	prepared, err := a.store.PrepareImportJob(ctx, request)
	if prepared == nil && err == nil {
		return job, nil
	}
	return prepared, err
}

func writeImportJob(w http.ResponseWriter, r *http.Request, job *store.ImportJob, err error) {
	if operationError(w, r, err) {
		return
	}
	if job == nil {
		httpjson.Error(w, http.StatusNotFound, "Import job not found")
		return
	}
	httpjson.Data(w, http.StatusOK, job)
}

func (a *publicAPI) importWorker(w http.ResponseWriter, r *http.Request, queue jobs.Queue) {
	if !queue.VerifiesSignatures() && !a.auth.Demo() {
		httpjson.Error(w, http.StatusServiceUnavailable, "Invalid QStash signature")
		return
	}
	signature := r.Header.Get("Upstash-Signature")
	if queue.VerifiesSignatures() && signature == "" {
		httpjson.Error(w, http.StatusUnauthorized, "Missing QStash signature")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		httpjson.Error(w, http.StatusBadRequest, "Invalid worker payload")
		return
	}
	if queue.VerifiesSignatures() {
		origin := auth.Origin(r)
		if origin == "" || !queue.Verify(signature, body, origin+r.URL.RequestURI()) {
			httpjson.Error(w, http.StatusUnauthorized, "Invalid QStash signature")
			return
		}
	}

	if !json.Valid(body) {
		httpjson.Error(w, http.StatusBadRequest, "Invalid worker payload")
		return
	}
	var payload map[string]json.RawMessage
	var id, actor *string
	if json.Unmarshal(body, &payload) != nil || json.Unmarshal(payload["jobId"], &id) != nil || id == nil || *id == "" {
		httpjson.Error(w, http.StatusBadRequest, "jobId is required")
		return
	}
	if raw, ok := payload["actorEmail"]; ok && (json.Unmarshal(raw, &actor) != nil || actor == nil) {
		httpjson.Error(w, http.StatusBadRequest, "jobId is required")
		return
	}

	actorEmail := a.auth.AdminEmail()
	if actor != nil {
		actorEmail = *actor
	}
	request := store.Mutation{ID: *id, ActorEmail: actorEmail}
	job, err := a.store.PrepareImportJob(r.Context(), request)
	if err == nil && job != nil {
		a.cache.Invalidate(r.Context())
	}
	writeImportJob(w, r, job, err)
}
