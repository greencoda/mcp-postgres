package submodule

import (
	"go.uber.org/fx"

	health_controller "github.com/greencoda/mcp-postgres/internal/controller/health"
	oauth_controller "github.com/greencoda/mcp-postgres/internal/controller/oauth"
	smokeTests_controller "github.com/greencoda/mcp-postgres/internal/controller/smokeTests"
)

var ControllerModule = fx.Module(
	"controller",
	fx.Provide(
		health_controller.NewController,
		oauth_controller.NewController,
		smokeTests_controller.NewController,
	),
)
