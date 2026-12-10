package mcp

import (
	"go.uber.org/fx"

	mcp_sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	mcp_config "github.com/greencoda/mcp-postgres/internal/config/mcp"
	toolRepository_mcp "github.com/greencoda/mcp-postgres/internal/mcp/tool"
)

type ServerParams struct {
	fx.In

	MCPConfig         *mcp_config.Config
	MCPToolRepository toolRepository_mcp.IRepository
}

func NewServer(params ServerParams) *mcp_sdk.Server {
	server := mcp_sdk.NewServer(&mcp_sdk.Implementation{Name: params.MCPConfig.ServerName, Version: params.MCPConfig.ServerVersion}, nil)

	params.MCPToolRepository.RegisterTools(server)

	return server
}
