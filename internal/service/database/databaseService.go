// Package database implements schema discovery and read-only query execution for the MCP tools.
package database

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"
	"go.uber.org/fx"

	"github.com/greencoda/mcp-postgres/internal/clientContext"
	database_config "github.com/greencoda/mcp-postgres/internal/config/database"
	query_config "github.com/greencoda/mcp-postgres/internal/config/query"
	metrics_instrumentation "github.com/greencoda/mcp-postgres/internal/instrumentation/metrics"
)

const (
	maxLoggedSQLLength   = 200
	rejectedSQLPreview   = 50
	cursorName           = "mcp_query"
	clientTimeoutGrace   = 5 * time.Second
	toolDescribeTable    = "describe_table"
	toolQuery            = "query"
	reasonNonSelect      = "non_select"
	reasonTableNotListed = "table_not_allowed"
)

const listTablesSQL = `
SELECT t.table_name::text AS table_name,
       t.table_type::text AS table_type,
       COUNT(c.column_name) AS column_count,
       STRING_AGG(c.column_name::text, ', ' ORDER BY c.ordinal_position)
           FILTER (WHERE c.ordinal_position <= 5) AS sample_columns
FROM information_schema.tables t
JOIN information_schema.columns c
     ON c.table_name = t.table_name
    AND c.table_schema = t.table_schema
WHERE t.table_schema = $1
  AND t.table_type IN ('BASE TABLE', 'VIEW')
  AND has_table_privilege(
      current_user,
      quote_ident(t.table_schema) || '.' || quote_ident(t.table_name),
      'SELECT')
GROUP BY t.table_name, t.table_type
ORDER BY t.table_name`

const tableCommentSQL = `
SELECT obj_description(pgc.oid, 'pg_class') AS table_comment
FROM pg_catalog.pg_class pgc
JOIN pg_catalog.pg_namespace pgn ON pgc.relnamespace = pgn.oid
WHERE pgc.relname = $1
  AND pgn.nspname = $2`

const describeTableSQL = `
SELECT c.column_name::text, c.data_type::text, c.is_nullable::text,
       c.character_maximum_length::int, c.numeric_precision::int, c.column_default::text,
       col_description(pgc.oid, c.ordinal_position::int) AS column_comment
FROM information_schema.columns c
JOIN pg_catalog.pg_class pgc ON pgc.relname = c.table_name
    AND pgc.relnamespace = (
        SELECT oid FROM pg_catalog.pg_namespace WHERE nspname = c.table_schema)
WHERE c.table_schema = $1
  AND c.table_name = $2
ORDER BY c.ordinal_position`

const firstAccessibleTableSQL = `
SELECT table_name::text FROM information_schema.tables
WHERE table_schema = $1
  AND table_type IN ('BASE TABLE', 'VIEW')
  AND has_table_privilege(current_user,
      quote_ident(table_schema) || '.' || quote_ident(table_name), 'SELECT')
ORDER BY table_name
LIMIT 1`

var (
	sqlStringLiteral = regexp.MustCompile(`(?s)'(?:''|[^'])*'`)
	sqlNumber        = regexp.MustCompile(`\b\d+\b`)
	whitespace       = regexp.MustCompile(`\s+`)
)

// ValidationError is a request the caller can fix (non-SELECT SQL, table outside the allowlist);
// the MCP layer reports it as VALIDATION_ERROR rather than INTERNAL_ERROR.
type ValidationError struct {
	message string
}

func NewValidationError(message string) *ValidationError {
	return &ValidationError{message: message}
}

func (e *ValidationError) Error() string {
	return e.message
}

type TableInfo struct {
	TableName     string  `db:"table_name"     json:"table_name"`
	TableType     string  `db:"table_type"     json:"table_type"`
	ColumnCount   int64   `db:"column_count"   json:"column_count"`
	SampleColumns *string `db:"sample_columns" json:"sample_columns"`
}

type ColumnInfo struct {
	ColumnName             string  `json:"column_name"`
	DataType               string  `json:"data_type"`
	IsNullable             string  `json:"is_nullable"`
	CharacterMaximumLength *int32  `json:"character_maximum_length"`
	NumericPrecision       *int32  `json:"numeric_precision"`
	ColumnDefault          *string `json:"column_default"`
	ColumnComment          *string `json:"column_comment,omitempty"`
}

