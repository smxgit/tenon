package rules

import (
	"context"
	"database/sql"
)

func list(ctx context.Context, db *sql.DB, name string) error {
	rows, err := db.QueryContext(ctx, "SELECT id FROM t WHERE name = ?", name)
	if err != nil {
		return err
	}
	return rows.Close()
}
