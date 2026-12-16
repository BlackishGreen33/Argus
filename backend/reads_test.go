package backend

import (
	"math"
	"reflect"
	"testing"
)

func TestDemoQueryContract(t *testing.T) {
	related := []candidate{{ComponentPURL: "pkg:npm/alpha", ComponentName: "Example Alpha"}}
	s := &store{demo: demoState{CVEs: []cve{
		{CVEID: "CVE-1", Severity: ptr("HIGH"), CVSSScoreV3: ptr(0.0), CVSSScoreV4: ptr(9.8), TriageStatus: "PENDING", Candidates: related},
		{CVEID: "CVE-2", Severity: ptr("HIGH"), CVSSScoreV4: ptr(8.4), TriageStatus: "DEFERRED", Candidates: related},
		{CVEID: "CVE-3", Severity: ptr("CRITICAL"), TriageStatus: "CONFIRMED"},
	}}}

	in := cveFilters{Query: " ALPHA ", Severity: "HIGH", Ecosystem: "npm", Page: 1, PageSize: 1}
	page, err := s.listCves(t.Context(), in)
	if err != nil || page.Total != 2 || len(page.Data) != 1 || page.Data[0].CVEID != "CVE-2" {
		t.Fatalf("ranked first page = %+v, %v", page, err)
	}
	page.Data[0].Candidates[0].Status = "REJECTED"
	detail, err := s.getCve(t.Context(), idRequest{ID: "CVE-2"})
	if err != nil || detail == nil || detail.Candidates[0].Status != "" {
		t.Fatalf("detail was affected by editing the page result: %+v, %v", detail, err)
	}

	in.Page, in.PageSize = math.MaxInt, 5000
	page, err = s.listCves(t.Context(), in)
	if err != nil || page.Total != 2 || page.Data == nil || len(page.Data) != 0 {
		t.Fatalf("out-of-range page = %+v, %v", page, err)
	}

	overview, err := s.overview(t.Context(), struct{}{})
	ecosystems := []countByName{{Name: "npm", Count: 2}}
	if err != nil || overview.RiskIndex != 50 || overview.OpenCritical != 0 || overview.OpenHigh != 2 ||
		!reflect.DeepEqual(overview.Ecosystems, ecosystems) {
		t.Fatalf("overview = %+v, %v", overview, err)
	}
}
