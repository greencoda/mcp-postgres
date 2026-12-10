package apiKey_test

import (
	"sync"
	"testing"

	. "github.com/smartystreets/goconvey/convey"

	auth_config "github.com/greencoda/mcp-postgres/internal/config/auth"
	apiKey_service "github.com/greencoda/mcp-postgres/internal/service/apiKey"
)

func Test_Registry(t *testing.T) {
	Convey("Given a registry built from configured clients", t, func() {
		registry := apiKey_service.NewRegistryFromClients(map[string]auth_config.Client{
			"alice": {ClientID: "alice@example.com", ClientSecret: "secret-a", RedirectURI: "https://claude.ai/"},
			"bob":   {ClientID: "bob@example.com", ClientSecret: "secret-b"},
			"noid":  {ClientSecret: "secret-c"},
		})

		Convey("Authenticate matches each client's secret", func() {
			entry, ok := registry.Authenticate([]byte("secret-a"))
			So(ok, ShouldBeTrue)
			So(entry, ShouldResemble, apiKey_service.Entry{Name: "alice", ClientID: "alice@example.com"})

			entry, ok = registry.Authenticate([]byte("secret-c"))
			So(ok, ShouldBeTrue)
			So(entry.Name, ShouldEqual, "noid")
		})

		Convey("Authenticate rejects wrong and empty keys", func() {
			_, ok := registry.Authenticate([]byte("wrong"))
			So(ok, ShouldBeFalse)

			_, ok = registry.Authenticate(nil)
			So(ok, ShouldBeFalse)
		})

		Convey("OAuth clients are indexed by clientID, except blank ones", func() {
			entry, ok := registry.LookupOAuthClient("bob@example.com")
			So(ok, ShouldBeTrue)
			So(entry.Name, ShouldEqual, "bob")

			_, ok = registry.LookupOAuthClient("")
			So(ok, ShouldBeFalse)

			_, ok = registry.LookupOAuthClient("unknown@example.com")
			So(ok, ShouldBeFalse)
		})

		Convey("ValidateOAuthClient requires the matching secret", func() {
			_, ok := registry.ValidateOAuthClient("alice@example.com", "secret-a")
			So(ok, ShouldBeTrue)

			_, ok = registry.ValidateOAuthClient("alice@example.com", "secret-b")
			So(ok, ShouldBeFalse)

			_, ok = registry.ValidateOAuthClient("alice@example.com", "")
			So(ok, ShouldBeFalse)

			_, ok = registry.ValidateOAuthClient("unknown@example.com", "secret-a")
			So(ok, ShouldBeFalse)
		})

		Convey("Redirect URIs are checked against a registered prefix only", func() {
			So(registry.IsRedirectURIAllowed("alice@example.com", "https://claude.ai/api/callback"), ShouldBeTrue)
			So(registry.IsRedirectURIAllowed("alice@example.com", "https://evil.example/"), ShouldBeFalse)
			So(registry.IsRedirectURIAllowed("bob@example.com", "https://anything.example/"), ShouldBeTrue)
			So(registry.IsRedirectURIAllowed("unknown@example.com", "https://anything.example/"), ShouldBeTrue)
		})

		Convey("Concurrent authentication is safe", func() {
			var wg sync.WaitGroup

			for range 8 {
				wg.Go(func() {
					for range 200 {
						registry.Authenticate([]byte("secret-b"))
					}
				})
			}

			wg.Wait()
		})
	})
}
