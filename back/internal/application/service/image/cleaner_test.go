package image

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"klubok/internal/application/service/image/mocks"
	"klubok/internal/application/zapctx"
	"klubok/internal/provider/storage"
)

func TestCleaner_Process(t *testing.T) {
	const hash = "hash"

	originalKey := storage.OriginalKey(hash, extPNG)
	fullKey := storage.FullKey(hash, extPNG)

	errDelete := errors.New("delete failed")
	errDB := errors.New("db failed")

	tests := []struct {
		name               string
		exists             bool
		existsErr          error
		deleteErrs         []error
		wantDeleteCalls    int
		wantOriginalExists bool
		wantFullExists     bool
		wantSleeps         []time.Duration
	}{
		{
			name:               "Referenced blob is kept",
			exists:             true,
			wantDeleteCalls:    0,
			wantOriginalExists: true,
			wantFullExists:     true,
		},
		{
			name:            "Unreferenced blob is deleted",
			wantDeleteCalls: 2,
		},
		{
			name:            "Transient delete error is retried",
			deleteErrs:      []error{errDelete},
			wantDeleteCalls: 3,
			wantSleeps:      []time.Duration{time.Second},
		},
		{
			name:               "Permanent delete error gives up",
			deleteErrs:         []error{errDelete, errDelete, errDelete},
			wantDeleteCalls:    3,
			wantOriginalExists: true,
			wantFullExists:     true,
			wantSleeps:         []time.Duration{time.Second, 5 * time.Second},
		},
		{
			name:               "Reference check error gives up",
			existsErr:          errDB,
			wantDeleteCalls:    0,
			wantOriginalExists: true,
			wantFullExists:     true,
			wantSleeps:         []time.Duration{time.Second, 5 * time.Second},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStorage()
			putTestObject(t, store, originalKey)
			putTestObject(t, store, fullKey)

			if len(tt.deleteErrs) > 0 {
				store.deleteErrs[originalKey] = tt.deleteErrs
			}

			querier := mocks.NewQuerierMock(t)
			querier.EXPECT().
				ImageExistsByBlobHash(mock.Anything, hash).
				Return(tt.exists, tt.existsErr)

			cleaner := newCleaner(store, querier, newBlobLocker(), nil, zapctx.NewLogger(zap.NewNop()))
			var sleeps []time.Duration
			cleaner.sleep = func(_ context.Context, d time.Duration) { sleeps = append(sleeps, d) }

			cleaner.process(context.Background(), Blob{Hash: hash, Mime: mimePNG})

			assert.Equal(t, tt.wantDeleteCalls, store.deleteCallCount())
			assert.Equal(t, tt.wantOriginalExists, objectExists(t, store, originalKey))
			assert.Equal(t, tt.wantFullExists, objectExists(t, store, fullKey))
			assert.Equal(t, tt.wantSleeps, sleeps)
		})
	}
}

func TestCleaner_ProcessLogsAttempts(t *testing.T) {
	core, logs := observer.New(zapcore.WarnLevel)
	querier := mocks.NewQuerierMock(t)
	querier.EXPECT().
		ImageExistsByBlobHash(mock.Anything, "hash").
		Return(false, errDB)

	cleaner := newCleaner(newFakeStorage(), querier, newBlobLocker(), nil, zapctx.NewLogger(zap.New(core)))
	cleaner.sleep = func(context.Context, time.Duration) {}

	cleaner.process(context.Background(), Blob{Hash: "hash", Mime: mimePNG})

	entries := logs.FilterMessage("Failed to delete image blob").All()
	require.Len(t, entries, cleanupAttempts)
	for i, entry := range entries {
		assert.Equal(t, int64(i+1), entry.ContextMap()["attempt"])
	}
	assert.Equal(t, 1, logs.FilterMessage("Gave up deleting image blob").Len())
}

func TestCleaner_EnqueueOverflow(t *testing.T) {
	observedCore, observedLogs := observer.New(zapcore.InfoLevel)
	cleaner := newCleaner(newFakeStorage(), mocks.NewQuerierMock(t), newBlobLocker(), nil, zapctx.NewLogger(zap.New(observedCore)))
	cleaner.queue = make(chan []Blob, 1)

	ctx := zapctx.WithFields(context.Background(), zap.String("request_id", "req-1"))

	cleaner.enqueue(ctx, []Blob{{Hash: "first", Mime: mimePNG}})
	cleaner.enqueue(ctx, []Blob{{Hash: "second", Mime: mimePNG}})

	assert.Len(t, cleaner.queue, 1)
	assert.Equal(t, "first", (<-cleaner.queue)[0].Hash)

	// request_id из контекста должен попасть в лог переполнения очереди.
	entries := observedLogs.FilterMessage("Image cleanup queue is full, blobs will leak").All()
	require.Len(t, entries, 1)
	assert.Equal(t, "req-1", entries[0].ContextMap()["request_id"])
}

