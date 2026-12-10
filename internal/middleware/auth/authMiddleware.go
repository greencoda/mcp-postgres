// Package auth authenticates requests to the MCP endpoint.
package auth

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"go.uber.org/fx"

	"github.com/greencoda/mcp-postgres/internal/clientContext"
	auth_config "github.com/greencoda/mcp-postgres/internal/config/auth"
	metrics_instrumentation "github.com/greencoda/mcp-postgres/internal/instrumentation/metrics"
	apiKey_service "github.com/greencoda/mcp-postgres/internal/service/apiKey"
	jwt_service "github.com/greencoda/mcp-postgres/internal/service/jwt"
	oauth_service "github.com/greencoda/mcp-postgres/internal/service/oauth"
	"github.com/greencoda/mcp-postgres/internal/util/web"
)

const (
	bearerPrefix     = "Bearer "
	unauthorizedBody = `{"error":"Unauthorized"}`

	// jwtClientName labels unverified gateway users in metrics; the per-user identity stays in
	// Client.ID so the metric label set remains bounded.
	jwtClientName = "jwt"
)

type IMiddleware interface {
	HandlerFunc(ctx *gin.Context)
}

type Middleware struct {
	registry         apiKey_service.IRegistry
	oauthService     oauth_service.IService
	jwtValidator     jwt_service.IValidator
	jwksVerifyClaims bool
	metrics          *metrics_instrumentation.Metrics
	logger           zerolog.Logger
}

type MiddlewareParams struct {
	fx.In

	AuthConfig   *auth_config.Config
	Registry     apiKey_service.IRegistry
	OAuthService oauth_service.IService
	JWTValidator jwt_service.IValidator
	Metrics      *metrics_instrumentation.Metrics
	Logger       zerolog.Logger
}

func NewMiddleware(params MiddlewareParams) IMiddleware {
	return &Middleware{
		registry:         params.Registry,
		oauthService:     params.OAuthService,
		jwtValidator:     params.JWTValidator,
		jwksVerifyClaims: params.AuthConfig.JWKSVerifyClaims,
		metrics:          params.Metrics,
		logger:           params.Logger,
	}
}

// HandlerFunc accepts `Authorization: Bearer <credential>` where the credential is, in order of
// precedence: (1) a configured clientSecret, (2) an OAuth access token issued by /token, or (3) a
// MCP gateway JWT (only when auth.jwksURI is set). On success the client identity is put
// in the request context for the tool handlers.
func (m *Middleware) HandlerFunc(ctx *gin.Context) {
	token, ok := strings.CutPrefix(ctx.GetHeader("Authorization"), bearerPrefix)
	if !ok {
		m.logger.Error().
			Str("path", ctx.Request.URL.Path).
			Str("method", ctx.Request.Method).
			Msg("authentication failed: missing or invalid Authorization header")
		m.reject(ctx)

		return
	}

	client, ok := m.authenticate(token)
	if !ok {
		m.logger.Error().
			Str("path", ctx.Request.URL.Path).
			Str("method", ctx.Request.Method).
			Str("tokenKind", tokenKind(token)).
			Int("tokenLength", len(token)).
			Msg("authentication failed: token invalid (tried API key, OAuth, JWT)")
		m.reject(ctx)

		return
	}

	m.logger.Debug().Str("client", client.Name).Str("clientId", client.ID).Msg("authenticated client")
	m.metrics.AuthRequests.WithLabelValues(metrics_instrumentation.ResultSuccess, client.Name).Inc()

	requestContext := clientContext.NewContext(ctx.Request.Context(), client)
	requestContext = m.logger.With().Str("client", client.Name).Logger().WithContext(requestContext)

	ctx.Request = ctx.Request.WithContext(requestContext)
	ctx.Next()
}

func (m *Middleware) authenticate(token string) (clientContext.Client, bool) {
	if entry, ok := m.registry.Authenticate([]byte(token)); ok {
		return clientContext.Client{Name: entry.Name, ID: entry.ClientID}, true
	}

	if oauth_service.LooksLikeToken(token) {
		if accessToken, ok := m.oauthService.LookupToken(token); ok {
			return clientContext.Client{Name: accessToken.ClientName, ID: accessToken.ClientID}, true
		}
	}

	if m.jwtValidator.Enabled() && jwt_service.LooksLikeJWT(token) {
		return m.authenticateJWT(token)
	}

	return clientContext.Client{}, false
}

func (m *Middleware) authenticateJWT(token string) (clientContext.Client, bool) {
	clientID, ok := m.jwtValidator.ExtractClientID(token)
	if !ok {
		return clientContext.Client{}, false
	}

	if !m.jwksVerifyClaims {
		return clientContext.Client{Name: jwtClientName, ID: clientID}, true
	}

	entry, ok := m.registry.LookupOAuthClient(clientID)
	if !ok {
		return clientContext.Client{}, false
	}

	return clientContext.Client{Name: entry.Name, ID: entry.ClientID}, true
}

// reject answers 401 with the RFC 9728 resource_metadata pointer MCP clients use to discover the
// OAuth endpoints.
func (m *Middleware) reject(ctx *gin.Context) {
	m.metrics.AuthRequests.WithLabelValues(metrics_instrumentation.ResultFailure, metrics_instrumentation.UnknownClient).Inc()

	resourceMetadata := web.BaseURL(ctx.Request) + "/.well-known/oauth-protected-resource"
	ctx.Header("WWW-Authenticate", `Bearer realm="MCP", resource_metadata="`+resourceMetadata+`"`)
	ctx.Data(http.StatusUnauthorized, "application/json", []byte(unauthorizedBody))
	ctx.Abort()
}

// tokenKind describes a rejected credential for troubleshooting without logging any of it.
func tokenKind(token string) string {
	switch {
	case token == "":
		return "empty"
	case jwt_service.LooksLikeJWT(token):
		return "jwt"
	case oauth_service.LooksLikeToken(token):
		return "oauth"
	default:
		return "opaque"
	}
}
