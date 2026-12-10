package mcp

import (
	"time"

	"go.uber.org/fx"

	config_util "github.com/greencoda/pkg/util/config"

	submodule_mcp_app "github.com/greencoda/mcp-postgres/internal/app/mcp/submodule"
	logging_instrumentation "github.com/greencoda/mcp-postgres/internal/instrumentation/logging"
)

// stopTimeout is an upper bound for all shutdown hooks; the HTTP server enforces the configured
// server.shutdownTimeout itself, which must stay below this.
const stopTimeout = 5 * time.Minute

func NewApp(configFilename *string) *fx.App {
	if configFilename == nil {
		return nil
	}

	return fx.New(
		fx.StopTimeout(stopTimeout),
		fx.Supply(
			config_util.ConfigFilename(*configFilename),
		),
		fx.WithLogger(
			logging_instrumentation.NewFXLogger,
		),
		submodule_mcp_app.ClientModule,
		submodule_mcp_app.ConfigModule,
		submodule_mcp_app.ControllerModule,
		submodule_mcp_app.InstrumentationModule,
		submodule_mcp_app.MCPModule,
		submodule_mcp_app.MiddlewareModule,
		submodule_mcp_app.ServerModule,
		submodule_mcp_app.ServiceModule,
		fx.Invoke(bootstrap),
	)
}
