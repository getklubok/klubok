package fanout

import (
	"context"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// outputClosed проверяет, что out закрыт, не блокируясь на чтении.
func outputClosed(out <-chan string) bool {
	select {
	case _, ok := <-out:
		return !ok
	default:
		return false
	}
}

func TestPumpMessages_ForwardsAndClosesOnInputClose(t *testing.T) {
	in := make(chan *redis.Message, 3)
	in <- &redis.Message{Channel: DefaultChannel, Payload: "first"}
	in <- &redis.Message{Channel: DefaultChannel, Payload: "second"}
	in <- &redis.Message{Channel: DefaultChannel, Payload: "third"}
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
	require.Eventually(t, func() bool {
		return outputClosed(out)
	}, time.Second, 10*time.Millisecond)
}

func TestPumpMessages_BlockedSendDoesNotLeakAfterCancel(t *testing.T) {
	in := make(chan *redis.Message, 1)
	in <- &redis.Message{Channel: DefaultChannel, Payload: "pending"}

	// Без буфера и без читателя: отправка out <- блокируется во внутреннем select.
	out := make(chan string)

	ctx, cancel := context.WithCancel(t.Context())
	go pumpMessages(ctx, in, out)

	// Даём горутине забрать сообщение и застрять на out <-; в любом
	// чередовании инвариант один — после cancel горутина выходит.
	time.Sleep(50 * time.Millisecond)

	cancel()

	require.Eventually(t, func() bool {
		return outputClosed(out)
	}, time.Second, 10*time.Millisecond)
}
