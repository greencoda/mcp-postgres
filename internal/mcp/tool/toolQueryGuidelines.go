package tool

import (
	"context"

	mcp_sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const toolNameQueryGuidelines = "query_guidelines"

func init() {
	addToolRegistrar(func(repository *Repository, server *mcp_sdk.Server) {
		mcp_sdk.AddTool(
			server,
			&mcp_sdk.Tool{
				Name:  toolNameQueryGuidelines,
				Title: "Query Guidelines",
				Description: `Use this tool before running any query. Returns {"guidelines": "..."} with the row limit, ` +
					`response format, allowed SQL syntax, query timeout, and the recommended workflow ` +
					`(query_guidelines → list_tables → describe_table → query_database). ` +
					`Do NOT skip this step — callers that omit it frequently encounter schema mismatches.`,
				Annotations: readOnlyAnnotations(true),
				OutputSchema: mustSchema(`{
					"type": "object",
					"properties": {
						"guidelines": { "type": "string" }
					},
					"required": ["guidelines"]
				}`),
			},
			tool_QueryGuidelines(repository),
		)
	})
}

type tool_QueryGuidelinesResponse struct {
	Guidelines string `json:"guidelines"`
}

func tool_QueryGuidelines(r *Repository) mcp_sdk.ToolHandlerFor[any, any] {
	return func(ctx context.Context, req *mcp_sdk.CallToolRequest, params any) (*mcp_sdk.CallToolResult, any, error) {
		return nil, tool_QueryGuidelinesResponse{Guidelines: r.databaseService.Guidelines()}, nil
	}
}
