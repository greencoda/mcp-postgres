// Package oauth issues and verifies OAuth 2.0 PKCE authorization codes, access tokens and RFC 7591
// dynamic client registrations without server-side storage.
//
// Every value is self-contained: its fields are JSON-encoded and sealed with AES-256-GCM under a
// key derived from oauth.secret, so any replica that shares the secret can verify what another
// replica issued, and nothing is lost on restart. The type prefix is bound as additional authenticated data, so a code can never be
// replayed as a token or a client ID (and vice versa).
//
// Trade-offs versus a shared store, accepted deliberately:
//   - Authorization codes are single-use per replica only (consumed code IDs are remembered in
//     memory until they expire). PKCE still requires the original code_verifier to redeem a code.
//   - Tokens cannot be revoked individually before they expire; rotating oauth.secret revokes all.
package oauth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"go.uber.org/fx"

	oauth_config "github.com/greencoda/mcp-postgres/internal/config/oauth"
)

const (
	prefixCode   = "mcpc_"
	prefixToken  = "mcpt_"
	prefixClient = "mcpd_"

	keyDerivationInfo = "mcp-postgres oauth v1"

	// Dynamic client IDs embed their redirect URIs, so registrations are bounded to keep IDs (and
	// the authorize URLs that carry them) comfortably inside proxy header and URL limits.
	MaxRedirectURIs            = 10
	MaxRedirectURIsTotalLength = 4096

	// maxSealedLength rejects oversized values before decoding them.
	maxSealedLength = 16 * 1024

	usedCodePurgeInterval = time.Minute
)

var ErrRedirectURIsTooLarge = errors.New("redirect_uris exceed the allowed size")

// AuthCode is a redeemed authorization code.
type AuthCode struct {
	CodeChallenge string
	RedirectURI   string
	clientIDHash  []byte
}

// IssuedTo reports whether the code was issued to clientID.
func (c AuthCode) IssuedTo(clientID string) bool {
	return subtle.ConstantTimeCompare(c.clientIDHash, hashClientID(clientID)) == 1
}

// Token is a verified access token.
type Token struct {
	ClientName string
	ClientID   string
	ExpiresAt  time.Time
}

// DynamicClient is a verified RFC 7591 registration.
type DynamicClient struct {
	ClientID     string
	RedirectURIs []string
	IssuedAt     time.Time
	ExpiresAt    time.Time
}

type IService interface {
	CreateCode(clientID, codeChallenge, redirectURI string) string
	// ConsumeCode verifies a code and marks it used; it returns false if the code is invalid,
	// expired or was already redeemed on this replica.
	ConsumeCode(code string) (AuthCode, bool)
	CreateToken(clientName, clientID string) string
	LookupToken(token string) (Token, bool)
	TokenTTL() time.Duration
	RegisterClient(redirectURIs []string) (DynamicClient, error)
	LookupClient(clientID string) (DynamicClient, bool)
	// IsRedirectURIAllowed reports whether redirectURI exactly matches one registered for the
	// dynamic client.
	IsRedirectURIAllowed(clientID, redirectURI string) bool
}

type codePayload struct {
	ID            string `json:"j"`
	ClientIDHash  []byte `json:"c"`
	CodeChallenge string `json:"cc"`
	RedirectURI   string `json:"r"`
	ExpiresAt     int64  `json:"e"`
}

type tokenPayload struct {
	ClientName string `json:"n"`
	ClientID   string `json:"i"`
	ExpiresAt  int64  `json:"e"`
}

type clientPayload struct {
	RedirectURIs []string `json:"r"`
	IssuedAt     int64    `json:"t"`
	ExpiresAt    int64    `json:"e"`
}

type Service struct {
	aead cipher.AEAD
	now  func() time.Time

	codeTTL          time.Duration
	tokenTTL         time.Duration
	dynamicClientTTL time.Duration

	usedCodesMu   sync.Mutex
	usedCodes     map[string]time.Time
	lastCodePurge time.Time
}

type ServiceParams struct {
	fx.In

	OAuthConfig *oauth_config.Config
	Logger      zerolog.Logger
}

func NewService(params ServiceParams) (IService, error) {
	secret := []byte(params.OAuthConfig.Secret)
	if len(secret) == 0 {
		params.Logger.Warn().Msg("oauth.secret is not set: using a random secret, so OAuth sessions " +
			"end when this instance restarts and are not valid on other replicas")

		secret = make([]byte, 32)
		_, _ = rand.Read(secret)
	}

	return NewServiceWithClock(secret, params.OAuthConfig, time.Now)
}

// NewServiceWithClock builds a service with an injectable clock, for tests.
func NewServiceWithClock(secret []byte, cfg *oauth_config.Config, now func() time.Time) (*Service, error) {
	key, err := hkdf.Key(sha256.New, secret, nil, keyDerivationInfo, 32)
	if err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	return &Service{
		aead:             aead,
		now:              now,
		codeTTL:          cfg.CodeTTL,
		tokenTTL:         cfg.TokenTTL,
		dynamicClientTTL: cfg.DynamicClientTTL,
		usedCodes:        make(map[string]time.Time),
	}, nil
}

func (s *Service) CreateCode(clientID, codeChallenge, redirectURI string) string {
	return s.seal(prefixCode, codePayload{
		ID:            randomID(),
		ClientIDHash:  hashClientID(clientID),
		CodeChallenge: codeChallenge,
		RedirectURI:   redirectURI,
		ExpiresAt:     s.now().Add(s.codeTTL).Unix(),
	})
}

