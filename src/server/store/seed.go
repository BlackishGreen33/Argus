package store

import (
	"context"

	"argus/src/server/source"

	"github.com/jackc/pgx/v5"
)

// Seed writes the built-in source records without marking unrelated records as missing.
func Seed(ctx context.Context, data source.Data) error {
	db, err := openDatabase(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		return applyStage(ctx, tx, data, false)
	})
}
