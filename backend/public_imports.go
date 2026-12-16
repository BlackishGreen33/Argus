package backend

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
)

const importWorkerPath = "/api/import-worker"

func (a *publicAPI) registerImports(mux *http.ServeMux) {
	queue := loadImportQueue()

	mux.HandleFunc("GET /api/overview", func(w http.ResponseWriter, r *http.Request) {
		data, err := cached(r.Context(), a.cache, "overview", 15, func() (overviewData, error) {
			return a.store.overview(r.Context(), struct{}{})
		})
		if !operationError(w, r, err) {
			writeData(w, http.StatusOK, data)
		}
	})

	mux.HandleFunc("GET /api/audit-events", func(w http.ResponseWriter, r *http.Request) {
		data, err := cached(r.Context(), a.cache, "audit-events", 5, func() ([]auditEvent, error) {
			return a.store.listAuditEvents(r.Context(), struct{}{})
		})
		if !operationError(w, r, err) {
			writeData(w, http.StatusOK, data)
		}
	})

	mux.HandleFunc("POST /api/imports", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := a.admin(w, r)
		if !ok {
			return
		}
		ctx := r.Context()
		job, err := a.store.createImportJob(ctx, actorRequest{ActorEmail: actor})
		if operationError(w, r, err) {
			return
		}
		prepared, err := a.dispatchImport(ctx, queue, job, actor)
		if operationError(w, r, err) {
			return
		}
		if a.store.db == nil {
			job = prepared
		}
		a.invalidate(ctx)
		writeData(w, http.StatusAccepted, job)
	})

	mux.HandleFunc("GET /api/imports/{id}", func(w http.ResponseWriter, r *http.Request) {
		job, err := a.store.getImportJob(r.Context(), idRequest{ID: r.PathValue("id")})
		writeImportJob(w, r, job, err)
	})

	mux.HandleFunc("POST /api/imports/{id}/merge", a.importMutation(a.store.mergeImportJob))
	mux.HandleFunc("POST /api/imports/{id}/retry", a.importMutation(func(ctx context.Context, request mutationRequest) (*importJob, error) {
		job, err := a.store.retryImportJob(ctx, request)
		if err != nil || job == nil || job.Status != "QUEUED" {
			return job, err
		}
		return a.dispatchImport(ctx, queue, job, request.ActorEmail)
	}))

	mux.HandleFunc("POST "+importWorkerPath, func(w http.ResponseWriter, r *http.Request) {
		a.importWorker(w, r, queue)
	})
}

func (a *publicAPI) importMutation(operation func(context.Context, mutationRequest) (*importJob, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := a.admin(w, r)
		if !ok {
			return
		}
		request := mutationRequest{idRequest: idRequest{ID: r.PathValue("id")}, actorRequest: actorRequest{ActorEmail: actor}}
		job, err := operation(r.Context(), request)
		if err == nil && job != nil {
			a.invalidate(r.Context())
		}
		writeImportJob(w, r, job, err)
	}
}

func (a *publicAPI) dispatchImport(ctx context.Context, queue importQueue, job *importJob, actor string) (*importJob, error) {
	if a.store.db != nil && queue.publish(ctx, job.ID, actor) {
		return job, nil
	}
	request := mutationRequest{idRequest: idRequest{ID: job.ID}, actorRequest: actorRequest{ActorEmail: actor}}
	prepared, err := a.store.prepareImportJob(ctx, request)
	if prepared == nil && err == nil {
		return job, nil
	}
	return prepared, err
}

func writeImportJob(w http.ResponseWriter, r *http.Request, job *importJob, err error) {
	if operationError(w, r, err) {
		return
	}
	if job == nil {
		writeError(w, http.StatusNotFound, "Import job not found")
		return
	}
	writeData(w, http.StatusOK, job)
}

func (a *publicAPI) importWorker(w http.ResponseWriter, r *http.Request, queue importQueue) {
	if !queue.verifiesSignatures() && !a.auth.demo {
		writeError(w, http.StatusServiceUnavailable, "Invalid QStash signature")
		return
	}
	signature := r.Header.Get("Upstash-Signature")
	if queue.verifiesSignatures() && signature == "" {
		writeError(w, http.StatusUnauthorized, "Missing QStash signature")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid worker payload")
		return
	}
	if queue.verifiesSignatures() {
		origin := effectiveOrigin(r)
		if origin == "" || !queue.verify(signature, body, origin+r.URL.RequestURI()) {
			writeError(w, http.StatusUnauthorized, "Invalid QStash signature")
			return
		}
	}

	if !json.Valid(body) {
		writeError(w, http.StatusBadRequest, "Invalid worker payload")
		return
	}
	var payload map[string]json.RawMessage
	var id, actor *string
	if json.Unmarshal(body, &payload) != nil || json.Unmarshal(payload["jobId"], &id) != nil || id == nil || *id == "" {
		writeError(w, http.StatusBadRequest, "jobId is required")
		return
	}
	if raw, ok := payload["actorEmail"]; ok && (json.Unmarshal(raw, &actor) != nil || actor == nil) {
		writeError(w, http.StatusBadRequest, "jobId is required")
		return
	}

	request := mutationRequest{
		idRequest:    idRequest{ID: *id},
		actorRequest: actorRequest{ActorEmail: valueOr(actor, a.auth.adminEmail)},
	}
	job, err := a.store.prepareImportJob(r.Context(), request)
	if err == nil && job != nil {
		a.invalidate(r.Context())
	}
	writeImportJob(w, r, job, err)
}
