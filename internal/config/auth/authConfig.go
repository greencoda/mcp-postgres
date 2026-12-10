package auth

import (
	"errors"
	"fmt"
	"strings"

	"github.com/greencoda/confiq"

	"github.com/greencoda/pkg/util/config"

	server_config "github.com/greencoda/mcp-postgres/internal/config/server"
)

// Client is one named API key / OAuth client. The map key in Config.Clients is the client name used
// in logs and metrics.
type Client struct {
	// ClientID is the OAuth client ID and identifies the owner; without it the client works as an
	// API key only.
	ClientID string `cfg:"clientID"`
	// ClientSecret is the Bearer API key and the OAuth client secret.
	ClientSecret string `cfg:"clientSecret"`
	// RedirectURI is an optional prefix that OAuth redirect URIs for this client must start with.
	RedirectURI string `cfg:"redirectURI"`
}

type Config struct {
	// Clients holds the credentials of every API key / OAuth client, read once at startup, so
	// changing them needs a restart. It is a pointer because confiq panics when decoding a map
	// whose key is absent from the file; use ClientsByName.
	Clients *map[string]Client `cfg:"clients"`

	// JWKSURI enables JWT authentication (tokens issued by the MCP gateway) when set.
	JWKSURI string `cfg:"jwksURI"`

	// JWKSVerifyClaims additionally requires the JWT identity to match a clientID in Clients.
	JWKSVerifyClaims bool `cfg:"jwksVerifyClaims,default=false"`

	// JWTClientIDClaims is a comma-separated list of dot-separated claim paths, tried in order;
	// the first non-blank string becomes the client identity. Empty means defaultClientIDClaims.
	JWTClientIDClaims string `cfg:"jwtClientIDClaims"`
}

const defaultClientIDClaims = "user.email,user._id"

func NewConfig(configSet *confiq.ConfigSet) (*Config, error) {
	cfg, err := config.LoadConfigFromSetWithPrefix[Config](configSet, "auth")
	if err != nil {
		return nil, err
	}

	clients := cfg.ClientsByName()

	if len(clients) == 0 && cfg.JWKSURI == "" {
		return nil, errors.New("auth.clients is empty and auth.jwksURI is not set: no client could authenticate")
	}

	for name, client := range clients {
		if strings.TrimSpace(client.ClientSecret) == "" {
			return nil, fmt.Errorf("auth.clients.%s.clientSecret is required", name)
		}
	}

	paths := cfg.ClientIDClaimPaths()
	if len(paths) == 0 {
		return nil, errors.New("auth.jwtClientIDClaims lists no claim paths")
	}

	for _, path := range paths {
		if strings.Contains(path, "..") || strings.HasPrefix(path, ".") || strings.HasSuffix(path, ".") {
			return nil, fmt.Errorf("auth.jwtClientIDClaims has an invalid path %q", path)
		}
	}

	return cfg, nil
}

// ClientsByName returns the configured clients keyed by client name; nil when none are configured.
func (c *Config) ClientsByName() map[string]Client {
	if c.Clients == nil {
		return nil
	}

	return *c.Clients
}

// ClientIDClaimPaths returns the ordered claim paths that identify a JWT client.
func (c *Config) ClientIDClaimPaths() []string {
	if c.JWTClientIDClaims == "" {
		return server_config.SplitList(defaultClientIDClaims)
	}

	return server_config.SplitList(c.JWTClientIDClaims)
}
