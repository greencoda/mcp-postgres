package database

import (
	"errors"
	"time"

	"github.com/greencoda/confiq"

	"github.com/greencoda/pkg/util/config"
)

type Config struct {
	// URL accepts both libpq URLs (postgres://host:5432/db?sslmode=require) and the JDBC form
	// (jdbc:postgresql://host:5432/db?sslmode=require&currentSchema=x).
	URL      string `cfg:"url"`
	User     string `cfg:"user"`
	Password string `cfg:"password"`

	// Schema is inspected by list_tables and describe_table. When it is not public, the connection
	// search_path must point at it too (currentSchema=<schema> in the URL), otherwise
	// query_database cannot resolve the unqualified table names list_tables reports.
	Schema string `cfg:"schema,default=public"`

	MaxConns          int32         `cfg:"maxConns,default=20"`
	MinConns          int32         `cfg:"minConns,default=5"`
	ConnectTimeout    time.Duration `cfg:"connectTimeout,default=10s"`
	MaxConnLifetime   time.Duration `cfg:"maxConnLifetime,default=30m"`
	MaxConnIdleTime   time.Duration `cfg:"maxConnIdleTime,default=5m"`
	HealthCheckPeriod time.Duration `cfg:"healthCheckPeriod,default=1m"`
}

func NewConfig(configSet *confiq.ConfigSet) (*Config, error) {
	cfg, err := config.LoadConfigFromSetWithPrefix[Config](configSet, "database")
	if err != nil {
		return nil, err
	}

	if cfg.URL == "" {
		return nil, errors.New("database.url is required")
	}

	return cfg, nil
}
