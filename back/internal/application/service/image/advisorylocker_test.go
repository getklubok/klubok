package image

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/application/service/image/mocks"
)

// Эталонные векторы FNV-1a 64.
func TestAdvisoryKey(t *testing.T) {
	// uint64 не конвертируется в int64 в константном выражении, поэтому переменные.
	fnvBasis := uint64(0xcbf29ce484222325)  // пустая строка
	fnvFoobar := uint64(0x85944171f73967e8) // "foobar"

	tests := []struct {
		name string
		hash string
		want int64
	}{
		{
			name: "Empty hash",
			hash: "",
			want: int64(fnvBasis), //nolint:gosec // осознанная конверсия эталонного вектора
		},
		{
			name: "Known vector foobar",
			hash: "foobar",
			want: int64(fnvFoobar), //nolint:gosec // осознанная конверсия эталонного вектора
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, advisoryKey(tt.hash))
		})
	}

	// Разные хэши дают разные ключи (для пёрплекса достаточно, что совпадения не массовые).
	hashes := []string{
		"a94a8fe5ccb19ba61c4c0873d391e987982fbbd3",
		"2c26b46b68ffc68ff99b453c1d30413413422d70",
		"e5fa44f2b31c1fb553b6021e7360d07d5d91ff5e",
	}

	t.Run("Distinct hashes produce distinct keys", func(t *testing.T) {
		distinct := make(map[int64]struct{}, len(hashes))
		for _, hash := range hashes {
			distinct[advisoryKey(hash)] = struct{}{}
		}
		assert.Len(t, distinct, len(hashes))
	})
}

func TestAdvisoryLocker_NilPoolRunsFnDirectly(t *testing.T) {
	defaultQuerier := mocks.NewQuerierMock(t)
	locker := newAdvisoryLocker(nil)

	errWrong := errors.New("fn failed")

	tests := []struct {
		name    string
		fnErr   error
		wantErr error
	}{
		{
			name: "Fn success passes default querier",
		},
		{
			name:    "Fn error is returned as is",
			fnErr:   errWrong,
			wantErr: errWrong,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var received Querier

			err := locker.withLock(context.Background(), "hash", defaultQuerier, func(q Querier) error {
				received = q

				return tt.fnErr
			})

			assert.Same(t, defaultQuerier, received)
			assert.Equal(t, tt.wantErr, err)
		})
	}
}

func TestAdvisoryLocker_NilReceiverRunsFnDirectly(t *testing.T) {
	var locker *advisoryLocker

	defaultQuerier := mocks.NewQuerierMock(t)

	called := false
	err := locker.withLock(context.Background(), "hash", defaultQuerier, func(Querier) error {
		called = true

		return nil
	})

	require.NoError(t, err)
	assert.True(t, called)
}

// fakeAdvisoryConn — подмена соединения пула: фиксирует порядок операций с локом.
type fakeAdvisoryConn struct {
	mu                sync.Mutex
	events            []string // последовательность попыток: "lock" / "fn" / "unlock"
	lockErr           error    // ошибка на SELECT pg_advisory_lock
	unlockErr         error    // ошибка на SELECT pg_advisory_unlock
	lockArgs          []any
	unlockArgs        []any
	lockCtxCanceled   bool // ctx был отменён уже на lock? Тогда отмена в fn ничего не доказывает
	unlockCtxCanceled bool // ctx был отменён на unlock: лок нельзя снимать отменённым ctx
	released          bool
	closed            bool
}

func (f *fakeAdvisoryConn) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	switch {
	case strings.Contains(sql, "pg_advisory_lock("):
		f.events = append(f.events, "lock")
		f.lockArgs = args
		f.lockCtxCanceled = ctx.Err() != nil
		if f.lockErr != nil {
			return pgconn.CommandTag{}, f.lockErr
		}

	case strings.Contains(sql, "pg_advisory_unlock("):
		f.events = append(f.events, "unlock")
		f.unlockArgs = args
		f.unlockCtxCanceled = ctx.Err() != nil
		if f.unlockErr != nil {
			return pgconn.CommandTag{}, f.unlockErr
		}
	}

	return pgconn.CommandTag{}, nil
}

