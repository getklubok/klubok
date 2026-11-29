package image

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"klubok/internal/application/zapctx"
	"klubok/internal/domain"
	"klubok/internal/provider/storage"
)

// Config задаёт лимиты обработки загружаемых изображений.
type Config struct {
	MaxFileSizeBytes    int64
	MaxPixels           int
	PreviewMaxSidePx    int
	FullscreenMaxSidePx int
}

// Service загружает изображения диаграмм и управляет жизненным циклом файлов.
type Service struct {
	querier  Querier
	storage  storage.Storage
	locker   *blobLocker
	advisory *advisoryLocker
	cleaner  *cleaner
	log      zapctx.Logging
	cfg      Config

	idFunc func() string
}

// NewService создаёт сервис изображений. advisoryPool включает межрепликаный
// advisory-лок файлов; nil (одна реплика) оставляет только внутрипроцессный лок.
func NewService(querier Querier, store storage.Storage, advisoryPool *pgxpool.Pool, cfg Config, log zapctx.Logging) *Service {
	advisory := newAdvisoryLocker(advisoryPool)

	s := &Service{
		querier:  querier,
		storage:  store,
		locker:   newBlobLocker(),
		advisory: advisory,
		log:      log.Named("image_service"),
		cfg:      cfg,

		idFunc: domain.NewID,
	}
	s.cleaner = newCleaner(store, querier, s.locker, advisory, s.log)

	return s
}

// Start запускает фоновый очиститель файлов.
func (s *Service) Start(ctx context.Context) {
	s.cleaner.start(ctx)
}

// Stop останавливает фоновый очиститель и ждёт его завершения.
func (s *Service) Stop() {
	s.cleaner.stop()
}

// EnqueueCleanup ставит в очередь удаление файлов, на которые больше нет ссылок.
func (s *Service) EnqueueCleanup(ctx context.Context, blobs []Blob) {
	s.cleaner.enqueue(ctx, blobs)
}
