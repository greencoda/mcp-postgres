package submodule

import (
	"go.uber.org/fx"

	mcp_server "github.com/greencoda/mcp-postgres/internal/server/mcp"
)

var ServerModule = fx.Module(
	"server",
	fx.Provide(
		mcp_server.NewRouter,
		mcp_server.NewServer,
	),
)
