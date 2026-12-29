package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/domain"
)

const (
	testCookieName  = "KLUBOK_SID"
	testCookieValue = "valid-session"
	testUserID      = "user-1"
)

func newTestClaims() domain.Claims {
	return domain.Claims{
		SessionID: domain.SessionID("session-1"),
		UserID:    domain.UserID(testUserID),
	}
}

type authenticatorFunc = AuthenticateFunc

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *jsonRPCError   `json:"error"`
}

type jsonRPCError struct {
	Code    int64  `json:"code"`
	Message string `json:"message"`
}

func newMCPPostRequest(t *testing.T, body string) *http.Request {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")

	return req
}

func serveMCP(handler http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	return rec
}

func validCookie() *http.Cookie {
	return &http.Cookie{Name: testCookieName, Value: testCookieValue}
}

func decodeJSONRPCResponse(t *testing.T, rec *httptest.ResponseRecorder) jsonRPCResponse {
	t.Helper()

	var resp jsonRPCResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp), "body: %s", rec.Body.String())

	return resp
}

func addTestTool(server *sdkmcp.Server, called *bool) {
	server.AddTool(&sdkmcp.Tool{
		Name:        "test_echo",
		Description: "Возвращает пользователя из контекста запроса",
		InputSchema: map[string]any{"type": "object"},
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
		if called != nil {
			*called = true
		}

		claims, err := domain.ClaimsFromContext(ctx)
		if err != nil {
			return nil, fmt.Errorf("получить claims из контекста: %w", err)
		}

		return &sdkmcp.CallToolResult{
			Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: string(claims.UserID)}},
		}, nil
	})
}

