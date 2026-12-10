package auth_test

import (
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"

	gojwt "github.com/golang-jwt/jwt/v5"

	. "github.com/smartystreets/goconvey/convey"

	"github.com/greencoda/mcp-postgres/internal/clientContext"
	auth_config "github.com/greencoda/mcp-postgres/internal/config/auth"
	auth_middleware "github.com/greencoda/mcp-postgres/internal/middleware/auth"
	jwt_service "github.com/greencoda/mcp-postgres/internal/service/jwt"
	"github.com/greencoda/mcp-postgres/internal/testutil"
)

type fixture struct {
	router     *gin.Engine
	privateKey *rsa.PrivateKey
	token      string
}

func newFixture(t *testing.T, jwtEnabled, verifyClaims bool) *fixture {
	gin.SetMode(gin.TestMode)

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	validator := jwt_service.NewValidatorWithKeyfunc(nil, []string{"user.email", "user._id"}, zerolog.Nop())
	if jwtEnabled {
		validator = jwt_service.NewValidatorWithKeyfunc(func(*gojwt.Token) (any, error) {
			return &privateKey.PublicKey, nil
		}, []string{"user.email", "user._id"}, zerolog.Nop())
	}

	oauthService := testutil.NewOAuthService(t)

	middleware := auth_middleware.NewMiddleware(auth_middleware.MiddlewareParams{
		AuthConfig:   &auth_config.Config{JWKSVerifyClaims: verifyClaims},
		Registry:     testutil.NewRegistry(t),
		OAuthService: oauthService,
		JWTValidator: validator,
		Metrics:      testutil.NewMetrics(),
		Logger:       zerolog.Nop(),
	})

	router := gin.New()
	router.POST("/mcp", middleware.HandlerFunc, func(ctx *gin.Context) {
		client := clientContext.FromContext(ctx.Request.Context())
		ctx.String(http.StatusOK, client.Name+"|"+client.ID)
	})

	return &fixture{
		router:     router,
		privateKey: privateKey,
		token:      oauthService.CreateToken("alice", "alice@example.com"),
	}
}

func (f *fixture) signJWT(t *testing.T, method gojwt.SigningMethod, key any, user map[string]any, expiresIn time.Duration) string {
	claims := gojwt.MapClaims{"exp": time.Now().Add(expiresIn).Unix()}
	if user != nil {
		claims["user"] = user
	}

	signed, err := gojwt.NewWithClaims(method, claims).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}

	return signed
}

func (f *fixture) call(authorization string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/mcp", nil)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}

	recorder := httptest.NewRecorder()
	f.router.ServeHTTP(recorder, req)

	return recorder
}

func Test_Middleware(t *testing.T) {
	Convey("Given the auth middleware with JWT disabled", t, func() {
		f := newFixture(t, false, false)

		Convey("A configured clientSecret authenticates as that client", func() {
			recorder := f.call("Bearer secret-a")
			So(recorder.Code, ShouldEqual, http.StatusOK)
			So(recorder.Body.String(), ShouldEqual, "alice|alice@example.com")

			recorder = f.call("Bearer secret-tool")
			So(recorder.Code, ShouldEqual, http.StatusOK)
			So(recorder.Body.String(), ShouldEqual, "tool|")
		})

		Convey("An OAuth access token authenticates as the client it was issued to", func() {
			recorder := f.call("Bearer " + f.token)
			So(recorder.Code, ShouldEqual, http.StatusOK)
			So(recorder.Body.String(), ShouldEqual, "alice|alice@example.com")
		})

		Convey("Missing, malformed or wrong credentials get 401 with the resource metadata pointer", func() {
			for _, authorization := range []string{"", "secret-a", "Basic c2VjcmV0LWE=", "bearer secret-a", "Bearer wrong", "Bearer "} {
				recorder := f.call(authorization)
				So(recorder.Code, ShouldEqual, http.StatusUnauthorized)
				So(recorder.Body.String(), ShouldEqual, `{"error":"Unauthorized"}`)
				So(recorder.Header().Get("WWW-Authenticate"), ShouldEqual,
					`Bearer realm="MCP", resource_metadata="http://localhost:8080/.well-known/oauth-protected-resource"`)
			}
		})

		Convey("A valid JWT is rejected while JWKS auth is disabled", func() {
			jwt := f.signJWT(t, gojwt.SigningMethodRS256, f.privateKey, map[string]any{"email": "carol@example.com"}, time.Hour)
			So(f.call("Bearer "+jwt).Code, ShouldEqual, http.StatusUnauthorized)
		})
	})

	Convey("Given the auth middleware with JWT enabled", t, func() {
		f := newFixture(t, true, false)

		Convey("A valid JWT authenticates by user.email", func() {
			jwt := f.signJWT(t, gojwt.SigningMethodRS256, f.privateKey, map[string]any{"email": "carol@example.com", "_id": "42"}, time.Hour)

			recorder := f.call("Bearer " + jwt)
			So(recorder.Code, ShouldEqual, http.StatusOK)
			So(recorder.Body.String(), ShouldEqual, "jwt|carol@example.com")
		})

		Convey("user._id is used when there is no email", func() {
			jwt := f.signJWT(t, gojwt.SigningMethodRS256, f.privateKey, map[string]any{"_id": "42"}, time.Hour)

			recorder := f.call("Bearer " + jwt)
			So(recorder.Code, ShouldEqual, http.StatusOK)
			So(recorder.Body.String(), ShouldEqual, "jwt|42")
		})

		Convey("Expired, identity-less, foreign-signed or HMAC tokens are rejected", func() {
			otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
			So(err, ShouldBeNil)

			for _, jwt := range []string{
				f.signJWT(t, gojwt.SigningMethodRS256, f.privateKey, map[string]any{"email": "carol@example.com"}, -time.Hour),
				f.signJWT(t, gojwt.SigningMethodRS256, f.privateKey, nil, time.Hour),
				f.signJWT(t, gojwt.SigningMethodRS256, f.privateKey, map[string]any{"name": "carol"}, time.Hour),
				f.signJWT(t, gojwt.SigningMethodRS256, otherKey, map[string]any{"email": "carol@example.com"}, time.Hour),
				f.signJWT(t, gojwt.SigningMethodHS256, []byte("shared"), map[string]any{"email": "carol@example.com"}, time.Hour),
			} {
				So(f.call("Bearer "+jwt).Code, ShouldEqual, http.StatusUnauthorized)
			}
		})
	})

	Convey("Given the auth middleware with JWT claim verification", t, func() {
		f := newFixture(t, true, true)

		Convey("A JWT whose email is a configured clientID authenticates as that client", func() {
			jwt := f.signJWT(t, gojwt.SigningMethodRS256, f.privateKey, map[string]any{"email": "bob@example.com"}, time.Hour)

			recorder := f.call("Bearer " + jwt)
			So(recorder.Code, ShouldEqual, http.StatusOK)
			So(recorder.Body.String(), ShouldEqual, "bob|bob@example.com")
		})

		Convey("A JWT for an unknown user is rejected", func() {
			jwt := f.signJWT(t, gojwt.SigningMethodRS256, f.privateKey, map[string]any{"email": "carol@example.com"}, time.Hour)
			So(f.call("Bearer "+jwt).Code, ShouldEqual, http.StatusUnauthorized)
		})
	})
}
