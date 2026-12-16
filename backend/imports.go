package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"argus/backend/source"
	"github.com/jackc/pgx/v5"
)

const importDataset = "comp.sql + vul.sql"

const importColumns = `id, dataset, status, "sourceChecksum", summary, "sampleDiffs",
	"errorMessage", "retryCount", "createdBy", "createdAt", "startedAt", "finishedAt"`

func scanImportJob(row pgx.Row) (*importJob, error) {
	var job importJob
	var createdAt time.Time
	var startedAt, finishedAt *time.Time
	err := row.Scan(&job.ID, &job.Dataset, &job.Status, &job.SourceChecksum, &job.Summary,
		&job.SampleDiffs, &job.ErrorMessage, &job.RetryCount, &job.CreatedBy, &createdAt, &startedAt, &finishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	job.CreatedAt = timestamp(createdAt)
	if startedAt != nil {
		job.StartedAt = ptr(timestamp(*startedAt))
	}
	if finishedAt != nil {
		job.FinishedAt = ptr(timestamp(*finishedAt))
	}
	return &job, nil
}

func (s *store) getImportJob(ctx context.Context, input idRequest) (*importJob, error) {
	if s.db != nil {
		if input.ID == "" {
			return scanImportJob(s.db.QueryRow(ctx, `SELECT `+importColumns+` FROM "ImportJob" ORDER BY "createdAt" DESC LIMIT 1`))
		}
		return readImportJob(ctx, s.db, input.ID)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if i := s.demoImportIndex(input.ID); i >= 0 {
		job := s.demo.Imports[i]
		return &job, nil
	}
	return nil, nil
}

func readImportJob(ctx context.Context, db queryer, id string) (*importJob, error) {
	return scanImportJob(db.QueryRow(ctx, `SELECT `+importColumns+` FROM "ImportJob" WHERE id = $1`, id))
}

func (s *store) demoImportIndex(id string) int {
	if id == "" && len(s.demo.Imports) > 0 {
		return 0
	}
	return slices.IndexFunc(s.demo.Imports, func(job importJob) bool { return job.ID == id })
}

func (s *store) createImportJob(ctx context.Context, input actorRequest) (*importJob, error) {
	job := importJob{ID: newID(), Dataset: importDataset, Status: "QUEUED",
		CreatedBy: &input.ActorEmail, CreatedAt: timestamp(time.Now())}
	event := importAudit(job.ID, input.ActorEmail, "IMPORT_QUEUED", nil)
	if s.db == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.demo.Imports = append([]importJob{job}, s.demo.Imports...)
		s.writeDemoAudit(event)
		return &job, nil
	}
	event.Metadata = map[string]any{"dataset": importDataset}
	return inTx(ctx, s.db, func(tx pgx.Tx) (*importJob, error) {
		job, err := scanImportJob(tx.QueryRow(ctx, `INSERT INTO "ImportJob" (id, "createdBy")
			VALUES ($1, $2) RETURNING `+importColumns, job.ID, input.ActorEmail))
		if err != nil {
			return nil, err
		}
		return job, writeAudit(ctx, tx, event)
	})
}

func (s *store) retryImportJob(ctx context.Context, input mutationRequest) (*importJob, error) {
	event := importAudit(input.ID, input.ActorEmail, "IMPORT_QUEUED", map[string]any{"retry": true})
	if s.db == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		i := s.demoImportIndex(input.ID)
		if i < 0 {
			return nil, nil
		}
		job := s.demo.Imports[i]
		job.RetryCount++
		job.Status = "QUEUED"
		job.ErrorMessage = nil
		s.demo.Imports[i] = job
		s.writeDemoAudit(event)
		return &job, nil
	}
	return inTx(ctx, s.db, func(tx pgx.Tx) (*importJob, error) {
		job, err := scanImportJob(tx.QueryRow(ctx, `UPDATE "ImportJob"
			SET "retryCount" = "retryCount" + 1, status = 'QUEUED', "errorMessage" = NULL
			WHERE id = $1 RETURNING `+importColumns, input.ID))
		if err != nil || job == nil {
			return job, err
		}
		return job, writeAudit(ctx, tx, event)
	})
}

