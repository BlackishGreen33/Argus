package backend

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestDemoMutationsPreserveSnapshotsAndAudit(t *testing.T) {
	s := &store{demo: demoState{CVEs: []cve{{
		ID: "row", CVEID: "CVE-1", SourceID: "source", TriageStatus: "PENDING",
		Title: ptr("keep"), CVSSScoreV3: ptr(8.0), AffectedVersions: []string{"old"},
		Candidates: []candidate{{ID: "candidate", Status: "CANDIDATE"}},
	}}}}
	ctx := t.Context()
	actor := actorRequest{ActorEmail: "admin@example.test"}
	cveKey := mutationRequest{idRequest{ID: "CVE-1"}, actor}
	updated, err := s.updateCve(ctx, patchRequest{cveKey, editsFromJSON(t, `{"cvssScoreV3":null,"affectedVersions":[]}`)})
	if err != nil || updated == nil || updated.Title == nil || *updated.Title != "keep" ||
		updated.CVSSScoreV3 != nil || updated.AffectedVersions == nil || len(updated.AffectedVersions) != 0 {
		t.Fatalf("partial edit lost field semantics: %+v, %v", updated, err)
	}
	_, err = s.updateCve(ctx, patchRequest{cveKey, editsFromJSON(t, `{"cweIds":[null]}`)})
	if !errors.Is(err, errInvalidMutation) {
		t.Fatalf("accepted invalid array: %v", err)
	}
	candidateKey := mutationRequest{idRequest{ID: "candidate"}, actor}
	if _, err := s.updateCandidate(ctx, statusRequest{candidateKey, "CONFIRMED"}); err != nil {
		t.Fatal(err)
	}
	batch, err := s.batchUpdateStatus(ctx, batchRequest{actor, []string{"missing", "CVE-1"}, "DEFERRED"})
	if err != nil || len(batch) != 1 || batch[0].TriageStatus != "DEFERRED" || len(batch[0].History) != 2 {
		t.Fatalf("unexpected batch response: %+v, %v", batch, err)
	}
	if updated.TriageStatus != "PENDING" || updated.Candidates[0].Status != "CANDIDATE" || len(updated.History) != 1 {
		t.Fatalf("subsequent mutations changed an earlier response: %+v", updated)
	}
	if e := s.demo.Audit[0]; e.Action != "BATCH_STATUS_CHANGED" || e.ActorEmail == nil || *e.ActorEmail != actor.ActorEmail {
		t.Fatalf("missing batch actor/action: %+v", e)
	}
}

func editsFromJSON(t *testing.T, raw string) map[string]json.RawMessage {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}
