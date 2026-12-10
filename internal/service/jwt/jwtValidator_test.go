package jwt_test

import (
	"crypto/rand"
	"crypto/rsa"
	"testing"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"
	"github.com/rs/zerolog"

	. "github.com/smartystreets/goconvey/convey"

	jwt_service "github.com/greencoda/mcp-postgres/internal/service/jwt"
)

func signToken(t *testing.T, key *rsa.PrivateKey, user map[string]any) string {
	t.Helper()

	claims := gojwt.MapClaims{
		"user": user,
		"exp":  time.Now().Add(time.Hour).Unix(),
	}

	token, err := gojwt.NewWithClaims(gojwt.SigningMethodRS256, claims).SignedString(key)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}

	return token
}

func TestExtractClientID(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	keyfunc := func(*gojwt.Token) (any, error) { return &key.PublicKey, nil }
	validator := jwt_service.NewValidatorWithKeyfunc(keyfunc, []string{"user.email", "user._id"}, zerolog.Nop())

	Convey("Given a validator with a known signing key", t, func() {
		Convey("When the user has an email", func() {
			token := signToken(t, key, map[string]any{"_id": "id-1", "email": "alice@example.com"})

			id, ok := validator.ExtractClientID(token)

			Convey("Then the email is the identity", func() {
				So(ok, ShouldBeTrue)
				So(id, ShouldEqual, "alice@example.com")
			})
		})

		Convey("When the email is blank", func() {
			token := signToken(t, key, map[string]any{"_id": "id-2", "email": "  "})

			id, ok := validator.ExtractClientID(token)

			Convey("Then the _id is the identity", func() {
				So(ok, ShouldBeTrue)
				So(id, ShouldEqual, "id-2")
			})
		})

		Convey("When the user has neither email nor _id", func() {
			token := signToken(t, key, map[string]any{"firstName": "Alice"})

			_, ok := validator.ExtractClientID(token)

			Convey("Then the token is rejected", func() {
				So(ok, ShouldBeFalse)
			})
		})

		Convey("When the token has no user claim", func() {
			token := gojwt.NewWithClaims(gojwt.SigningMethodRS256, gojwt.MapClaims{
				"exp": time.Now().Add(time.Hour).Unix(),
			})
			signed, err := token.SignedString(key)
			So(err, ShouldBeNil)

			_, ok := validator.ExtractClientID(signed)

			Convey("Then the token is rejected", func() {
				So(ok, ShouldBeFalse)
			})
		})

		Convey("When the first configured claim is missing", func() {
			custom := jwt_service.NewValidatorWithKeyfunc(keyfunc, []string{"ext.login", "user._id"}, zerolog.Nop())
			token := signToken(t, key, map[string]any{"_id": "id-3"})

			id, ok := custom.ExtractClientID(token)

			Convey("Then the next configured claim is used", func() {
				So(ok, ShouldBeTrue)
				So(id, ShouldEqual, "id-3")
			})
		})

		Convey("When a configured claim is a non-string", func() {
			token := signToken(t, key, map[string]any{"_id": float64(42), "email": "alice@example.com"})

			_, ok := validator.ExtractClientID(token)

			Convey("Then the token is rejected even though an earlier claim is valid", func() {
				So(ok, ShouldBeFalse)
			})
		})

		Convey("When the claim path is top-level", func() {
			custom := jwt_service.NewValidatorWithKeyfunc(keyfunc, []string{"client"}, zerolog.Nop())
			token := gojwt.NewWithClaims(gojwt.SigningMethodRS256, gojwt.MapClaims{
				"client": "svc-7",
				"exp":    time.Now().Add(time.Hour).Unix(),
			})
			signed, err := token.SignedString(key)
			So(err, ShouldBeNil)

			id, ok := custom.ExtractClientID(signed)

			Convey("Then the top-level claim is the identity", func() {
				So(ok, ShouldBeTrue)
				So(id, ShouldEqual, "svc-7")
			})
		})
	})
}
