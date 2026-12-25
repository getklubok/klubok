package sso

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testClientID = "test-client"

func TestOIDCProvider_Authenticate(t *testing.T) {
	tests := []struct {
		name         string
		claims       func(issuer string) map[string]any
		token        func(t *testing.T, ts *oidcTestServer) string
		emptyIDToken bool
		nonce        string
		want         Claims
		wantErr      string
	}{
		{
			name:   "verified token claims are extracted",
			claims: func(issuer string) map[string]any { return testClaims(issuer, "nonce-1") },
			nonce:  "nonce-1",
			want: Claims{
				Sub:               "sub-1",
				Email:             "user@example.com",
				PreferredUsername: "alice",
			},
		},
		{
			name:    "nonce mismatch is rejected",
			claims:  func(issuer string) map[string]any { return testClaims(issuer, "token-nonce") },
			nonce:   "request-nonce",
			wantErr: "invalid nonce",
		},
		{
			name:    "missing id_token is rejected",
			nonce:   "nonce-1",
			wantErr: "id_token missing in token response",
		},
		{
			name:         "empty id_token is rejected",
			emptyIDToken: true,
			nonce:        "nonce-1",
			wantErr:      "id_token missing in token response",
		},
		{
			name: "missing sub is rejected",
			claims: func(issuer string) map[string]any {
				claims := testClaims(issuer, "nonce-1")
				delete(claims, "sub")

				return claims
			},
			nonce:   "nonce-1",
			wantErr: "sub or email missing in claims",
		},
		{
			name: "missing email is rejected",
			claims: func(issuer string) map[string]any {
				claims := testClaims(issuer, "nonce-1")
				delete(claims, "email")

				return claims
			},
			nonce:   "nonce-1",
			wantErr: "sub or email missing in claims",
		},
		{
			name: "token signed by another key is rejected",
			token: func(t *testing.T, ts *oidcTestServer) string {
				t.Helper()

				return signToken(t, attackRSAKey(t), map[string]any{"alg": "RS256", "typ": "JWT", "kid": "test-key"}, testClaims(ts.srv.URL, "nonce-1"))
			},
			nonce:   "nonce-1",
			wantErr: "verify id_token",
		},
		{
			name: "foreign audience is rejected",
			claims: func(issuer string) map[string]any {
				claims := testClaims(issuer, "nonce-1")
				claims["aud"] = "other-client"

				return claims
			},
			nonce:   "nonce-1",
			wantErr: "verify id_token",
		},
		{
			name: "foreign issuer is rejected",
			claims: func(issuer string) map[string]any {
				claims := testClaims(issuer, "nonce-1")
				claims["iss"] = "https://evil.example"

				return claims
			},
			nonce:   "nonce-1",
			wantErr: "verify id_token",
		},
		{
			name: "unsigned token with alg none is rejected",
			token: func(t *testing.T, ts *oidcTestServer) string {
				t.Helper()

				header, err := json.Marshal(map[string]any{"alg": "none", "typ": "JWT"})
				require.NoError(t, err)

				payload, err := json.Marshal(testClaims(ts.srv.URL, "nonce-1"))
				require.NoError(t, err)

				return base64.RawURLEncoding.EncodeToString(header) + "." +
					base64.RawURLEncoding.EncodeToString(payload) + "."
			},
			nonce:   "nonce-1",
			wantErr: "verify id_token",
		},
		{
			name: "expired token is rejected by the library verifier",
			claims: func(issuer string) map[string]any {
				claims := testClaims(issuer, "nonce-1")
				claims["exp"] = time.Now().Add(-time.Hour).Unix()

				return claims
			},
			nonce:   "nonce-1",
			wantErr: "token is expired",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ts := newOIDCTestServer(t)
			ts.emptyIDToken = tt.emptyIDToken
			switch {
			case tt.token != nil:
				ts.idToken = tt.token(t, ts)
			case tt.claims != nil:
				ts.idToken = signToken(t, testRSAKey(t), jwtHeader("test-key"), tt.claims(ts.srv.URL))
			}

			provider := ts.provider(t)

			got, err := provider.Authenticate(context.Background(), "code", tt.nonce)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				assert.Empty(t, got)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestOIDCProvider_AuthenticateExchangeError(t *testing.T) {
	ts := newOIDCTestServer(t)
	ts.idToken = signToken(t, testRSAKey(t), jwtHeader("test-key"), testClaims(ts.srv.URL, "nonce-1"))

	provider := ts.provider(t)
	ts.tokenStatus = http.StatusInternalServerError

	_, err := provider.Authenticate(context.Background(), "code", "nonce-1")
	require.ErrorContains(t, err, "exchange code")
}

func TestNewOIDCProvider_DiscoveryError(t *testing.T) {
	ts := newOIDCTestServer(t)
	ts.discoveryStatus = http.StatusNotFound

	_, err := NewOIDCProvider(context.Background(), Config{
		IssuerURL:    ts.srv.URL,
		ClientID:     testClientID,
		ClientSecret: "secret",
		RedirectURL:  "http://localhost/callback",
	})
	require.ErrorContains(t, err, "oidc discovery")
}

func TestOIDCProvider_AuthCodeURL(t *testing.T) {
	ts := newOIDCTestServer(t)

	raw := ts.provider(t).AuthCodeURL("state-1", "nonce-1")

	u, err := url.Parse(raw)
	require.NoError(t, err)

	query := u.Query()
	assert.Equal(t, "state-1", query.Get("state"))
	assert.Equal(t, "nonce-1", query.Get("nonce"))
	assert.Equal(t, testClientID, query.Get("client_id"))
	assert.Equal(t, "http://localhost/callback", query.Get("redirect_uri"))
	assert.ElementsMatch(t, []string{"openid", "email", "profile"}, strings.Fields(query.Get("scope")))
}

func testClaims(issuer, nonce string) map[string]any {
	return map[string]any{
		"iss":                issuer,
		"aud":                testClientID,
		"sub":                "sub-1",
		"email":              "user@example.com",
		"preferred_username": "alice",
		"nonce":              nonce,
		"iat":                time.Now().Add(-time.Minute).Unix(),
		"exp":                time.Now().Add(time.Hour).Unix(),
	}
}

var (
	testKeyOnce   sync.Once       //nolint:gochecknoglobals // it's ok
	testKey       *rsa.PrivateKey //nolint:gochecknoglobals // it's ok
	errTestKeyGen error

	attackKeyOnce sync.Once       //nolint:gochecknoglobals // it's ok
	attackKey     *rsa.PrivateKey //nolint:gochecknoglobals // it's ok
	errAttackKey  error
)

// testRSAKey генерирует ключ один раз на пакет: генерация 2048 бит заметно медленная.
func testRSAKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()

	testKeyOnce.Do(func() {
		testKey, errTestKeyGen = rsa.GenerateKey(rand.Reader, 2048)
	})
	require.NoError(t, errTestKeyGen)

	return testKey
}

// attackRSAKey — второй ключ, которого нет в JWKS: им подписан негативный токен.
func attackRSAKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()

	attackKeyOnce.Do(func() {
		attackKey, errAttackKey = rsa.GenerateKey(rand.Reader, 2048)
	})
	require.NoError(t, errAttackKey)

	return attackKey
}

type oidcTestServer struct {
	srv *httptest.Server

	idToken         string
	emptyIDToken    bool
	discoveryStatus int
	tokenStatus     int
}

// newOIDCTestServer поднимает локальный OIDC-провайдер (discovery, token, JWKS).
func newOIDCTestServer(t *testing.T) *oidcTestServer {
	t.Helper()

	key := testRSAKey(t)

	ts := &oidcTestServer{}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		if ts.discoveryStatus != 0 {
			w.WriteHeader(ts.discoveryStatus)

			return
		}

		writeJSON(w, map[string]any{
			"issuer":                                ts.srv.URL,
			"authorization_endpoint":                ts.srv.URL + "/auth",
			"token_endpoint":                        ts.srv.URL + "/token",
			"jwks_uri":                              ts.srv.URL + "/jwks",
			"response_types_supported":              []string{"code"},
			"subject_types_supported":               []string{"public"},
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"keys": []map[string]any{{
				"kty": "RSA",
				"kid": "test-key",
				"use": "sig",
				"alg": "RS256",
				"n":   base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
			}},
		})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		if ts.tokenStatus != 0 {
			w.WriteHeader(ts.tokenStatus)

			return
		}

		response := map[string]any{
			"access_token": "access-token",
			"token_type":   "Bearer",
			"expires_in":   3600,
		}
		if ts.idToken != "" || ts.emptyIDToken {
			response["id_token"] = ts.idToken
		}

		writeJSON(w, response)
	})

	ts.srv = httptest.NewServer(mux)
	t.Cleanup(ts.srv.Close)

	return ts
}

func (ts *oidcTestServer) provider(t *testing.T) *OIDCProvider {
	t.Helper()

	provider, err := NewOIDCProvider(context.Background(), Config{
		IssuerURL:    ts.srv.URL,
		ClientID:     testClientID,
		ClientSecret: "secret",
		RedirectURL:  "http://localhost/callback",
	})
	require.NoError(t, err)

	return provider
}

func writeJSON(w http.ResponseWriter, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

func jwtHeader(kid string) map[string]any {
	return map[string]any{
		"alg": "RS256",
		"typ": "JWT",
		"kid": kid,
	}
}

func signToken(t *testing.T, key *rsa.PrivateKey, header, claims map[string]any) string {
	t.Helper()

	headerJSON, err := json.Marshal(header)
	require.NoError(t, err)

	payload, err := json.Marshal(claims)
	require.NoError(t, err)

	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(signingInput))

	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	require.NoError(t, err)

	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature)
}