func (f *fakeAdvisoryConn) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeAdvisoryConn) QueryRow(context.Context, string, ...any) pgx.Row {
	return fakeAdvisoryRow{}
}

func (f *fakeAdvisoryConn) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, errors.New("not implemented")
}

func (f *fakeAdvisoryConn) Release() {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.released = true
}

func (f *fakeAdvisoryConn) CloseConn(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.closed = true

	return nil
}

// record добавляет событие в общий порядок выполнения.
func (f *fakeAdvisoryConn) record(event string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.events = append(f.events, event)
}

type fakeAdvisoryRow struct{}

func (fakeAdvisoryRow) Scan(...any) error {
	return errors.New("not implemented")
}

// withLockCase — кейс таблицы TestAdvisoryLocker_WithLock.
type withLockCase struct {
	name        string
	acquireErr  error
	lockErr     error
	unlockErr   error
	fnErr       error
	cancelInFn  bool
	wantErr     error
	wantEvents  []string
	wantRelease bool
	wantClosed  bool
}

// assertWithLockOutcome проверяет результаты withLock по ожиданиям кейса.
func assertWithLockOutcome(
	t *testing.T,
	c withLockCase,
	hash string,
	conn *fakeAdvisoryConn,
	defaultQuerier Querier,
	received Querier,
	fnRan bool,
	err error,
) {
	t.Helper()

	if c.wantErr != nil {
		require.ErrorIs(t, err, c.wantErr)
	} else {
		require.NoError(t, err)
	}

	assert.Equal(t, c.wantEvents, conn.events)
	assert.Equal(t, c.wantRelease, conn.released)
	assert.Equal(t, c.wantClosed, conn.closed)

	if fnRan {
		// fn получает querier, привязанный к соединению с локом, а не дефолтный.
		assert.NotSame(t, defaultQuerier, received)
	}

	// Лок и разлочка выполняются одним и тем же ключом.
	if conn.lockArgs != nil {
		assert.Equal(t, []any{advisoryKey(hash)}, conn.lockArgs)
	}
	if len(conn.unlockArgs) > 0 {
		assert.Equal(t, conn.lockArgs, conn.unlockArgs)
	}

	// Отмена ctx внутри fn не отменяет разлочку: соединение с локом нельзя вернуть в пул.
	if c.cancelInFn {
		assert.False(t, conn.lockCtxCanceled, "lock must run on a live context")
		assert.False(t, conn.unlockCtxCanceled, "unlock must run on a non-cancelled context")
	}
}

func TestAdvisoryLocker_AcquireError(t *testing.T) {
	cfg, err := pgxpool.ParseConfig("postgres://user:pass@127.0.0.1:5432/db?sslmode=disable")
	require.NoError(t, err)

	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	require.NoError(t, err)
	pool.Close()

	locker := newAdvisoryLocker(pool)
	conn, err := locker.acquire(context.Background())
	require.Error(t, err)
	assert.Nil(t, conn)
}

func TestPooledConn_CloseConn(t *testing.T) {
	host, port := startFakePostgres(t)

	cfg, err := pgxpool.ParseConfig("postgres://user:pass@localhost:5432/db?sslmode=disable")
	require.NoError(t, err)
	cfg.ConnConfig.Host = host
	cfg.ConnConfig.Port = port
	cfg.ConnConfig.TLSConfig = nil

	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, err := pool.Acquire(ctx)
	require.NoError(t, err)

	err = pooledConn{Conn: conn}.CloseConn(ctx)
	require.NoError(t, err)

	conn.Release()
}

func startFakePostgres(t *testing.T) (string, uint16) {
	t.Helper()

	var listenConfig net.ListenConfig

	ln, err := listenConfig.Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}

			go serveFakePostgres(conn)
		}
	}()

	addr, ok := ln.Addr().(*net.TCPAddr)
	require.True(t, ok)

	return "127.0.0.1", uint16(addr.Port) //nolint:gosec // test port fits uint16
}

