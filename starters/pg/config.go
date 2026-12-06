package pg

import (
	"fmt"

	"github.com/jackc/pgx/v5"
)

func pgxConfig(url string) (*pgx.ConnConfig, error) {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		// The error of pgx can quote the URL, password included.
		return nil, fmt.Errorf("pg: datasource url: cannot parse it")
	}
	return cfg, nil
}
