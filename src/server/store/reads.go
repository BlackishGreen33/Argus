package store

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	"argus/src/server/source"

	"github.com/jackc/pgx/v5"
)

type CVEFilters struct {
	Query     string `json:"query"`
	Severity  string `json:"severity"`
	Status    string `json:"status"`
	Ecosystem string `json:"ecosystem"`
	Page      int    `json:"page"`
	PageSize  int    `json:"pageSize"`
}

type CVEPage struct {
	Data     []CVE `json:"data"`
	Total    int   `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"pageSize"`
}

type CountByName struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type OverviewData struct {
	Severity     []CountByName `json:"severity"`
	Ecosystems   []CountByName `json:"ecosystems"`
	OpenCritical int           `json:"openCritical"`
	OpenHigh     int           `json:"openHigh"`
	RiskIndex    int           `json:"riskIndex"`
	LatestImport *ImportJob    `json:"latestImport"`
}

func (s *Store) ListCVEs(ctx context.Context, in CVEFilters) (CVEPage, error) {
	page := max(in.Page, 1)
	pageSize := in.PageSize
	if pageSize == 0 {
		pageSize = 10
	}
	pageSize = min(max(pageSize, 1), 5000)
	result := CVEPage{Data: []CVE{}, Page: page, PageSize: pageSize}
	if s.db == nil {
		in.Query = strings.ToLower(strings.TrimSpace(in.Query))
		s.mu.RLock()
		defer s.mu.RUnlock()
		matches := []CVE{}
		for _, record := range s.demo.CVEs {
			if matchesDemoCVE(record, in) {
				matches = append(matches, record)
			}
		}
		slices.SortStableFunc(matches, func(a, b CVE) int {
			return comparePriority(
				a.Severity, valueOr(a.CVSSScoreV3, valueOr(a.CVSSScoreV4, 0)),
				b.Severity, valueOr(b.CVSSScoreV3, valueOr(b.CVSSScoreV4, 0)),
			)
		})
		result.Total = len(matches)
		start, end := pageBounds(result.Total, page, pageSize)
		for _, record := range matches[start:end] {
			result.Data = append(result.Data, cloneCVE(record))
		}
		return result, nil
	}

	// ponytail: sort matching summaries before paging to preserve tied scores in database order.
	rows, err := s.db.Query(ctx, `SELECT v.id, v.severity, COALESCE(v."cvssScoreV3", v."cvssScoreV4", 0)
		FROM "Cve" v
		WHERE ($1 = '' OR v."cveId" ILIKE '%' || $1 || '%' OR v.title ILIKE '%' || $1 || '%'
			OR v.description ILIKE '%' || $1 || '%' OR EXISTS (
				SELECT 1 FROM "CpeCandidate" cc JOIN "Component" comp ON comp.purl = cc."componentPurl"
				WHERE cc."cveId" = v.id AND comp.name ILIKE '%' || $1 || '%'
			))
		AND ($2 = '' OR v.severity = $2)
		AND ($3 = '' OR v."triageStatus"::text = $3)
		AND ($4 = '' OR EXISTS (
			SELECT 1 FROM "CpeCandidate" cc
			WHERE cc."cveId" = v.id AND cc."componentPurl" LIKE 'pkg:' || $4 || '/%'
		))`,
		in.Query, in.Severity, in.Status, in.Ecosystem)
	if err != nil {
		return result, err
	}
	type summary struct {
		id       string
		severity *string
		score    float64
	}
	matches, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (summary, error) {
		var item summary
		err := row.Scan(&item.id, &item.severity, &item.score)
		return item, err
	})
	if err != nil {
		return result, err
	}
	result.Total = len(matches)
	slices.SortStableFunc(matches, func(a, b summary) int {
		return comparePriority(a.severity, a.score, b.severity, b.score)
	})
	start, end := pageBounds(result.Total, page, pageSize)
	if start == end {
		return result, nil
	}
	ids := make([]string, 0, end-start)
	for _, item := range matches[start:end] {
		ids = append(ids, item.id)
	}

	rows, err = s.db.Query(ctx, cveSelect+` WHERE id = ANY($1::text[])`, ids)
	if err != nil {
		return result, err
	}
	records, err := pgx.CollectRows(rows, scanCVE)
	if err != nil {
		return result, err
	}
	byID := make(map[string]*CVE, len(records))
	for i := range records {
		byID[records[i].ID] = &records[i]
	}
	if err := loadCandidates(ctx, s.db, ids, byID); err != nil {
		return result, err
	}
	for _, id := range ids {
		if record := byID[id]; record != nil {
			result.Data = append(result.Data, *record)
		}
	}
	return result, nil
}