func TestCleaner_EnqueueRealQueueOverflow(t *testing.T) {
	observedCore, observedLogs := observer.New(zapcore.WarnLevel)
	cleaner := newCleaner(newFakeStorage(), mocks.NewQuerierMock(t), newBlobLocker(), nil, zapctx.NewLogger(zap.New(observedCore)))

	for i := range cleanupQueueSize {
		cleaner.enqueue(context.Background(), []Blob{{Hash: strconv.Itoa(i), Mime: mimePNG}})
	}
	require.Len(t, cleaner.queue, cleanupQueueSize)

	cleaner.enqueue(context.Background(), []Blob{{Hash: "overflow", Mime: mimePNG}})

	assert.Len(t, cleaner.queue, cleanupQueueSize)
	assert.Equal(t, 1, observedLogs.FilterMessage("Image cleanup queue is full, blobs will leak").Len())
}

func TestCleaner_ProcessCanceledDuringRetry(t *testing.T) {
	const hash = "hash"

	originalKey := storage.OriginalKey(hash, extPNG)

	store := newFakeStorage()
	putTestObject(t, store, originalKey)
	putTestObject(t, store, storage.FullKey(hash, extPNG))
	store.deleteErrs[originalKey] = []error{errors.New("delete failed")}

	querier := mocks.NewQuerierMock(t)
	querier.EXPECT().
		ImageExistsByBlobHash(mock.Anything, hash).
		Return(false, nil)

	cleaner := newCleaner(store, querier, newBlobLocker(), nil, zapctx.NewLogger(zap.NewNop()))

	ctx, cancel := context.WithCancel(context.Background())
	cleaner.sleep = func(context.Context, time.Duration) { cancel() }

	cleaner.process(ctx, Blob{Hash: hash, Mime: mimePNG})

	// Отмена во время паузы между попытками: повтора нет, файл остаётся на месте.
	assert.Equal(t, 1, store.deleteCallCount())
	assert.True(t, objectExists(t, store, originalKey))
}

func TestCleaner_RepeatedDelete(t *testing.T) {
	const hash = "hash"

	store := newFakeStorage()
	putTestObject(t, store, storage.OriginalKey(hash, extPNG))
	putTestObject(t, store, storage.FullKey(hash, extPNG))

	querier := mocks.NewQuerierMock(t)
	querier.EXPECT().
		ImageExistsByBlobHash(mock.Anything, hash).
		Return(false, nil)

	cleaner := newCleaner(store, querier, newBlobLocker(), nil, zapctx.NewLogger(zap.NewNop()))
	cleaner.sleep = func(context.Context, time.Duration) {}

	cleaner.process(context.Background(), Blob{Hash: hash, Mime: mimePNG})
	cleaner.process(context.Background(), Blob{Hash: hash, Mime: mimePNG})

	assert.Equal(t, 4, store.deleteCallCount())
}

func TestCleaner_StartStop(t *testing.T) {
	const hash = "hash"

	store := newFakeStorage()
	putTestObject(t, store, storage.OriginalKey(hash, extPNG))
	store.deleteCh = make(chan string, 2)

	querier := mocks.NewQuerierMock(t)
	querier.EXPECT().
		ImageExistsByBlobHash(mock.Anything, hash).
		Return(false, nil)

	cleaner := newCleaner(store, querier, newBlobLocker(), nil, zapctx.NewLogger(zap.NewNop()))
	cleaner.start(context.Background())

	cleaner.enqueue(context.Background(), []Blob{{Hash: hash, Mime: mimePNG}})

	select {
	case key := <-store.deleteCh:
		assert.Equal(t, storage.OriginalKey(hash, extPNG), key)
	case <-time.After(time.Second):
		t.Fatal("cleanup worker did not delete the blob")
	}

	cleaner.stop()
	cleaner.stop()
}

func putTestObject(t *testing.T, store *fakeStorage, key string) {
	t.Helper()

	data := []byte("image")

	require.NoError(t, store.Put(context.Background(), key, bytes.NewReader(data), int64(len(data)), mimePNG))
}

func objectExists(t *testing.T, store *fakeStorage, key string) bool {
	t.Helper()

	_, ok := store.object(key)

	return ok
}
