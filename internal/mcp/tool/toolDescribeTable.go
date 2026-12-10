package tool

import (
	"context"

	mcp_sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	database_service "github.com/greencoda/mcp-postgres/internal/service/database"
)

const toolNameDescribeTable = "describe_table"

func init() {
	addToolRegistrar(func(repository *Repository, server *mcp_sdk.Server) {
		mcp_sdk.AddTool(
			server,
			&mcp_sdk.Tool{
				Name:  toolNameDescribeTable,
				Title: "Describe Table",
				Description: `Use this tool when you need full column metadata for a specific table or view before ` +
					`writing a query. Returns a JSON object with optional table_comment (from COMMENT ON TABLE ` +
					`or COMMENT ON VIEW) and a columns array. Each column entry contains: column_name, data_type, ` +
					`is_nullable, character_maximum_length, numeric_precision, column_default, and optional ` +
					`column_comment (from COMMENT ON COLUMN). Do NOT use this tool without first calling ` +
					`list_tables to confirm the table name exists.`,
				Annotations: readOnlyAnnotations(true),
				OutputSchema: mustSchema(`{
					"type": "object",
					"properties": {
						"table_comment": { "type": "string" },
						"columns": {
							"type": "array",
							"items": {
								"type": "object",
								"properties": {
									"column_name":              { "type": "string" },
									"data_type":                { "type": "string" },
									"is_nullable":              { "type": "string" },
									"character_maximum_length": { "type": ["integer", "null"] },
									"numeric_precision":        { "type": ["integer", "null"] },
									"column_default":           { "type": ["string", "null"] },
									"column_comment":           { "type": "string" }
								},
								"required": ["column_name", "data_type", "is_nullable"]
							}
						}
					},
					"required": ["columns"]
				}`),
			},
			tool_DescribeTable(repository),
		)
	})
}

type tool_DescribeTableParams struct {
	TableName string `json:"tableName" jsonschema:"Name of the table or view to describe. Obtain valid names from list_tables first. Example: 'users' or 'order_summary_view'"`
}

func tool_DescribeTable(r *Repository) mcp_sdk.ToolHandlerFor[tool_DescribeTableParams, any] {
	return func(ctx context.Context, req *mcp_sdk.CallToolRequest, params tool_DescribeTableParams) (*mcp_sdk.CallToolResult, any, error) {
		r.logger.Debug().Str("table", params.TableName).Msg("describe_table called")

		var (
			description *database_service.TableDescription
			err         error
		)

		r.timed(ctx, toolNameDescribeTable, func() error {
			description, err = r.databaseService.DescribeTable(ctx, params.TableName)

			return err
		})

		if err != nil {
			return errorResult(err), nil, nil
		}

		return nil, description, nil
	}
}