func pageBounds(total, page, size int) (start, end int) {
	if page-1 > total/size {
		return total, total
	}
	start = (page - 1) * size
	return start, start + min(size, total-start)
}

func matchesDemoCVE(record CVE, in CVEFilters) bool {
	if in.Severity != "" && in.Severity != valueOr(record.Severity, "") {
		return false
	}
	if in.Status != "" && in.Status != record.TriageStatus {
		return false
	}
	if in.Ecosystem != "" && !slices.ContainsFunc(record.Candidates, func(item Candidate) bool {
		return strings.HasPrefix(item.ComponentPURL, "pkg:"+in.Ecosystem+"/")
	}) {
		return false
	}
	if in.Query == "" {
		return true
	}
	fields := []string{record.CVEID, valueOr(record.Title, ""), valueOr(record.Description, "")}
	for _, item := range record.Candidates {
		fields = append(fields, item.ComponentName)
	}
	return strings.Contains(strings.ToLower(strings.Join(fields, " ")), in.Query)
}

func cloneCVE(record CVE) CVE {
	record.AffectedVersions = slices.Clone(record.AffectedVersions)
	record.CWEIDs = slices.Clone(record.CWEIDs)
	record.Candidates = slices.Clone(record.Candidates)
	record.History = slices.Clone(record.History)
	return record
}

func severityRank(severity string) int {
	switch severity {
	case "CRITICAL":
		return 4
	case "HIGH":
		return 3
	case "MEDIUM":
		return 2
	case "LOW":
		return 1
	default:
		return 0
	}
}

func comparePriority(aSeverity *string, aScore float64, bSeverity *string, bScore float64) int {
	if order := cmp.Compare(severityRank(valueOr(bSeverity, "")), severityRank(valueOr(aSeverity, ""))); order != 0 {
		return order
	}
	return cmp.Compare(bScore, aScore)
}

const cveSelect = `SELECT id, "cveId", "sourceId", "sourceName", "sourcePublishDate", "sourceUpdateDate",
	"sourceLink", title, description, "affectedVersions", "cvssScoreV4", "cvssScoreV3", "cvssScoreV2", severity,
	type, "cweIds", "triageStatus"::text, "sourceMissing" FROM "Cve"`

func scanCVE(row pgx.CollectableRow) (CVE, error) {
	data := CVE{Candidates: []Candidate{}, History: []AuditEvent{}}
	var versions, cwes []byte
	var published, updated *time.Time
	err := row.Scan(&data.ID, &data.CVEID, &data.SourceID, &data.SourceName, &published, &updated,
		&data.SourceLink, &data.Title, &data.Description, &versions, &data.CVSSScoreV4, &data.CVSSScoreV3,
		&data.CVSSScoreV2, &data.Severity, &data.Type, &cwes, &data.TriageStatus, &data.SourceMissing)
	data.AffectedVersions, data.CWEIDs = source.ArrayJSON(versions), source.ArrayJSON(cwes)
	data.SourcePublishDate, data.SourceUpdateDate = optionalTimestamp(published), optionalTimestamp(updated)
	return data, err
}

