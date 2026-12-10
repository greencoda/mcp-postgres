package submodule

import (
	"go.uber.org/fx"

	auth_middleware "github.com/greencoda/mcp-postgres/internal/middleware/auth"
)

var MiddlewareModule = fx.Module(
	"middleware",
	fx.Provide(
		auth_middleware.NewMiddleware,
	),
)
