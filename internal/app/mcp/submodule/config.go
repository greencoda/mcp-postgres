package submodule

import (
	"go.uber.org/fx"

	app_config "github.com/greencoda/mcp-postgres/internal/config/app"
	auth_config "github.com/greencoda/mcp-postgres/internal/config/auth"
	database_config "github.com/greencoda/mcp-postgres/internal/config/database"
	config_loader "github.com/greencoda/mcp-postgres/internal/config/loader"
	mcp_config "github.com/greencoda/mcp-postgres/internal/config/mcp"
	oauth_config "github.com/greencoda/mcp-postgres/internal/config/oauth"
	query_config "github.com/greencoda/mcp-postgres/internal/config/query"
	server_config "github.com/greencoda/mcp-postgres/internal/config/server"
)

var ConfigModule = fx.Module(
	"config",
	fx.Provide(
		config_loader.LoadConfigYAML,
	),
	fx.Provide(
		app_config.NewConfig,
		auth_config.NewConfig,
		database_config.NewConfig,
		mcp_config.NewConfig,
		oauth_config.NewConfig,
		query_config.NewConfig,
		server_config.NewConfig,
	),
)