func (s *store) prepareImportJob(ctx context.Context, input mutationRequest) (*importJob, error) {
	if s.db == nil {
		return s.demoImportWork(input, []string{"QUEUED", "RUNNING"}, "IMPORT_FAILED", "导入失败", s.prepareDemoImport)
	}
	return s.importWork(ctx, input, []string{"QUEUED", "RUNNING"}, "IMPORT_FAILED", "导入失败",
		func(tx pgx.Tx, job *importJob) error {
			if _, err := tx.Exec(ctx, `UPDATE "ImportJob"
				SET status = 'RUNNING', "startedAt" = now() AT TIME ZONE 'UTC', "errorMessage" = NULL WHERE id = $1`,
				input.ID); err != nil {
				return err
			}
			data, err := source.Load()
			if err != nil {
				return err
			}
			if err := stageImport(ctx, tx, input.ID, data); err != nil {
				return err
			}
			job.Summary, job.SampleDiffs = importPreview(data)
			preview := map[string]any{"summary": job.Summary, "sampleDiffs": job.SampleDiffs}
			if err := execImportJSON(ctx, tx, `UPDATE "ImportJob"
				SET "sourceChecksum" = $2, summary = $3::jsonb->'summary',
					"sampleDiffs" = $3::jsonb->'sampleDiffs', status = 'PREVIEW_READY' WHERE id = $1`,
				preview, input.ID, data.Checksum); err != nil {
				return err
			}
			return writeAudit(ctx, tx, importAudit(input.ID, input.ActorEmail, "IMPORT_PREVIEW_READY", importMetadata(job.Summary)))
		})
}

func (s *store) mergeImportJob(ctx context.Context, input mutationRequest) (*importJob, error) {
	if s.db == nil {
		return s.demoImportWork(input, []string{"PREVIEW_READY"}, "IMPORT_MERGE_FAILED", "合并失败", s.mergeDemoImport)
	}
	return s.importWork(ctx, input, []string{"PREVIEW_READY"}, "IMPORT_MERGE_FAILED", "合并失败",
		func(tx pgx.Tx, job *importJob) error {
			data, err := readImportStage(ctx, tx, input.ID)
			if err != nil {
				return err
			}
			if len(data.Components)+len(data.CVEs) == 0 {
				return nil
			}
			if _, err := tx.Exec(ctx, `UPDATE "ImportJob" SET status = 'MERGING' WHERE id = $1`, input.ID); err != nil {
				return err
			}
			// The import replaces a single source snapshot. Serialize its merges across jobs.
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(1855151392, 1)`); err != nil {
				return err
			}
			if err := applyStage(ctx, tx, data, true); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE "ImportJob"
				SET status = 'SUCCEEDED', "finishedAt" = now() AT TIME ZONE 'UTC' WHERE id = $1`, input.ID); err != nil {
				return err
			}
			return writeAudit(ctx, tx, importAudit(input.ID, input.ActorEmail, "IMPORT_MERGED", importMetadata(job.Summary)))
		})
}

