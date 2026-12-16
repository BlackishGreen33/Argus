package store

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestTransactionPoolerConfig(t *testing.T) {
	config, err := databaseConfig("postgresql://postgres@localhost:6543/postgres?pgbouncer=true&sslmode=require")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := config.ConnConfig.RuntimeParams["pgbouncer"]; ok {
		t.Fatal("Prisma's pgbouncer option leaked to PostgreSQL")
	}
	if config.ConnConfig.DefaultQueryExecMode != pgx.QueryExecModeExec {
		t.Fatal("pooler connection should use unnamed extended protocol statements")
	}
}
