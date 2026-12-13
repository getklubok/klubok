package image

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"klubok/internal/application/service/image/mocks"
	"klubok/internal/application/zapctx"
	"klubok/internal/provider/storage"
)

func TestService_StartStopEnqueueCleanup(t *testing.T) {
	const hash = "hash"

	store := newFakeStorage()
	putTestObject(t, store, storage.OriginalKey(hash, extPNG))
	putTestObject(t, store, storage.FullKey(hash, extPNG))
	store.deleteCh = make(chan string, 4)

	querier := mocks.NewQuerierMock(t)
	querier.EXPECT().
		ImageExistsByBlobHash(mock.Anything, hash).
		Return(false, nil)

	svc := NewService(querier, store, nil, Config{}, zapctx.NewLogger(zap.NewNop()))
	svc.Start(context.Background())

	svc.EnqueueCleanup(context.Background(), []Blob{{Hash: hash, Mime: mimePNG}})

	select {
	case key := <-store.deleteCh:
		assert.Equal(t, storage.OriginalKey(hash, extPNG), key)
	case <-time.After(2 * time.Second):
		t.Fatal("cleaner did not process enqueued cleanup")
	}

	svc.Stop()
	svc.Stop()

	// После остановки воркера задача остаётся в очереди и не обрабатывается.
	deletesBefore := store.deleteCallCount()
	svc.EnqueueCleanup(context.Background(), []Blob{{Hash: "after-stop", Mime: mimePNG}})

	assert.Len(t, svc.cleaner.queue, 1)
	assert.Equal(t, deletesBefore, store.deleteCallCount())
}
