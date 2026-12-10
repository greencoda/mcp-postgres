package oauth

import (
	"errors"
	"time"

	"github.com/greencoda/confiq"

	"github.com/greencoda/pkg/util/config"
)

// MinSecretLength is the shortest accepted OAuth secret, in bytes (openssl rand -hex 32 gives 64).
const MinSecretLength = 32

type Config struct {
	// Secret seals authorization codes, access tokens and dynamic client IDs, so every replica can
	// verify what any other replica issued without shared storage. All replicas must share it.
	// When empty, a random secret is generated at startup: fine for a single local instance, but
	// OAuth sessions then end on restart and do not work across replicas.
	Secret string `cfg:"secret"`

	CodeTTL          time.Duration `cfg:"codeTTL,default=5m"`
	TokenTTL         time.Duration `cfg:"tokenTTL,default=1h"`
	DynamicClientTTL time.Duration `cfg:"dynamicClientTTL,default=24h"`
}

func NewConfig(configSet *confiq.ConfigSet) (*Config, error) {
	cfg, err := config.LoadConfigFromSetWithPrefix[Config](configSet, "oauth")
	if err != nil {
		return nil, err
	}

	if cfg.Secret != "" && len(cfg.Secret) < MinSecretLength {
		return nil, errors.New("oauth.secret must be at least 32 bytes; generate one with: openssl rand -hex 32")
	}

	if cfg.CodeTTL <= 0 || cfg.TokenTTL <= 0 || cfg.DynamicClientTTL <= 0 {
		return nil, errors.New("oauth TTLs must be positive")
	}

	return cfg, nil
}