type TableDescription struct {
	TableComment *string      `json:"table_comment,omitempty"`
	Columns      []ColumnInfo `json:"columns"`
}

type QueryMetadata struct {
	SQLHash        string `json:"sql_hash"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	MaxRows        int    `json:"max_rows"`
}

type QueryResult struct {
	Rows              []Row         `json:"rows"`
	RowCount          int           `json:"row_count"`
	QueryTimeMs       int64         `json:"query_time_ms"`
	Truncated         bool          `json:"truncated,omitempty"`
	TruncationMessage string        `json:"truncation_message,omitempty"`
	QueryMetadata     QueryMetadata `json:"query_metadata"`
}

type IService interface {
	Guidelines() string
	ListTables(ctx context.Context) ([]TableInfo, error)
	DescribeTable(ctx context.Context, tableName string) (*TableDescription, error)
	Query(ctx context.Context, sql string) (*QueryResult, error)
	// FirstAccessibleTable returns a table describe_table will accept, for the smoke tests.
	FirstAccessibleTable(ctx context.Context) (string, bool)
	Ping(ctx context.Context) error
}

type Service struct {
	pool               *pgxpool.Pool
	schema             string
	allowedTables      []string
	timeoutSeconds     int
	maxRows            int
	logQueries         bool
	customInstructions string
	metrics            *metrics_instrumentation.Metrics
	logger             zerolog.Logger
}

type ServiceParams struct {
	fx.In

	Pool           *pgxpool.Pool
	DatabaseConfig *database_config.Config
	QueryConfig    *query_config.Config
	Metrics        *metrics_instrumentation.Metrics
	Logger         zerolog.Logger
}

func NewService(params ServiceParams) (IService, error) {
	customInstructions, err := loadCustomInstructions(params.QueryConfig.CustomInstructionsFile)
	if err != nil {
		return nil, err
	}

	if customInstructions != "" {
		params.Logger.Info().Str("path", params.QueryConfig.CustomInstructionsFile).Msg("loaded custom instructions")
	}

	allowedTables := params.QueryConfig.AllowedTableList()
	if len(allowedTables) == 0 {
		params.Logger.Info().Msg("allowed tables: no app-level table filter (all accessible tables allowed)")
	} else {
		params.Logger.Info().Strs("tables", allowedTables).Msg("allowed tables: restricting to allowlist")
	}

	return &Service{
		pool:               params.Pool,
		schema:             params.DatabaseConfig.Schema,
		allowedTables:      allowedTables,
		timeoutSeconds:     params.QueryConfig.TimeoutSeconds,
		maxRows:            params.QueryConfig.MaxRows,
		logQueries:         params.QueryConfig.LogQueries,
		customInstructions: customInstructions,
		metrics:            params.Metrics,
		logger:             params.Logger,
	}, nil
}

// loadCustomInstructions fails startup when a configured file cannot be read, so a mounting
// mistake is noticed immediately rather than silently dropping the schema notes.
func loadCustomInstructions(path string) (string, error) {
	if path == "" {
		return "", nil
	}

	content, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("failed to read query.customInstructionsFile %q: %w", path, err)
	}

	return strings.TrimSpace(string(content)), nil
}

func (s *Service) Guidelines() string {
	guidelines := fmt.Sprintf(guidelinesTemplate, s.maxRows, s.timeoutSeconds)
	if s.customInstructions == "" {
		return guidelines
	}

	return guidelines + "\nSCHEMA NOTES:\n" + s.customInstructions + "\n"
}

func (s *Service) ListTables(ctx context.Context) ([]TableInfo, error) {
	rows, err := s.pool.Query(ctx, listTablesSQL, s.schema)
	if err != nil {
		return nil, err
	}

	tables, err := pgx.CollectRows(rows, pgx.RowToStructByName[TableInfo])
	if err != nil {
		return nil, err
	}

	if len(s.allowedTables) > 0 {
		tables = slices.DeleteFunc(tables, func(table TableInfo) bool {
			return !slices.Contains(s.allowedTables, table.TableName)
		})
	}

	if tables == nil {
		tables = []TableInfo{}
	}

	return tables, nil
}

func (s *Service) DescribeTable(ctx context.Context, tableName string) (*TableDescription, error) {
	if err := s.validateTableAccess(ctx, tableName); err != nil {
		return nil, err
	}

	var tableComment *string

	err := s.pool.QueryRow(ctx, tableCommentSQL, tableName, s.schema).Scan(&tableComment)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	rows, err := s.pool.Query(ctx, describeTableSQL, s.schema, tableName)
	if err != nil {
		return nil, err
	}

	columns, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ColumnInfo, error) {
		var column ColumnInfo
		err := row.Scan(&column.ColumnName, &column.DataType, &column.IsNullable,
			&column.CharacterMaximumLength, &column.NumericPrecision, &column.ColumnDefault, &column.ColumnComment)

		return column, err
	})
	if err != nil {
		return nil, err
	}

	if columns == nil {
		columns = []ColumnInfo{}
	} else {
		// Counted only for tables that exist, so arbitrary names cannot grow the label set.
		client := clientContext.FromContext(ctx)
		s.metrics.DescribeTableCalls.WithLabelValues(client.Name, tableName).Inc()
	}

	return &TableDescription{TableComment: tableComment, Columns: columns}, nil
}

func (s *Service) Query(ctx context.Context, sql string) (*QueryResult, error) {
	if err := s.validateSQL(ctx, sql); err != nil {
		return nil, err
	}

	client := clientContext.FromContext(ctx)
	sqlHash := shortSQLHash(sql)

	if s.logQueries {
		s.logger.Info().
			Str("client", client.Name).
			Str("query_hash", sqlHash).
			Str("query_summary", summarizeSQLForLog(sql)).
			Msg("query_database")
	}

	start := time.Now()

	rows, err := s.executeReadOnly(ctx, sql)
	if err != nil {
		return nil, err
	}

	queryTime := time.Since(start)

	result := &QueryResult{
		QueryTimeMs: queryTime.Milliseconds(),
		QueryMetadata: QueryMetadata{
			SQLHash:        sqlHash,
			TimeoutSeconds: s.timeoutSeconds,
			MaxRows:        s.maxRows,
		},
	}

	if len(rows) > s.maxRows {
		rows = rows[:s.maxRows]
		result.Truncated = true
		result.TruncationMessage = fmt.Sprintf("Results limited to %d rows. Use WHERE clauses, LIMIT, "+
			"or aggregate functions to narrow the query.", s.maxRows)
	}

	result.Rows = rows
	result.RowCount = len(rows)
	s.metrics.QueryRows.WithLabelValues(client.Name).Observe(float64(len(rows)))

	return result, nil
}

func (s *Service) FirstAccessibleTable(ctx context.Context) (string, bool) {
	if len(s.allowedTables) > 0 {
		return s.allowedTables[0], true
	}

	var tableName string
	if err := s.pool.QueryRow(ctx, firstAccessibleTableSQL, s.schema).Scan(&tableName); err != nil {
		return "", false
	}

	return tableName, true
}

func (s *Service) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

// executeReadOnly runs sql inside a READ ONLY transaction that is always rolled back.
//
// The statement is wrapped in a server-side cursor and at most maxRows+1 rows are fetched, so the
// server stops producing rows at the limit (the extra row only detects truncation). DECLARE is
// sent over the extended protocol, which rejects multiple statements, and PostgreSQL only accepts
// SELECT/VALUES (without data-modifying CTEs) as a cursor query. statement_timeout is enforced by
// the server; the client-side deadline is a slightly longer backstop for a stalled connection.
func (s *Service) executeReadOnly(ctx context.Context, sql string) ([]Row, error) {
	queryCtx, cancel := context.WithTimeout(ctx, time.Duration(s.timeoutSeconds)*time.Second+clientTimeoutGrace)
	defer cancel()

	conn, err := s.pool.Acquire(queryCtx)
	if err != nil {
		return nil, s.connectionError(ctx, err)
	}
	defer conn.Release()

	tx, err := conn.BeginTx(queryCtx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, s.connectionError(ctx, err)
	}

	defer func() {
		// Rollback runs even after cancellation; a broken connection is discarded by the pool.
		rollbackCtx, rollbackCancel := context.WithTimeout(context.Background(), clientTimeoutGrace)
		defer rollbackCancel()

		_ = tx.Rollback(rollbackCtx)
	}()

	_, err = tx.Exec(queryCtx, "SELECT set_config('statement_timeout', $1, true)", strconv.Itoa(s.timeoutSeconds)+"s")
	if err != nil {
		return nil, s.connectionError(ctx, err)
	}

	s.logger.Debug().Str("preview", preview(sql, 100)).Msg("executing query")

	_, err = tx.Conn().PgConn().ExecParams(queryCtx, "DECLARE "+cursorName+" NO SCROLL CURSOR FOR "+sql,
		nil, nil, nil, nil).Close()
	if err != nil {
		return nil, s.queryError(ctx, err)
	}

	fetchSQL := fmt.Sprintf("FETCH FORWARD %d FROM %s", s.maxRows+1, cursorName)

	rows, err := tx.Query(queryCtx, fetchSQL, pgx.QueryExecModeSimpleProtocol)
	if err != nil {
		return nil, s.queryError(ctx, err)
	}
	defer rows.Close()

	fields := rows.FieldDescriptions()

	var result []Row

	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return nil, s.queryError(ctx, err)
		}

		result = append(result, newRow(fields, values, rows.RawValues()))
	}

	if err := rows.Err(); err != nil {
		return nil, s.queryError(ctx, err)
	}

	if result == nil {
		result = []Row{}
	}

	s.logger.Debug().Int("rows", len(result)).Msg("query returned")

	return result, nil
}

func (s *Service) connectionError(ctx context.Context, err error) error {
	s.logger.Error().Err(err).Str("client", clientContext.FromContext(ctx).Name).Msg("database connection failed")

	return fmt.Errorf("database connection failed: %w", err)
}

func (s *Service) queryError(ctx context.Context, err error) error {
	s.logger.Error().Err(err).Str("client", clientContext.FromContext(ctx).Name).Msg("query execution failed")

	return fmt.Errorf("query execution failed: %w - verify column names with describe_table "+
		"or table names with list_tables", err)
}

func (s *Service) validateTableAccess(ctx context.Context, tableName string) error {
	if len(s.allowedTables) == 0 || slices.Contains(s.allowedTables, tableName) {
		return nil
	}

	client := clientContext.FromContext(ctx)
	s.logger.Warn().Str("client", client.Name).Str("table", tableName).Msg("blocked access to table")
	s.metrics.ToolRejected.WithLabelValues(client.Name, toolDescribeTable, reasonTableNotListed).Inc()

	return &ValidationError{message: fmt.Sprintf("Table '%s' is not in the allowed list.", tableName)}
}

// validateSQL is the first write barrier: only statements starting with SELECT or WITH get through.
func (s *Service) validateSQL(ctx context.Context, sql string) error {
	stripped := strings.TrimSpace(sql)
	normalized := strings.ToUpper(whitespace.ReplaceAllString(stripped, " "))

	if strings.HasPrefix(normalized, "SELECT") || strings.HasPrefix(normalized, "WITH") {
		return nil
	}

	statementPreview := preview(stripped, rejectedSQLPreview)
	client := clientContext.FromContext(ctx)
	s.logger.Warn().Str("client", client.Name).Str("preview", statementPreview).Msg("rejected non-SELECT")
	s.metrics.ToolRejected.WithLabelValues(client.Name, toolQuery, reasonNonSelect).Inc()

	return &ValidationError{message: "Only SELECT queries are permitted. Got: " + statementPreview}
}

// summarizeSQLForLog masks literals and numbers so logged queries do not leak filter values.
func summarizeSQLForLog(sql string) string {
	sanitized := sqlStringLiteral.ReplaceAllString(sql, "'?'")
	sanitized = sqlNumber.ReplaceAllString(sanitized, "?")
	sanitized = strings.TrimSpace(whitespace.ReplaceAllString(sanitized, " "))

	if runes := []rune(sanitized); len(runes) > maxLoggedSQLLength {
		return string(runes[:maxLoggedSQLLength]) + "..."
	}

	return sanitized
}

func shortSQLHash(sql string) string {
	sum := sha256.Sum256([]byte(sql))

	return hex.EncodeToString(sum[:6])
}

func preview(value string, length int) string {
	value = strings.TrimSpace(value)
	if runes := []rune(value); len(runes) > length {
		return string(runes[:length])
	}

	return value
}