func (s *store) importWork(
	ctx context.Context, input mutationRequest, allowed []string, failAction, failMessage string,
	apply func(pgx.Tx, *importJob) error,
) (*importJob, error) {
	return inTx(ctx, s.db, func(tx pgx.Tx) (*importJob, error) {
		job, err := scanImportJob(tx.QueryRow(ctx, `SELECT `+importColumns+` FROM "ImportJob" WHERE id = $1 FOR UPDATE`, input.ID))
		if err != nil || job == nil || !slices.Contains(allowed, job.Status) {
			return job, err
		}

		// The savepoint rolls back failed writes while the outer transaction still owns the job.
		if err := pgx.BeginFunc(ctx, tx, func(work pgx.Tx) error { return apply(work, job) }); err != nil {
			slog.Error("import operation failed", "job", input.ID, "error", err)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if _, err := tx.Exec(ctx, `UPDATE "ImportJob"
				SET status = 'FAILED', "errorMessage" = $2, "finishedAt" = now() AT TIME ZONE 'UTC' WHERE id = $1`,
				input.ID, failMessage); err != nil {
				return nil, err
			}
			if err := writeAudit(ctx, tx, importAudit(input.ID, input.ActorEmail, failAction, map[string]any{"error": failMessage})); err != nil {
				return nil, err
			}
		}
		return readImportJob(ctx, tx, input.ID)
	})
}

func (s *store) demoImportWork(
	input mutationRequest, allowed []string, failAction, failMessage string,
	apply func(*importJob, source.Data, string),
) (*importJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.demoImportIndex(input.ID)
	if i < 0 {
		return nil, nil
	}
	job := s.demo.Imports[i]
	if !slices.Contains(allowed, job.Status) {
		return &job, nil
	}
	data, err := source.Load()
	if err != nil {
		slog.Error("import operation failed", "job", input.ID, "error", err)
		job.Status = "FAILED"
		job.ErrorMessage = &failMessage
		job.FinishedAt = ptr(timestamp(time.Now()))
		s.writeDemoAudit(importAudit(job.ID, input.ActorEmail, failAction, map[string]any{"error": failMessage}))
	} else {
		apply(&job, data, input.ActorEmail)
	}
	s.demo.Imports[i] = job
	return &job, nil
}

func (s *store) prepareDemoImport(job *importJob, data source.Data, actor string) {
	job.Status = "PREVIEW_READY"
	job.StartedAt = ptr(timestamp(time.Now()))
	job.ErrorMessage = nil
	job.SourceChecksum = &data.Checksum
	job.Summary, job.SampleDiffs = importPreview(data)
	s.writeDemoAudit(importAudit(job.ID, actor, "IMPORT_PREVIEW_READY", importMetadata(job.Summary)))
}

func (s *store) mergeDemoImport(job *importJob, data source.Data, actor string) {
	componentIndex := make(map[string]int, len(s.demo.Components))
	for i, record := range s.demo.Components {
		componentIndex[record.PURL] = i
		s.demo.Components[i].SourceMissing = true
	}
	for _, item := range data.Components {
		record := importedComponent(item)
		if i, exists := componentIndex[record.PURL]; exists {
			s.demo.Components[i] = record
		} else {
			componentIndex[record.PURL] = len(s.demo.Components)
			s.demo.Components = append(s.demo.Components, record)
		}
	}

	cveIndex := make(map[string]int, len(s.demo.CVEs))
	for i, record := range s.demo.CVEs {
		cveIndex[record.CVEID] = i
		s.demo.CVEs[i].SourceMissing = true
	}
	for _, item := range data.CVEs {
		record := importedCVE(item)
		if i, exists := cveIndex[item.CVEID]; exists {
			existing := s.demo.CVEs[i]
			record.ID = existing.ID
			record.TriageStatus = existing.TriageStatus
			record.History = existing.History
			record.Candidates = slices.Clone(existing.Candidates)
		}
		linked := make(map[string]bool, len(record.Candidates))
		for _, candidate := range record.Candidates {
			linked[candidate.ComponentPURL] = true
		}
		for _, component := range source.Match(item, data.Components) {
			if !linked[component.PURL] {
				record.Candidates = append(record.Candidates, candidate{
					ID: newID(), ComponentPURL: component.PURL,
					ComponentName: strings.TrimSpace(valueOr(component.Vendor, "") + " " + component.Name),
					CPE:           component.CPE, MatchReason: "triage.matchReasonPrefix",
					Status: "CANDIDATE", Confidence: ptr(0.68),
				})
				linked[component.PURL] = true
			}
		}
		if i, exists := cveIndex[item.CVEID]; exists {
			s.demo.CVEs[i] = record
		} else {
			cveIndex[item.CVEID] = len(s.demo.CVEs)
			s.demo.CVEs = append(s.demo.CVEs, record)
		}
	}
	job.Status = "SUCCEEDED"
	job.FinishedAt = ptr(timestamp(time.Now()))
	s.writeDemoAudit(importAudit(job.ID, actor, "IMPORT_MERGED", importMetadata(job.Summary)))
}

