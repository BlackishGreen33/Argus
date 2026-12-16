package backend

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5"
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

func TestTransactionPoolerConfig(t *testing.T) {
	config, err := databaseConfig("postgresql://postgres@localhost:6543/postgres?pgbouncer=true&sslmode=require")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := config.ConnConfig.RuntimeParams["pgbouncer"]; ok {
		t.Fatal("Prisma's pgbouncer option leaked to PostgreSQL")
	}
	if config.ConnConfig.DefaultQueryExecMode != pgx.QueryExecModeExec {
		t.Fatal("pooler connection should use unnamed extended protocol statements")
	}
}
