package query

import (
	"errors"
	"time"

	"github.com/greencoda/confiq"

	"github.com/greencoda/pkg/util/config"

	server_config "github.com/greencoda/mcp-postgres/internal/config/server"
)

type Config struct {
	// TimeoutSeconds is an integer number of seconds.
	TimeoutSeconds int  `cfg:"timeoutSeconds,default=50"`
	MaxRows        int  `cfg:"maxRows,default=1000"`
	LogQueries     bool `cfg:"logQueries,default=false"`

	// AllowedTables is a comma-separated allowlist; "*" or empty disables the app-level filter and
	// leaves the database grants as the only control.
	AllowedTables string `cfg:"allowedTables,default=*"`

	CustomInstructionsFile string `cfg:"customInstructionsFile"`
}

func NewConfig(configSet *confiq.ConfigSet) (*Config, error) {
	cfg, err := config.LoadConfigFromSetWithPrefix[Config](configSet, "query")
	if err != nil {
		return nil, err
	}

	if cfg.TimeoutSeconds <= 0 {
		return nil, errors.New("query.timeoutSeconds must be positive")
	}

	if cfg.MaxRows <= 0 {
		return nil, errors.New("query.maxRows must be positive")
	}

	return cfg, nil
}

func (c *Config) Timeout() time.Duration {
	return time.Duration(c.TimeoutSeconds) * time.Second
}

// AllowedTableList returns the parsed allowlist, or nil when every accessible table is allowed.
func (c *Config) AllowedTableList() []string {
	if c.AllowedTables == "*" {
		return nil
	}

	return server_config.SplitList(c.AllowedTables)
}
