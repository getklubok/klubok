package tracer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	semconv "go.opentelemetry.io/otel/semconv/v1.30.0"

	"klubok/internal/domain"
)

// setupTestProvider подменяет глобальный TracerProvider на SDK с
// in-memory экспортером и возвращает функцию восстановления.
func setupTestProvider(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	return recorder
}

func findAttr(attrs []attribute.KeyValue, key attribute.Key) (attribute.Value, bool) {
	for _, a := range attrs {
		if a.Key == key {
			return a.Value, true
		}
	}

	return attribute.Value{}, false
}

func TestCleanPath(t *testing.T) {
	tests := []struct {
		name string
		path string
		want string
	}{
		{name: "ulid", path: "/api/diagrams/01ARZ3NDEKTSV4RRFFQ69G5FAV", want: "/api/diagrams/:id"},
		{name: "embed token", path: "/embed/abc123", want: "/embed/:token"},
		{name: "static", path: "/assets/app.js", want: "/assets/app.js"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, cleanPath(tt.path))
		})
	}
}

func TestMiddleware_ExcludedPaths(t *testing.T) {
	tests := []struct {
		name      string
		excluded  []string
		path      string
		wantSpans int
	}{
		{name: "excluded path is not traced", excluded: []string{"/health"}, path: "/health", wantSpans: 0},
		{name: "other path is traced", excluded: []string{"/health"}, path: "/api/diagrams", wantSpans: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := setupTestProvider(t)

			called := false
			handler := Middleware("test/http", domain.IPMasker{}, tt.excluded...)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				called = true
				w.WriteHeader(http.StatusOK)
			}))

			req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, tt.path, nil)
			handler.ServeHTTP(httptest.NewRecorder(), req)

			assert.True(t, called, "request must reach next")
			assert.Len(t, recorder.Ended(), tt.wantSpans)
		})
	}
}

func TestMiddleware_Status(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		wantStatus codes.Code
	}{
		{name: "2xx is not an error", status: http.StatusOK, wantStatus: codes.Unset},
		{name: "4xx is not an error", status: http.StatusNotFound, wantStatus: codes.Unset},
		{name: "5xx is an error", status: http.StatusInternalServerError, wantStatus: codes.Error},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := setupTestProvider(t)

			handler := Middleware("test/http", domain.IPMasker{})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
			}))

			req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/any", nil)
			handler.ServeHTTP(httptest.NewRecorder(), req)

			spans := recorder.Ended()
			require.Len(t, spans, 1)
			assert.Equal(t, tt.wantStatus, spans[0].Status().Code)

			status, ok := findAttr(spans[0].Attributes(), semconv.HTTPResponseStatusCodeKey)
			require.True(t, ok)
			assert.Equal(t, int64(tt.status), status.AsInt64())
		})
	}
}

func TestMiddleware_ClientAddressMasking(t *testing.T) {
	tests := []struct {
		name   string
		masker domain.IPMasker
		remote string
		want   string
	}{
		{
			name:   "Masker disabled - full client address",
			masker: domain.IPMasker{Enabled: false, V4Octets: 3, V6Octets: 7},
			remote: "1.2.3.4:5678",
			want:   "1.2.3.4:5678",
		},
		{
			name:   "Masker enabled - truncated ipv4 client address",
			masker: domain.IPMasker{Enabled: true, V4Octets: 3, V6Octets: 7},
			remote: "1.2.3.4:5678",
			want:   "1.2.3.x",
		},
		{
			name:   "Masker enabled - truncated ipv6 client address",
			masker: domain.IPMasker{Enabled: true, V4Octets: 3, V6Octets: 7},
			remote: "[2001:db8:85a3:0:0:8a2e:370:7334]:443",
			want:   "2001:db8:85a3:0:0:8a2e:370:x",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := setupTestProvider(t)

			handler := Middleware("test/http", tt.masker)(http.NotFoundHandler())
			req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/any", nil)
			req.RemoteAddr = tt.remote
			handler.ServeHTTP(httptest.NewRecorder(), req)
			spans := recorder.Ended()
			assert.NotEmpty(t, spans)

			attrs := spans[0].Attributes()
			got, found := findAttr(attrs, "client.address")
			assert.True(t, found, "client.address attribute not found")
			assert.Equal(t, tt.want, got.AsString())
		})
	}
}

// FuzzCleanPath проверяет, что после очистки в имени span'а не остаётся
// ни одной 26-символьной ULID-серии, иначе число операций в трейсере растёт.
func FuzzCleanPath(f *testing.F) {
	for _, seed := range []string{
		"/api/diagrams/01ARZ3NDEKTSV4RRFFQ69G5FAV",
		"/api/users/01ARZ3NDEKTSV4RRFFQ69G5FAV/posts/01BX5ZZKBKACTAV9WEVGEMMVRZ",
		"/embed/abc123",
		"/assets/app.js",
		"",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, path string) {
		assert.NotRegexp(t, ulidRegex, cleanPath(path))
	})
}
