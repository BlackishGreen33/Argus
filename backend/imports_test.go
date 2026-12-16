package backend

import (
	"context"
	"testing"
)

func TestDemoImportKeepsReviewedAndMissingRecords(t *testing.T) {
	s := &store{demo: demoState{
		Components: []component{{PURL: "pkg:missing"}},
		CVEs: []cve{
			{ID: "local-id", CVEID: "CVE-2026-9999", TriageStatus: "CONFIRMED",
				Candidates: []candidate{{ID: "reviewed", ComponentPURL: "pkg:7-zip/7-zip", Status: "REJECTED"}}},
			{ID: "missing-id", CVEID: "local-only"},
		},
	}}
	ctx := context.Background()
	actor := actorRequest{ActorEmail: "admin@example.com"}
	job, err := s.createImportJob(ctx, actor)
	if err != nil || job == nil || job.Status != "QUEUED" {
		t.Fatalf("create: %+v, %v", job, err)
	}
	request := mutationRequest{idRequest{job.ID}, actor}
	if early, err := s.mergeImportJob(ctx, request); err != nil || early.Status != "QUEUED" {
		t.Fatalf("merge without preview: %+v, %v", early, err)
	}
	preview, err := s.prepareImportJob(ctx, request)
	if err != nil || preview == nil || preview.Status != "PREVIEW_READY" || preview.Summary["candidates"] != 3576 {
		t.Fatalf("preview: %+v, %v", preview, err)
	}
	for range 2 {
		merged, err := s.mergeImportJob(ctx, request)
		if err != nil || merged == nil || merged.Status != "SUCCEEDED" {
			t.Fatalf("merge: %+v, %v", merged, err)
		}
	}
	reviewed := s.demo.CVEs[0]
	if reviewed.ID != "local-id" || reviewed.TriageStatus != "CONFIRMED" ||
		reviewed.Candidates[0].ID != "reviewed" || reviewed.Candidates[0].Status != "REJECTED" {
		t.Fatalf("merge overwrote reviewed data: %+v", reviewed)
	}
	if !s.demo.CVEs[1].SourceMissing || !s.demo.Components[0].SourceMissing || len(s.demo.Audit) != 3 {
		t.Fatalf("merge lost missing records or duplicated audit: %+v", s.demo.Audit)
	}
}
