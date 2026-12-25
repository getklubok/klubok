package yandex

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
)

// MockTransport - мок транспорта для перехвата запросов.
type MockTransport struct {
	RoundTripFunc func(req *http.Request) (*http.Response, error)
}

// RoundTrip - реализация интерфейса http.RoundTripper.
func (m *MockTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return m.RoundTripFunc(req)
}

func TestNewCaptchaService(t *testing.T) {
	srv := NewCaptchaService("key", zap.NewNop())

	assert.Equal(t, defaultTimeout, srv.client.Timeout)
}

func TestCaptchaService_Check(t *testing.T) {
	tests := []struct {
		name      string
		canceled  bool
		transport func(t *testing.T) *MockTransport
		want      bool
	}{
		{
			name: "Should success check token",
			transport: func(t *testing.T) *MockTransport {
				t.Helper()

				return &MockTransport{
					RoundTripFunc: func(req *http.Request) (*http.Response, error) {
						assert.Equal(t, "https://smartcaptcha.cloud.yandex.ru/validate", req.URL.String())
						assert.Equal(t, http.MethodPost, req.Method)
						assert.Equal(t, "application/x-www-form-urlencoded", req.Header.Get("Content-Type"))

						err := req.ParseForm()
						assert.NoError(t, err)

						assert.Equal(t, "key", req.Form.Get("secret"))
						assert.Equal(t, "token-string", req.Form.Get("token"))
						assert.Equal(t, "0.0.0.0", req.Form.Get("ip"))

						return jsonResponse(http.StatusOK, `{
							"status": "ok",
							"message": "success"
						}`), nil
					},
				}
			},
			want: true,
		},
		{
			name: "Should fail check token",
			transport: func(t *testing.T) *MockTransport {
				t.Helper()

				return &MockTransport{
					RoundTripFunc: func(*http.Request) (*http.Response, error) {
						return jsonResponse(http.StatusOK, `{
							"status": "failed",
							"message": ""
						}`), nil
					},
				}
			},
			want: false,
		},
		{
			name: "Should allow access on transport error",
			transport: func(t *testing.T) *MockTransport {
				t.Helper()

				return &MockTransport{
					RoundTripFunc: func(*http.Request) (*http.Response, error) {
						return nil, errors.New("connection reset")
					},
				}
			},
			want: true,
		},
		{
			name: "Should allow access on non JSON body",
			transport: func(t *testing.T) *MockTransport {
				t.Helper()

				return &MockTransport{
					RoundTripFunc: func(*http.Request) (*http.Response, error) {
						return &http.Response{
							StatusCode: http.StatusOK,
							Body:       io.NopCloser(strings.NewReader("<html>oops</html>")),
						}, nil
					},
				}
			},
			want: true,
		},
		{
			name: "Should allow access on status 500",
			transport: func(t *testing.T) *MockTransport {
				t.Helper()

				return &MockTransport{
					RoundTripFunc: func(*http.Request) (*http.Response, error) {
						return &http.Response{
							StatusCode: http.StatusInternalServerError,
							Body:       http.NoBody,
						}, nil
					},
				}
			},
			want: true,
		},
		{
			name:     "Should allow access on canceled context",
			canceled: true,
			transport: func(t *testing.T) *MockTransport {
				t.Helper()

				return &MockTransport{
					RoundTripFunc: func(req *http.Request) (*http.Response, error) {
						return nil, req.Context().Err()
					},
				}
			},
			want: true,
		},
		{
			name: "Should allow access on response body read error",
			transport: func(t *testing.T) *MockTransport {
				t.Helper()

				return &MockTransport{
					RoundTripFunc: func(*http.Request) (*http.Response, error) {
						return &http.Response{
							StatusCode: http.StatusOK,
							Body:       io.NopCloser(iotest.ErrReader(errors.New("read failed"))),
						}, nil
					},
				}
			},
			want: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			if tt.canceled {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			srv := NewCaptchaService("key", zap.NewNop())
			srv.client.Transport = tt.transport(t)

			got := srv.Check(ctx, "token-string", "0.0.0.0")
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestCaptchaService_Timeout(t *testing.T) {
	assert.Equal(t, 3*time.Second, NewCaptchaService("key", zap.NewNop()).client.Timeout)
}

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}
