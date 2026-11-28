package fanout

import (
	"context"

	"github.com/redis/go-redis/v9"
)

// NewRedisTransport возвращает функции публикации и подписки поверх Redis pub/sub.
// go-redis сам переподключается и переподписывается после обрыва с Redis.
func NewRedisTransport(rdb *redis.Client, channel string) (
	func(ctx context.Context, payload []byte) error,
	func(ctx context.Context) (<-chan string, func()),
) {
	publish := func(ctx context.Context, payload []byte) error {
		return rdb.Publish(ctx, channel, payload).Err()
	}

	subscribe := func(ctx context.Context) (<-chan string, func()) {
		sub := rdb.Subscribe(ctx, channel)

		out := make(chan string, defaultChannelBuffer)
		go pumpMessages(ctx, sub.Channel(), out)

		return out, func() { _ = sub.Close() }
	}

	return publish, subscribe
}

// pumpMessages перекладывает сообщения подписки в поток payload,
// останавливаясь по отмене контекста или закрытию подписки.
func pumpMessages(ctx context.Context, messages <-chan *redis.Message, out chan<- string) {
	defer close(out)

	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-messages:
			if !ok {
				return
			}

			select {
			case out <- msg.Payload:
			case <-ctx.Done():
				return
			}
		}
	}
}
