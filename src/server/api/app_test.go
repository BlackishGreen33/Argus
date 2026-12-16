package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNativeAPI(t *testing.T) {
	t.Setenv("DEMO_MODE", "true")
	t.Setenv("NEXT_PUBLIC_SUPABASE_URL", "")
	t.Setenv("UPSTASH_REDIS_REST_URL", "")
	t.Setenv("QSTASH_CURRENT_SIGNING_KEY", "")
	handler := Handler()
	for _, test := range []struct {
		method string
		path   string
		status int
	}{
		{http.MethodGet, "/api/health", http.StatusOK},
		{http.MethodGet, "/api/cves?page=1", http.StatusOK},
		{http.MethodGet, "/api/cves?page=", http.StatusBadRequest},
		{http.MethodGet, "/api/source-preview", http.StatusNotFound},
		{http.MethodDelete, "/api/cves/CVE-2026-9999", http.StatusForbidden},
		{http.MethodPost, "/api/imports/unknown/merge", http.StatusForbidden},
	} {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, nil))
			if response.Code != test.status || !json.Valid(response.Body.Bytes()) {
				t.Fatalf("got HTTP %d, want %d: %s", response.Code, test.status, response.Body)
			}
		})
	}
}
