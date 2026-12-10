package mcp

import (
	"net/http"

	"go.uber.org/fx"

	mcp_sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	mcp_config "github.com/greencoda/mcp-postgres/internal/config/mcp"
)

type TransportParams struct {
	fx.In

	MCPConfig *mcp_config.Config
	MCPServer *mcp_sdk.Server
}

// NewTransport serves the MCP Streamable HTTP endpoint.
//
// Stateless by default so any replica can serve any request without sticky routing; in-memory
// sessions are lost on pod restarts and rolling deploys, which surfaces to clients as "session not
// found". Responses are plain application/json rather than an SSE stream: every tool call completes within a single request.
func NewTransport(params TransportParams) *mcp_sdk.StreamableHTTPHandler {
	return mcp_sdk.NewStreamableHTTPHandler(func(req *http.Request) *mcp_sdk.Server {
		return params.MCPServer
	}, &mcp_sdk.StreamableHTTPOptions{
		Stateless:    params.MCPConfig.Stateless,
		JSONResponse: true,
	})
}
