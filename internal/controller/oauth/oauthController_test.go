package oauth_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"

	. "github.com/smartystreets/goconvey/convey"

	oauth_controller "github.com/greencoda/mcp-postgres/internal/controller/oauth"
	oauth_service "github.com/greencoda/mcp-postgres/internal/service/oauth"
	"github.com/greencoda/mcp-postgres/internal/testutil"
)

const (
	verifier    = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	staticRedir = "https://claude.ai/api/mcp/auth_callback"
	dynRedir    = "http://localhost:33418/callback"
)

func challenge(v string) string {
	sum := sha256.Sum256([]byte(v))

	return base64.RawURLEncoding.EncodeToString(sum[:])
}

type fixture struct {
	router       *gin.Engine
	oauthService *oauth_service.Service
}

func newFixture(t *testing.T) *fixture {
	gin.SetMode(gin.TestMode)

	oauthService := testutil.NewOAuthService(t)
	controller := oauth_controller.NewController(oauth_controller.ControllerParams{
		Registry:     testutil.NewRegistry(t),
		OAuthService: oauthService,
		Logger:       zerolog.Nop(),
	})

	router := gin.New()
	router.GET("/.well-known/oauth-protected-resource", controller.ProtectedResourceMetadata)
	router.GET("/.well-known/oauth-authorization-server", controller.AuthorizationServerMetadata)
	router.POST("/register", controller.Register)
	router.GET("/authorize", controller.Authorize)
	router.POST("/authorize", controller.AuthorizeSubmit)
	router.POST("/token", controller.Token)

	return &fixture{router: router, oauthService: oauthService}
}

func (f *fixture) do(req *http.Request) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	f.router.ServeHTTP(recorder, req)

	return recorder
}

func authorizeQuery(clientID, redirectURI string, overrides map[string]string) url.Values {
	values := url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {redirectURI},
		"code_challenge":        {challenge(verifier)},
		"code_challenge_method": {"S256"},
		"state":                 {"xyz"},
	}
	for k, v := range overrides {
		values.Set(k, v)
	}

	return values
}

func (f *fixture) authorize(values url.Values) *httptest.ResponseRecorder {
	return f.do(httptest.NewRequest(http.MethodGet, "http://localhost:8080/authorize?"+values.Encode(), nil))
}

func (f *fixture) postForm(path string, values url.Values, basicUser, basicPass string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8080"+path, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if basicUser != "" {
		req.SetBasicAuth(basicUser, basicPass)
	}

	return f.do(req)
}

func codeFrom(recorder *httptest.ResponseRecorder) (string, url.Values) {
	So(recorder.Code, ShouldEqual, http.StatusFound)

	location, err := url.Parse(recorder.Header().Get("Location"))
	So(err, ShouldBeNil)

	return location.Query().Get("code"), location.Query()
}

func tokenForm(clientID, code, redirectURI string) url.Values {
	return url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {clientID},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}
}

func decode(recorder *httptest.ResponseRecorder) map[string]any {
	var body map[string]any
	So(json.Unmarshal(recorder.Body.Bytes(), &body), ShouldBeNil)

	return body
}

func (f *fixture) register(redirectURIs ...string) string {
	payload, _ := json.Marshal(map[string]any{"client_name": "Test", "redirect_uris": redirectURIs})
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/register", strings.NewReader(string(payload)))
	req.Header.Set("Content-Type", "application/json")

	recorder := f.do(req)
	So(recorder.Code, ShouldEqual, http.StatusCreated)

	body := decode(recorder)
	So(body["token_endpoint_auth_method"], ShouldEqual, "none")

	return body["client_id"].(string)
}

