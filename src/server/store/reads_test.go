package store

import (
	"math"
	"reflect"
	"testing"
)

func TestDemoQueryContract(t *testing.T) {
	related := []Candidate{{ComponentPURL: "pkg:npm/alpha", ComponentName: "Example Alpha"}}
	s := &Store{demo: demoState{CVEs: []CVE{
		{CVEID: "CVE-1", Severity: ptr("HIGH"), CVSSScoreV3: ptr(0.0), CVSSScoreV4: ptr(9.8), TriageStatus: "PENDING", Candidates: related},
		{CVEID: "CVE-2", Severity: ptr("HIGH"), CVSSScoreV4: ptr(8.4), TriageStatus: "DEFERRED", Candidates: related},
		{CVEID: "CVE-3", Severity: ptr("CRITICAL"), TriageStatus: "CONFIRMED"},
	}}}

	in := CVEFilters{Query: " ALPHA ", Severity: "HIGH", Ecosystem: "npm", Page: 1, PageSize: 1}
	page, err := s.ListCVEs(t.Context(), in)
	if err != nil || page.Total != 2 || len(page.Data) != 1 || page.Data[0].CVEID != "CVE-2" {
		t.Fatalf("ranked first page = %+v, %v", page, err)
	}
	page.Data[0].Candidates[0].Status = "REJECTED"
	detail, err := s.GetCVE(t.Context(), "CVE-2")
	if err != nil || detail == nil || detail.Candidates[0].Status != "" {
		t.Fatalf("detail was affected by editing the page result: %+v, %v", detail, err)
	}

	in.Page, in.PageSize = math.MaxInt, 5000
	page, err = s.ListCVEs(t.Context(), in)
	if err != nil || page.Total != 2 || page.Data == nil || len(page.Data) != 0 {
		t.Fatalf("out-of-range page = %+v, %v", page, err)
	}

	Overview, err := s.Overview(t.Context())
	ecosystems := []CountByName{{Name: "npm", Count: 2}}
	if err != nil || Overview.RiskIndex != 50 || Overview.OpenCritical != 0 || Overview.OpenHigh != 2 ||
		!reflect.DeepEqual(Overview.Ecosystems, ecosystems) {
		t.Fatalf("overview = %+v, %v", Overview, err)
	}
}