func (s *Store) GetCVE(ctx context.Context, id string) (*CVE, error) {
	if s.db != nil {
		return readCVE(ctx, s.db, id)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, record := range s.demo.CVEs {
		if record.CVEID == id {
			return ptr(cloneCVE(record)), nil
		}
	}
	return nil, nil
}

func readCVE(ctx context.Context, db queryer, cveID string) (*CVE, error) {
	return readCVEWithHistory(ctx, db, cveID, 30)
}

func readCVEWithHistory(ctx context.Context, db queryer, cveID string, limit int) (*CVE, error) {
	record, err := readOne(ctx, db, cveSelect+` WHERE "cveId" = $1`, cveID, scanCVE)
	if err != nil || record == nil {
		return record, err
	}
	if err := loadCandidates(ctx, db, []string{record.ID}, map[string]*CVE{record.ID: record}); err != nil {
		return nil, err
	}
	record.History, err = queryAuditEvents(ctx, db, record, limit)
	return record, err
}

const candidateSelect = `SELECT cc."cveId", cc.id, cc."componentPurl", comp.name, comp.vendor, comp.cpe,
	cc."matchReason", cc.status::text, cc.confidence
	FROM "CpeCandidate" cc JOIN "Component" comp ON comp.purl = cc."componentPurl"`

type candidateRecord struct {
	cveID string
	Candidate
}

func scanCandidate(row pgx.CollectableRow) (candidateRecord, error) {
	var item candidateRecord
	var name string
	var vendor *string
	err := row.Scan(&item.cveID, &item.ID, &item.ComponentPURL, &name, &vendor, &item.CPE,
		&item.MatchReason, &item.Status, &item.Confidence)
	item.ComponentName = item.ComponentPURL
	if name != "" {
		item.ComponentName = strings.TrimSpace(valueOr(vendor, "") + " " + name)
	}
	if !strings.HasPrefix(item.MatchReason, "triage.") {
		item.MatchReason = "triage.matchReasonPrefix"
	}
	return item, err
}

func loadCandidates(ctx context.Context, db queryer, ids []string, records map[string]*CVE) error {
	rows, err := db.Query(ctx, candidateSelect+` WHERE cc."cveId" = ANY($1::text[])`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		item, err := scanCandidate(rows)
		if err != nil {
			return err
		}
		if record := records[item.cveID]; record != nil {
			record.Candidates = append(record.Candidates, item.Candidate)
		}
	}
	return rows.Err()
}

func readCandidate(ctx context.Context, db queryer, id string) (*Candidate, error) {
	record, err := readOne(ctx, db, candidateSelect+` WHERE cc.id = $1`, id, scanCandidate)
	if err != nil || record == nil {
		return nil, err
	}
	return &record.Candidate, nil
}

const componentSelect = `SELECT purl, cpe, type, vendor, name, version, license, description, repository,
	"publishDate", language, "recordTime", "sourceMissing" FROM "Component"`

func scanComponent(row pgx.CollectableRow) (Component, error) {
	var data Component
	var published, recorded *time.Time
	err := row.Scan(&data.PURL, &data.CPE, &data.Type, &data.Vendor, &data.Name, &data.Version,
		&data.License, &data.Description, &data.Repository, &published, &data.Language, &recorded, &data.SourceMissing)
	data.PublishDate, data.RecordTime = optionalTimestamp(published), optionalTimestamp(recorded)
	return data, err
}

func (s *Store) ListComponents(ctx context.Context, query string) ([]Component, error) {
	var data []Component
	if s.db == nil {
		s.mu.RLock()
		defer s.mu.RUnlock()
		data = s.demo.Components
	} else {
		rows, err := s.db.Query(ctx, componentSelect+` ORDER BY name ASC`)
		if err != nil {
			return nil, err
		}
		data, err = pgx.CollectRows(rows, scanComponent)
		if err != nil {
			return nil, err
		}
	}
	result := []Component{}
	query = strings.ToLower(query)
	for _, record := range data {
		if strings.Contains(strings.ToLower(record.PURL+" "+record.Name+" "+valueOr(record.Vendor, "")), query) {
			result = append(result, record)
		}
	}
	return result, nil
}

func readComponent(ctx context.Context, db queryer, purl string) (*Component, error) {
	return readOne(ctx, db, componentSelect+` WHERE purl = $1`, purl, scanComponent)
}

func readOne[T any](ctx context.Context, db queryer, sql, key string, scan pgx.RowToFunc[T]) (*T, error) {
	rows, err := db.Query(ctx, sql, key)
	if err != nil {
		return nil, err
	}
	record, err := pgx.CollectOneRow(rows, scan)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &record, nil
}

func optionalTimestamp(value *time.Time) *string {
	if value == nil {
		return nil
	}
	return ptr(timestamp(*value))
}

func (s *Store) ListAuditEvents(ctx context.Context) ([]AuditEvent, error) {
	if s.db != nil {
		return queryAuditEvents(ctx, s.db, nil, 100)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]AuditEvent{}, s.demo.Audit[:min(100, len(s.demo.Audit))]...), nil
}

