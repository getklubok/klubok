package metrics

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestServer_Stop(t *testing.T) {
	tests := []struct {
		name string
		s    *Server
	}{
		{
			name: "Nil httpServer does not panic",
			s:    &Server{log: zap.NewNop()},
		},
		{
			name: "Zero value Server does not panic",
			s:    &Server{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.NotPanics(t, func() {
				tt.s.Stop()
			})
		})
	}
}

// freePort занимает свободный порт и сразу освобождает его.
func freePort(t *testing.T) int {
	t.Helper()

	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	addr, ok := l.Addr().(*net.TCPAddr)
	require.True(t, ok, "listener address must be a TCP address")
	port := addr.Port
	require.NoError(t, l.Close())

	return port
}

// TestServer_StartStop проверяет полный жизненный цикл сервера метрик:
// эндпоинт /metrics доступен и отдаёт наши метрики, после Stop соединения
// не принимаются, повторный Stop безопасен.
func TestServer_StartStop(t *testing.T) {
	ctx := t.Context()
	m := New(zap.NewNop(), func() int { return 42 }, nil, nil)
	port := freePort(t)

	s := NewServer(ServerConfig{
		Metrics: m,
		HTTP: ServerConfigHTTP{
			Port:              port,
			ReadHeaderTimeout: time.Second,
		},
	}, zap.NewNop())

	metricsURL := fmt.Sprintf("http://127.0.0.1:%d/metrics", port)

	// Сервер поднялся и отдаёт gauge из замыкания с почтовым каналом.
	require.Eventually(t, func() bool {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, metricsURL, nil)
		if err != nil {
			return false
		}

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return false
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			return false
		}

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return false
		}

		return bytes.Contains(body, []byte("klubok_email_channel_size"))
	}, 2*time.Second, 20*time.Millisecond, "metrics server must serve /metrics with our metrics")

	s.Stop()

	// После Stop новые соединения не принимаются.
	dialer := &net.Dialer{Timeout: 200 * time.Millisecond}
	require.Eventually(t, func() bool {
		conn, err := dialer.DialContext(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			return true
		}
		_ = conn.Close()

		return false
	}, 2*time.Second, 20*time.Millisecond, "metrics server must stop accepting connections")

	// Повторный Stop — безопасный no-op.
	assert.NotPanics(t, s.Stop)
}
