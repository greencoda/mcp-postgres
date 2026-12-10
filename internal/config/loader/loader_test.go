package loader_test

import (
	"os"
	"path/filepath"
	"testing"

	config_util "github.com/greencoda/pkg/util/config"

	. "github.com/smartystreets/goconvey/convey"

	config_loader "github.com/greencoda/mcp-postgres/internal/config/loader"
	query_config "github.com/greencoda/mcp-postgres/internal/config/query"
)

func Test_ExpandString(t *testing.T) {
	Convey("Given environment variable references", t, func() {
		t.Setenv("MCP_TEST_SET", "value")
		t.Setenv("MCP_TEST_EMPTY", "")

		Convey("A set variable is substituted", func() {
			So(config_loader.ExpandString("${MCP_TEST_SET}"), ShouldEqual, "value")
		})

		Convey("An unset variable uses its default", func() {
			So(config_loader.ExpandString("${MCP_TEST_UNSET:fallback}"), ShouldEqual, "fallback")
		})

		Convey("An unset variable without default becomes empty", func() {
			So(config_loader.ExpandString("${MCP_TEST_UNSET}"), ShouldEqual, "")
		})

		Convey("A variable set to empty keeps the empty value instead of the default", func() {
			So(config_loader.ExpandString("${MCP_TEST_EMPTY:fallback}"), ShouldEqual, "")
		})

		Convey("References are substituted inside larger strings", func() {
			So(config_loader.ExpandString("${MCP_TEST_UNSET:3600}s"), ShouldEqual, "3600s")
		})
	})
}

func Test_LoadConfigYAML(t *testing.T) {
	Convey("Given a YAML config referencing the environment", t, func() {
		t.Setenv("MCP_QUERY_TIMEOUT_SECONDS", "120")
		t.Setenv("MCP_ALLOWED_TABLES", `a, b ,"quoted": #c`)

		path := filepath.Join(t.TempDir(), "config.yaml")
		So(os.WriteFile(path, []byte(`
query:
  timeoutSeconds: "${MCP_QUERY_TIMEOUT_SECONDS:50}"
  maxRows: "${MCP_MAX_ROWS:1000}"
  logQueries: "${MCP_LOG_QUERIES:true}"
  allowedTables: "${MCP_ALLOWED_TABLES:*}"
`), 0o600), ShouldBeNil)

		configSet, err := config_loader.LoadConfigYAML(config_util.ConfigFilename(path))
		So(err, ShouldBeNil)

		cfg, err := query_config.NewConfig(configSet)
		So(err, ShouldBeNil)

		Convey("Expanded strings decode into typed fields", func() {
			So(cfg.TimeoutSeconds, ShouldEqual, 120)
			So(cfg.MaxRows, ShouldEqual, 1000)
			So(cfg.LogQueries, ShouldBeTrue)
		})

		Convey("Values with YAML-significant characters are taken literally", func() {
			So(cfg.AllowedTableList(), ShouldResemble, []string{"a", "b", `"quoted": #c`})
		})
	})

	Convey("Given a missing config file", t, func() {
		_, err := config_loader.LoadConfigYAML("does-not-exist.yaml")

		So(err, ShouldNotBeNil)
	})
}
