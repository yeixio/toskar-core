package mimir

import (
	"context"
	"database/sql"
	"net"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/yeixio/toskar-core/internal/outbound"
)

// openDB opens a connected database. PostgreSQL's and MySQL's drivers dial
// by themselves, so they're given the gate every connection goes through
// (#232).
func openDB(driver, dsn string) (*sql.DB, error) {
	dial := outbound.Dialer((&net.Dialer{}).DialContext)
	switch driver {
	case "pgx":
		cfg, err := pgx.ParseConfig(dsn)
		if err != nil {
			return nil, err
		}
		// The name is left for the gate to check and the dialer to look up.
		cfg.LookupFunc = func(_ context.Context, host string) ([]string, error) { return []string{host}, nil }
		cfg.DialFunc = dial
		return stdlib.OpenDB(*cfg), nil
	case "mysql":
		cfg, err := mysql.ParseDSN(dsn)
		if err != nil {
			return nil, err
		}
		cfg.DialFunc = dial
		c, err := mysql.NewConnector(cfg)
		if err != nil {
			return nil, err
		}
		return sql.OpenDB(c), nil
	}
	return sql.Open(driver, dsn)
}
