package image

import (
	"context"
	"fmt"
	"hash/fnv"

	"github.com/jackc/pgx/v5/pgxpool"

	"klubok/internal/db/sqlc"
)

// advisoryConn — соединение пула, удерживающее сессионный advisory-лок.
type advisoryConn interface {
	sqlc.DBTX

	// Release возвращает соединение в пул.
	Release()

	// CloseConn закрывает нижележащее соединение: его нельзя возвращать
	// в пул с висящим сессионным локом.
	CloseConn(ctx context.Context) error
}

// pooledConn — адаптер соединения пула под advisoryConn.
type pooledConn struct {
	*pgxpool.Conn
}

var _ advisoryConn = (*pooledConn)(nil)

func (p pooledConn) CloseConn(ctx context.Context) error {
	if err := p.Conn.Conn().Close(ctx); err != nil {
		return fmt.Errorf("close pooled connection: %w", err)
	}

	return nil
}

// advisoryLocker защищает запись и очистку одного файла между процессами-репликами:
// очистка не должна удалить файл, пока реплика-загрузчик не закоммитила строку images.
// Внутрипроцессный blobLocker здесь не помогает — работает только pg_advisory_lock.
type advisoryLocker struct {
	// acquire выделяет соединение пула; nil — лок выключен (одна реплика).
	acquire func(ctx context.Context) (advisoryConn, error)
}

func newAdvisoryLocker(pool *pgxpool.Pool) *advisoryLocker {
	if pool == nil {
		return &advisoryLocker{}
	}

	return &advisoryLocker{
		acquire: func(ctx context.Context) (advisoryConn, error) {
			conn, err := pool.Acquire(ctx)
			if err != nil {
				return nil, fmt.Errorf("acquire pooled connection: %w", err)
			}

			return pooledConn{Conn: conn}, nil
		},
	}
}

// withLock выполняет fn, удерживая advisory-лок по хэшу файла на выделенном соединении.
// При выключенном локе (одна реплика) fn выполняется с querier по умолчанию.
func (l *advisoryLocker) withLock(ctx context.Context, hash string, querier Querier, fn func(Querier) error) error {
	if l == nil || l.acquire == nil {
		return fn(querier)
	}

	conn, err := l.acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire connection for blob advisory lock: %w", err)
	}

	key := advisoryKey(hash)
	locked := false

	defer func() {
		if locked {
			// Разлочка на неотменяемом контексте: ctx мог быть отменён внутри fn.
			if _, err := conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", key); err != nil {
				// Разлочить не удалось: соединение с висящим сессионным локом нельзя возвращать в пул — закрываем его.
				_ = conn.CloseConn(context.WithoutCancel(ctx))
			}
		}

		conn.Release()
	}()

	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", key); err != nil {
		return fmt.Errorf("acquire blob advisory lock: %w", err)
	}
	locked = true

	return fn(sqlc.New(conn))
}

// advisoryKey вычисляет 64-битный ключ advisory-лока из хэша файла.
// Умышленное переполнение: uint64 -> int64 даёт двоичное дополнение, что не теряет биты ключа.
func advisoryKey(hash string) int64 {
	h := fnv.New64a()

	_, _ = h.Write([]byte(hash))

	return int64(h.Sum64()) //nolint:gosec // осознанная конверсия ключа
}
