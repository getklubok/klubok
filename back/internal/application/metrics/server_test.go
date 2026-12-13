package metrics

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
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

// freeListener открывает слушатель на свободном порту и оставляет его открытым:
// порт остаётся занят этим тестом до Stop сервера, гонки за порт нет.
func freeListener(t *testing.T) net.Listener {
	t.Helper()

	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	return l
}

// readyListener сигнализирует, что http.Server.Serve дошёл до Accept.
type readyListener struct {
	net.Listener

	once  sync.Once
	ready chan struct{}
}

func (l *readyListener) Accept() (net.Conn, error) {
	l.once.Do(func() { close(l.ready) })

	//nolint:wrapcheck // прозрачная обёртка: http.Server проверяет net.Error напрямую
	return l.Listener.Accept()
}

// TestServer_StartStop проверяет полный жизненный цикл сервера метрик:
// эндпоинт /metrics доступен и отдаёт наши метрики, после Stop соединения
// не принимаются, повторный Stop безопасен.
func TestServer_StartStop(t *testing.T) {
	ctx := t.Context()
	m := New(zap.NewNop(), func() int { return 42 }, nil, nil)
	l := &readyListener{
		Listener: freeListener(t),
		ready:    make(chan struct{}),
	}
	addr, ok := l.Addr().(*net.TCPAddr)
	require.True(t, ok, "listener address must be a TCP address")
	port := addr.Port

	s := NewServer(ServerConfig{
		Metrics: m,
		HTTP: ServerConfigHTTP{
			Listener:          l,
			ReadHeaderTimeout: time.Second,
		},
	}, zap.NewNop())

	// Сервер поднялся и отдаёт gauge из замыкания с почтовым каналом.
	select {
	case <-l.ready:
	case <-time.After(2 * time.Second):
		t.Fatal("metrics server did not start serving")
	}

	reqCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	metricsURL := fmt.Sprintf("http://127.0.0.1:%d/metrics", port)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, metricsURL, nil)
	require.NoError(t, err)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Contains(t, string(body), "klubok_email_channel_size")

	s.Stop()

	// После Stop новые соединения не принимаются.
	conn, err := (&net.Dialer{Timeout: 200 * time.Millisecond}).DialContext(
		ctx,
		"tcp",
		fmt.Sprintf("127.0.0.1:%d", port),
	)
	if err == nil {
		_ = conn.Close()
	}

	require.Error(t, err, "metrics server must stop accepting connections")

	// Повторный Stop — безопасный no-op.
	assert.NotPanics(t, s.Stop)
}
