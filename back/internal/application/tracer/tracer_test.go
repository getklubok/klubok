package tracer

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
)

func TestNew(t *testing.T) {
	tests := []struct {
		name string
		cfg  func(endpoint string) Config
	}{
		{
			name: "always sampler",
			cfg: func(endpoint string) Config {
				return Config{
					ServiceName:   "test",
					Endpoint:      endpoint,
					Insecure:      true,
					SamplerRatio:  1,
					ExportTimeout: time.Second,
				}
			},
		},
		{
			name: "never sampler",
			cfg: func(endpoint string) Config {
				return Config{
					ServiceName:  "test",
					Endpoint:     endpoint,
					Insecure:     true,
					SamplerRatio: 0,
				}
			},
		},
		{
			name: "ratio sampler",
			cfg: func(endpoint string) Config {
				return Config{
					ServiceName:   "test",
					Endpoint:      endpoint,
					Insecure:      true,
					SamplerRatio:  0.5,
					ExportTimeout: time.Second,
				}
			},
		},
		{
			name: "default endpoint",
			cfg: func(string) Config {
				return Config{
					ServiceName:  "test",
					SamplerRatio: 1,
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				w.WriteHeader(http.StatusOK)
			}))
			t.Cleanup(srv.Close)

			endpoint := strings.TrimPrefix(srv.URL, "http://")
			endpoint = strings.TrimPrefix(endpoint, "https://")

			previous := otel.GetTracerProvider()
			tp, err := New(t.Context(), tt.cfg(endpoint))
			require.NoError(t, err)
			require.NotNil(t, tp)

			t.Cleanup(func() {
				otel.SetTracerProvider(previous)
				_ = tp.Shutdown(context.Background())
			})
		})
	}
}

func TestNew_Sampler(t *testing.T) {
	tests := []struct {
		name        string
		ratio       float64
		wantSampled bool
	}{
		{name: "always samples", ratio: 1, wantSampled: true},
		{name: "never samples", ratio: 0, wantSampled: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				w.WriteHeader(http.StatusOK)
			}))
			t.Cleanup(srv.Close)

			previous := otel.GetTracerProvider()
			tp, err := New(t.Context(), Config{
				ServiceName:  "test",
				Endpoint:     strings.TrimPrefix(srv.URL, "http://"),
				Insecure:     true,
				SamplerRatio: tt.ratio,
			})
			require.NoError(t, err)
			t.Cleanup(func() {
				otel.SetTracerProvider(previous)
				_ = tp.Shutdown(context.Background())
			})

			_, span := Start(t.Context(), "test-span")
			assert.Equal(t, tt.wantSampled, span.SpanContext().IsSampled())
		})
	}
}

func TestStart(t *testing.T) {
	recorder := setupTestProvider(t)

	_, span := Start(t.Context(), "service.operation")
	span.End()

	spans := recorder.Ended()
	require.Len(t, spans, 1)
	assert.Equal(t, "service.operation", spans[0].Name())
	assert.Equal(t, trace.SpanKindInternal, spans[0].SpanKind())
}
