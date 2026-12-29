package application

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ogen-go/ogen/middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"klubok/internal/restapi/handler"
)

func TestInitTracer(t *testing.T) {
	t.Run("disabled returns nil middleware and cleanup", func(t *testing.T) {
		cfg := &Configuration{}

		mw, cleanup, err := initTracer(t.Context(), cfg, zap.NewNop())
		require.NoError(t, err)
		assert.Nil(t, mw)
		assert.Nil(t, cleanup)
	})

	t.Run("enabled returns middleware and cleanup", func(t *testing.T) {
		core, logs := observer.New(zapcore.InfoLevel)
		cfg := &Configuration{
			HTTP: HTTPServer{WriteTimeout: time.Second},
			Tracer: Tracer{
				Enabled:       true,
				Endpoint:      "127.0.0.1:4318",
				Insecure:      true,
				SamplerRatio:  1,
				ExportTimeout: time.Second,
			},
		}

		mw, cleanup, err := initTracer(t.Context(), cfg, zap.New(core))
		require.NoError(t, err)
		require.NotNil(t, mw)
		require.NotNil(t, cleanup)

		cleanup()
		assert.Empty(t, logs.FilterMessage("tracer shutdown failed").All())
	})
}

func TestHTTPToOgenMiddleware(t *testing.T) {
	errNext := errors.New("next failed")

	tests := []struct {
		name       string
		nextErr    error
		wantStatus int
	}{
		{name: "success", nextErr: nil, wantStatus: http.StatusOK},
		{name: "error", nextErr: errNext, wantStatus: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var captured *httptest.ResponseRecorder

			httpMw := func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					captured, _ = w.(*httptest.ResponseRecorder)
					next.ServeHTTP(w, r)
				})
			}

			rawReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/test", nil)
			next := func(req middleware.Request) (middleware.Response, error) {
				assert.Same(t, rawReq, req.Raw)

				return middleware.Response{Type: "ok"}, tt.nextErr
			}

			resp, err := httpToOgenMiddleware(httpMw)(middleware.Request{Raw: rawReq}, next)
			require.NoError(t, err)
			assert.Equal(t, "ok", resp.Type)
			require.NotNil(t, captured)
			assert.Equal(t, tt.wantStatus, captured.Code)

			if tt.nextErr != nil {
				assert.Contains(t, captured.Body.String(), tt.nextErr.Error())
			}
		})
	}
}

func TestNewOASServer(t *testing.T) {
	apiHandler := handler.NewHandler(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	securityHandler := handler.NewSecurity(nil, nil, zap.NewNop())
	manager := NewMiddlewareManager(&Configuration{}, func(h http.Handler) http.Handler { return h }, nil)

	srv, err := newOASServer(apiHandler, securityHandler, manager)
	require.NoError(t, err)
	assert.NotNil(t, srv)
}

func TestBuildApp_FeaturesAndCleanup(t *testing.T) {
	tests := []struct {
		name         string
		environment  string
		devLogin     bool
		wantDevLogin bool
	}{
		{
			name:         "local with dev login enabled",
			environment:  "local",
			devLogin:     true,
			wantDevLogin: true,
		},
		{
			name:         "local with dev login disabled",
			environment:  "local",
			devLogin:     false,
			wantDevLogin: false,
		},
		{
			name:         "prod ignores dev login",
			environment:  "prod",
			devLogin:     true,
			wantDevLogin: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := newBuildAppTestConfig(t)
			cfg.Environment = tt.environment
			cfg.Feature.DevLogin.Enabled = tt.devLogin
			cfg.Feature.Auth.Email.Enabled = true
			cfg.Mailer = Mailer{
				Host:              "smtp.example.com",
				Port:              465,
				Username:          "no-reply@example.com",
				Password:          "secret",
				From:              "Klubok <no-reply@example.com>",
				SendInterval:      time.Minute,
				ChannelBufferSize: 10,
			}

			core, logs := observer.New(zapcore.InfoLevel)

			stack, err := buildApp(t.Context(), cfg, zap.New(core), nil)
			require.NoError(t, err)
			require.NotNil(t, stack)

			stopped := false
			defer func() {
				if !stopped {
					stack.stop()
				}
			}()

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/features", nil)
			rec := httptest.NewRecorder()
			stack.mux.ServeHTTP(rec, req)
			require.Equal(t, http.StatusOK, rec.Code)

			assert.Contains(t, rec.Body.String(), `"devLogin":{"enabled":`+boolJSON(tt.wantDevLogin)+`}`)

			stack.stop()
			stopped = true

			assert.False(t, hasGoroutine("service/image.(*cleaner).run"), "image cleaner goroutine leaked")

			for _, msg := range []string{"WebSocket stopped", "User cleaner stopped", "Session updater stopped"} {
				assert.NotEmpty(t, logs.FilterMessage(msg).All(), msg)
			}
		})
	}
}

