package api

import (
	_ "embed"
	"io"
	"net/http"
	"runtime"

	"argus/src/server/cache"
	"argus/src/server/httpjson"
	"argus/src/server/store"
)

//go:embed openapi.json
var openAPI []byte

func (a *publicAPI) registerSystem(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		httpjson.Write(w, http.StatusOK, map[string]any{"ok": true, "service": "argus", "backend": "go", "go": runtime.Version()})
	})
	mux.HandleFunc("GET /api/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(openAPI)
	})
	mux.HandleFunc("GET /api/docs", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<!doctype html><html><head><meta charset="utf-8"><title>Argus REST API</title></head><body style="font-family:system-ui;padding:40px;background:#f4f1eb;color:#262522"><h1>Argus REST API</h1><p>OpenAPI JSON: <a href="/api/openapi.json">/api/openapi.json</a></p><p>Try <code>GET /api/cves</code> or <code>GET /api/overview</code>.</p></body></html>`)
	})

	mux.HandleFunc("GET /api/overview", func(w http.ResponseWriter, r *http.Request) {
		data, err := cache.Read(r.Context(), a.cache, "overview", 15, func() (store.OverviewData, error) {
			return a.store.Overview(r.Context())
		})
		if !operationError(w, r, err) {
			httpjson.Data(w, http.StatusOK, data)
		}
	})

	mux.HandleFunc("GET /api/audit-events", func(w http.ResponseWriter, r *http.Request) {
		data, err := cache.Read(r.Context(), a.cache, "audit-events", 5, func() ([]store.AuditEvent, error) {
			return a.store.ListAuditEvents(r.Context())
		})
		if !operationError(w, r, err) {
			httpjson.Data(w, http.StatusOK, data)
		}
	})
}