func TestHandlerAuthentication(t *testing.T) {
	const initBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`

	errNotFound := fmt.Errorf("find session by cid: %w", domain.ErrSessionNotFound)
	errInternal := errors.New("database unavailable")

	tests := []struct {
		name          string
		body          string
		cookie        *http.Cookie
		authErr       error
		wantStatus    int
		wantAuthCalls int
	}{
		{
			name:       "без cookie — 401 до JSON-RPC",
			body:       initBody,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "без cookie и некорректный JSON — 401 до JSON-RPC",
			body:       `{"jsonrpc":`,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:          "неизвестная cookie — 401",
			body:          initBody,
			cookie:        &http.Cookie{Name: testCookieName, Value: "unknown"},
			authErr:       errNotFound,
			wantStatus:    http.StatusUnauthorized,
			wantAuthCalls: 1,
		},
		{
			name:          "истёкшая cookie — 401",
			body:          initBody,
			cookie:        &http.Cookie{Name: testCookieName, Value: "expired"},
			authErr:       errNotFound,
			wantStatus:    http.StatusUnauthorized,
			wantAuthCalls: 1,
		},
		{
			name:          "внутренняя ошибка аутентификации — 500",
			body:          initBody,
			cookie:        &http.Cookie{Name: testCookieName, Value: "broken"},
			authErr:       errInternal,
			wantStatus:    http.StatusInternalServerError,
			wantAuthCalls: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			authCalls := 0
			auth := authenticatorFunc(func(_ context.Context, rawCookie string) (domain.Claims, error) {
				authCalls++

				if rawCookie == testCookieValue {
					return newTestClaims(), nil
				}
				if tt.authErr != nil {
					return domain.Claims{}, tt.authErr
				}

				return domain.Claims{}, errNotFound
			})

			var toolCalled bool
			handler := NewHandler(auth, Config{
				CookieName: testCookieName,
				ConfigureServer: func(server *sdkmcp.Server) {
					addTestTool(server, &toolCalled)
				},
			})

			req := newMCPPostRequest(t, tt.body)
			if tt.cookie != nil {
				req.AddCookie(tt.cookie)
			}

			rec := serveMCP(handler, req)

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Equal(t, tt.wantAuthCalls, authCalls)
			assert.False(t, toolCalled)
			if tt.wantStatus == http.StatusUnauthorized {
				assert.Contains(t, rec.Body.String(), http.StatusText(http.StatusUnauthorized))
			}
		})
	}
}

func TestHandlerMCPStatelessFlow(t *testing.T) {
	auth := authenticatorFunc(func(_ context.Context, rawCookie string) (domain.Claims, error) {
		if rawCookie == testCookieValue {
			return newTestClaims(), nil
		}

		return domain.Claims{}, fmt.Errorf("find session by cid: %w", domain.ErrSessionNotFound)
	})

	newHandler := func() *Handler {
		return NewHandler(auth, Config{
			CookieName:   testCookieName,
			MaxBodyBytes: 1 << 20,
			ConfigureServer: func(server *sdkmcp.Server) {
				addTestTool(server, nil)
			},
		})
	}

	firstReplica := newHandler()
	secondReplica := newHandler()

	const (
		initializeBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`
		listToolsBody  = `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`
		callToolBody   = `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"test_echo","arguments":{}}}`
	)

	tests := []struct {
		name        string
		handler     *Handler
		cookie      *http.Cookie
		body        string
		wantStatus  int
		wantID      string
		checkResult func(t *testing.T, result json.RawMessage)
	}{
		{
			name:       "initialize на первой реплике",
			handler:    firstReplica,
			cookie:     validCookie(),
			body:       initializeBody,
			wantStatus: http.StatusOK,
			wantID:     "1",
			checkResult: func(t *testing.T, result json.RawMessage) {
				t.Helper()

				var got struct {
					ProtocolVersion string `json:"protocolVersion"`
					ServerInfo      struct {
						Name    string `json:"name"`
						Version string `json:"version"`
					} `json:"serverInfo"`
				}
				require.NoError(t, json.Unmarshal(result, &got))
				assert.Equal(t, serverName, got.ServerInfo.Name)
				assert.NotEmpty(t, got.ServerInfo.Version)
				assert.NotEmpty(t, got.ProtocolVersion)
			},
		},
		{
			name:       "tools/list на второй реплике без MCP-сессии",
			handler:    secondReplica,
			cookie:     validCookie(),
			body:       listToolsBody,
			wantStatus: http.StatusOK,
			wantID:     "2",
			checkResult: func(t *testing.T, result json.RawMessage) {
				t.Helper()

				var got struct {
					Tools []struct {
						Name        string         `json:"name"`
						Description string         `json:"description"`
						InputSchema map[string]any `json:"inputSchema"`
					} `json:"tools"`
				}
				require.NoError(t, json.Unmarshal(result, &got))
				require.Len(t, got.Tools, 1)
				assert.Equal(t, "test_echo", got.Tools[0].Name)
				assert.NotEmpty(t, got.Tools[0].Description)
				assert.Equal(t, "object", got.Tools[0].InputSchema["type"])
			},
		},
		{
			name:       "tools/call на второй реплике без состояния MCP-сессии",
			handler:    secondReplica,
			cookie:     validCookie(),
			body:       callToolBody,
			wantStatus: http.StatusOK,
			wantID:     "3",
			checkResult: func(t *testing.T, result json.RawMessage) {
				t.Helper()

				var got struct {
					Content []struct {
						Type string `json:"type"`
						Text string `json:"text"`
					} `json:"content"`
					IsError bool `json:"isError"`
				}
				require.NoError(t, json.Unmarshal(result, &got))
				require.NotEmpty(t, got.Content)
				assert.Equal(t, "text", got.Content[0].Type)
				assert.Equal(t, testUserID, got.Content[0].Text)
				assert.False(t, got.IsError)
			},
		},
		{
			name:       "повторный запрос без cookie — 401",
			handler:    secondReplica,
			body:       listToolsBody,
			wantStatus: http.StatusUnauthorized,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := newMCPPostRequest(t, tt.body)
			if tt.cookie != nil {
				req.AddCookie(tt.cookie)
			}

			rec := serveMCP(tt.handler, req)

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.NotContains(t, rec.Header().Get("Content-Type"), "text/event-stream")

			if tt.wantStatus == http.StatusUnauthorized {
				return
			}

			assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
			assert.Empty(t, rec.Header().Get("Mcp-Session-Id"))

			resp := decodeJSONRPCResponse(t, rec)
			assert.Equal(t, "2.0", resp.JSONRPC)
			assert.Equal(t, tt.wantID, string(resp.ID))
			require.Nil(t, resp.Error)
			require.NotEmpty(t, resp.Result)

			if tt.checkResult != nil {
				tt.checkResult(t, resp.Result)
			}
		})
	}
}