func TestStartWebSocket(t *testing.T) {
	t.Run("success does not panic", func(t *testing.T) {
		stack := &appStack{wsStart: func() error { return nil }}

		assert.NotPanics(t, func() { startWebSocket(stack) })
	})

	t.Run("error panics", func(t *testing.T) {
		stack := &appStack{wsStart: func() error { return errors.New("listen failed") }}

		assert.PanicsWithError(t, "start websocket: listen failed", func() { startWebSocket(stack) })
	})
}

func TestIsListenError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "server closed is expected", err: http.ErrServerClosed, want: false},
		{name: "other error is reported", err: errors.New("listen failed"), want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isListenError(tt.err))
		})
	}
}

func TestShutdownHTTPServer_NoErrorDoesNotLog(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(srv.Close)

	core, logs := observer.New(zapcore.DebugLevel)
	shutdownHTTPServer(srv.Config, time.Second, zap.New(core))

	assert.Empty(t, logs.FilterMessage("HTTP server shutdown failed").All())
}

func TestBuildApp_MCPFeatureFlag(t *testing.T) {
	tests := []struct {
		name       string
		enabled    bool
		wantStatus int
	}{
		{
			name:       "MCP выключен: /api/mcp отвечает 404",
			enabled:    false,
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "MCP включён: /api/mcp без cookie отвечает 401",
			enabled:    true,
			wantStatus: http.StatusUnauthorized,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := newBuildAppTestConfig(t)
			cfg.Feature.MCP = MCP{
				Enabled:      tt.enabled,
				MaxBodyBytes: 1024,
			}

			stack, err := buildApp(t.Context(), cfg, zap.NewNop(), nil)
			require.NoError(t, err)
			defer stack.stop()

			req := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				"/api/mcp",
				strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`),
			)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")

			rec := httptest.NewRecorder()
			stack.mux.ServeHTTP(rec, req)

			assert.Equal(t, tt.wantStatus, rec.Code)
		})
	}
}

func TestBuildApp_WSFanoutEnabled(t *testing.T) {
	cfg := newBuildAppTestConfig(t)
	cfg.Feature.WSFanout.Enabled = true
	cfg.Redis.Addr = "127.0.0.1:1"

	stack, err := buildApp(t.Context(), cfg, zap.NewNop(), nil)
	require.NoError(t, err)
	require.NotNil(t, stack)

	stack.stop()
}

func TestBuildApp_InitSSOErrorStopsServices(t *testing.T) {
	discovery := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer discovery.Close()

	cfg := newBuildAppTestConfig(t)
	cfg.Feature.Auth.SSO.Enabled = true
	cfg.Feature.Auth.SSO.IssuerURL = discovery.URL
	cfg.Feature.Auth.SSO.ClientID = "client-id"
	cfg.Feature.Auth.SSO.ClientSecret = "client-secret"
	cfg.Feature.Auth.SSO.RedirectURL = "http://localhost/callback"

	core, logs := observer.New(zapcore.InfoLevel)

	stack, err := buildApp(t.Context(), cfg, zap.New(core), nil)
	require.Error(t, err)
	assert.Nil(t, stack)
	assert.Contains(t, err.Error(), "init sso provider")
	assert.False(t, hasGoroutine("service/image.(*cleaner).run"), "image cleaner goroutine leaked")

	for _, msg := range []string{"WebSocket stopped", "User cleaner stopped", "Session updater stopped"} {
		assert.NotEmpty(t, logs.FilterMessage(msg).All(), msg)
	}
}

func hasGoroutine(substr string) bool {
	buf := make([]byte, 1<<20)
	n := runtime.Stack(buf, true)

	return strings.Contains(string(buf[:n]), substr)
}

func boolJSON(v bool) string {
	if v {
		return "true"
	}

	return "false"
}

func newBuildAppTestConfig(t *testing.T) *Configuration {
	t.Helper()

	return &Configuration{
		Environment: "local",
		AppBaseURL:  "http://localhost:5173",
		HTTP: HTTPServer{
			Port:          0,
			RateLimitByIP: 100,
			ReadTimeout:   time.Second,
			WriteTimeout:  time.Second,
			Cookie: Cookie{
				Name:        "KLUBOK_SID",
				ExpiresDays: 365,
				Domain:      "localhost",
			},
		},
		WebSocket: WebSocketServer{Port: 0},
		Postgres: Postgres{
			DSN: PostgresDSN{Database: "klubok"},
		},
		Metrics: Metrics{
			Port:              0,
			ReadTimeout:       time.Second,
			ReadHeaderTimeout: time.Second,
			WriteTimeout:      time.Second,
			IdleTimeout:       time.Second,
		},
		Storage: Storage{
			Provider: "local",
			Local:    StorageLocal{Path: t.TempDir()},
		},
		Images: Images{
			MaxFileSizeBytes:    1 << 20,
			MaxPixels:           1_000_000,
			PreviewMaxSidePx:    250,
			FullscreenMaxSidePx: 2048,
		},
		Diagram: Diagram{MaxImageShapes: 10},
		Feature: Feature{
			FakeAutoAccounts: FakeAutoAccounts{Enabled: true},
			IPMasking: IPMasking{
				V4Octets: 3,
				V6Octets: 7,
			},
		},
	}
}

func TestRun_LoadConfigurationError(t *testing.T) {
	resetConfigEnv(t)

	err := Run()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "load configuration")
}

func TestRun_BuildAppSSOError(t *testing.T) {
	resetConfigEnv(t)
	setValidBaseEnv(t)

	discovery := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer discovery.Close()

	t.Setenv("ENVIRONMENT", "local")
	t.Setenv("STORAGE_LOCAL_PATH", t.TempDir())
	t.Setenv("HTTP_PORT", "99999")
	t.Setenv("WEBSOCKET_PORT", "0")
	t.Setenv("METRICS_PORT", "0")
	t.Setenv("POSTGRES_POOL_MAX_IDLE_CONNS", "0")
	t.Setenv("FEATURE_FAKE_AUTO_ACCOUNTS_ENABLED", "false")
	t.Setenv("FEATURE_AUTH_SSO_ENABLED", "true")
	t.Setenv("FEATURE_AUTH_SSO_ISSUER_URL", discovery.URL)
	t.Setenv("FEATURE_AUTH_SSO_CLIENT_ID", "client-id")
	t.Setenv("FEATURE_AUTH_SSO_CLIENT_SECRET", "client-secret")
	t.Setenv("FEATURE_AUTH_SSO_REDIRECT_URL", "http://localhost/callback")

	err := Run()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "init sso provider")
}

func TestRun_NewDBError(t *testing.T) {
	resetConfigEnv(t)
	setValidBaseEnv(t)

	t.Setenv("ENVIRONMENT", "local")
	t.Setenv("STORAGE_LOCAL_PATH", t.TempDir())
	t.Setenv("POSTGRES_POOL_MAX_OPEN_CONNS", "-1")

	err := Run()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "new db")
}
