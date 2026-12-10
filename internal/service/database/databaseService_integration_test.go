package database_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/rs/zerolog"
	"go.uber.org/fx/fxtest"

	. "github.com/smartystreets/goconvey/convey"

	postgres_client "github.com/greencoda/mcp-postgres/internal/client/postgres"
	app_config "github.com/greencoda/mcp-postgres/internal/config/app"
	database_config "github.com/greencoda/mcp-postgres/internal/config/database"
	query_config "github.com/greencoda/mcp-postgres/internal/config/query"
	database_service "github.com/greencoda/mcp-postgres/internal/service/database"
	"github.com/greencoda/mcp-postgres/internal/testutil"
)

// testDatabaseURLEnv names a disposable database the integration tests may drop and recreate
// tables in, e.g. postgres://admin:admin@127.0.0.1:55432/mcp_test.
const testDatabaseURLEnv = "MCP_TEST_DATABASE_URL"

// schema is a small fixture plus a table of types.
const schema = `
DROP VIEW IF EXISTS test_view;
DROP TABLE IF EXISTS test_table, type_table;
DROP SEQUENCE IF EXISTS test_seq;
CREATE SEQUENCE test_seq;

CREATE TABLE test_table (
    id   INTEGER PRIMARY KEY,
    name TEXT NOT NULL
);
COMMENT ON TABLE test_table IS 'Test table containing sample user records';
COMMENT ON COLUMN test_table.id IS 'User id';
COMMENT ON COLUMN test_table.name IS 'User name';

INSERT INTO test_table VALUES (1, 'Alice');
INSERT INTO test_table VALUES (2, 'Bob');

CREATE VIEW test_view AS
SELECT id, name FROM test_table WHERE id = 1;

CREATE TABLE type_table (
    b    BOOLEAN,
    i8   BIGINT,
    n    NUMERIC(10,2),
    f8   DOUBLE PRECISION,
    d    DATE,
    ts   TIMESTAMP,
    tstz TIMESTAMPTZ,
    u    UUID,
    j    JSONB,
    arr  INTEGER[],
    iv   INTERVAL
);
INSERT INTO type_table VALUES (
    true, 9007199254740993, 12.50, 'NaN', '2026-01-02', '2026-01-02 03:04:05.123',
    '2026-01-02 03:04:05+00', 'a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11', '{"k": [1, "v"]}', '{1,2}', '1 day'
);
`

func newService(t *testing.T, databaseURL string, queryConfig *query_config.Config) database_service.IService {
	lifecycle := fxtest.NewLifecycle(t)

	pool, err := postgres_client.NewPool(postgres_client.PoolParams{
		Lifecycle: lifecycle,
		AppConfig: &app_config.Config{Name: "mcp-postgres-test"},
		DatabaseConfig: &database_config.Config{
			URL:               databaseURL,
			MaxConns:          4,
			MinConns:          0,
			ConnectTimeout:    5 * time.Second,
			MaxConnLifetime:   time.Minute,
			MaxConnIdleTime:   time.Minute,
			HealthCheckPeriod: time.Minute,
		},
		Logger: zerolog.Nop(),
	})
	if err != nil {
		t.Fatal(err)
	}

	lifecycle.RequireStart()
	t.Cleanup(lifecycle.RequireStop)

	service, err := database_service.NewService(database_service.ServiceParams{
		Pool:           pool,
		DatabaseConfig: &database_config.Config{Schema: "public"},
		QueryConfig:    queryConfig,
		Metrics:        testutil.NewMetrics(),
		Logger:         zerolog.Nop(),
	})
	if err != nil {
		t.Fatal(err)
	}

	return service
}

