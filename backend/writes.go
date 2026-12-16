package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/jackc/pgx/v5"
)

type patchRequest struct {
	mutationRequest
	Patch map[string]json.RawMessage `json:"patch"`
}

type statusRequest struct {
	mutationRequest
	Status string `json:"status"`
}

type batchRequest struct {
	actorRequest
	IDs    []string `json:"ids"`
	Status string   `json:"status"`
}

type componentRequest struct {
	actorRequest
	Component map[string]json.RawMessage `json:"component"`
}

var errInvalidMutation = errors.New("invalid mutation")

var triageStatuses = []string{"PENDING", "CONFIRMED", "DEFERRED", "FALSE_POSITIVE"}
var severities = []string{"CRITICAL", "HIGH", "MEDIUM", "LOW"}

type fieldRule struct {
	name     string
	min      int
	max      int
	nullable bool
}

var cveFieldRules = []fieldRule{
	{name: "title", min: 1, max: 512},
	{name: "description", min: 1, max: 20000},
	{name: "severity"},
	{name: "cvssScoreV2", nullable: true},
	{name: "cvssScoreV3", nullable: true},
	{name: "cvssScoreV4", nullable: true},
	{name: "affectedVersions"},
	{name: "cweIds"},
}

var componentFieldRules = []fieldRule{
	{name: "purl", min: 3, max: 512},
	{name: "cpe", max: 255, nullable: true},
	{name: "type", max: 255, nullable: true},
	{name: "vendor", max: 255, nullable: true},
	{name: "name", min: 1, max: 255},
	{name: "version", min: 1, max: 255},
	{name: "license", max: 1000, nullable: true},
	{name: "description", max: 20000, nullable: true},
	{name: "repository", nullable: true},
	{name: "publishDate", nullable: true},
	{name: "language", max: 255, nullable: true},
	{name: "recordTime", nullable: true},
}

func decodeEdits(raw map[string]json.RawMessage, rules []fieldRule) (map[string]any, []string, error) {
	if raw == nil {
		return nil, nil, errInvalidMutation
	}
	edits := make(map[string]any, len(raw))
	names := make([]string, 0, len(raw))
	for _, rule := range rules {
		input, exists := raw[rule.name]
		if !exists {
			continue
		}
		value, err := rule.decode(input)
		if err != nil {
			return nil, nil, err
		}
		edits[rule.name] = value
		names = append(names, rule.name)
	}
	if len(edits) != len(raw) {
		return nil, nil, errInvalidMutation
	}
	return edits, names, nil
}

func (rule fieldRule) decode(raw json.RawMessage) (any, error) {
	switch rule.name {
	case "cvssScoreV2", "cvssScoreV3", "cvssScoreV4":
		var score *float64
		if json.Unmarshal(raw, &score) != nil || (score != nil && (*score < 0 || *score > 10)) {
			return nil, errInvalidMutation
		}
		return score, nil
	case "affectedVersions", "cweIds":
		var entries []*string
		if json.Unmarshal(raw, &entries) != nil || entries == nil {
			return nil, errInvalidMutation
		}
		values := make([]string, len(entries))
		for i, entry := range entries {
			if entry == nil {
				return nil, errInvalidMutation
			}
			values[i] = *entry
		}
		return values, nil
	default:
		var value *string
		if json.Unmarshal(raw, &value) != nil || (value == nil && !rule.nullable) {
			return nil, errInvalidMutation
		}
		if value != nil {
			if rule.max > 0 {
				length := 0
				for _, char := range *value {
					length += utf16.RuneLen(char)
				}
				if length < rule.min || length > rule.max {
					return nil, errInvalidMutation
				}
			}
			if rule.name == "severity" && !slices.Contains(severities, *value) {
				return nil, errInvalidMutation
			}
			if rule.name == "repository" && *value != "" {
				parsed, err := url.Parse(*value)
				if err != nil || !parsed.IsAbs() {
					return nil, errInvalidMutation
				}
			}
		}
		return value, nil
	}
}

func fieldValue[T any](edits map[string]any, field string, old T) T {
	if value, ok := edits[field]; ok {
		return value.(T)
	}
	return old
}

