// Package oauth implements the OAuth 2.0 authorization server endpoints MCP clients such as Claude
// Desktop, GitHub Copilot and ChatGPT use to obtain a Bearer token:
//
//	GET  /.well-known/oauth-protected-resource   RFC 9728 resource metadata
//	GET  /.well-known/oauth-authorization-server RFC 8414 server metadata
//	POST /register                               RFC 7591 dynamic client registration
//	GET  /authorize                              auto-approves configured clients; login form for dynamic clients
//	POST /authorize                              processes the login form
//	POST /token                                  exchanges code + code_verifier for an access token
//
// Two kinds of client exist. Configured clients (clientID + clientSecret under auth.clients) are
// auto-approved at /authorize and must authenticate with their client secret at /token.
// Dynamically registered clients have no secret; instead the user proves they hold a configured
// client's credentials on the /authorize login form, and the client then redeems the code with
// PKCE alone.
package oauth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"go.uber.org/fx"

	apiKey_service "github.com/greencoda/mcp-postgres/internal/service/apiKey"
	oauth_service "github.com/greencoda/mcp-postgres/internal/service/oauth"
	"github.com/greencoda/mcp-postgres/internal/util/web"
)

// MCPPath is the protected resource advertised in the RFC 9728 metadata.
const MCPPath = "/mcp"

const (
	errInvalidClient         = "invalid_client"
	errInvalidGrant          = "invalid_grant"
	errInvalidClientMetadata = "invalid_client_metadata"
	errInvalidRequest        = "invalid_request"
	errUnsupportedGrantType  = "unsupported_grant_type"
	errUnsupportedRespType   = "unsupported_response_type"
	errDescRedirectMismatch  = "redirect_uri does not match registered URI"
	errDescInvalidRedirect   = "redirect_uri is not a valid URI"

	grantTypeAuthorizationCode = "authorization_code"
	responseTypeCode           = "code"
	codeChallengeMethodS256    = "S256"

	// dynamicClientName labels every dynamic client in metrics, keeping the label set bounded.
	dynamicClientName = "dynamic"

	invalidCredentialsMessage = "Invalid credentials. Please try again."
	maxRegistrationBodyBytes  = 64 * 1024
)

var authorizeParams = []string{"response_type", "client_id", "redirect_uri", "code_challenge", "code_challenge_method"}

type Controller struct {
	registry     apiKey_service.IRegistry
	oauthService oauth_service.IService
	logger       zerolog.Logger
}

type ControllerParams struct {
	fx.In

	Registry     apiKey_service.IRegistry
	OAuthService oauth_service.IService
	Logger       zerolog.Logger
}

func NewController(params ControllerParams) *Controller {
	params.Logger.Info().Msg("OAuth PKCE endpoints active")

	return &Controller{
		registry:     params.Registry,
		oauthService: params.OAuthService,
		logger:       params.Logger,
	}
}

func (c *Controller) ProtectedResourceMetadata(ctx *gin.Context) {
	base := web.BaseURL(ctx.Request)

	ctx.JSON(http.StatusOK, gin.H{
		"resource":                 base + MCPPath,
		"authorization_servers":    []string{base},
		"bearer_methods_supported": []string{"header"},
	})
}

// AuthorizationServerMetadata always advertises registration_endpoint: registering yields a
// client_id immediately, but the user must still log in with configured client credentials at /authorize.
func (c *Controller) AuthorizationServerMetadata(ctx *gin.Context) {
	base := web.BaseURL(ctx.Request)

	ctx.JSON(http.StatusOK, gin.H{
		"issuer":                                base,
		"authorization_endpoint":                base + "/authorize",
		"token_endpoint":                        base + "/token",
		"registration_endpoint":                 base + "/register",
		"response_types_supported":              []string{responseTypeCode},
		"grant_types_supported":                 []string{grantTypeAuthorizationCode},
		"code_challenge_methods_supported":      []string{codeChallengeMethodS256},
		"token_endpoint_auth_methods_supported": []string{"client_secret_post", "client_secret_basic", "none"},
	})
}

