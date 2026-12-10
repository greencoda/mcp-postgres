package mcp

import (
	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"go.uber.org/fx"

	zerolog_util "github.com/greencoda/pkg/util/zerolog"
	mcp_sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	ginprometheus "github.com/zsais/go-gin-prometheus"

	"github.com/greencoda/pkg/constant/releaseStage"

	app_config "github.com/greencoda/mcp-postgres/internal/config/app"
	server_config "github.com/greencoda/mcp-postgres/internal/config/server"
	health_controller "github.com/greencoda/mcp-postgres/internal/controller/health"
	oauth_controller "github.com/greencoda/mcp-postgres/internal/controller/oauth"
	smokeTests_controller "github.com/greencoda/mcp-postgres/internal/controller/smokeTests"
	auth_middleware "github.com/greencoda/mcp-postgres/internal/middleware/auth"
	securityHeaders_middleware "github.com/greencoda/mcp-postgres/internal/middleware/securityHeaders"
)

// corsAllowedHeaders lists Authorization explicitly: the "*" wildcard does not cover it.
var corsAllowedHeaders = []string{
	"*", "Authorization", "Content-Type", "Accept", "Origin",
	"Mcp-Session-Id", "Mcp-Protocol-Version", "Last-Event-ID",
}

type RouterParams struct {
	fx.In

	AppConfig    *app_config.Config
	ServerConfig *server_config.Config

	AuthMiddleware auth_middleware.IMiddleware

	HealthController     *health_controller.Controller
	OAuthController      *oauth_controller.Controller
	SmokeTestsController *smokeTests_controller.Controller

	MCPTransport *mcp_sdk.StreamableHTTPHandler

	GinPrometheus *ginprometheus.Prometheus

	Logger zerolog.Logger
}

func NewRouter(
	params RouterParams,
) *gin.Engine {
	gin.DefaultWriter = zerolog_util.NewFixedLevelLogger(zerolog.DebugLevel, params.Logger)
	gin.DefaultErrorWriter = zerolog_util.NewFixedLevelLogger(zerolog.ErrorLevel, params.Logger)

	if params.AppConfig.ReleaseStage == releaseStage.PRODUCTION {
		gin.SetMode(gin.ReleaseMode)
	}

	router := gin.New()
	router.Use(gin.Recovery())
	if params.AppConfig.LogSettings.LogServiceCalls {
		router.Use(gin.Logger())
	}

	router.Use(securityHeaders_middleware.Handler)

	if origins := params.ServerConfig.CORS.Origins(); len(origins) > 0 {
		router.Use(cors.New(cors.Config{
			AllowOrigins:  origins,
			AllowMethods:  []string{"GET", "POST", "DELETE", "OPTIONS"},
			AllowHeaders:  corsAllowedHeaders,
			ExposeHeaders: []string{"Mcp-Session-Id"},
			MaxAge:        params.ServerConfig.CORS.MaxAge,
		}))
	}

	// Registers the HTTP request metrics and serves /actuator/prometheus
	params.GinPrometheus.Use(router)

	// Instrumentation (Actuator-style paths)
	router.GET("/health", params.HealthController.Health)
	router.GET("/actuator/health", params.HealthController.Status)
	router.GET("/actuator/health/liveness", params.HealthController.Liveness)
	router.GET("/actuator/health/readiness", params.HealthController.Readiness)
	router.GET("/smoke-tests", params.SmokeTestsController.Handler)

	// OAuth 2.0 authorization server
	router.GET("/.well-known/oauth-protected-resource", params.OAuthController.ProtectedResourceMetadata)
	router.GET("/.well-known/oauth-authorization-server", params.OAuthController.AuthorizationServerMetadata)
	router.POST("/register", params.OAuthController.Register)
	router.GET("/authorize", params.OAuthController.Authorize)
	router.POST("/authorize", params.OAuthController.AuthorizeSubmit)
	router.POST("/token", params.OAuthController.Token)

	// MCP
	router.Any(oauth_controller.MCPPath,
		params.AuthMiddleware.HandlerFunc,
		gin.WrapH(params.MCPTransport),
	)

	return router
}
