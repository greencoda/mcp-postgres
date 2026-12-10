package oauth_test

import (
	"strings"
	"testing"
	"time"

	. "github.com/smartystreets/goconvey/convey"

	oauth_config "github.com/greencoda/mcp-postgres/internal/config/oauth"
	oauth_service "github.com/greencoda/mcp-postgres/internal/service/oauth"
)

var testConfig = &oauth_config.Config{
	CodeTTL:          5 * time.Minute,
	TokenTTL:         time.Hour,
	DynamicClientTTL: 24 * time.Hour,
}

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func newService(t *testing.T, secret string, c *clock) *oauth_service.Service {
	t.Helper()

	service, err := oauth_service.NewServiceWithClock([]byte(secret), testConfig, c.Now)
	if err != nil {
		t.Fatal(err)
	}

	return service
}

func Test_Service(t *testing.T) {
	Convey("Given two replicas sharing a secret", t, func() {
		c := &clock{now: time.Unix(1_800_000_000, 0)}
		replicaA := newService(t, strings.Repeat("s", 32), c)
		replicaB := newService(t, strings.Repeat("s", 32), c)

		Convey("A code issued by one replica is redeemed by the other", func() {
			code := replicaA.CreateCode("client-1", "challenge", "https://app/cb")

			authCode, ok := replicaB.ConsumeCode(code)
			So(ok, ShouldBeTrue)
			So(authCode.CodeChallenge, ShouldEqual, "challenge")
			So(authCode.RedirectURI, ShouldEqual, "https://app/cb")
			So(authCode.IssuedTo("client-1"), ShouldBeTrue)
			So(authCode.IssuedTo("client-2"), ShouldBeFalse)
		})

		Convey("A code is single-use on a replica", func() {
			code := replicaA.CreateCode("client-1", "challenge", "https://app/cb")

			_, ok := replicaA.ConsumeCode(code)
			So(ok, ShouldBeTrue)

			_, ok = replicaA.ConsumeCode(code)
			So(ok, ShouldBeFalse)
		})

		Convey("A code expires after its TTL", func() {
			code := replicaA.CreateCode("client-1", "challenge", "https://app/cb")
			c.now = c.now.Add(testConfig.CodeTTL + 2*time.Second)

			_, ok := replicaA.ConsumeCode(code)
			So(ok, ShouldBeFalse)
		})

		Convey("A token issued by one replica is accepted by the other until it expires", func() {
			token := replicaA.CreateToken("alice", "alice@example.com")
			So(oauth_service.LooksLikeToken(token), ShouldBeTrue)

			entry, ok := replicaB.LookupToken(token)
			So(ok, ShouldBeTrue)
			So(entry.ClientName, ShouldEqual, "alice")
			So(entry.ClientID, ShouldEqual, "alice@example.com")

			c.now = c.now.Add(testConfig.TokenTTL + 2*time.Second)

			_, ok = replicaB.LookupToken(token)
			So(ok, ShouldBeFalse)
		})

		Convey("Values cannot be used as a different type", func() {
			code := replicaA.CreateCode("client-1", "challenge", "https://app/cb")
			token := replicaA.CreateToken("alice", "alice@example.com")

			_, ok := replicaA.LookupToken("mcpt_" + strings.TrimPrefix(code, "mcpc_"))
			So(ok, ShouldBeFalse)

			_, ok = replicaA.ConsumeCode("mcpc_" + strings.TrimPrefix(token, "mcpt_"))
			So(ok, ShouldBeFalse)

			_, ok = replicaA.LookupClient("mcpd_" + strings.TrimPrefix(token, "mcpt_"))
			So(ok, ShouldBeFalse)
		})

		Convey("Tampered or garbage values are rejected", func() {
			token := replicaA.CreateToken("alice", "alice@example.com")
			tampered := token[:len(token)-2] + "AA"

			_, ok := replicaA.LookupToken(tampered)
			So(ok, ShouldBeFalse)

			for _, garbage := range []string{"", "mcpt_", "mcpt_!!!", "mcpt_AAAA", "not-a-token"} {
				_, ok = replicaA.LookupToken(garbage)
				So(ok, ShouldBeFalse)
			}
		})

		Convey("Dynamic clients carry their redirect URIs", func() {
			client, err := replicaA.RegisterClient([]string{"https://claude.ai/api/mcp/auth_callback"})
			So(err, ShouldBeNil)

			found, ok := replicaB.LookupClient(client.ClientID)
			So(ok, ShouldBeTrue)
			So(found.RedirectURIs, ShouldResemble, []string{"https://claude.ai/api/mcp/auth_callback"})

			So(replicaB.IsRedirectURIAllowed(client.ClientID, "https://claude.ai/api/mcp/auth_callback"), ShouldBeTrue)
			So(replicaB.IsRedirectURIAllowed(client.ClientID, "https://claude.ai/api/mcp/auth_callback/x"), ShouldBeFalse)
			So(replicaB.IsRedirectURIAllowed(client.ClientID, ""), ShouldBeFalse)
			So(replicaB.IsRedirectURIAllowed("unknown", "https://claude.ai/api/mcp/auth_callback"), ShouldBeFalse)

			c.now = c.now.Add(testConfig.DynamicClientTTL + 2*time.Second)

			_, ok = replicaB.LookupClient(client.ClientID)
			So(ok, ShouldBeFalse)
		})

		Convey("Oversized registrations are refused", func() {
			_, err := replicaA.RegisterClient(make([]string, oauth_service.MaxRedirectURIs+1))
			So(err, ShouldEqual, oauth_service.ErrRedirectURIsTooLarge)

			_, err = replicaA.RegisterClient([]string{"https://x/" + strings.Repeat("a", oauth_service.MaxRedirectURIsTotalLength)})
			So(err, ShouldEqual, oauth_service.ErrRedirectURIsTooLarge)
		})
	})

	Convey("Given replicas with different secrets", t, func() {
		c := &clock{now: time.Now()}
		replicaA := newService(t, strings.Repeat("a", 32), c)
		replicaB := newService(t, strings.Repeat("b", 32), c)

		Convey("Tokens from one are rejected by the other", func() {
			_, ok := replicaB.LookupToken(replicaA.CreateToken("alice", "alice@example.com"))
			So(ok, ShouldBeFalse)
		})
	})
}

func Test_DynamicClientLabel(t *testing.T) {
	Convey("The label is short and stable", t, func() {
		label := oauth_service.DynamicClientLabel("mcpd_some-long-client-id")

		So(label, ShouldStartWith, "dynamic-")
		So(len(label), ShouldEqual, len("dynamic-")+16)
		So(oauth_service.DynamicClientLabel("mcpd_some-long-client-id"), ShouldEqual, label)
	})
}