func Test_Integration(t *testing.T) {
	databaseURL := os.Getenv(testDatabaseURLEnv)
	if databaseURL == "" {
		t.Skip(testDatabaseURLEnv + " is not set")
	}

	connString, _, err := postgres_client.ToConnString(databaseURL)
	if err != nil {
		t.Fatal(err)
	}

	setupConn, err := pgx.Connect(context.Background(), connString)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setupConn.Exec(context.Background(), schema); err != nil {
		t.Fatal(err)
	}
	_ = setupConn.Close(context.Background())

	queryConfig := &query_config.Config{TimeoutSeconds: 2, MaxRows: 1000, AllowedTables: "*"}

	Convey("Given the database service on a real PostgreSQL", t, func() {
		ctx := context.Background()
		service := newService(t, databaseURL, queryConfig)

		Convey("Ping succeeds", func() {
			So(service.Ping(ctx), ShouldBeNil)
		})

		Convey("list_tables includes tables and views", func() {
			tables, err := service.ListTables(ctx)
			So(err, ShouldBeNil)

			byName := map[string]database_service.TableInfo{}
			for _, table := range tables {
				byName[table.TableName] = table
			}
			So(byName["test_table"].TableType, ShouldEqual, "BASE TABLE")
			So(byName["test_table"].ColumnCount, ShouldEqual, 2)
			So(byName["test_view"].TableType, ShouldEqual, "VIEW")
		})

		Convey("describe_table returns table and column comments", func() {
			description, err := service.DescribeTable(ctx, "test_table")
			So(err, ShouldBeNil)
			So(*description.TableComment, ShouldEqual, "Test table containing sample user records")
			So(description.Columns, ShouldHaveLength, 2)
			So(description.Columns[0].ColumnName, ShouldEqual, "id")
			So(*description.Columns[0].ColumnComment, ShouldEqual, "User id")
			So(description.Columns[1].IsNullable, ShouldEqual, "NO")
		})

		Convey("a SELECT returns ordered rows and metadata", func() {
			result, err := service.Query(ctx, "SELECT name, id FROM test_table ORDER BY id;")
			So(err, ShouldBeNil)
			So(result.RowCount, ShouldEqual, 2)
			So(result.Truncated, ShouldBeFalse)
			So(result.QueryMetadata.MaxRows, ShouldEqual, 1000)

			encoded, err := json.Marshal(result.Rows[0])
			So(err, ShouldBeNil)
			So(string(encoded), ShouldEqual, `{"name":"Alice","id":1}`)
		})

		Convey("a WITH query is accepted", func() {
			result, err := service.Query(ctx, "WITH t AS (SELECT 1 AS x) SELECT x FROM t")
			So(err, ShouldBeNil)
			So(result.RowCount, ShouldEqual, 1)
		})

		Convey("values serialize to JSON-friendly forms", func() {
			result, err := service.Query(ctx, "SELECT * FROM type_table")
			So(err, ShouldBeNil)

			encoded, err := json.Marshal(result.Rows[0])
			So(err, ShouldBeNil)
			So(string(encoded), ShouldEqual, `{"b":true,"i8":9007199254740993,"n":12.50,"f8":"NaN",`+
				`"d":"2026-01-02","ts":"2026-01-02T03:04:05.123","tstz":"2026-01-02T03:04:05Z",`+
				`"u":"a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11","j":{"k":[1,"v"]},"arr":[1,2],"iv":"1 day"}`)
		})

		Convey("results beyond max_rows are truncated", func() {
			small := newService(t, databaseURL, &query_config.Config{TimeoutSeconds: 2, MaxRows: 5, AllowedTables: "*"})

			result, err := small.Query(ctx, "SELECT g FROM generate_series(1, 100) g")
			So(err, ShouldBeNil)
			So(result.RowCount, ShouldEqual, 5)
			So(result.Truncated, ShouldBeTrue)
			So(result.TruncationMessage, ShouldNotBeEmpty)
		})

		Convey("a query over the timeout is cancelled by statement_timeout", func() {
			start := time.Now()
			_, err := service.Query(ctx, "SELECT pg_sleep(10)")
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "statement timeout")
			So(time.Since(start), ShouldBeLessThan, 6*time.Second)
		})

		Convey("writes are rejected by every layer", func() {
			var validationErr *database_service.ValidationError

			_, err := service.Query(ctx, "DELETE FROM test_table")
			So(errors.As(err, &validationErr), ShouldBeTrue)

			// Passes prefix validation; the extended protocol refuses multiple statements.
			_, err = service.Query(ctx, "SELECT 1; DELETE FROM test_table")
			So(err, ShouldNotBeNil)
			So(errors.As(err, &validationErr), ShouldBeFalse)

			// Passes prefix validation; PostgreSQL refuses data-modifying CTEs in a cursor.
			_, err = service.Query(ctx, "WITH d AS (DELETE FROM test_table RETURNING *) SELECT * FROM d")
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "data-modifying")

			// Passes prefix validation and the cursor; the READ ONLY transaction refuses the write.
			_, err = service.Query(ctx, "SELECT nextval('test_seq')")
			So(err, ShouldNotBeNil)
			So(strings.ToLower(err.Error()), ShouldContainSubstring, "read-only transaction")

			result, err := service.Query(ctx, "SELECT count(*) AS n FROM test_table")
			So(err, ShouldBeNil)
			n, _ := result.Rows[0].Get("n")
			So(n, ShouldEqual, 2)
		})

		Convey("a failed query leaves the pool usable", func() {
			_, err := service.Query(ctx, "SELECT no_such_column FROM test_table")
			So(err.Error(), ShouldContainSubstring, "verify column names with describe_table")

			_, err = service.Query(ctx, "SELECT 1")
			So(err, ShouldBeNil)
		})

		Convey("the allowlist restricts describe_table", func() {
			restricted := newService(t, databaseURL, &query_config.Config{TimeoutSeconds: 2, MaxRows: 10, AllowedTables: "test_view"})

			_, err := restricted.DescribeTable(ctx, "test_table")
			var validationErr *database_service.ValidationError
			So(errors.As(err, &validationErr), ShouldBeTrue)

			tables, err := restricted.ListTables(ctx)
			So(err, ShouldBeNil)
			So(tables, ShouldHaveLength, 1)

			table, ok := restricted.FirstAccessibleTable(ctx)
			So(ok, ShouldBeTrue)
			So(table, ShouldEqual, "test_view")
		})
	})
}