// Register is open to anyone; no client_secret is issued. The security gate is the login form at
// /authorize.
func (c *Controller) Register(ctx *gin.Context) {
	var body map[string]any

	err := json.NewDecoder(io.LimitReader(ctx.Request.Body, maxRegistrationBodyBytes)).Decode(&body)
	if err != nil {
		oauthError(ctx, http.StatusBadRequest, errInvalidClientMetadata, "request body must be a JSON object")

		return
	}

	rawURIs, ok := body["redirect_uris"].([]any)
	if !ok || len(rawURIs) == 0 {
		oauthError(ctx, http.StatusBadRequest, errInvalidClientMetadata, "redirect_uris must be a non-empty array")

		return
	}

	redirectURIs := make([]string, 0, len(rawURIs))

	for _, rawURI := range rawURIs {
		uri, ok := rawURI.(string)
		if !ok || strings.TrimSpace(uri) == "" {
			oauthError(ctx, http.StatusBadRequest, errInvalidClientMetadata, "redirect_uris must contain non-blank strings")

			return
		}

		redirectURIs = append(redirectURIs, uri)
	}

	clientName, _ := body["client_name"].(string)

	client, err := c.oauthService.RegisterClient(redirectURIs)
	if errors.Is(err, oauth_service.ErrRedirectURIsTooLarge) {
		oauthError(ctx, http.StatusBadRequest, errInvalidClientMetadata, "redirect_uris must contain at most 10 URIs "+
			"totalling at most 4096 characters")

		return
	}

	if err != nil {
		c.logger.Error().Err(err).Msg("dynamic client registration failed")
		ctx.Status(http.StatusInternalServerError)

		return
	}

	c.logger.Info().
		Str("client", oauth_service.DynamicClientLabel(client.ClientID)).
		Str("name", web.SanitizeForLog(clientName)).
		Strs("redirect_uris", sanitizeAll(redirectURIs)).
		Msg("dynamic client registered")

	ctx.JSON(http.StatusCreated, gin.H{
		"client_id":                  client.ClientID,
		"client_id_issued_at":        client.IssuedAt.Unix(),
		"client_name":                clientName,
		"redirect_uris":              redirectURIs,
		"token_endpoint_auth_method": "none",
		"grant_types":                []string{grantTypeAuthorizationCode},
		"response_types":             []string{responseTypeCode},
	})
}

// Authorize auto-approves configured clients (they must still present their secret at /token) and
// shows dynamic clients a login form asking for configured client credentials.
func (c *Controller) Authorize(ctx *gin.Context) {
	params, ok := requireParams(ctx, authorizeParams...)
	if !ok {
		return
	}

	clientID := params["client_id"]

	if _, isStatic := c.registry.LookupOAuthClient(clientID); isStatic {
		c.autoApprove(ctx, params)

		return
	}

	if !c.validDynamicClient(ctx, clientID, params["redirect_uri"]) {
		return
	}

	renderLoginForm(ctx, params, "")
}

// AuthorizeSubmit processes the login form for a dynamic client.
func (c *Controller) AuthorizeSubmit(ctx *gin.Context) {
	params, ok := requireParams(ctx, authorizeParams...)
	if !ok {
		return
	}

	clientID := params["client_id"]
	redirectURI := params["redirect_uri"]

	if !c.validDynamicClient(ctx, clientID, redirectURI) || !validateAuthorizeRequest(ctx, params) {
		return
	}

	credentialClientID, hasClientID := formValue(ctx, "credential_client_id")
	credentialSecret, hasSecret := formValue(ctx, "credential_secret")

	var (
		user          apiKey_service.Entry
		authenticated bool
	)

	if hasClientID && hasSecret {
		user, authenticated = c.registry.ValidateOAuthClient(credentialClientID, credentialSecret)
	}

	if !authenticated {
		c.logger.Warn().
			Str("client", oauth_service.DynamicClientLabel(clientID)).
			Msg("authorization form: invalid credentials for dynamic client")
		renderLoginForm(ctx, params, invalidCredentialsMessage)

		return
	}

	code := c.oauthService.CreateCode(clientID, params["code_challenge"], redirectURI)

	c.logger.Info().
		Str("user", user.Name).
		Str("client", oauth_service.DynamicClientLabel(clientID)).
		Msg("user authorized dynamic client, code issued")

	redirectWithParams(ctx, redirectURI, params["state"], [][2]string{{"code", code}})
}

// Token exchanges an authorization code for an access token.
//
// configured clients must authenticate with client_secret (form field or HTTP Basic). They cannot fall back to PKCE alone: /authorize auto-approves them, so a PKCE-only
// exchange would let anyone who knows a client_id (an email address) obtain a token for it.
func (c *Controller) Token(ctx *gin.Context) {
	params, ok := requireParams(ctx, "grant_type", "code", "redirect_uri", "client_id", "code_verifier")
	if !ok {
		return
	}

	if params["grant_type"] != grantTypeAuthorizationCode {
		tokenError(ctx, errUnsupportedGrantType)

		return
	}

	clientID := params["client_id"]

	client, ok := c.authenticateTokenClient(ctx, clientID)
	if !ok {
		tokenError(ctx, errInvalidClient)

		return
	}

	authCode, ok := c.oauthService.ConsumeCode(params["code"])
	if !ok || authCode.RedirectURI != params["redirect_uri"] {
		tokenError(ctx, errInvalidGrant)

		return
	}

	if !authCode.IssuedTo(clientID) {
		c.logger.Warn().Str("client", client.Name).Msg("token request rejected: code was issued to a different client")
		tokenError(ctx, errInvalidGrant)

		return
	}

	if !verifyPKCE(params["code_verifier"], authCode.CodeChallenge) {
		c.logger.Warn().Str("client", client.Name).Msg("token request rejected: PKCE verification failed")
		tokenError(ctx, errInvalidGrant)

		return
	}

	token := c.oauthService.CreateToken(client.Name, client.ClientID)
	c.logger.Debug().Str("client", client.Name).Msg("issued access token")

	ctx.Header("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, gin.H{
		"access_token": token,
		"token_type":   "Bearer",
		"expires_in":   int64(c.oauthService.TokenTTL().Seconds()),
	})
}