func importAudit(id, actor, action string, metadata map[string]any) auditEvent {
	return auditEvent{Action: action, ActorEmail: &actor, TargetType: ptr("IMPORT_JOB"), TargetID: &id, Metadata: metadata}
}

func importPreview(data source.Data) (map[string]int, []map[string]string) {
	candidates := 0
	cveSample, componentSample := "n/a", "n/a"
	for _, item := range data.CVEs {
		candidates += len(source.Match(item, data.Components))
	}
	if len(data.CVEs) > 0 {
		cveSample = data.CVEs[0].CVEID
	}
	if len(data.Components) > 0 {
		componentSample = data.Components[0].PURL
	}
	return map[string]int{"components": len(data.Components), "cves": len(data.CVEs), "candidates": candidates},
		[]map[string]string{
			{"entity": "CVE", "key": cveSample, "change": "来源资料可供预览"},
			{"entity": "Component", "key": componentSample, "change": "来源资料可供预览"},
		}
}

func importMetadata(summary map[string]int) map[string]any {
	data := make(map[string]any, len(summary))
	for key, count := range summary {
		data[key] = count
	}
	return data
}

type stageRow struct {
	ID         string `json:"id"`
	EntityType string `json:"entityType"`
	StableKey  string `json:"stableKey"`
	Payload    any    `json:"payload"`
}

func stageImport(ctx context.Context, tx pgx.Tx, id string, data source.Data) error {
	rows := make([]stageRow, 0, len(data.Components)+len(data.CVEs))
	for _, item := range data.Components {
		rows = append(rows, stageRow{newID(), "COMPONENT", item.PURL, item})
	}
	for _, item := range data.CVEs {
		rows = append(rows, stageRow{newID(), "CVE", item.CVEID, item})
	}
	if _, err := tx.Exec(ctx, `DELETE FROM "ImportStageRow" WHERE "importJobId" = $1`, id); err != nil {
		return err
	}
	return execImportJSON(ctx, tx, `INSERT INTO "ImportStageRow" (id, "importJobId", "entityType", "stableKey", payload)
		SELECT id, $1, "entityType", "stableKey", payload FROM jsonb_to_recordset($2::jsonb)
		AS staged(id text, "entityType" text, "stableKey" text, payload jsonb)`, rows, id)
}

// In pgx Exec mode explicit JSON text keeps these parameters independent of client-side type inference.
func execImportJSON(ctx context.Context, tx pgx.Tx, sql string, value any, args ...any) error {
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, sql, append(args, string(payload))...)
	return err
}

func readImportStage(ctx context.Context, tx pgx.Tx, id string) (source.Data, error) {
	var data source.Data
	rows, err := tx.Query(ctx, `SELECT "entityType", "stableKey", payload FROM "ImportStageRow"
		WHERE "importJobId" = $1 ORDER BY "entityType", "stableKey"`, id)
	if err != nil {
		return data, err
	}
	defer rows.Close()

	for rows.Next() {
		var entity, key string
		var payload []byte
		if err := rows.Scan(&entity, &key, &payload); err != nil {
			return data, err
		}
		switch entity {
		case "COMPONENT":
			var item source.Component
			if err := json.Unmarshal(payload, &item); err != nil || item.PURL == "" || item.PURL != key {
				return data, fmt.Errorf("invalid staged component %q", key)
			}
			data.Components = append(data.Components, item)
		case "CVE":
			var item source.CVE
			if err := json.Unmarshal(payload, &item); err != nil || item.SourceID == "" || item.CVEID == "" || item.CVEID != key {
				return data, fmt.Errorf("invalid staged CVE %q", key)
			}
			data.CVEs = append(data.CVEs, item)
		}
	}
	return data, rows.Err()
}