func Test_Controller(t *testing.T) {
	Convey("Given the OAuth controller", t, func() {
		f := newFixture(t)

		Convey("Metadata endpoints advertise absolute URLs on the request host", func() {
			recorder := f.do(httptest.NewRequest(http.MethodGet, "http://localhost:8080/.well-known/oauth-protected-resource", nil))
			So(recorder.Code, ShouldEqual, http.StatusOK)
			So(decode(recorder)["resource"], ShouldEqual, "http://localhost:8080/mcp")

			recorder = f.do(httptest.NewRequest(http.MethodGet, "http://localhost:8080/.well-known/oauth-authorization-server", nil))
			So(recorder.Code, ShouldEqual, http.StatusOK)
			body := decode(recorder)
			So(body["token_endpoint"], ShouldEqual, "http://localhost:8080/token")
			So(body["registration_endpoint"], ShouldEqual, "http://localhost:8080/register")
		})

		Convey("A configured client is auto-approved and exchanges the code with its secret", func() {
			code, query := codeFrom(f.authorize(authorizeQuery("alice@example.com", staticRedir, nil)))
			So(code, ShouldStartWith, "mcpc_")
			So(query.Get("state"), ShouldEqual, "xyz")

			recorder := f.postForm("/token", func() url.Values {
				v := tokenForm("alice@example.com", code, staticRedir)
				v.Set("client_secret", "secret-a")
				return v
			}(), "", "")
			So(recorder.Code, ShouldEqual, http.StatusOK)
			So(recorder.Header().Get("Cache-Control"), ShouldEqual, "no-store")

			body := decode(recorder)
			So(body["token_type"], ShouldEqual, "Bearer")
			So(body["expires_in"], ShouldEqual, 3600)

			entry, ok := f.oauthService.LookupToken(body["access_token"].(string))
			So(ok, ShouldBeTrue)
			So(entry.ClientName, ShouldEqual, "alice")
			So(entry.ClientID, ShouldEqual, "alice@example.com")

			Convey("and the code is single-use", func() {
				v := tokenForm("alice@example.com", code, staticRedir)
				v.Set("client_secret", "secret-a")
				recorder := f.postForm("/token", v, "", "")
				So(recorder.Code, ShouldEqual, http.StatusBadRequest)
				So(decode(recorder)["error"], ShouldEqual, "invalid_grant")
			})
		})

		Convey("A configured client can send its secret with HTTP Basic", func() {
			code, _ := codeFrom(f.authorize(authorizeQuery("bob@example.com", "https://anything.example/cb", nil)))

			recorder := f.postForm("/token", tokenForm("bob@example.com", code, "https://anything.example/cb"), "bob@example.com", "secret-b")
			So(recorder.Code, ShouldEqual, http.StatusOK)
		})

		Convey("A configured client cannot exchange a code with PKCE alone or a wrong secret", func() {
			code, _ := codeFrom(f.authorize(authorizeQuery("alice@example.com", staticRedir, nil)))

			recorder := f.postForm("/token", tokenForm("alice@example.com", code, staticRedir), "", "")
			So(recorder.Code, ShouldEqual, http.StatusBadRequest)
			So(decode(recorder)["error"], ShouldEqual, "invalid_client")

			recorder = f.postForm("/token", tokenForm("alice@example.com", code, staticRedir), "alice@example.com", "nope")
			So(decode(recorder)["error"], ShouldEqual, "invalid_client")

			recorder = f.postForm("/token", tokenForm("alice@example.com", code, staticRedir), "bob@example.com", "secret-b")
			So(decode(recorder)["error"], ShouldEqual, "invalid_client")
		})

		Convey("A code issued to one client cannot be redeemed by another", func() {
			code, _ := codeFrom(f.authorize(authorizeQuery("bob@example.com", staticRedir, nil)))

			v := tokenForm("alice@example.com", code, staticRedir)
			v.Set("client_secret", "secret-a")
			So(decode(f.postForm("/token", v, "", ""))["error"], ShouldEqual, "invalid_grant")
		})

		Convey("Wrong verifier or redirect_uri is invalid_grant", func() {
			code, _ := codeFrom(f.authorize(authorizeQuery("alice@example.com", staticRedir, nil)))
			v := tokenForm("alice@example.com", code, staticRedir)
			v.Set("client_secret", "secret-a")
			v.Set("code_verifier", "wrong-verifier-wrong-verifier-wrong-verifier")
			So(decode(f.postForm("/token", v, "", ""))["error"], ShouldEqual, "invalid_grant")

			code, _ = codeFrom(f.authorize(authorizeQuery("alice@example.com", staticRedir, nil)))
			v = tokenForm("alice@example.com", code, staticRedir+"x")
			v.Set("client_secret", "secret-a")
			So(decode(f.postForm("/token", v, "", ""))["error"], ShouldEqual, "invalid_grant")
		})

		Convey("Other grant types are rejected", func() {
			v := tokenForm("alice@example.com", "x", staticRedir)
			v.Set("grant_type", "client_credentials")
			So(decode(f.postForm("/token", v, "", ""))["error"], ShouldEqual, "unsupported_grant_type")
		})

		Convey("A redirect_uri outside the configured prefix is answered directly, not redirected to", func() {
			recorder := f.authorize(authorizeQuery("alice@example.com", "https://evil.example/cb", nil))
			So(recorder.Code, ShouldEqual, http.StatusBadRequest)
			So(recorder.Header().Get("Location"), ShouldBeEmpty)
		})

		Convey("Unsupported response_type or challenge method redirects with an error", func() {
			_, query := codeFrom(f.authorize(authorizeQuery("alice@example.com", staticRedir, map[string]string{"response_type": "token"})))
			So(query.Get("error"), ShouldEqual, "unsupported_response_type")
			So(query.Get("state"), ShouldEqual, "xyz")

			_, query = codeFrom(f.authorize(authorizeQuery("alice@example.com", staticRedir, map[string]string{"code_challenge_method": "plain"})))
			So(query.Get("error"), ShouldEqual, "invalid_request")
		})

		Convey("Missing parameters are a 400", func() {
			values := authorizeQuery("alice@example.com", staticRedir, nil)
			values.Del("code_challenge")
			So(f.authorize(values).Code, ShouldEqual, http.StatusBadRequest)
		})

		Convey("Unknown clients are rejected at /authorize", func() {
			So(f.authorize(authorizeQuery("mallory@example.com", staticRedir, nil)).Code, ShouldEqual, http.StatusUnauthorized)
		})

		Convey("A dynamic client goes through the login form", func() {
			clientID := f.register(dynRedir)
			So(clientID, ShouldStartWith, "mcpd_")

			recorder := f.authorize(authorizeQuery(clientID, dynRedir, nil))
			So(recorder.Code, ShouldEqual, http.StatusOK)
			So(recorder.Body.String(), ShouldContainSubstring, `name="credential_secret"`)
			So(recorder.Body.String(), ShouldContainSubstring, clientID)

			Convey("wrong credentials re-render the form", func() {
				v := authorizeQuery(clientID, dynRedir, nil)
				v.Set("credential_client_id", "alice@example.com")
				v.Set("credential_secret", "nope")
				recorder := f.postForm("/authorize", v, "", "")
				So(recorder.Code, ShouldEqual, http.StatusOK)
				So(recorder.Body.String(), ShouldContainSubstring, "Invalid credentials")
			})

			Convey("correct credentials yield a code the public client redeems with PKCE", func() {
				v := authorizeQuery(clientID, dynRedir, nil)
				v.Set("credential_client_id", "alice@example.com")
				v.Set("credential_secret", "secret-a")
				code, query := codeFrom(f.postForm("/authorize", v, "", ""))
				So(query.Get("state"), ShouldEqual, "xyz")

				recorder := f.postForm("/token", tokenForm(clientID, code, dynRedir), "", "")
				So(recorder.Code, ShouldEqual, http.StatusOK)

				entry, ok := f.oauthService.LookupToken(decode(recorder)["access_token"].(string))
				So(ok, ShouldBeTrue)
				So(entry.ClientName, ShouldEqual, "dynamic")
				So(entry.ClientID, ShouldEqual, oauth_service.DynamicClientLabel(clientID))
			})

			Convey("an unregistered redirect_uri is rejected", func() {
				So(f.authorize(authorizeQuery(clientID, "http://localhost:1/other", nil)).Code, ShouldEqual, http.StatusBadRequest)
			})
		})

		Convey("Registration validates redirect_uris", func() {
			for _, body := range []string{`not json`, `{}`, `{"redirect_uris":[]}`, `{"redirect_uris":[" "]}`, `{"redirect_uris":[1]}`} {
				req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/register", strings.NewReader(body))
				So(f.do(req).Code, ShouldEqual, http.StatusBadRequest)
			}

			uris := make([]string, 11)
			for i := range uris {
				uris[i] = "http://localhost/cb"
			}
			payload, _ := json.Marshal(map[string]any{"redirect_uris": uris})
			req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/register", strings.NewReader(string(payload)))
			So(f.do(req).Code, ShouldEqual, http.StatusBadRequest)
		})
	})
}
