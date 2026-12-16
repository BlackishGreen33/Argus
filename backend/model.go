package backend

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type candidate struct {
	ID            string   `json:"id"`
	ComponentPURL string   `json:"componentPurl"`
	ComponentName string   `json:"componentName"`
	CPE           *string  `json:"cpe"`
	MatchReason   string   `json:"matchReason"`
	Status        string   `json:"status"`
	Confidence    *float64 `json:"confidence"`
}

type auditEvent struct {
	ID            string         `json:"id"`
	Action        string         `json:"action"`
	ActorEmail    *string        `json:"actorEmail"`
	TargetType    *string        `json:"targetType"`
	TargetID      *string        `json:"targetId"`
	CVEID         *string        `json:"cveId"`
	ComponentPURL *string        `json:"componentPurl"`
	Metadata      map[string]any `json:"metadata"`
	CreatedAt     string         `json:"createdAt"`
}

type cve struct {
	ID                string       `json:"id"`
	CVEID             string       `json:"cveId"`
	SourceID          string       `json:"sourceId"`
	SourceName        *string      `json:"sourceName"`
	SourcePublishDate *string      `json:"sourcePublishDate"`
	SourceUpdateDate  *string      `json:"sourceUpdateDate"`
	SourceLink        *string      `json:"sourceLink"`
	Title             *string      `json:"title"`
	Description       *string      `json:"description"`
	AffectedVersions  []string     `json:"affectedVersions"`
	CVSSScoreV4       *float64     `json:"cvssScoreV4"`
	CVSSScoreV3       *float64     `json:"cvssScoreV3"`
	CVSSScoreV2       *float64     `json:"cvssScoreV2"`
	Severity          *string      `json:"severity"`
	Type              *string      `json:"type"`
	CWEIDs            []string     `json:"cweIds"`
	TriageStatus      string       `json:"triageStatus"`
	SourceMissing     bool         `json:"sourceMissing"`
	Candidates        []candidate  `json:"candidates"`
	History           []auditEvent `json:"history"`
}

type component struct {
	PURL          string  `json:"purl"`
	CPE           *string `json:"cpe"`
	Type          *string `json:"type"`
	Vendor        *string `json:"vendor"`
	Name          string  `json:"name"`
	Version       string  `json:"version"`
	License       *string `json:"license"`
	Description   *string `json:"description"`
	Repository    *string `json:"repository"`
	PublishDate   *string `json:"publishDate"`
	Language      *string `json:"language"`
	RecordTime    *string `json:"recordTime"`
	SourceMissing bool    `json:"sourceMissing"`
}

type importJob struct {
	ID             string              `json:"id"`
	Dataset        string              `json:"dataset"`
	Status         string              `json:"status"`
	SourceChecksum *string             `json:"sourceChecksum"`
	Summary        map[string]int      `json:"summary"`
	SampleDiffs    []map[string]string `json:"sampleDiffs"`
	ErrorMessage   *string             `json:"errorMessage"`
	RetryCount     int                 `json:"retryCount"`
	CreatedBy      *string             `json:"createdBy"`
	CreatedAt      string              `json:"createdAt"`
	StartedAt      *string             `json:"startedAt"`
	FinishedAt     *string             `json:"finishedAt"`
}

type store struct {
	db   *pgxpool.Pool
	mu   sync.RWMutex
	demo demoState
}

type demoState struct {
	CVEs       []cve       `json:"cves"`
	Components []component `json:"components"`
	Audit      []auditEvent
	Imports    []importJob
}

type queryer interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

type actorRequest struct {
	ActorEmail string `json:"actorEmail"`
}

type idRequest struct {
	ID string `json:"id"`
}

type mutationRequest struct {
	idRequest
	actorRequest
}

var errConflict = errors.New("already exists")

func inTx[T any](ctx context.Context, db *pgxpool.Pool, fn func(pgx.Tx) (T, error)) (T, error) {
	var result T
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var err error
		result, err = fn(tx)
		return err
	})
	return result, err
}

func newID() string {
	return rand.Text()
}

func timestamp(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

func ptr[T any](value T) *T {
	return &value
}

func valueOr[T any](value *T, fallback T) T {
	if value == nil {
		return fallback
	}
	return *value
}

func writeAudit(ctx context.Context, db queryer, event auditEvent) error {
	var metadata json.RawMessage
	if event.Metadata != nil {
		var err error
		metadata, err = json.Marshal(event.Metadata)
		if err != nil {
			return err
		}
	}
	_, err := db.Exec(ctx, `INSERT INTO "AuditEvent"
		(id, action, "actorEmail", "targetType", "targetId", "cveId", "componentPurl", metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		newID(), event.Action, event.ActorEmail, event.TargetType, event.TargetID, event.CVEID, event.ComponentPURL, metadata)
	return err
}

// Caller holds the store's write lock.
func (s *store) writeDemoAudit(event auditEvent) auditEvent {
	event.ID = newID()
	event.CreatedAt = timestamp(time.Now())
	s.demo.Audit = append([]auditEvent{event}, s.demo.Audit...)
	return event
}