func (c *Controller) authenticateTokenClient(ctx *gin.Context, clientID string) (apiKey_service.Entry, bool) {
	secret, hasSecret := formValue(ctx, "client_secret")
	if !hasSecret {
		secret, hasSecret = basicAuthSecret(ctx.Request, clientID)
	}

	if hasSecret {
		entry, ok := c.registry.ValidateOAuthClient(clientID, secret)
		if !ok {
			c.logger.Warn().Str("client_id", web.SanitizeForLog(clientID)).Msg("token request rejected: invalid client credentials")
		}

		return entry, ok
	}

	if _, isStatic := c.registry.LookupOAuthClient(clientID); isStatic {
		c.logger.Warn().
			Str("client_id", web.SanitizeForLog(clientID)).
			Msg("token request rejected: configured clients must authenticate with client_secret")

		return apiKey_service.Entry{}, false
	}

	if _, ok := c.oauthService.LookupClient(clientID); !ok {
		c.logger.Warn().Msg("token request rejected: unknown public client")

		return apiKey_service.Entry{}, false
	}

	return apiKey_service.Entry{Name: dynamicClientName, ClientID: oauth_service.DynamicClientLabel(clientID)}, true
}

func (c *Controller) autoApprove(ctx *gin.Context, params map[string]string) {
	clientID := params["client_id"]
	redirectURI := params["redirect_uri"]

	if !c.registry.IsRedirectURIAllowed(clientID, redirectURI) {
		oauthError(ctx, http.StatusBadRequest, errInvalidRequest, errDescRedirectMismatch)

		return
	}

	if !validateAuthorizeRequest(ctx, params) {
		return
	}

	code := c.oauthService.CreateCode(clientID, params["code_challenge"], redirectURI)
	c.logger.Debug().Str("client_id", web.SanitizeForLog(clientID)).Msg("issued authorization code for configured client")

	redirectWithParams(ctx, redirectURI, params["state"], [][2]string{{"code", code}})
}

// validDynamicClient checks the dynamic client exists and that redirectURI is one it registered.
// Per RFC 6749 §4.1.2.1 an unvalidated redirect URI is answered directly, never redirected to.
func (c *Controller) validDynamicClient(ctx *gin.Context, clientID, redirectURI string) bool {
	if _, ok := c.oauthService.LookupClient(clientID); !ok {
		ctx.JSON(http.StatusUnauthorized, gin.H{"error": errInvalidClient})

		return false
	}

	if !c.oauthService.IsRedirectURIAllowed(clientID, redirectURI) {
		oauthError(ctx, http.StatusBadRequest, errInvalidRequest, errDescRedirectMismatch)

		return false
	}

	return true
}

// validateAuthorizeRequest checks response_type and code_challenge_method, reporting failures to
// the (already validated) redirect URI.
func validateAuthorizeRequest(ctx *gin.Context, params map[string]string) bool {
	if params["response_type"] != responseTypeCode {
		redirectWithParams(ctx, params["redirect_uri"], params["state"], [][2]string{
			{"error", errUnsupportedRespType},
			{"error_description", "Only response_type=code is supported"},
		})

		return false
	}

	if params["code_challenge_method"] != codeChallengeMethodS256 {
		redirectWithParams(ctx, params["redirect_uri"], params["state"], [][2]string{
			{"error", errInvalidRequest},
			{"error_description", "Only code_challenge_method=S256 is supported"},
		})

		return false
	}

	return true
}

// requireParams reads the named query/form parameters, answering 400 if any is missing. The
// optional "state" parameter is included when present.
func requireParams(ctx *gin.Context, names ...string) (map[string]string, bool) {
	params := make(map[string]string, len(names)+1)

	for _, name := range names {
		value, ok := formValue(ctx, name)
		if !ok {
			oauthError(ctx, http.StatusBadRequest, errInvalidRequest, "missing required parameter: "+name)

			return nil, false
		}

		params[name] = value
	}

	if state, ok := formValue(ctx, "state"); ok {
		params["state"] = state
	}

	return params, true
}

