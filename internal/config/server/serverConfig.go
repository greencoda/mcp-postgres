package server

import (
	"strings"
	"time"

	"github.com/greencoda/confiq"

	"github.com/greencoda/pkg/util/config"
)

type CORSConfig struct {
	// AllowedOrigins is a comma-separated list.
	AllowedOrigins string        `cfg:"allowedOrigins,default=https://claude.ai"`
	MaxAge         time.Duration `cfg:"maxAge,default=1h"`
}

type Config struct {
	Port int `cfg:"port,default=8080"`

	// ShutdownTimeout bounds how long in-flight requests may run after SIGTERM. It must exceed the
	// query timeout so a running query can still return its result or error.
	ShutdownTimeout time.Duration `cfg:"shutdownTimeout,default=90s"`

	CORS CORSConfig `cfg:"cors"`
}

func NewConfig(configSet *confiq.ConfigSet) (*Config, error) {
	return config.LoadConfigFromSetWithPrefix[Config](configSet, "server")
}

func (c CORSConfig) Origins() []string {
	return SplitList(c.AllowedOrigins)
}

// SplitList splits a comma-separated list, trimming whitespace and dropping empty entries.
func SplitList(value string) []string {
	var result []string

	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			result = append(result, item)
		}
	}

	return result
}
