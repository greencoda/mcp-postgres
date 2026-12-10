package postgres_test

import (
	"testing"
	"time"

	"github.com/rs/zerolog"
	"go.uber.org/fx/fxtest"

	. "github.com/smartystreets/goconvey/convey"

	postgres_client "github.com/greencoda/mcp-postgres/internal/client/postgres"
	app_config "github.com/greencoda/mcp-postgres/internal/config/app"
	database_config "github.com/greencoda/mcp-postgres/internal/config/database"
)

func Test_ToConnString(t *testing.T) {
	Convey("Given a libpq URL", t, func() {
		connString, dropped, err := postgres_client.ToConnString("postgres://host:5432/db?sslmode=require")

		Convey("It is returned unchanged", func() {
			So(err, ShouldBeNil)
			So(connString, ShouldEqual, "postgres://host:5432/db?sslmode=require")
			So(dropped, ShouldBeEmpty)
		})
	})

	Convey("Given a JDBC URL", t, func() {
		connString, dropped, err := postgres_client.ToConnString(
			"jdbc:postgresql://host:5432/db?sslmode=require&currentSchema=app&ApplicationName=x&prepareThreshold=0")

		Convey("It is converted to a libpq URL with translated parameters", func() {
			So(err, ShouldBeNil)
			So(connString, ShouldEqual, "postgresql://host:5432/db?application_name=x&search_path=app&sslmode=require")
		})

		Convey("JDBC-only parameters are reported as dropped", func() {
			So(dropped, ShouldResemble, []string{"prepareThreshold"})
		})
	})

	Convey("Given a JDBC URL with ssl=true", t, func() {
		connString, _, err := postgres_client.ToConnString("jdbc:postgresql://host/db?ssl=true")

		Convey("It maps to sslmode=require", func() {
			So(err, ShouldBeNil)
			So(connString, ShouldEqual, "postgresql://host/db?sslmode=require")
		})
	})
}

func Test_NewPool_ConnectTimeout(t *testing.T) {
	Convey("Given database.connectTimeout of 10s", t, func() {
		build := func(url string) time.Duration {
			pool, err := postgres_client.NewPool(postgres_client.PoolParams{
				Lifecycle:      fxtest.NewLifecycle(t),
				AppConfig:      &app_config.Config{Name: "test"},
				DatabaseConfig: &database_config.Config{URL: url, ConnectTimeout: 10 * time.Second, MaxConns: 1},
				Logger:         zerolog.Nop(),
			})
			So(err, ShouldBeNil)
			defer pool.Close()

			return pool.Config().ConnConfig.ConnectTimeout
		}

		Convey("it applies when the URL has no connect_timeout", func() {
			So(build("postgres://127.0.0.1:1/db"), ShouldEqual, 10*time.Second)
		})

		Convey("a JDBC connectTimeout in the URL wins", func() {
			So(build("jdbc:postgresql://127.0.0.1:1/db?connectTimeout=3"), ShouldEqual, 3*time.Second)
		})
	})
}
