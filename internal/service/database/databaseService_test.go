package database

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/rs/zerolog"

	. "github.com/smartystreets/goconvey/convey"

	"github.com/greencoda/mcp-postgres/internal/clientContext"
	metrics_instrumentation "github.com/greencoda/mcp-postgres/internal/instrumentation/metrics"
)

func newUnitService(allowedTables []string) *Service {
	return &Service{
		allowedTables:  allowedTables,
		timeoutSeconds: 50,
		maxRows:        1000,
		metrics:        metrics_instrumentation.NewMetricsWithRegisterer(prometheus.NewRegistry(), "test"),
		logger:         zerolog.Nop(),
	}
}

func Test_validateSQL(t *testing.T) {
	Convey("Given the SQL validator", t, func() {
		service := newUnitService(nil)
		ctx := clientContext.NewContext(context.Background(), clientContext.Client{Name: "alice"})

		Convey("SELECT and WITH statements are accepted regardless of case and leading whitespace", func() {
			for _, sql := range []string{"SELECT 1", "  select * from t", "\n\tWith x AS (SELECT 1) SELECT * FROM x"} {
				So(service.validateSQL(ctx, sql), ShouldBeNil)
			}
		})

		Convey("Other statements are rejected as validation errors", func() {
			for _, sql := range []string{"DELETE FROM t", "INSERT INTO t VALUES (1)", "UPDATE t SET a = 1", "TRUNCATE t", ""} {
				err := service.validateSQL(ctx, sql)

				var validationErr *ValidationError
				So(errors.As(err, &validationErr), ShouldBeTrue)
				So(err.Error(), ShouldStartWith, "Only SELECT queries are permitted. Got: ")
			}

			So(testutil.ToFloat64(service.metrics.ToolRejected.WithLabelValues("alice", "query", "non_select")), ShouldEqual, 5)
		})
	})
}

func Test_validateTableAccess(t *testing.T) {
	Convey("Given an allowlist", t, func() {
		service := newUnitService([]string{"accounts"})

		Convey("Listed tables are allowed and others rejected", func() {
			So(service.validateTableAccess(context.Background(), "accounts"), ShouldBeNil)

			err := service.validateTableAccess(context.Background(), "secrets")
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldEqual, "Table 'secrets' is not in the allowed list.")
		})
	})

	Convey("Without an allowlist every table is allowed", t, func() {
		So(newUnitService(nil).validateTableAccess(context.Background(), "anything"), ShouldBeNil)
	})
}

func Test_Guidelines(t *testing.T) {
	Convey("Given the guidelines", t, func() {
		service := newUnitService(nil)

		Convey("Limits are filled in and there are no schema notes by default", func() {
			guidelines := service.Guidelines()
			So(guidelines, ShouldContainSubstring, "RECOMMENDED WORKFLOW")
			So(guidelines, ShouldContainSubstring, "Row limit   : 1000 rows per query")
			So(guidelines, ShouldContainSubstring, "Timeout     : 50 seconds")
			So(guidelines, ShouldNotContainSubstring, "SCHEMA NOTES:")
		})

		Convey("Custom instructions are appended as schema notes", func() {
			path := filepath.Join(t.TempDir(), "instructions.md")
			So(os.WriteFile(path, []byte("\n  Use the accounts view.  \n"), 0o600), ShouldBeNil)

			instructions, err := loadCustomInstructions(path)
			So(err, ShouldBeNil)

			service.customInstructions = instructions
			So(service.Guidelines(), ShouldEndWith, "\nSCHEMA NOTES:\nUse the accounts view.\n")
		})

		Convey("An unreadable instructions file fails", func() {
			_, err := loadCustomInstructions(filepath.Join(t.TempDir(), "missing.md"))
			So(err, ShouldNotBeNil)
		})
	})
}

func Test_logHelpers(t *testing.T) {
	Convey("Query summaries mask literals and numbers", t, func() {
		So(summarizeSQLForLog("SELECT *\n FROM users WHERE email = 'a@b.c' AND id = 42"),
			ShouldEqual, "SELECT * FROM users WHERE email = '?' AND id = ?")
	})

	Convey("SQL hashes are 12 hex characters", t, func() {
		So(shortSQLHash("SELECT 1"), ShouldHaveLength, 12)
		So(shortSQLHash("SELECT 1"), ShouldEqual, shortSQLHash("SELECT 1"))
	})
}
