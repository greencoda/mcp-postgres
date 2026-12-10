package database

// guidelinesTemplate is returned by query_guidelines; %d placeholders are the row limit and the
// timeout in seconds.
const guidelinesTemplate = `PostgreSQL MCP Server — Query Guidelines

RECOMMENDED WORKFLOW:
  1. query_guidelines  — read constraints and response format (this tool)
  2. list_tables       — discover accessible tables and views
  3. describe_table    — inspect column names, types, nullability, and table/column comments
  4. query_database    — run a SELECT statement

QUERY CONSTRAINTS:
  • Only SELECT statements are permitted (no INSERT, UPDATE, DELETE, TRUNCATE)
  • WITH (CTE) clauses are supported
  • Row limit   : %d rows per query
  • Timeout     : %d seconds

RESPONSE FORMAT (query_database tool):
  Normal   : {"rows": [...], "row_count": N, "query_time_ms": N,
              "query_metadata": {"sql_hash": "...", "timeout_seconds": N, "max_rows": N}}
  Truncated: {"rows": [...], "row_count": N, "query_time_ms": N,
              "truncated": true, "truncation_message": "...",
              "query_metadata": {"sql_hash": "...", "timeout_seconds": N, "max_rows": N}}
  When truncated, refine with WHERE clauses, LIMIT, or aggregate functions.

TIME-BASED QUERIES:
  • To anchor relative date filters, first run:
      SELECT NOW(), current_setting('TIMEZONE')
  • Example filter: WHERE created_at > NOW() - INTERVAL '7 days'
  • describe_table shows column types — look for timestamp/timestamptz columns

BEST PRACTICES:
  • Use WHERE and LIMIT to narrow results; avoid SELECT * on large tables
  • Use aggregate functions (COUNT, SUM, AVG, MIN, MAX) for summary data
  • Use GROUP BY for breakdowns; ORDER BY for deterministic results
  • list_tables includes the first 5 column names per table as sample_columns
  • describe_table includes table_comment and column_comment when documented
  • Call describe_table for full column metadata before writing complex queries
`