func queryAuditEvents(ctx context.Context, db queryer, cve *CVE, limit int) ([]AuditEvent, error) {
	var recordID, publicID *string
	if cve != nil {
		recordID, publicID = &cve.ID, &cve.CVEID
	}
	// Retained audit entries can lose the relation when a source CVE is removed.
	rows, err := db.Query(ctx, `SELECT id, action, "actorEmail", "targetType", "targetId", "cveId",
		"componentPurl", metadata, "createdAt" FROM "AuditEvent"
		WHERE $1::text IS NULL OR "cveId" = $1
		   OR ("cveId" IS NULL AND "targetType" = 'CVE' AND "targetId" = $2
		       AND action IN ('STATUS_CHANGED', 'CVE_UPDATED'))
		ORDER BY "createdAt" DESC LIMIT NULLIF($3::int, 0)`, recordID, publicID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (AuditEvent, error) {
		var data AuditEvent
		var created time.Time
		err := row.Scan(&data.ID, &data.Action, &data.ActorEmail, &data.TargetType, &data.TargetID,
			&data.CVEID, &data.ComponentPURL, &data.Metadata, &created)
		data.CreatedAt = timestamp(created)
		return data, err
	})
}

type overviewCVE struct {
	severity *string
	status   string
	purls    []string
}

func (s *Store) overviewCVEs(ctx context.Context) ([]overviewCVE, error) {
	if s.db != nil {
		rows, err := s.db.Query(ctx, `SELECT v.severity, v."triageStatus"::text,
			ARRAY(SELECT cc."componentPurl" FROM "CpeCandidate" cc WHERE cc."cveId" = v.id)
			FROM "Cve" v`)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(row pgx.CollectableRow) (overviewCVE, error) {
			var item overviewCVE
			err := row.Scan(&item.severity, &item.status, &item.purls)
			return item, err
		})
	}
	page, err := s.ListCVEs(ctx, CVEFilters{Page: 1, PageSize: 5000})
	data := make([]overviewCVE, 0, len(page.Data))
	for _, record := range page.Data {
		item := overviewCVE{severity: record.Severity, status: record.TriageStatus}
		for _, related := range record.Candidates {
			item.purls = append(item.purls, related.ComponentPURL)
		}
		data = append(data, item)
	}
	return data, err
}

func (s *Store) Overview(ctx context.Context) (OverviewData, error) {
	data, err := s.overviewCVEs(ctx)
	if err != nil {
		return OverviewData{}, err
	}
	result := OverviewData{
		Severity:   []CountByName{{Name: "CRITICAL"}, {Name: "HIGH"}, {Name: "MEDIUM"}, {Name: "LOW"}},
		Ecosystems: []CountByName{},
	}
	indices := map[string]int{}
	risk := 0
	for _, record := range data {
		rank := severityRank(valueOr(record.severity, ""))
		if rank > 0 {
			result.Severity[4-rank].Count++
		}
		if record.status == "PENDING" || record.status == "DEFERRED" {
			risk += severityRank(valueOr(record.severity, "LOW"))
			switch rank {
			case 4:
				result.OpenCritical++
			case 3:
				result.OpenHigh++
			}
		}
		for _, purl := range record.purls {
			name := ecosystemName(purl)
			index, exists := indices[name]
			if !exists {
				index = len(result.Ecosystems)
				indices[name] = index
				result.Ecosystems = append(result.Ecosystems, CountByName{Name: name})
			}
			result.Ecosystems[index].Count++
		}
	}
	slices.SortStableFunc(result.Ecosystems, func(a, b CountByName) int {
		return cmp.Compare(b.Count, a.Count)
	})
	result.Ecosystems = result.Ecosystems[:min(6, len(result.Ecosystems))]
	result.RiskIndex = int(math.Round(float64(risk) / float64(max(len(data)*4, 1)) * 100))
	result.LatestImport, err = s.GetImportJob(ctx, "")
	return result, err
}

func ecosystemName(purl string) string {
	_, suffix, found := strings.Cut(purl, ":")
	if !found {
		return "other"
	}
	ecosystem, _, _ := strings.Cut(suffix, ":")
	ecosystem, _, _ = strings.Cut(ecosystem, "/")
	return ecosystem
}
