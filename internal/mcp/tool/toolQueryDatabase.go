package tool

import (
	"context"

	mcp_sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	database_service "github.com/greencoda/mcp-postgres/internal/service/database"
)

const (
	toolNameQueryDatabase = "query_database"

	// metricLabelQuery is the metric tool label for query_database.
	metricLabelQuery = "query"
)

func init() {
	addToolRegistrar(func(repository *Repository, server *mcp_sdk.Server) {
		mcp_sdk.AddTool(
			server,
			&mcp_sdk.Tool{
				Name:  toolNameQueryDatabase,
				Title: "Run SQL Query",
				Description: `Use this tool when you need to run a read-only SELECT statement against the database. ` +
					`Returns {"rows": [...], "row_count": N, "query_time_ms": N, "query_metadata": ` +
					`{"sql_hash": "...", "timeout_seconds": N, "max_rows": N}}; adds "truncated": true and ` +
					`"truncation_message" when the row limit is reached — refine with WHERE, LIMIT, or ` +
					`aggregates. Do NOT call this tool without first calling query_guidelines and ` +
					`describe_table. Only SELECT and WITH (CTE) statements are permitted.`,
				Annotations: readOnlyAnnotations(false),
				OutputSchema: mustSchema(`{
					"type": "object",
					"properties": {
						"rows": {
							"type": "array",
							"items": { "type": "object", "additionalProperties": true }
						},
						"row_count":          { "type": "integer" },
						"query_time_ms":      { "type": "integer" },
						"truncated":          { "type": "boolean" },
						"truncation_message": { "type": "string" },
						"query_metadata": {
							"type": "object",
							"properties": {
								"sql_hash":        { "type": "string" },
								"timeout_seconds": { "type": "integer" },
								"max_rows":        { "type": "integer" }
							},
							"required": ["sql_hash", "timeout_seconds", "max_rows"]
						}
					},
					"required": ["rows", "row_count", "query_time_ms", "query_metadata"]
				}`),
			},
			tool_QueryDatabase(repository),
		)
	})
}

type tool_QueryDatabaseParams struct {
	SQL string `json:"sql" jsonschema:"SQL SELECT statement to execute. Only SELECT and WITH (CTE) statements are permitted. Example: 'SELECT id, name FROM users LIMIT 10'"`
}

func tool_QueryDatabase(r *Repository) mcp_sdk.ToolHandlerFor[tool_QueryDatabaseParams, any] {
	return func(ctx context.Context, req *mcp_sdk.CallToolRequest, params tool_QueryDatabaseParams) (*mcp_sdk.CallToolResult, any, error) {
		var (
			result *database_service.QueryResult
			err    error
		)

		r.timed(ctx, metricLabelQuery, func() error {
			result, err = r.databaseService.Query(ctx, params.SQL)

			return err
		})

		if err != nil {
			return errorResult(err), nil, nil
		}

		return nil, result, nil
	}
}
