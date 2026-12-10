package tool

import (
	"context"

	mcp_sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	database_service "github.com/greencoda/mcp-postgres/internal/service/database"
)

const toolNameListTables = "list_tables"

func init() {
	addToolRegistrar(func(repository *Repository, server *mcp_sdk.Server) {
		mcp_sdk.AddTool(
			server,
			&mcp_sdk.Tool{
				Name:  toolNameListTables,
				Title: "List Tables",
				Description: `Use this tool when you need to discover which tables and views are accessible. ` +
					`Returns {"tables": [...]} where each entry has table_name, table_type, column_count, ` +
					`and sample_columns (first 5 column names). Call describe_table for full column metadata, ` +
					`then query_database to run SELECT statements. Do NOT call this tool repeatedly within ` +
					`the same session — call it once and reuse the result.`,
				Annotations: readOnlyAnnotations(false),
				OutputSchema: mustSchema(`{
					"type": "object",
					"properties": {
						"tables": {
							"type": "array",
							"items": {
								"type": "object",
								"properties": {
									"table_name":     { "type": "string" },
									"table_type":     { "type": "string" },
									"column_count":   { "type": "integer" },
									"sample_columns": { "type": ["string", "null"] }
								},
								"required": ["table_name", "table_type", "column_count"]
							}
						}
					},
					"required": ["tables"]
				}`),
			},
			tool_ListTables(repository),
		)
	})
}

type tool_ListTablesResponse struct {
	Tables []database_service.TableInfo `json:"tables"`
}

func tool_ListTables(r *Repository) mcp_sdk.ToolHandlerFor[any, any] {
	return func(ctx context.Context, req *mcp_sdk.CallToolRequest, params any) (*mcp_sdk.CallToolResult, any, error) {
		r.logger.Debug().Msg("list_tables called")

		var (
			tables []database_service.TableInfo
			err    error
		)

		r.timed(ctx, toolNameListTables, func() error {
			tables, err = r.databaseService.ListTables(ctx)

			return err
		})

		if err != nil {
			return errorResult(err), nil, nil
		}

		return nil, tool_ListTablesResponse{Tables: tables}, nil
	}
}
