package mcp

import (
	"go.uber.org/fx"

	mcp_server "github.com/greencoda/mcp-postgres/internal/server/mcp"
)

type BootstrapParams struct {
	fx.In

	Lifecycle fx.Lifecycle

	MCPServer mcp_server.IServer
}

func bootstrap(
	params BootstrapParams,
) {
	params.Lifecycle.Append(fx.Hook{
		OnStart: params.MCPServer.Start,
		OnStop:  params.MCPServer.Stop,
	})
}
