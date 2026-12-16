package store

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestDemoMutationsPreserveSnapshotsAndAudit(t *testing.T) {
	s := &Store{demo: demoState{CVEs: []CVE{{
		ID: "row", CVEID: "CVE-1", SourceID: "source", TriageStatus: "PENDING",
		Title: ptr("keep"), CVSSScoreV3: ptr(8.0), AffectedVersions: []string{"old"},
		Candidates: []Candidate{{ID: "candidate", Status: "CANDIDATE"}},
	}}}}
	ctx := t.Context()
	actor := "admin@example.test"
	cveKey := Mutation{ID: "CVE-1", ActorEmail: actor}
	updated, err := s.UpdateCVE(ctx, cveKey, editsFromJSON(t, `{"cvssScoreV3":null,"affectedVersions":[]}`))
	if err != nil || updated == nil || updated.Title == nil || *updated.Title != "keep" ||
		updated.CVSSScoreV3 != nil || updated.AffectedVersions == nil || len(updated.AffectedVersions) != 0 {
		t.Fatalf("partial edit lost field semantics: %+v, %v", updated, err)
	}
	_, err = s.UpdateCVE(ctx, cveKey, editsFromJSON(t, `{"cweIds":[null]}`))
	if !errors.Is(err, ErrInvalidMutation) {
		t.Fatalf("accepted invalid array: %v", err)
	}
	candidateKey := Mutation{ID: "candidate", ActorEmail: actor}
	if _, err := s.UpdateCandidateStatus(ctx, candidateKey, "CONFIRMED"); err != nil {
		t.Fatal(err)
	}
	batch, err := s.BatchCVEStatus(ctx, actor, []string{"missing", "CVE-1"}, "DEFERRED")
	if err != nil || len(batch) != 1 || batch[0].TriageStatus != "DEFERRED" || len(batch[0].History) != 2 {
		t.Fatalf("unexpected batch response: %+v, %v", batch, err)
	}
	if updated.TriageStatus != "PENDING" || updated.Candidates[0].Status != "CANDIDATE" || len(updated.History) != 1 {
		t.Fatalf("subsequent mutations changed an earlier response: %+v", updated)
	}
	if e := s.demo.Audit[0]; e.Action != "BATCH_STATUS_CHANGED" || e.ActorEmail == nil || *e.ActorEmail != actor {
		t.Fatalf("missing batch actor/action: %+v", e)
	}
}

func TestComponentFieldRules(t *testing.T) {
	fields := editsFromJSON(t, `{"purl":"pkg:npm/example","vendor":null,"name":null,"actorEmail":"ignored"}`)
	patchRules := ComponentPatchFields()
	patch := patchRules.Select(fields)
	if len(patch) != 2 || string(patch["vendor"]) != "null" || string(patch["name"]) != "null" {
		t.Fatalf("unexpected selected patch fields: %v", patch)
	}
	patchErrors := patchRules.Errors(patch)
	if len(patchErrors) != 1 || len(patchErrors["name"]) == 0 {
		t.Fatalf("unexpected patch field errors: %v", patchErrors)
	}
	createRules := ComponentCreateFields()
	create := createRules.Select(fields)
	if string(create["purl"]) != string(fields["purl"]) {
		t.Fatal("Component creation must accept the original PURL")
	}
	createErrors := createRules.Errors(create, "purl", "name", "version")
	if len(createErrors) != 2 || len(createErrors["name"]) == 0 || len(createErrors["version"]) == 0 {
		t.Fatalf("unexpected create field errors: %v", createErrors)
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
