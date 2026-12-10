// Package apiKey authenticates clients against the credentials configured under auth.clients.
//
// Each entry in the config is one user or tool; the map key is the client name used in logs and
// metrics:
//
//	auth:
//	  clients:
//	    alice: {clientID: "alice@example.com", clientSecret: "...", redirectURI: "https://claude.ai/"}
//	    bob:   {clientID: "bob@example.com",   clientSecret: "..."}
//
// clientSecret is the Bearer API key; clientID + clientSecret are also the OAuth credentials.
// redirectURI is an optional prefix that OAuth redirect URIs for that client must start with.
package apiKey

import (
	"crypto/subtle"
	"strings"

	"go.uber.org/fx"

	auth_config "github.com/greencoda/mcp-postgres/internal/config/auth"
)

// Entry is an authenticated client identity. Secrets are never stored on it.
type Entry struct {
	Name     string
	ClientID string
}

type IRegistry interface {
	// Authenticate matches a Bearer API key against every client secret in constant time.
	Authenticate(providedKey []byte) (Entry, bool)
	// LookupOAuthClient finds a client by client ID without checking its secret.
	LookupOAuthClient(clientID string) (Entry, bool)
	// ValidateOAuthClient checks client ID + client secret in constant time.
	ValidateOAuthClient(clientID, clientSecret string) (Entry, bool)
	// IsRedirectURIAllowed reports whether redirectURI starts with the client's registered
	// redirect URI prefix. Clients without a registered prefix accept any redirect URI.
	IsRedirectURIAllowed(clientID, redirectURI string) bool
}

type secretEntry struct {
	secret []byte
	entry  Entry
}

// Registry is immutable once built, so authentication never takes a lock.
type Registry struct {
	apiKeys          []secretEntry
	oauthSecrets     map[string][]byte
	oauthEntries     map[string]Entry
	redirectPrefixes map[string]string
}

type RegistryParams struct {
	fx.In

	AuthConfig *auth_config.Config
}

func NewRegistry(params RegistryParams) IRegistry {
	return NewRegistryFromClients(params.AuthConfig.ClientsByName())
}

func NewRegistryFromClients(clients map[string]auth_config.Client) *Registry {
	registry := &Registry{
		oauthSecrets:     make(map[string][]byte),
		oauthEntries:     make(map[string]Entry),
		redirectPrefixes: make(map[string]string),
	}

	for name, client := range clients {
		entry := Entry{Name: name, ClientID: client.ClientID}
		registry.apiKeys = append(registry.apiKeys, secretEntry{secret: []byte(client.ClientSecret), entry: entry})

		if strings.TrimSpace(client.ClientID) == "" {
			continue
		}

		registry.oauthSecrets[client.ClientID] = []byte(client.ClientSecret)
		registry.oauthEntries[client.ClientID] = entry

		if strings.TrimSpace(client.RedirectURI) != "" {
			registry.redirectPrefixes[client.ClientID] = client.RedirectURI
		}
	}

	return registry
}

func (r *Registry) Authenticate(providedKey []byte) (Entry, bool) {
	for _, key := range r.apiKeys {
		if subtle.ConstantTimeCompare(key.secret, providedKey) == 1 {
			return key.entry, true
		}
	}

	return Entry{}, false
}

func (r *Registry) LookupOAuthClient(clientID string) (Entry, bool) {
	entry, ok := r.oauthEntries[clientID]

	return entry, ok
}

func (r *Registry) ValidateOAuthClient(clientID, clientSecret string) (Entry, bool) {
	storedSecret, ok := r.oauthSecrets[clientID]
	if !ok {
		return Entry{}, false
	}

	if subtle.ConstantTimeCompare(storedSecret, []byte(clientSecret)) != 1 {
		return Entry{}, false
	}

	return r.oauthEntries[clientID], true
}

func (r *Registry) IsRedirectURIAllowed(clientID, redirectURI string) bool {
	prefix, ok := r.redirectPrefixes[clientID]
	if !ok {
		return true
	}

	return strings.HasPrefix(redirectURI, prefix)
}
