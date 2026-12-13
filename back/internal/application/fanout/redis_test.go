package fanout

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// requireClosed ждёт закрытия out, не опрашивая канал по таймеру.
// requireClosed ждёт закрытия out, вычитывая возможные значения до закрытия.
func requireClosed(t *testing.T, out <-chan string) {
	t.Helper()

	timer := time.NewTimer(time.Second)
	defer timer.Stop()

	for {
		select {
		case _, ok := <-out:
			if !ok {
				return
			}
		case <-timer.C:
			t.Fatal("output channel was not closed")
		}
	}
}

func TestNewRedisTransport(t *testing.T) {
	const channel = "test:channel"

	t.Run("publish sends payload to channel", func(t *testing.T) {
		srv, addr := startFakeRedis(t)
		rdb := redis.NewClient(&redis.Options{Addr: addr, Protocol: 2})
		t.Cleanup(func() { _ = rdb.Close() })

		publish, _ := NewRedisTransport(rdb, channel)
		require.NoError(t, publish(t.Context(), []byte("payload-1")))

		select {
		case got := <-srv.published:
			assert.Equal(t, [2]string{channel, "payload-1"}, got)
		case <-time.After(2 * time.Second):
			t.Fatal("publish did not reach redis")
		}
	})

	t.Run("subscribe forwards messages and close closes output", func(t *testing.T) {
		srv, addr := startFakeRedis(t)
		srv.message = "hello"
		rdb := redis.NewClient(&redis.Options{Addr: addr, Protocol: 2})
		t.Cleanup(func() { _ = rdb.Close() })

		_, subscribe := NewRedisTransport(rdb, channel)
		out, closeSub := subscribe(t.Context())

		select {
		case got := <-out:
			assert.Equal(t, "hello", got)
		case <-time.After(2 * time.Second):
			t.Fatal("subscription did not receive message")
		}

		closeSub()
		requireClosed(t, out)
	})
}

// fakeRedis — минимальный RESP-сервер для проверки Redis-транспорта без внешнего Redis.
type fakeRedis struct {
	ln        net.Listener
	published chan [2]string
	message   string
}

func startFakeRedis(t *testing.T) (*fakeRedis, string) {
	t.Helper()

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	s := &fakeRedis{
		ln:        ln,
		published: make(chan [2]string, 1),
	}

	go s.serve()

	t.Cleanup(func() { _ = ln.Close() })

	return s, ln.Addr().String()
}

func (s *fakeRedis) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}

		go s.handle(conn)
	}
}

func (s *fakeRedis) handle(conn net.Conn) {
	defer conn.Close()

	r := bufio.NewReader(conn)
	w := bufio.NewWriter(conn)

	for {
		args, err := readRedisCommand(r)
		if err != nil {
			return
		}

		switch strings.ToUpper(args[0]) {
		case "HELLO":
			writeLine(w, "-ERR unknown command 'HELLO'")
		case "PUBLISH":
			s.published <- [2]string{args[1], args[2]}
			writeLine(w, ":1")
		case "SUBSCRIBE":
			writeLine(w, fmt.Sprintf("*3\r\n$9\r\nsubscribe\r\n$%d\r\n%s\r\n:1", len(args[1]), args[1]))
			if s.message != "" {
				writeLine(w, fmt.Sprintf("*3\r\n$7\r\nmessage\r\n$%d\r\n%s\r\n$%d\r\n%s",
					len(args[1]), args[1], len(s.message), s.message))
			}
		default:
			writeLine(w, "+OK")
		}

		if err := w.Flush(); err != nil {
			return
		}
	}
}

func readRedisCommand(r *bufio.Reader) ([]string, error) {
	header, err := r.ReadString('\n')
	if err != nil {
		return nil, fmt.Errorf("read command header: %w", err)
	}

	header = strings.TrimRight(header, "\r\n")
	if !strings.HasPrefix(header, "*") {
		return nil, fmt.Errorf("unexpected RESP header %q", header)
	}

	count, err := strconv.Atoi(header[1:])
	if err != nil {
		return nil, fmt.Errorf("parse RESP array size: %w", err)
	}

	args := make([]string, 0, count)
	for range count {
		sizeLine, err := r.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("read bulk header: %w", err)
		}

		sizeLine = strings.TrimRight(sizeLine, "\r\n")
		if !strings.HasPrefix(sizeLine, "$") {
			return nil, fmt.Errorf("unexpected RESP bulk header %q", sizeLine)
		}

		size, err := strconv.Atoi(sizeLine[1:])
		if err != nil {
			return nil, fmt.Errorf("parse RESP bulk size: %w", err)
		}

		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, fmt.Errorf("read bulk payload: %w", err)
		}

		args = append(args, string(buf[:size]))
	}

	return args, nil
}

func writeLine(w *bufio.Writer, line string) {
	_, _ = w.WriteString(line + "\r\n")
}

func TestPumpMessages_ForwardsAndClosesOnInputClose(t *testing.T) {
	in := make(chan *redis.Message, 3)
	in <- &redis.Message{Channel: WSChannel, Payload: "first"}
	in <- &redis.Message{Channel: WSChannel, Payload: "second"}
	in <- &redis.Message{Channel: WSChannel, Payload: "third"}
	close(in)

	out := make(chan string)

	ctx := t.Context()

	go pumpMessages(ctx, in, out)

	var got []string
	for payload := range out {
		got = append(got, payload)
	}

	assert.Equal(t, []string{"first", "second", "third"}, got)
}

func TestPumpMessages_CancelClosesOutput(t *testing.T) {
	// Вход никогда не закрывается — как реальная подписка go-redis.
	in := make(chan *redis.Message)
	out := make(chan string)

	ctx, cancel := context.WithCancel(t.Context())
	go pumpMessages(ctx, in, out)

	cancel()

	// После отмены горутина завершается и закрывает out: читатель подписки
	// (drain) выходит по закрытию канала, а не зависает.
	requireClosed(t, out)
}

func TestPumpMessages_BlockedSendDoesNotLeakAfterCancel(t *testing.T) {
	in := make(chan *redis.Message, 1)
	in <- &redis.Message{Channel: WSChannel, Payload: "pending"}

	// Без буфера и без читателя: отправка out <- блокируется во внутреннем select.
	out := make(chan string)

	ctx, cancel := context.WithCancel(t.Context())
	go pumpMessages(ctx, in, out)

	// Без sleep: горутина может ещё не забрать сообщение, но в любом чередовании
	// инвариант один — после cancel горутина выходит и закрывает out.
	cancel()

	requireClosed(t, out)
}