func (record *cve) edit(edits map[string]any) {
	record.Title = fieldValue(edits, "title", record.Title)
	record.Description = fieldValue(edits, "description", record.Description)
	record.Severity = fieldValue(edits, "severity", record.Severity)
	record.CVSSScoreV2 = fieldValue(edits, "cvssScoreV2", record.CVSSScoreV2)
	record.CVSSScoreV3 = fieldValue(edits, "cvssScoreV3", record.CVSSScoreV3)
	record.CVSSScoreV4 = fieldValue(edits, "cvssScoreV4", record.CVSSScoreV4)
	record.AffectedVersions = fieldValue(edits, "affectedVersions", record.AffectedVersions)
	record.CWEIDs = fieldValue(edits, "cweIds", record.CWEIDs)
}

func (record *component) edit(edits map[string]any) {
	record.Name = valueOr(fieldValue(edits, "name", (*string)(nil)), record.Name)
	record.Version = valueOr(fieldValue(edits, "version", (*string)(nil)), record.Version)
	record.CPE = fieldValue(edits, "cpe", record.CPE)
	record.Type = fieldValue(edits, "type", record.Type)
	record.Vendor = fieldValue(edits, "vendor", record.Vendor)
	record.License = fieldValue(edits, "license", record.License)
	record.Description = fieldValue(edits, "description", record.Description)
	record.Repository = fieldValue(edits, "repository", record.Repository)
	record.PublishDate = fieldValue(edits, "publishDate", record.PublishDate)
	record.Language = fieldValue(edits, "language", record.Language)
	record.RecordTime = fieldValue(edits, "recordTime", record.RecordTime)
}

func normalizeComponentDates(edits map[string]any) error {
	for _, key := range []string{"publishDate", "recordTime"} {
		value := fieldValue(edits, key, (*string)(nil))
		if value == nil || *value == "" {
			delete(edits, key)
			continue
		}
		var parsed time.Time
		var err error
		for _, layout := range []string{
			time.RFC3339Nano,
			"2006-01-02T15:04:05Z0700",
			"2006-01-02T15:04:05",
			"2006-01-02T15:04",
			time.DateTime,
			time.DateOnly,
			"2006-01",
			"2006",
			time.RFC1123Z,
			time.RFC1123,
			time.RFC850,
			"2006/01/02",
			"1/2/2006",
		} {
			parsed, err = time.Parse(layout, strings.TrimSpace(*value))
			if err == nil {
				break
			}
		}
		if err != nil {
			return errInvalidMutation
		}
		edits[key] = parsed.UTC().Truncate(time.Millisecond)
	}
	return nil
}

// Callers pass the fixed table and key names and validated, whitelisted edits.
func updateFields(ctx context.Context, tx pgx.Tx, table, key, id string, edits map[string]any) error {
	if len(edits) == 0 {
		return nil
	}
	assignments := []string{`"updatedAt" = now() AT TIME ZONE 'UTC'`}
	args := []any{id}
	for _, field := range slices.Sorted(maps.Keys(edits)) {
		value := edits[field]
		if array, ok := value.([]string); ok {
			encoded, err := json.Marshal(array)
			if err != nil {
				return err
			}
			value = json.RawMessage(encoded)
		}
		args = append(args, value)
		assignments = append(assignments, fmt.Sprintf("%s = $%d", pgx.Identifier{field}.Sanitize(), len(args)))
	}
	_, err := tx.Exec(ctx, `UPDATE `+table+` SET `+strings.Join(assignments, ", ")+` WHERE `+key+` = $1`, args...)
	return err
}

func cveAudit(action, email, cveID string) auditEvent {
	return auditEvent{Action: action, ActorEmail: ptr(email), TargetType: ptr("CVE"), TargetID: ptr(cveID)}
}

func componentAudit(action, email, purl string) auditEvent {
	return auditEvent{
		Action: action, ActorEmail: ptr(email), TargetType: ptr("COMPONENT"), TargetID: ptr(purl), ComponentPURL: ptr(purl),
	}
}

