package submodule

import (
	"go.uber.org/fx"

	apiKey_service "github.com/greencoda/mcp-postgres/internal/service/apiKey"
	database_service "github.com/greencoda/mcp-postgres/internal/service/database"
	jwt_service "github.com/greencoda/mcp-postgres/internal/service/jwt"
	oauth_service "github.com/greencoda/mcp-postgres/internal/service/oauth"
)

var ServiceModule = fx.Module(
	"service",
	fx.Provide(
		apiKey_service.NewRegistry,
		database_service.NewService,
		jwt_service.NewValidator,
		oauth_service.NewService,
	),
)