// formValue looks a parameter up in the form body and query string (body first), reporting whether
// it was present at all.
func formValue(ctx *gin.Context, name string) (string, bool) {
	if err := ctx.Request.ParseForm(); err != nil {
		return "", false
	}

	values, ok := ctx.Request.Form[name]
	if !ok || len(values) == 0 {
		return "", false
	}

	return values[0], true
}

// basicAuthSecret returns the password from an HTTP Basic header whose username is expectedID.
func basicAuthSecret(req *http.Request, expectedID string) (string, bool) {
	encoded, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Basic ")
	if !ok {
		return "", false
	}

	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", false
	}

	username, password, ok := strings.Cut(string(decoded), ":")
	if !ok || username == "" || username != expectedID {
		return "", false
	}

	return password, true
}

// verifyPKCE checks BASE64URL(SHA256(code_verifier)) against the stored S256 challenge in
// constant time.
func verifyPKCE(codeVerifier, codeChallenge string) bool {
	sum := sha256.Sum256([]byte(codeVerifier))
	computed := base64.RawURLEncoding.EncodeToString(sum[:])

	return subtle.ConstantTimeCompare([]byte(computed), []byte(codeChallenge)) == 1
}

func redirectWithParams(ctx *gin.Context, redirectURI, state string, params [][2]string) {
	parsed, err := url.Parse(redirectURI)
	if err != nil {
		oauthError(ctx, http.StatusBadRequest, errInvalidRequest, errDescInvalidRedirect)

		return
	}

	if state != "" {
		params = append(params, [2]string{"state", state})
	}

	var query strings.Builder

	for _, param := range params {
		if query.Len() > 0 {
			query.WriteByte('&')
		}

		query.WriteString(url.QueryEscape(param[0]) + "=" + url.QueryEscape(param[1]))
	}

	if parsed.RawQuery == "" {
		parsed.RawQuery = query.String()
	} else {
		parsed.RawQuery += "&" + query.String()
	}

	ctx.Redirect(http.StatusFound, parsed.String())
}

func oauthError(ctx *gin.Context, status int, code, description string) {
	ctx.JSON(status, gin.H{"error": code, "error_description": description})
}

func tokenError(ctx *gin.Context, code string) {
	ctx.Header("Cache-Control", "no-store")
	ctx.JSON(http.StatusBadRequest, gin.H{"error": code})
}

func sanitizeAll(values []string) []string {
	sanitized := make([]string, len(values))
	for i, value := range values {
		sanitized[i] = web.SanitizeForLog(value)
	}

	return sanitized
}

const loginFormHead = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Authorize MCP Access</title>
<style>
body{font-family:system-ui,sans-serif;max-width:400px;margin:80px auto;padding:0 20px;color:#111}
h2{margin-bottom:8px}
p{margin:0 0 16px}
.error{color:#c00;margin-bottom:12px}
label{display:block;margin-bottom:12px;font-size:.9rem}
input{width:100%;padding:7px 8px;box-sizing:border-box;border:1px solid #ccc;border-radius:4px;margin-top:4px}
button{margin-top:8px;padding:8px 24px;background:#0070f3;color:#fff;border:none;border-radius:4px;cursor:pointer;font-size:1rem}
</style>
</head>
<body>
<h2>Authorize MCP Access</h2>
<p>Enter your API credentials to authorize this application.</p>
`

const loginFormTail = `<label>Client ID<br>
<input type="text" name="credential_client_id" required autocomplete="username"></label>
<label>Client Secret<br>
<input type="password" name="credential_secret" required autocomplete="current-password"></label>
<button type="submit">Authorize</button>
</form>
</body>
</html>
`

// renderLoginForm embeds every OAuth parameter as a hidden field so the form POST is
// self-contained.
func renderLoginForm(ctx *gin.Context, params map[string]string, errorMessage string) {
	var page strings.Builder

	page.WriteString(loginFormHead)

	if errorMessage != "" {
		page.WriteString(`<p class="error">` + html.EscapeString(errorMessage) + "</p>\n")
	}

	page.WriteString(`<form method="POST" action="/authorize">` + "\n")

	for _, name := range slices.Concat(authorizeParams, []string{"state"}) {
		value, ok := params[name]
		if !ok {
			continue
		}

		page.WriteString(`<input type="hidden" name="` + html.EscapeString(name) + `" value="` + html.EscapeString(value) + `">` + "\n")
	}

	page.WriteString(loginFormTail)

	ctx.Data(http.StatusOK, "text/html; charset=utf-8", []byte(page.String()))
}
