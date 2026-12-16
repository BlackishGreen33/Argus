package store

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/url"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed demo.json
var demoJSON []byte

// Open selects the configured PostgreSQL database or loads the Demo snapshot.
func Open() (*Store, error) {
	s := &Store{}
	if os.Getenv("DEMO_MODE") == "false" {
		pool, err := openDatabase(context.Background())
		if err != nil {
			return nil, err
		}
		s.db = pool
	} else if err := json.Unmarshal(demoJSON, &s.demo); err != nil {
		return nil, err
	}
	return s, nil
}

func openDatabase(ctx context.Context) (*pgxpool.Pool, error) {
	config, err := databaseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		return nil, err
	}
	return pgxpool.NewWithConfig(ctx, config)
}

func databaseConfig(raw string) (*pgxpool.Config, error) {
	dsn, err := url.Parse(raw)
	if err != nil || (dsn.Scheme != "postgresql" && dsn.Scheme != "postgres") {
		return nil, errors.New("DATABASE_URL must be a PostgreSQL URL")
	}
	params := dsn.Query()
	// Prisma's compatibility option is not a PostgreSQL connection parameter.
	params.Del("pgbouncer")
	dsn.RawQuery = params.Encode()
	config, err := pgxpool.ParseConfig(dsn.String())
	if err != nil {
		return nil, errors.New("invalid DATABASE_URL")
	}
	config.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	config.MaxConns = 5
	return config, nil
}

// Persistent reports whether the store uses PostgreSQL.
func (s *Store) Persistent() bool {
	return s.db != nil
}
