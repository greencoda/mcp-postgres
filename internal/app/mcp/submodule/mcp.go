package submodule

import (
	"go.uber.org/fx"

	mcp "github.com/greencoda/mcp-postgres/internal/mcp"
	toolRepository_mcp "github.com/greencoda/mcp-postgres/internal/mcp/tool"
)

var MCPModule = fx.Module(
	"mcp",
	fx.Provide(
		mcp.NewServer,
		mcp.NewTransport,
		toolRepository_mcp.NewRepository,
	),
)