func TestHandlerProtocolErrors(t *testing.T) {
	auth := authenticatorFunc(func(_ context.Context, rawCookie string) (domain.Claims, error) {
		if rawCookie == testCookieValue {
			return newTestClaims(), nil
		}

		return domain.Claims{}, fmt.Errorf("find session by cid: %w", domain.ErrSessionNotFound)
	})
	handler := NewHandler(auth, Config{
		CookieName:   testCookieName,
		MaxBodyBytes: 1 << 20,
	})

	tests := []struct {
		name          string
		body          string
		wantStatus    int
		wantErrorCode int64
		wantID        string
		wantEmptyBody bool
	}{
		{
			name:          "синтаксически некорректный JSON",
			body:          `{"jsonrpc":`,
			wantStatus:    http.StatusBadRequest,
			wantErrorCode: jsonrpc.CodeParseError,
			wantID:        "null",
		},
		{
			name:          "пустое тело",
			body:          "",
			wantStatus:    http.StatusBadRequest,
			wantErrorCode: jsonrpc.CodeParseError,
			wantID:        "null",
		},
		{
			name:          "JSON не является JSON-RPC запросом",
			body:          `{"foo":"bar"}`,
			wantStatus:    http.StatusBadRequest,
			wantErrorCode: jsonrpc.CodeInvalidRequest,
			wantID:        "null",
		},
		{
			name:          "неизвестный JSON-RPC метод",
			body:          `{"jsonrpc":"2.0","id":7,"method":"unknown/method","params":{}}`,
			wantStatus:    http.StatusBadRequest,
			wantErrorCode: jsonrpc.CodeMethodNotFound,
			wantID:        "7",
		},
		{
			name:          "вызов без обязательных params",
			body:          `{"jsonrpc":"2.0","id":8,"method":"tools/call"}`,
			wantStatus:    http.StatusBadRequest,
			wantErrorCode: jsonrpc.CodeInvalidRequest,
			wantID:        "8",
		},
		{
			name:          "уведомление с id",
			body:          `{"jsonrpc":"2.0","id":9,"method":"notifications/initialized"}`,
			wantStatus:    http.StatusBadRequest,
			wantErrorCode: jsonrpc.CodeInvalidRequest,
			wantID:        "9",
		},
		{
			name:          "запрос без id",
			body:          `{"jsonrpc":"2.0","method":"tools/list","params":{}}`,
			wantStatus:    http.StatusBadRequest,
			wantErrorCode: jsonrpc.CodeInvalidRequest,
			wantID:        "null",
		},
		{
			name:          "неизвестный инструмент",
			body:          `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"missing","arguments":{}}}`,
			wantStatus:    http.StatusOK,
			wantErrorCode: jsonrpc.CodeInvalidParams,
			wantID:        "10",
		},
		{
			name:          "неизвестное уведомление без id",
			body:          `{"jsonrpc":"2.0","method":"unknown/notification"}`,
			wantStatus:    http.StatusAccepted,
			wantEmptyBody: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := newMCPPostRequest(t, tt.body)
			req.AddCookie(validCookie())

			rec := serveMCP(handler, req)

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.NotContains(t, rec.Header().Get("Content-Type"), "text/event-stream")
			assert.Empty(t, rec.Header().Get("Mcp-Session-Id"))

			if tt.wantEmptyBody {
				assert.Empty(t, rec.Body.String())
				return
			}

			assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))

			resp := decodeJSONRPCResponse(t, rec)
			assert.Equal(t, "2.0", resp.JSONRPC)
			assert.Equal(t, tt.wantID, string(resp.ID))
			require.NotNil(t, resp.Error)
			assert.Equal(t, tt.wantErrorCode, resp.Error.Code)
			assert.NotEmpty(t, resp.Error.Message)
			assert.Empty(t, resp.Result)
		})
	}
}

// FuzzHandlerJSONRPCBody проверяет, что разбор произвольного тела запроса
// не паникует, не отдаёт 5xx и не открывает SSE-поток.
func FuzzHandlerJSONRPCBody(f *testing.F) {
	for _, seed := range []string{
		"",
		"{",
		"{}",
		"null",
		"[]",
		`{"jsonrpc":`,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"test_echo","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"unknown/method","params":{}}`,
		`{"jsonrpc":"2.0","method":"unknown/notification"}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		strings.Repeat(" ", 64),
	} {
		f.Add([]byte(seed))
	}

	auth := authenticatorFunc(func(_ context.Context, rawCookie string) (domain.Claims, error) {
		if rawCookie == testCookieValue {
			return newTestClaims(), nil
		}

		return domain.Claims{}, fmt.Errorf("find session by cid: %w", domain.ErrSessionNotFound)
	})
	handler := NewHandler(auth, Config{
		CookieName:   testCookieName,
		MaxBodyBytes: 64 * 1024,
		ConfigureServer: func(server *sdkmcp.Server) {
			addTestTool(server, nil)
		},
	})

	f.Fuzz(func(t *testing.T, body []byte) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/mcp", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.AddCookie(validCookie())

		rec := serveMCP(handler, req)

		assert.Less(t, rec.Code, http.StatusInternalServerError)
		assert.NotContains(t, rec.Header().Get("Content-Type"), "text/event-stream")
		if rec.Code == http.StatusAccepted {
			assert.Empty(t, rec.Body.String())
			return
		}
		if rec.Header().Get("Content-Type") == "application/json" {
			assert.True(t, json.Valid(rec.Body.Bytes()), "invalid JSON response for body %q: %s", body, rec.Body.String())
		}
	})
}