func (s *store) updateCve(ctx context.Context, in patchRequest) (*cve, error) {
	edits, names, err := decodeEdits(in.Patch, cveFieldRules)
	if err != nil || in.ID == "" || in.ActorEmail == "" {
		return nil, errInvalidMutation
	}
	event := cveAudit("CVE_UPDATED", in.ActorEmail, in.ID)
	event.Metadata = map[string]any{"fields": names}
	if s.db == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		index := slices.IndexFunc(s.demo.CVEs, func(row cve) bool { return row.CVEID == in.ID })
		if index < 0 {
			return nil, nil
		}
		record := &s.demo.CVEs[index]
		record.edit(edits)
		event.CVEID = ptr(record.ID)
		record.History = append([]auditEvent{s.writeDemoAudit(event)}, record.History...)
		return ptr(cloneCVE(*record)), nil
	}
	return inTx(ctx, s.db, func(tx pgx.Tx) (*cve, error) {
		var id string
		err := tx.QueryRow(ctx, `SELECT id FROM "Cve" WHERE "cveId" = $1 FOR UPDATE`, in.ID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if err := updateFields(ctx, tx, `"Cve"`, `"cveId"`, in.ID, edits); err != nil {
			return nil, err
		}
		record, err := readCVEWithHistory(ctx, tx, in.ID, 0)
		if err != nil {
			return nil, err
		}
		event.CVEID = ptr(id)
		return record, writeAudit(ctx, tx, event)
	})
}

// Caller holds the store's write lock.
func (s *store) setDemoStatus(record *cve, email, status string) {
	event := cveAudit("STATUS_CHANGED", email, record.CVEID)
	event.CVEID = ptr(record.ID)
	event.Metadata = map[string]any{"from": record.TriageStatus, "status": status}
	record.TriageStatus = status
	record.History = append([]auditEvent{s.writeDemoAudit(event)}, record.History...)
}

