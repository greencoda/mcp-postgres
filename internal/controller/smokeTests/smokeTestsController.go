// Package smokeTests serves GET /smoke-tests, required by the MCP Guidelines §7.2. The
// common MCP server fetches these definitions and runs them at startup and on each proxy refresh,
// asserting every tool is discoverable, invocable and returns the expected fields.
package smokeTests

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/fx"

	database_service "github.com/greencoda/mcp-postgres/internal/service/database"
)

type Assertion struct {
	OutputContains []string `json:"output_contains"`
}

type SmokeTest struct {
	Tool      string         `json:"tool"`
	Name      string         `json:"name"`
	Input     map[string]any `json:"input"`
	TimeoutMs int            `json:"timeout_ms"`
	Assert    Assertion      `json:"assert"`
}

type Response struct {
	Tests []SmokeTest `json:"tests"`
}

type Controller struct {
	databaseService database_service.IService
}

type ControllerParams struct {
	fx.In

	DatabaseService database_service.IService
}

func NewController(params ControllerParams) *Controller {
	return &Controller{databaseService: params.DatabaseService}
}

// Handler builds the describe_table test from the first allowlisted table, or the first accessible
// table in the configured schema; it is omitted when no table can be found.
func (c *Controller) Handler(ctx *gin.Context) {
	tests := []SmokeTest{
		{
			Tool:      "query_guidelines",
			Name:      "query_guidelines returns workflow and constraints",
			Input:     map[string]any{},
			TimeoutMs: 10000,
			Assert:    Assertion{OutputContains: []string{"guidelines", "RECOMMENDED WORKFLOW", "QUERY CONSTRAINTS"}},
		},
		{
			Tool:      "list_tables",
			Name:      "list_tables returns accessible tables",
			Input:     map[string]any{},
			TimeoutMs: 15000,
			Assert:    Assertion{OutputContains: []string{"tables", "table_name", "table_type"}},
		},
	}

	if tableName, ok := c.databaseService.FirstAccessibleTable(ctx.Request.Context()); ok {
		tests = append(tests, SmokeTest{
			Tool:      "describe_table",
			Name:      "describe_table returns column metadata for " + tableName,
			Input:     map[string]any{"tableName": tableName},
			TimeoutMs: 15000,
			Assert:    Assertion{OutputContains: []string{"columns"}},
		})
	}

	tests = append(tests, SmokeTest{
		Tool:      "query_database",
		Name:      "query_database executes a simple SELECT",
		Input:     map[string]any{"sql": "SELECT 1 AS result"},
		TimeoutMs: 30000,
		Assert:    Assertion{OutputContains: []string{"rows", "row_count", "query_metadata"}},
	})

	ctx.JSON(http.StatusOK, Response{Tests: tests})
}
