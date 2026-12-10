// Package testutil builds real collaborators for HTTP-level tests.
package testutil

import (
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	auth_config "github.com/greencoda/mcp-postgres/internal/config/auth"
	oauth_config "github.com/greencoda/mcp-postgres/internal/config/oauth"
	metrics_instrumentation "github.com/greencoda/mcp-postgres/internal/instrumentation/metrics"
	apiKey_service "github.com/greencoda/mcp-postgres/internal/service/apiKey"
	oauth_service "github.com/greencoda/mcp-postgres/internal/service/oauth"
)

// Clients has one client with a redirect prefix, one without, and one usable only as an API key.
var Clients = map[string]auth_config.Client{
	"alice": {ClientID: "alice@example.com", ClientSecret: "secret-a", RedirectURI: "https://claude.ai/"},
	"bob":   {ClientID: "bob@example.com", ClientSecret: "secret-b"},
	"tool":  {ClientSecret: "secret-tool"},
}

func NewRegistry(t *testing.T) *apiKey_service.Registry {
	t.Helper()

	return apiKey_service.NewRegistryFromClients(Clients)
}

func NewOAuthService(t *testing.T) *oauth_service.Service {
	t.Helper()

	service, err := oauth_service.NewServiceWithClock([]byte(strings.Repeat("k", 32)), &oauth_config.Config{
		CodeTTL:          5 * time.Minute,
		TokenTTL:         time.Hour,
		DynamicClientTTL: 24 * time.Hour,
	}, time.Now)
	if err != nil {
		t.Fatal(err)
	}

	return service
}

func NewMetrics() *metrics_instrumentation.Metrics {
	return metrics_instrumentation.NewMetricsWithRegisterer(prometheus.NewRegistry(), "test")
}
