package metrics

import (
	"context"
	"errors"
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
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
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

	once     sync.Once
	ready    chan struct{}
	doneOnce sync.Once
	done     chan struct{}
}

func (l *readyListener) Accept() (net.Conn, error) {
	l.once.Do(func() { close(l.ready) })

	conn, err := l.Listener.Accept()
	if err != nil && l.done != nil {
		l.doneOnce.Do(func() { close(l.done) })
	}

	//nolint:wrapcheck // прозрачная обёртка: http.Server проверяет net.Error напрямую
	return conn, err
}

type errorListener struct {
	net.Listener

	err      error
	accepted chan struct{}
	once     sync.Once
}

func (l *errorListener) Accept() (net.Conn, error) {
	l.once.Do(func() { close(l.accepted) })

	return nil, l.err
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

	// После Stop новые соединения не принимаются. Ядро может ещё короткое
	// время завершать handshake по закрытому слушателю, поэтому ждём отказа.
	require.Eventually(t, func() bool {
		conn, err := (&net.Dialer{Timeout: 200 * time.Millisecond}).DialContext(
			ctx,
			"tcp",
			fmt.Sprintf("127.0.0.1:%d", port),
		)
		if err != nil {
			return true
		}

		_ = conn.Close()

		return false
	}, time.Second, 10*time.Millisecond, "metrics server must stop accepting connections")

	// Повторный Stop — безопасный no-op.
	assert.NotPanics(t, s.Stop)
}

func TestServer_LogsServeErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantLogMsg bool
	}{
		{
			name:       "non-server error is logged",
			err:        errors.New("accept failed"),
			wantLogMsg: true,
		},
		{
			name:       "http.ErrServerClosed is not logged",
			err:        http.ErrServerClosed,
			wantLogMsg: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			core, logs := observer.New(zapcore.DebugLevel)
			l := &errorListener{
				Listener: freeListener(t),
				err:      tt.err,
				accepted: make(chan struct{}),
			}
			t.Cleanup(func() { _ = l.Close() })

			m := New(zap.NewNop(), func() int { return 0 }, nil, nil)
			NewServer(ServerConfig{
				Metrics: m,
				HTTP:    ServerConfigHTTP{Listener: l},
			}, zap.New(core))

			select {
			case <-l.accepted:
			case <-time.After(time.Second):
				t.Fatal("metrics server did not start accepting")
			}

			if tt.wantLogMsg {
				require.Eventually(t, func() bool {
					return logs.FilterMessage("Metrics listen").Len() == 1
				}, time.Second, time.Millisecond)

				return
			}

			time.Sleep(50 * time.Millisecond)
			assert.Equal(t, 0, logs.FilterMessage("Metrics listen").Len())
		})
	}
}

func TestServer_StopDoesNotLogErrors(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	l := &readyListener{
		Listener: freeListener(t),
		ready:    make(chan struct{}),
		done:     make(chan struct{}),
	}

	m := New(zap.NewNop(), func() int { return 0 }, nil, nil)
	s := NewServer(ServerConfig{
		Metrics: m,
		HTTP:    ServerConfigHTTP{Listener: l},
	}, zap.New(core))

	select {
	case <-l.ready:
	case <-time.After(time.Second):
		t.Fatal("metrics server did not start serving")
	}

	s.Stop()

	select {
	case <-l.done:
	case <-time.After(time.Second):
		t.Fatal("metrics server did not stop serving")
	}

	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, 0, logs.FilterMessage("Metrics listen").Len())
	assert.Equal(t, 0, logs.FilterMessage("Metrics stop").Len())
}
