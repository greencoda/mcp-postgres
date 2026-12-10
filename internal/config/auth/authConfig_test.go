package auth_test

import (
	"os"
	"path/filepath"
	"testing"

	config_util "github.com/greencoda/pkg/util/config"

	. "github.com/smartystreets/goconvey/convey"

	auth_config "github.com/greencoda/mcp-postgres/internal/config/auth"
	config_loader "github.com/greencoda/mcp-postgres/internal/config/loader"
)

func loadAuthConfigYAML(t *testing.T, authYAML string) (*auth_config.Config, error) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("auth:\n"+authYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	configSet, err := config_loader.LoadConfigYAML(config_util.ConfigFilename(path))
	if err != nil {
		t.Fatal(err)
	}

	return auth_config.NewConfig(configSet)
}

func loadAuthConfig(t *testing.T, claims string) (*auth_config.Config, error) {
	t.Helper()

	t.Setenv("MCP_JWT_CLIENT_ID_CLAIMS", claims)

	return loadAuthConfigYAML(t, `
  clients:
    tool: {clientSecret: "secret-tool"}
  jwtClientIDClaims: "${MCP_JWT_CLIENT_ID_CLAIMS:user.email,user._id}"
`)
}

func Test_Clients(t *testing.T) {
	Convey("Given clients configured in YAML", t, func() {
		t.Setenv("MCP_TEST_SECRET", "from-env")

		cfg, err := loadAuthConfigYAML(t, `
  clients:
    alice:
      clientID: "alice@example.com"
      clientSecret: "${MCP_TEST_SECRET}"
      redirectURI: "https://claude.ai/"
    tool:
      clientSecret: "secret-tool"
`)

		So(err, ShouldBeNil)

		Convey("All fields are decoded, and secrets can come from the environment", func() {
			So(cfg.ClientsByName(), ShouldResemble, map[string]auth_config.Client{
				"alice": {ClientID: "alice@example.com", ClientSecret: "from-env", RedirectURI: "https://claude.ai/"},
				"tool":  {ClientSecret: "secret-tool"},
			})
		})
	})

	Convey("Given a client without a secret", t, func() {
		_, err := loadAuthConfigYAML(t, `
  clients:
    alice: {clientID: "alice@example.com"}
`)

		Convey("Loading fails", func() {
			So(err, ShouldNotBeNil)
		})
	})

	Convey("Given a client whose secret expands to nothing", t, func() {
		_, err := loadAuthConfigYAML(t, `
  clients:
    alice: {clientID: "alice@example.com", clientSecret: "${MCP_TEST_UNSET_SECRET}"}
`)

		Convey("Loading fails", func() {
			So(err, ShouldNotBeNil)
		})
	})

	Convey("Given no clients and no JWKS endpoint", t, func() {
		_, err := loadAuthConfigYAML(t, `
  jwtClientIDClaims: "user.email"
`)

		Convey("Loading fails, since nobody could authenticate", func() {
			So(err, ShouldNotBeNil)
		})
	})

	Convey("Given no clients but a JWKS endpoint", t, func() {
		cfg, err := loadAuthConfigYAML(t, `
  jwksURI: "https://gateway.example/.well-known/jwks.json"
`)

		Convey("Loading succeeds", func() {
			So(err, ShouldBeNil)
			So(cfg.ClientsByName(), ShouldBeEmpty)
		})
	})
}

func Test_ClientIDClaimPaths(t *testing.T) {
	Convey("Given the JWT client identity claim setting", t, func() {
		Convey("When it is unset, the default paths apply in order", func() {
			cfg, err := loadAuthConfig(t, "")

			So(err, ShouldBeNil)
			So(cfg.ClientIDClaimPaths(), ShouldResemble, []string{"user.email", "user._id"})
		})

		Convey("When it lists paths, they keep their order and whitespace is trimmed", func() {
			cfg, err := loadAuthConfig(t, " ext.login , user._id ")

			So(err, ShouldBeNil)
			So(cfg.ClientIDClaimPaths(), ShouldResemble, []string{"ext.login", "user._id"})
		})

		Convey("When a path is malformed, loading fails", func() {
			_, err := loadAuthConfig(t, "user..email")

			So(err, ShouldNotBeNil)
		})

		Convey("When it lists no paths, loading fails", func() {
			_, err := loadAuthConfig(t, " , ")

			So(err, ShouldNotBeNil)
		})
	})
}