func importedComponent(item source.Component) component {
	return component{
		PURL: item.PURL, CPE: item.CPE, Type: item.Type, Vendor: item.Vendor,
		Name: item.Name, Version: item.Version, License: item.License,
		Description: item.Description, Repository: item.Repository,
		PublishDate: item.PublishDate, Language: item.Language, RecordTime: item.RecordTime,
	}
}

func importedCVE(item source.CVE) cve {
	return cve{
		ID: newID(), CVEID: item.CVEID, SourceID: item.SourceID, SourceName: item.SourceName,
		SourcePublishDate: item.SourcePublishDate, SourceUpdateDate: item.SourceUpdateDate,
		SourceLink: item.SourceLink, Title: item.Title, Description: item.Description,
		AffectedVersions: source.Array(item.AffectedVersion),
		CVSSScoreV4:      item.CVSSScoreV4, CVSSScoreV3: item.CVSSScoreV3, CVSSScoreV2: item.CVSSScoreV2,
		Severity: item.Severity, Type: item.Type, CWEIDs: source.Array(item.CWEID),
		TriageStatus: "PENDING", History: []auditEvent{}, Candidates: []candidate{},
	}
}

func parseSourceTimestamp(input *string) *string {
	if input == nil {
		return nil
	}
	value := strings.Replace(*input, " ", "T", 1)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02T15:04", time.DateOnly + "Z", time.DateOnly} {
		parsed, err := time.Parse(layout, value)
		if err == nil {
			return ptr(timestamp(parsed))
		}
	}
	return nil
}

type stagedCandidate struct {
	ID            string `json:"id"`
	CVEID         string `json:"cveId"`
	ComponentPURL string `json:"componentPurl"`
}

