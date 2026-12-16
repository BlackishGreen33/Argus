package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"argus/src/server/store"
)

func TestResourceQueryPagination(t *testing.T) {
	t.Setenv("DEMO_MODE", "true")
	t.Setenv("UPSTASH_REDIS_REST_URL", "")
	handler := Handler()

	for _, query := range []string{"status=BOGUS", "severity=", "ecosystem=ſ", "page=", "page=1.5", "page=1_0", "page=1;2", "pageSize=5001"} {
		result := httptest.NewRecorder()
		handler.ServeHTTP(result, httptest.NewRequest(http.MethodGet, "/api/cves?"+query, nil))
		if result.Code != http.StatusBadRequest {
			t.Errorf("query %s got status %d: %s", query, result.Code, result.Body.String())
		}
	}

	result := httptest.NewRecorder()
	handler.ServeHTTP(result, httptest.NewRequest(http.MethodGet, "/api/cves?severity=HIGH&page=1e0&pageSize=0x1", nil))
	var response struct {
		Data []store.CVE
		Meta struct{ Total, Page, PageSize int }
	}
	if err := json.Unmarshal(result.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if result.Code != http.StatusOK || len(response.Data) != 1 || response.Data[0].Severity == nil || *response.Data[0].Severity != "HIGH" ||
		response.Meta.Total != 4 || response.Meta.Page != 1 || response.Meta.PageSize != 1 {
		t.Fatalf("unexpected filtered response %d: %s", result.Code, result.Body.String())
	}
}