func (s *store) updateStatus(ctx context.Context, in statusRequest) (*cve, error) {
	if in.ID == "" || in.ActorEmail == "" || !slices.Contains(triageStatuses, in.Status) {
		return nil, errInvalidMutation
	}
	if s.db == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		index := slices.IndexFunc(s.demo.CVEs, func(row cve) bool { return row.CVEID == in.ID })
		if index < 0 {
			return nil, nil
		}
		record := &s.demo.CVEs[index]
		s.setDemoStatus(record, in.ActorEmail, in.Status)
		return ptr(cloneCVE(*record)), nil
	}
	return inTx(ctx, s.db, func(tx pgx.Tx) (*cve, error) {
		var id, previous string
		err := tx.QueryRow(ctx, `SELECT id, "triageStatus" FROM "Cve" WHERE "cveId" = $1 FOR UPDATE`, in.ID).
			Scan(&id, &previous)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE "Cve" SET "triageStatus" = $2, "updatedAt" = now() AT TIME ZONE 'UTC'
			WHERE id = $1`, id, in.Status); err != nil {
			return nil, err
		}
		record, err := readCVE(ctx, tx, in.ID)
		if err != nil {
			return nil, err
		}
		event := cveAudit("STATUS_CHANGED", in.ActorEmail, in.ID)
		event.CVEID = ptr(id)
		event.Metadata = map[string]any{"from": previous, "status": in.Status}
		return record, writeAudit(ctx, tx, event)
	})
}

func (s *store) batchUpdateStatus(ctx context.Context, in batchRequest) ([]cve, error) {
	if len(in.IDs) == 0 || slices.Contains(in.IDs, "") || in.ActorEmail == "" || !slices.Contains(triageStatuses, in.Status) {
		return nil, errInvalidMutation
	}
	event := auditEvent{Action: "BATCH_STATUS_CHANGED", ActorEmail: ptr(in.ActorEmail), TargetType: ptr("CVE"),
		Metadata: map[string]any{"cveIds": in.IDs, "status": in.Status}}
	if s.db == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		byID := make(map[string]*cve, len(s.demo.CVEs))
		for i := range s.demo.CVEs {
			row := &s.demo.CVEs[i]
			byID[row.CVEID] = row
		}
		matched := make([]*cve, 0, len(in.IDs))
		for _, id := range in.IDs {
			if record := byID[id]; record != nil {
				s.setDemoStatus(record, in.ActorEmail, in.Status)
				matched = append(matched, record)
			}
		}
		s.writeDemoAudit(event)
		result := make([]cve, 0, len(matched))
		for _, record := range matched {
			result = append(result, cloneCVE(*record))
		}
		return result, nil
	}
	return inTx(ctx, s.db, func(tx pgx.Tx) ([]cve, error) {
		rows, err := tx.Query(ctx, `SELECT id, "cveId" FROM "Cve"
			WHERE "cveId" = ANY($1::text[]) ORDER BY id FOR UPDATE`, in.IDs)
		if err != nil {
			return nil, err
		}
		type cveKey struct{ ID, CVEID string }
		keys, err := pgx.CollectRows(rows, pgx.RowToStructByPos[cveKey])
		if err != nil {
			return nil, err
		}
		if len(keys) > 0 {
			lockedIDs := make([]string, 0, len(keys))
			for _, key := range keys {
				lockedIDs = append(lockedIDs, key.ID)
			}
			if _, err := tx.Exec(ctx, `UPDATE "Cve" SET "triageStatus" = $2, "updatedAt" = now() AT TIME ZONE 'UTC'
				WHERE id = ANY($1::text[])`, lockedIDs, in.Status); err != nil {
				return nil, err
			}
		}
		result := make([]cve, 0, len(keys))
		for _, key := range keys {
			audit := cveAudit("STATUS_CHANGED", in.ActorEmail, key.CVEID)
			audit.CVEID = ptr(key.ID)
			audit.Metadata = map[string]any{"status": in.Status}
			if err := writeAudit(ctx, tx, audit); err != nil {
				return nil, err
			}
			record, err := readCVE(ctx, tx, key.CVEID)
			if err != nil {
				return nil, err
			}
			result = append(result, *record)
		}
		return result, writeAudit(ctx, tx, event)
	})
}

func (s *store) deleteCve(ctx context.Context, in mutationRequest) (bool, error) {
	if in.ID == "" || in.ActorEmail == "" {
		return false, errInvalidMutation
	}
	event := cveAudit("CVE_DELETED", in.ActorEmail, in.ID)
	if s.db == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		index := slices.IndexFunc(s.demo.CVEs, func(row cve) bool { return row.CVEID == in.ID })
		if index < 0 {
			return false, nil
		}
		event.Metadata = map[string]any{"sourceId": s.demo.CVEs[index].SourceID}
		s.demo.CVEs = slices.Delete(s.demo.CVEs, index, index+1)
		s.writeDemoAudit(event)
		return true, nil
	}
	return inTx(ctx, s.db, func(tx pgx.Tx) (bool, error) {
		var sourceID string
		err := tx.QueryRow(ctx, `SELECT "sourceId" FROM "Cve" WHERE "cveId" = $1 FOR UPDATE`, in.ID).Scan(&sourceID)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		event.Metadata = map[string]any{"sourceId": sourceID}
		if err := writeAudit(ctx, tx, event); err != nil {
			return false, err
		}
		_, err = tx.Exec(ctx, `DELETE FROM "Cve" WHERE "cveId" = $1`, in.ID)
		return err == nil, err
	})
}

func (s *store) createComponent(ctx context.Context, in componentRequest) (*component, error) {
	edits, _, err := decodeEdits(in.Component, componentFieldRules)
	if err != nil || edits["purl"] == nil || edits["name"] == nil || edits["version"] == nil || in.ActorEmail == "" {
		return nil, errInvalidMutation
	}
	purl := *edits["purl"].(*string)
	event := componentAudit("COMPONENT_CREATED", in.ActorEmail, purl)
	record := component{PURL: purl}
	record.edit(edits)
	if s.db == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		if slices.ContainsFunc(s.demo.Components, func(row component) bool { return row.PURL == purl }) {
			return nil, errConflict
		}
		s.demo.Components = append([]component{record}, s.demo.Components...)
		s.writeDemoAudit(event)
		return &record, nil
	}
	if err := normalizeComponentDates(edits); err != nil {
		return nil, err
	}
	return inTx(ctx, s.db, func(tx pgx.Tx) (*component, error) {
		tag, err := tx.Exec(ctx, `INSERT INTO "Component" (purl, cpe, type, vendor, name, version,
				license, description, repository, "publishDate", language, "recordTime", "updatedAt")
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, now() AT TIME ZONE 'UTC')
			ON CONFLICT (purl) DO NOTHING`, record.PURL, record.CPE, record.Type, record.Vendor, record.Name, record.Version,
			record.License, record.Description, record.Repository, edits["publishDate"], record.Language, edits["recordTime"])
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 0 {
			return nil, errConflict
		}
		if err := writeAudit(ctx, tx, event); err != nil {
			return nil, err
		}
		return readComponent(ctx, tx, purl)
	})
}

func (s *store) updateComponent(ctx context.Context, in patchRequest) (*component, error) {
	edits, names, err := decodeEdits(in.Patch, componentFieldRules[1:])
	if err != nil || in.ID == "" || in.ActorEmail == "" {
		return nil, errInvalidMutation
	}
	event := componentAudit("COMPONENT_UPDATED", in.ActorEmail, in.ID)
	event.Metadata = map[string]any{"fields": names}
	if s.db == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		index := slices.IndexFunc(s.demo.Components, func(row component) bool { return row.PURL == in.ID })
		if index < 0 {
			return nil, nil
		}
		record := &s.demo.Components[index]
		record.edit(edits)
		s.writeDemoAudit(event)
		return ptr(*record), nil
	}
	if err := normalizeComponentDates(edits); err != nil {
		return nil, err
	}
	return inTx(ctx, s.db, func(tx pgx.Tx) (*component, error) {
		var purl string
		err := tx.QueryRow(ctx, `SELECT purl FROM "Component" WHERE purl = $1 FOR UPDATE`, in.ID).Scan(&purl)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if err := updateFields(ctx, tx, `"Component"`, "purl", purl, edits); err != nil {
			return nil, err
		}
		if err := writeAudit(ctx, tx, event); err != nil {
			return nil, err
		}
		return readComponent(ctx, tx, purl)
	})
}

func (s *store) deleteComponent(ctx context.Context, in mutationRequest) (bool, error) {
	if in.ID == "" || in.ActorEmail == "" {
		return false, errInvalidMutation
	}
	event := componentAudit("COMPONENT_DELETED", in.ActorEmail, in.ID)
	if s.db == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		index := slices.IndexFunc(s.demo.Components, func(row component) bool { return row.PURL == in.ID })
		if index < 0 {
			return false, nil
		}
		s.demo.Components = slices.Delete(s.demo.Components, index, index+1)
		s.writeDemoAudit(event)
		return true, nil
	}
	return inTx(ctx, s.db, func(tx pgx.Tx) (bool, error) {
		var purl string
		err := tx.QueryRow(ctx, `SELECT purl FROM "Component" WHERE purl = $1 FOR UPDATE`, in.ID).Scan(&purl)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if err := writeAudit(ctx, tx, event); err != nil {
			return false, err
		}
		_, err = tx.Exec(ctx, `DELETE FROM "Component" WHERE purl = $1`, purl)
		return err == nil, err
	})
}

func (s *store) updateCandidate(ctx context.Context, in statusRequest) (*candidate, error) {
	if in.ID == "" || in.ActorEmail == "" || (in.Status != "CONFIRMED" && in.Status != "REJECTED") {
		return nil, errInvalidMutation
	}
	event := auditEvent{
		Action: "CPE_CANDIDATE_REVIEWED", ActorEmail: ptr(in.ActorEmail), TargetType: ptr("CPE_CANDIDATE"),
		TargetID: ptr(in.ID), Metadata: map[string]any{"status": in.Status},
	}
	if s.db == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		for i := range s.demo.CVEs {
			candidates := s.demo.CVEs[i].Candidates
			index := slices.IndexFunc(candidates, func(row candidate) bool { return row.ID == in.ID })
			if index >= 0 {
				candidates[index].Status = in.Status
				s.writeDemoAudit(event)
				return ptr(candidates[index]), nil
			}
		}
		return nil, nil
	}
	return inTx(ctx, s.db, func(tx pgx.Tx) (*candidate, error) {
		err := tx.QueryRow(ctx, `UPDATE "CpeCandidate" SET status = $2, "confirmedBy" = $3,
				"confirmedAt" = now() AT TIME ZONE 'UTC', "updatedAt" = now() AT TIME ZONE 'UTC'
			WHERE id = $1 RETURNING "cveId", "componentPurl"`, in.ID, in.Status, in.ActorEmail).
			Scan(&event.CVEID, &event.ComponentPURL)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if err := writeAudit(ctx, tx, event); err != nil {
			return nil, err
		}
		return readCandidate(ctx, tx, in.ID)
	})
}