func applyStage(ctx context.Context, tx pgx.Tx, data source.Data, markMissing bool) error {
	components := make([]component, 0, len(data.Components))
	componentKeys := make([]string, 0, len(data.Components))
	for _, item := range data.Components {
		record := importedComponent(item)
		record.PublishDate = parseSourceTimestamp(record.PublishDate)
		record.RecordTime = parseSourceTimestamp(record.RecordTime)
		components = append(components, record)
		componentKeys = append(componentKeys, record.PURL)
	}

	cves := make([]cve, 0, len(data.CVEs))
	cveKeys := make([]string, 0, len(data.CVEs))
	candidates := make([]stagedCandidate, 0)
	for _, item := range data.CVEs {
		record := importedCVE(item)
		record.SourcePublishDate = parseSourceTimestamp(record.SourcePublishDate)
		record.SourceUpdateDate = parseSourceTimestamp(record.SourceUpdateDate)
		cves = append(cves, record)
		cveKeys = append(cveKeys, record.CVEID)
		for _, component := range source.Match(item, data.Components) {
			candidates = append(candidates, stagedCandidate{newID(), item.CVEID, component.PURL})
		}
	}

	if len(components) > 0 {
		if err := execImportJSON(ctx, tx, upsertImportedComponents, components); err != nil {
			return err
		}
		if markMissing {
			if _, err := tx.Exec(ctx, `UPDATE "Component" SET "sourceMissing" = true, "updatedAt" = now() AT TIME ZONE 'UTC'
				WHERE purl <> ALL($1::text[])`, componentKeys); err != nil {
				return err
			}
		}
	}
	if len(cves) > 0 {
		if err := execImportJSON(ctx, tx, upsertImportedCVEs, cves); err != nil {
			return err
		}
		if markMissing {
			if _, err := tx.Exec(ctx, `UPDATE "Cve" SET "sourceMissing" = true, "updatedAt" = now() AT TIME ZONE 'UTC'
				WHERE "cveId" <> ALL($1::text[])`, cveKeys); err != nil {
				return err
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	return execImportJSON(ctx, tx, `INSERT INTO "CpeCandidate" (id, "cveId", "componentPurl", "matchReason", confidence, "updatedAt")
		SELECT linked.id, cve.id, linked."componentPurl", 'triage.matchReasonPrefix', 0.68, now() AT TIME ZONE 'UTC'
		FROM jsonb_to_recordset($1::jsonb) AS linked(id text, "cveId" text, "componentPurl" text)
		JOIN "Cve" AS cve ON cve."cveId" = linked."cveId"
		ON CONFLICT ("cveId", "componentPurl") DO UPDATE SET
			"matchReason" = EXCLUDED."matchReason", confidence = EXCLUDED.confidence, "updatedAt" = EXCLUDED."updatedAt"`, candidates)
}

const upsertImportedComponents = `INSERT INTO "Component" (
	purl, cpe, type, vendor, name, version, license, description, repository,
	"publishDate", language, "recordTime", "sourceMissing", "updatedAt"
)
SELECT purl, cpe, type, vendor, name, version, license, description, repository,
	"publishDate", language, "recordTime", false, now() AT TIME ZONE 'UTC'
FROM jsonb_populate_recordset(NULL::"Component", $1::jsonb)
ON CONFLICT (purl) DO UPDATE SET
	cpe = EXCLUDED.cpe, type = EXCLUDED.type, vendor = EXCLUDED.vendor, name = EXCLUDED.name,
	version = EXCLUDED.version, license = EXCLUDED.license, description = EXCLUDED.description,
	repository = EXCLUDED.repository, "publishDate" = EXCLUDED."publishDate", language = EXCLUDED.language,
	"recordTime" = EXCLUDED."recordTime", "sourceMissing" = false, "updatedAt" = EXCLUDED."updatedAt"`

const upsertImportedCVEs = `INSERT INTO "Cve" (
	id, "cveId", "sourceId", "sourceName", "sourcePublishDate", "sourceUpdateDate", "sourceLink",
	title, description, "affectedVersions", "cvssScoreV4", "cvssScoreV3", "cvssScoreV2",
	severity, type, "cweIds", "sourceMissing", "updatedAt"
)
SELECT id, "cveId", "sourceId", "sourceName", "sourcePublishDate", "sourceUpdateDate", "sourceLink",
	title, description, "affectedVersions", "cvssScoreV4", "cvssScoreV3", "cvssScoreV2",
	severity, type, "cweIds", false, now() AT TIME ZONE 'UTC'
FROM jsonb_populate_recordset(NULL::"Cve", $1::jsonb)
ON CONFLICT ("cveId") DO UPDATE SET
	"sourceId" = EXCLUDED."sourceId", "sourceName" = EXCLUDED."sourceName",
	"sourcePublishDate" = EXCLUDED."sourcePublishDate", "sourceUpdateDate" = EXCLUDED."sourceUpdateDate",
	"sourceLink" = EXCLUDED."sourceLink", title = EXCLUDED.title, description = EXCLUDED.description,
	"affectedVersions" = EXCLUDED."affectedVersions", "cvssScoreV4" = EXCLUDED."cvssScoreV4",
	"cvssScoreV3" = EXCLUDED."cvssScoreV3", "cvssScoreV2" = EXCLUDED."cvssScoreV2",
	severity = EXCLUDED.severity, type = EXCLUDED.type, "cweIds" = EXCLUDED."cweIds",
	"sourceMissing" = false, "updatedAt" = EXCLUDED."updatedAt"`
