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
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testClientID = "test-client"

func TestOIDCProvider_Authenticate(t *testing.T) {
	tests := []struct {
		name    string
		claims  func(issuer string) map[string]any
		nonce   string
		want    Claims
		wantErr string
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
			name: "expired token is rejected by the library verifier",
			claims: func(issuer string) map[string]any {
				claims := testClaims(issuer, "nonce-1")
				claims["exp"] = time.Now().Add(-time.Hour).Unix()

				return claims
			},
			nonce:   "nonce-1",
			wantErr: "verify id_token",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider := newOIDCTestProvider(t, tt.claims)

			got, err := provider.Authenticate(context.Background(), "code", tt.nonce)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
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

// newOIDCTestProvider поднимает локальный OIDC-провайдер (discovery, token,
// JWKS) и возвращает наш провайдер, смотрящий на него. claims == nil —
// token endpoint отвечает без id_token.
func newOIDCTestProvider(t *testing.T, claims func(issuer string) map[string]any) *OIDCProvider {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	var (
		srv     *httptest.Server
		idToken string
	)

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"issuer":                                srv.URL,
			"authorization_endpoint":                srv.URL + "/auth",
			"token_endpoint":                        srv.URL + "/token",
			"jwks_uri":                              srv.URL + "/jwks",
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
		response := map[string]any{
			"access_token": "access-token",
			"token_type":   "Bearer",
			"expires_in":   3600,
		}
		if idToken != "" {
			response["id_token"] = idToken
		}

		writeJSON(w, response)
	})

	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	if claims != nil {
		idToken = signRS256(t, key, claims(srv.URL))
	}

	provider, err := NewOIDCProvider(context.Background(), Config{
		IssuerURL:    srv.URL,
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

func signRS256(t *testing.T, key *rsa.PrivateKey, claims map[string]any) string {
	t.Helper()

	header, err := json.Marshal(map[string]any{
		"alg": "RS256",
		"typ": "JWT",
		"kid": "test-key",
	})
	require.NoError(t, err)

	payload, err := json.Marshal(claims)
	require.NoError(t, err)

	signingInput := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(signingInput))

	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	require.NoError(t, err)

	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature)
}