func (s *Service) ConsumeCode(code string) (AuthCode, bool) {
	var payload codePayload
	if !s.open(prefixCode, code, &payload) || s.expired(payload.ExpiresAt) {
		return AuthCode{}, false
	}

	if !s.markCodeUsed(payload.ID, time.Unix(payload.ExpiresAt, 0)) {
		return AuthCode{}, false
	}

	return AuthCode{
		CodeChallenge: payload.CodeChallenge,
		RedirectURI:   payload.RedirectURI,
		clientIDHash:  payload.ClientIDHash,
	}, true
}

func (s *Service) CreateToken(clientName, clientID string) string {
	return s.seal(prefixToken, tokenPayload{
		ClientName: clientName,
		ClientID:   clientID,
		ExpiresAt:  s.now().Add(s.tokenTTL).Unix(),
	})
}

func (s *Service) LookupToken(token string) (Token, bool) {
	var payload tokenPayload
	if !s.open(prefixToken, token, &payload) || s.expired(payload.ExpiresAt) {
		return Token{}, false
	}

	return Token{
		ClientName: payload.ClientName,
		ClientID:   payload.ClientID,
		ExpiresAt:  time.Unix(payload.ExpiresAt, 0),
	}, true
}

func (s *Service) TokenTTL() time.Duration {
	return s.tokenTTL
}

func (s *Service) RegisterClient(redirectURIs []string) (DynamicClient, error) {
	totalLength := 0
	for _, uri := range redirectURIs {
		totalLength += len(uri)
	}

	if len(redirectURIs) > MaxRedirectURIs || totalLength > MaxRedirectURIsTotalLength {
		return DynamicClient{}, ErrRedirectURIsTooLarge
	}

	issuedAt := s.now()
	expiresAt := issuedAt.Add(s.dynamicClientTTL)

	clientID := s.seal(prefixClient, clientPayload{
		RedirectURIs: redirectURIs,
		IssuedAt:     issuedAt.Unix(),
		ExpiresAt:    expiresAt.Unix(),
	})

	return DynamicClient{
		ClientID:     clientID,
		RedirectURIs: redirectURIs,
		IssuedAt:     time.Unix(issuedAt.Unix(), 0),
		ExpiresAt:    time.Unix(expiresAt.Unix(), 0),
	}, nil
}

func (s *Service) LookupClient(clientID string) (DynamicClient, bool) {
	var payload clientPayload
	if !s.open(prefixClient, clientID, &payload) || s.expired(payload.ExpiresAt) {
		return DynamicClient{}, false
	}

	return DynamicClient{
		ClientID:     clientID,
		RedirectURIs: payload.RedirectURIs,
		IssuedAt:     time.Unix(payload.IssuedAt, 0),
		ExpiresAt:    time.Unix(payload.ExpiresAt, 0),
	}, true
}

func (s *Service) IsRedirectURIAllowed(clientID, redirectURI string) bool {
	client, ok := s.LookupClient(clientID)
	if !ok || redirectURI == "" {
		return false
	}

	for _, registered := range client.RedirectURIs {
		if registered == redirectURI {
			return true
		}
	}

	return false
}

// DynamicClientLabel returns a short, stable identifier for a dynamic client, used in place of
// its (long) client_id inside access tokens and logs.
func DynamicClientLabel(clientID string) string {
	return "dynamic-" + hex.EncodeToString(hashClientID(clientID))[:16]
}

// LooksLikeToken reports whether value has the access-token prefix, letting the auth middleware
// skip decryption for API keys and JWTs.
func LooksLikeToken(value string) bool {
	return strings.HasPrefix(value, prefixToken)
}

func (s *Service) expired(expiresAt int64) bool {
	return s.now().After(time.Unix(expiresAt, 0))
}

func (s *Service) markCodeUsed(id string, expiresAt time.Time) bool {
	s.usedCodesMu.Lock()
	defer s.usedCodesMu.Unlock()

	now := s.now()
	if now.Sub(s.lastCodePurge) > usedCodePurgeInterval {
		for usedID, usedExpiry := range s.usedCodes {
			if now.After(usedExpiry) {
				delete(s.usedCodes, usedID)
			}
		}

		s.lastCodePurge = now
	}

	if _, used := s.usedCodes[id]; used {
		return false
	}

	s.usedCodes[id] = expiresAt

	return true
}

func (s *Service) seal(prefix string, payload any) string {
	plaintext, err := json.Marshal(payload)
	if err != nil {
		// The payload types are fixed structs of strings, byte slices and integers.
		panic(err)
	}

	nonce := make([]byte, s.aead.NonceSize())
	_, _ = rand.Read(nonce)

	sealed := s.aead.Seal(nonce, nonce, plaintext, []byte(prefix))

	return prefix + base64.RawURLEncoding.EncodeToString(sealed)
}

func (s *Service) open(prefix, value string, payload any) bool {
	encoded, ok := strings.CutPrefix(value, prefix)
	if !ok || len(encoded) > maxSealedLength {
		return false
	}

	sealed, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(sealed) < s.aead.NonceSize() {
		return false
	}

	nonceSize := s.aead.NonceSize()

	plaintext, err := s.aead.Open(nil, sealed[:nonceSize], sealed[nonceSize:], []byte(prefix))
	if err != nil {
		return false
	}

	return json.Unmarshal(plaintext, payload) == nil
}

func hashClientID(clientID string) []byte {
	sum := sha256.Sum256([]byte(clientID))

	return sum[:]
}

func randomID() string {
	id := make([]byte, 16)
	_, _ = rand.Read(id)

	return base64.RawURLEncoding.EncodeToString(id)
}
