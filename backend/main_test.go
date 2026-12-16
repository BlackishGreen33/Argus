package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestPrivateAPI(t *testing.T) {
	credential := strings.Repeat("x", 32)
	s := &store{}
	if err := json.Unmarshal(demoJSON, &s.demo); err != nil {
		t.Fatal(err)
	}
	handler := api(s, credential)

	for _, tc := range []struct {
		name, auth, body string
		status           int
	}{
		{"no credential", "", `{"page":1}`, http.StatusUnauthorized},
		{"client identity field", credential, `{"page":1,"role":"admin"}`, http.StatusBadRequest},
		{"valid read", credential, `{"page":1}`, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/listCves", strings.NewReader(tc.body))
			request.Header.Set("Authorization", "Bearer "+tc.auth)
			result := httptest.NewRecorder()
			handler.ServeHTTP(result, request)
			if result.Code != tc.status {
				t.Fatalf("got %d, want %d: %s", result.Code, tc.status, result.Body)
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
