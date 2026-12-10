package tool

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/gotidy/ptr"
	"github.com/rs/zerolog"
	"go.uber.org/fx"

	mcp_sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/greencoda/mcp-postgres/internal/clientContext"
	metrics_instrumentation "github.com/greencoda/mcp-postgres/internal/instrumentation/metrics"
	database_service "github.com/greencoda/mcp-postgres/internal/service/database"
)

const (
	errorCodeValidation = "VALIDATION_ERROR"
	errorCodeInternal   = "INTERNAL_ERROR"
)

type IRepository interface {
	RegisterTools(server *mcp_sdk.Server)
}

type Repository struct {
	databaseService database_service.IService
	metrics         *metrics_instrumentation.Metrics
	logger          zerolog.Logger
}

type RepositoryParams struct {
	fx.In

	DatabaseService database_service.IService
	Metrics         *metrics_instrumentation.Metrics
	Logger          zerolog.Logger
}

func NewRepository(params RepositoryParams) IRepository {
	return &Repository{
		databaseService: params.DatabaseService,
		metrics:         params.Metrics,
		logger:          params.Logger,
	}
}

func (r *Repository) RegisterTools(server *mcp_sdk.Server) {
	for _, registrar := range toolRegistrars {
		registrar(r, server)
	}
}

// Every tool is read-only and closed-world. Idempotent tools return the same output for the same
// input; "live" tools reflect database contents that may change between calls.
func readOnlyAnnotations(idempotent bool) *mcp_sdk.ToolAnnotations {
	return &mcp_sdk.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: ptr.Bool(false),
		IdempotentHint:  idempotent,
		OpenWorldHint:   ptr.Bool(false),
	}
}

// mustSchema parses a JSON Schema literal; a malformed schema panics at startup.
func mustSchema(schemaJSON string) *jsonschema.Schema {
	var schema jsonschema.Schema
	if err := json.Unmarshal([]byte(schemaJSON), &schema); err != nil {
		panic(err)
	}

	return &schema
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// errorResult reports a tool failure in the MCP Guidelines §6 envelope:
// {"error": {"code": "VALIDATION_ERROR" | "INTERNAL_ERROR", "message": "..."}}.
func errorResult(err error) *mcp_sdk.CallToolResult {
	code := errorCodeInternal

	var validationErr *database_service.ValidationError
	if errors.As(err, &validationErr) {
		code = errorCodeValidation
	}

	body, _ := json.Marshal(errorBody{Error: errorDetail{Code: code, Message: err.Error()}})

	return &mcp_sdk.CallToolResult{
		IsError: true,
		Content: []mcp_sdk.Content{&mcp_sdk.TextContent{Text: string(body)}},
	}
}

// timed records mcp_tool_duration_seconds for a tool call. The tool label for query_database is "query".
func (r *Repository) timed(ctx context.Context, tool string, call func() error) {
	start := time.Now()
	status := metrics_instrumentation.StatusSuccess

	if err := call(); err != nil {
		status = metrics_instrumentation.StatusError
	}

	client := clientContext.FromContext(ctx)
	r.metrics.ToolDuration.WithLabelValues(tool, status, client.Name).Observe(time.Since(start).Seconds())
}
