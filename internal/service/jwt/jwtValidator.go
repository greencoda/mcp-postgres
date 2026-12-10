// Package jwt validates JWTs issued by the MCP gateway against a remote JWKS.
package jwt

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"go.uber.org/fx"

	keyfunc "github.com/MicahParks/keyfunc/v3"
	gojwt "github.com/golang-jwt/jwt/v5"

	auth_config "github.com/greencoda/mcp-postgres/internal/config/auth"
)

// clockSkew is the leeway allowed on exp/nbf.
const clockSkew = 60 * time.Second

// validMethods restricts accepted algorithms to asymmetric signatures, ruling out "none" and
// HMAC key-confusion attacks against the public JWKS keys.
var validMethods = []string{"RS256", "RS384", "RS512", "ES256", "ES384", "ES512", "PS256", "PS384", "PS512"}

type IValidator interface {
	// Enabled reports whether a JWKS URI is configured.
	Enabled() bool
	// ExtractClientID verifies the token and returns its client identity from the configured
	// claim paths. It returns false for any invalid token or a token without an identity.
	ExtractClientID(token string) (string, bool)
}

type Validator struct {
	keyfunc        gojwt.Keyfunc
	clientIDClaims []string
	logger         zerolog.Logger
}

type ValidatorParams struct {
	fx.In

	Lifecycle  fx.Lifecycle
	AuthConfig *auth_config.Config
	Logger     zerolog.Logger
}

func NewValidator(params ValidatorParams) (IValidator, error) {
	if params.AuthConfig.JWKSURI == "" {
		params.Logger.Info().Msg("JWKS JWT auth disabled (auth.jwksURI not set)")

		return &Validator{logger: params.Logger}, nil
	}

	// The JWKS is refreshed in the background until shutdown. An unreachable endpoint at startup
	// is not fatal (keyfunc retries).
	ctx, cancel := context.WithCancel(context.Background())

	jwks, err := keyfunc.NewDefaultCtx(ctx, []string{params.AuthConfig.JWKSURI})
	if err != nil {
		cancel()

		return nil, fmt.Errorf("failed to create JWKS client: %w", err)
	}

	params.Lifecycle.Append(fx.StopHook(cancel))
	params.Logger.Info().Str("jwksURI", params.AuthConfig.JWKSURI).Msg("JWKS JWT auth enabled")

	return NewValidatorWithKeyfunc(jwks.Keyfunc, params.AuthConfig.ClientIDClaimPaths(), params.Logger), nil
}

// NewValidatorWithKeyfunc builds an enabled validator around an arbitrary key source, for tests.
func NewValidatorWithKeyfunc(kf gojwt.Keyfunc, clientIDClaims []string, logger zerolog.Logger) *Validator {
	return &Validator{keyfunc: kf, clientIDClaims: clientIDClaims, logger: logger}
}

func (v *Validator) Enabled() bool {
	return v.keyfunc != nil
}

func (v *Validator) ExtractClientID(token string) (string, bool) {
	if !v.Enabled() {
		return "", false
	}

	var claims gojwt.MapClaims

	_, err := gojwt.ParseWithClaims(token, &claims, v.keyfunc,
		gojwt.WithValidMethods(validMethods),
		gojwt.WithLeeway(clockSkew),
	)
	if err != nil {
		v.logger.Error().Err(err).Msg("JWT validation failed")

		return "", false
	}

	id, err := clientIDFromClaims(claims, v.clientIDClaims)
	if err != nil {
		v.logger.Error().Err(err).Msg("JWT client identity claim rejected")

		return "", false
	}

	if id == "" {
		v.logger.Error().Msg("JWT carries none of the configured client identity claims")

		return "", false
	}

	return id, true
}

// clientIDFromClaims returns the first non-blank string at the configured paths, in order. A
// non-string value at any configured path rejects the token, even when an earlier path matches.
func clientIDFromClaims(claims gojwt.MapClaims, paths []string) (string, error) {
	values := make([]string, len(paths))

	for i, path := range paths {
		raw, found := lookupClaim(claims, path)
		if !found || raw == nil {
			continue
		}

		value, isString := raw.(string)
		if !isString {
			return "", fmt.Errorf("claim %q is not a string", path)
		}

		values[i] = value
	}

	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value, nil
		}
	}

	return "", nil
}

// lookupClaim walks a dot-separated path through nested JSON objects. Keys containing dots
// cannot be addressed.
func lookupClaim(claims gojwt.MapClaims, path string) (any, bool) {
	var current any = map[string]any(claims)

	for _, key := range strings.Split(path, ".") {
		object, isObject := current.(map[string]any)
		if !isObject {
			return nil, false
		}

		if current, isObject = object[key]; !isObject {
			return nil, false
		}
	}

	return current, true
}

// LooksLikeJWT is a cheap pre-check: three dot-separated segments whose header starts with "eyJ"
// (base64url of `{"`), so other bearer values never reach signature verification.
func LooksLikeJWT(token string) bool {
	return strings.HasPrefix(token, "eyJ") && strings.Count(token, ".") == 2
}