func serveFakePostgres(conn net.Conn) {
	defer conn.Close()

	var lengthBuf [4]byte
	if _, err := io.ReadFull(conn, lengthBuf[:]); err != nil {
		return
	}
	length := int(binary.BigEndian.Uint32(lengthBuf[:]))
	if length < 4 {
		return
	}
	if _, err := io.CopyN(io.Discard, conn, int64(length-4)); err != nil {
		return
	}

	writeMessage := func(typ byte, payload []byte) bool {
		buf := make([]byte, 5+len(payload))
		buf[0] = typ
		binary.BigEndian.PutUint32(buf[1:5], uint32(4+len(payload))) //nolint:gosec // small test payload
		copy(buf[5:], payload)

		_, err := conn.Write(buf)

		return err == nil
	}
	parameter := func(key, value string) []byte {
		return append(append([]byte(key), 0), append([]byte(value), 0)...)
	}

	if !writeMessage('R', []byte{0, 0, 0, 0}) {
		return
	}
	if !writeMessage('S', parameter("server_version", "16.0")) ||
		!writeMessage('S', parameter("client_encoding", "UTF8")) ||
		!writeMessage('S', parameter("standard_conforming_strings", "on")) ||
		!writeMessage('K', []byte{0, 0, 0, 1, 0, 0, 0, 2}) ||
		!writeMessage('Z', []byte{'I'}) {
		return
	}

	_, _ = io.Copy(io.Discard, conn)
}

func TestAdvisoryLocker_WithLock(t *testing.T) {
	const hash = "a94a8fe5ccb19ba61c4c0873d391e987982fbbd3"

	errAcquire := errors.New("pool exhausted")
	errLock := errors.New("lock failed")
	errUnlock := errors.New("unlock failed")
	errFn := errors.New("fn failed")

	tests := []withLockCase{
		{
			name:        "Lock held while fn runs and released after",
			wantEvents:  []string{"lock", "fn", "unlock"},
			wantRelease: true,
		},
		{
			name:        "Fn error is returned as is",
			fnErr:       errFn,
			wantErr:     errFn,
			wantEvents:  []string{"lock", "fn", "unlock"},
			wantRelease: true,
		},
		{
			name:       "Acquire error skips fn and unlock",
			acquireErr: errAcquire,
			wantErr:    errAcquire,
		},
		{
			name:        "Lock error skips fn and unlock",
			lockErr:     errLock,
			wantErr:     errLock,
			wantEvents:  []string{"lock"}, // попытка взятия лока была, fn и unlock — нет
			wantRelease: true,
		},
		{
			name:        "Unlock failure destroys the connection",
			unlockErr:   errUnlock,
			wantEvents:  []string{"lock", "fn", "unlock"},
			wantRelease: true,
			wantClosed:  true,
		},
		{
			name:        "Unlock failure keeps fn error",
			unlockErr:   errUnlock,
			fnErr:       errFn,
			wantErr:     errFn,
			wantEvents:  []string{"lock", "fn", "unlock"},
			wantRelease: true,
			wantClosed:  true,
		},
		{
			name:        "Cancelled ctx inside fn still unlocks on live context",
			cancelInFn:  true,
			wantEvents:  []string{"lock", "fn", "unlock"},
			wantRelease: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conn := &fakeAdvisoryConn{lockErr: tt.lockErr, unlockErr: tt.unlockErr}
			defaultQuerier := mocks.NewQuerierMock(t)

			locker := &advisoryLocker{
				acquire: func(context.Context) (advisoryConn, error) {
					if tt.acquireErr != nil {
						return nil, tt.acquireErr
					}

					return conn, nil
				},
			}

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			var received Querier
			fnRan := false

			err := locker.withLock(ctx, hash, defaultQuerier, func(q Querier) error {
				conn.record("fn")
				received = q
				fnRan = true

				if tt.cancelInFn {
					cancel()
				}

				return tt.fnErr
			})

			assertWithLockOutcome(t, tt, hash, conn, defaultQuerier, received, fnRan, err)

			if tt.cancelInFn {
				require.ErrorIs(t, ctx.Err(), context.Canceled)
			}
		})
	}
}
