package backend

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResourceQueryPagination(t *testing.T) {
	api := publicAPI{store: &store{demo: demoState{CVEs: []cve{
		{CVEID: "CVE-1", Severity: ptr("HIGH"), TriageStatus: "PENDING"},
	}}}}
	mux := http.NewServeMux()
	api.registerResources(mux)

	for _, query := range []string{"status=BOGUS", "severity=", "ecosystem=ſ", "page=", "page=1.5", "page=1_0", "page=1;2", "pageSize=5001"} {
		result := httptest.NewRecorder()
		mux.ServeHTTP(result, httptest.NewRequest(http.MethodGet, "/api/cves?"+query, nil))
		if result.Code != http.StatusBadRequest {
			t.Errorf("query %s got status %d: %s", query, result.Code, result.Body.String())
		}
	}

	result := httptest.NewRecorder()
	mux.ServeHTTP(result, httptest.NewRequest(http.MethodGet, "/api/cves?severity=HIGH&page=1e0&pageSize=0x1", nil))
	var response struct {
		Data []cve
		Meta struct{ Total, Page, PageSize int }
	}
	if err := json.Unmarshal(result.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if result.Code != http.StatusOK || len(response.Data) != 1 || response.Data[0].CVEID != "CVE-1" ||
		response.Meta.Total != 1 || response.Meta.Page != 1 || response.Meta.PageSize != 1 {
		t.Fatalf("unexpected filtered response %d: %s", result.Code, result.Body.String())
	}
}
