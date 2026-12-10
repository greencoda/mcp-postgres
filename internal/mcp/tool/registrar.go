package tool

import mcp_sdk "github.com/modelcontextprotocol/go-sdk/mcp"

type toolRegistrar func(r *Repository, s *mcp_sdk.Server)

var toolRegistrars []toolRegistrar

func addToolRegistrar(registrar toolRegistrar) {
	toolRegistrars = append(toolRegistrars, registrar)
}
