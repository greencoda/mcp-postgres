// Package postgres creates the read-only PostgreSQL connection pool.
package postgres

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"
	"go.uber.org/fx"

	app_config "github.com/greencoda/mcp-postgres/internal/config/app"
	database_config "github.com/greencoda/mcp-postgres/internal/config/database"
)

const startupPingTimeout = 5 * time.Second

// jdbcParams translates the pgJDBC URL parameters that have a libpq equivalent. Any other pgJDBC
// parameter is dropped: pgx would forward it to the server as a runtime parameter, and the
// connection would fail with "unrecognized configuration parameter".
var jdbcParams = map[string]string{
	"currentSchema":   "search_path",
	"ApplicationName": "application_name",
	"connectTimeout":  "connect_timeout",
	"sslmode":         "sslmode",
	"sslrootcert":     "sslrootcert",
	"sslcert":         "sslcert",
	"sslkey":          "sslkey",
	"sslpassword":     "sslpassword",
	"user":            "user",
	"password":        "password",
}

type PoolParams struct {
	fx.In

	Lifecycle      fx.Lifecycle
	AppConfig      *app_config.Config
	DatabaseConfig *database_config.Config
	Logger         zerolog.Logger
}

// NewPool builds the connection pool. Connections are opened lazily, so the server starts (and
// reports itself unhealthy) while the database is unreachable.
func NewPool(params PoolParams) (*pgxpool.Pool, error) {
	cfg := params.DatabaseConfig

	connString, dropped, err := ToConnString(cfg.URL)
	if err != nil {
		return nil, err
	}

	if len(dropped) > 0 {
		params.Logger.Warn().Strs("parameters", dropped).Msg("ignoring JDBC-only parameters in database URL")
	}

	poolConfig, err := pgxpool.ParseConfig(connString)
	if err != nil {
		return nil, fmt.Errorf("invalid database URL: %w", err)
	}

	connConfig := poolConfig.ConnConfig
	if cfg.User != "" {
		connConfig.User = cfg.User
	}

	if cfg.Password != "" {
		connConfig.Password = cfg.Password
	}

	// connect_timeout in the URL (or JDBC connectTimeout) wins over database.connectTimeout.
	if connConfig.ConnectTimeout == 0 {
		connConfig.ConnectTimeout = cfg.ConnectTimeout
	}

	// Session-level read-only default: the second of three independent write barriers (after SQL
	// validation, before the per-query READ ONLY transaction). Replaces HikariCP's read-only=true.
	connConfig.RuntimeParams["default_transaction_read_only"] = "on"
	if _, ok := connConfig.RuntimeParams["application_name"]; !ok {
		connConfig.RuntimeParams["application_name"] = params.AppConfig.Name
	}

	poolConfig.MaxConns = cfg.MaxConns
	poolConfig.MinIdleConns = cfg.MinConns
	// Non-positive durations keep pgx's defaults (a zero HealthCheckPeriod would panic in pgx).
	if cfg.MaxConnLifetime > 0 {
		poolConfig.MaxConnLifetime = cfg.MaxConnLifetime
	}

	if cfg.MaxConnIdleTime > 0 {
		poolConfig.MaxConnIdleTime = cfg.MaxConnIdleTime
	}

	if cfg.HealthCheckPeriod > 0 {
		poolConfig.HealthCheckPeriod = cfg.HealthCheckPeriod
	}

	pool, err := pgxpool.NewWithConfig(context.Background(), poolConfig)
	if err != nil {
		return nil, fmt.Errorf("cannot create database pool: %w", err)
	}

	params.Lifecycle.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			pingCtx, cancel := context.WithTimeout(ctx, startupPingTimeout)
			defer cancel()

			if err := pool.Ping(pingCtx); err != nil {
				params.Logger.Warn().Err(err).Msg("database is not reachable at startup")
			}

			return nil
		},
		OnStop: func(context.Context) error {
			pool.Close()

			return nil
		},
	})

	return pool, nil
}

// ToConnString accepts a libpq URL or keyword/value string unchanged, and converts a pgJDBC URL
// (jdbc:postgresql://host:5432/db?sslmode=require&currentSchema=app) into a libpq URL. It returns
// the names of pgJDBC parameters it had to drop.
func ToConnString(databaseURL string) (string, []string, error) {
	rest, isJDBC := strings.CutPrefix(databaseURL, "jdbc:")
	if !isJDBC {
		return databaseURL, nil, nil
	}

	parsed, err := url.Parse(rest)
	if err != nil {
		return "", nil, fmt.Errorf("invalid JDBC database URL: %w", err)
	}

	query := parsed.Query()
	converted := url.Values{}

	var dropped []string

	for name, values := range query {
		if mapped, ok := jdbcParams[name]; ok {
			converted[mapped] = values

			continue
		}

		if name == "ssl" && query.Get("sslmode") == "" && strings.EqualFold(query.Get("ssl"), "true") {
			converted.Set("sslmode", "require")

			continue
		}

		dropped = append(dropped, name)
	}

	parsed.RawQuery = converted.Encode()
	slices.Sort(dropped)

	return parsed.String(), dropped, nil
}
