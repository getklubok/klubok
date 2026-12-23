package user

import (
	"context"
	"sync"
	"time"

	"go.uber.org/zap"
)

const cleanupInterval = time.Hour // Периодичность фоновой чистки устаревших данных

// Cleaner периодически удаляет устаревшие данные из БД: коды авторизации и неактивированных
// пользователей. Свежесть при использовании гарантируют ленивые чистки в LoginVerify/Activate,
// фоновой достаточно примерной периодичности. Оба запроса идемпотентны, поэтому дублирование
// чистки между репликами безвредно (как и у session.Updater).
type Cleaner struct {
	service *Service
	logger  *zap.Logger

	interval time.Duration
	wg       sync.WaitGroup
	stopChan chan struct{}
}

// NewCleaner создает новый экземпляр Cleaner и запускает фоновую горутину.
func NewCleaner(ctx context.Context, service *Service, logger *zap.Logger) *Cleaner {
	c := &Cleaner{
		service: service,
		logger:  logger.Named("user_cleaner"),

		interval: cleanupInterval,
		stopChan: make(chan struct{}),
	}

	c.wg.Go(func() {
		c.cleanupLoop(ctx)
	})
	c.logger.Info("User cleaner started")

	return c
}

// Stop останавливает фоновую горутину.
func (c *Cleaner) Stop() {
	close(c.stopChan)
	c.wg.Wait()
	c.logger.Info("User cleaner stopped")
}

// cleanupLoop периодически удаляет устаревшие данные из БД.
func (c *Cleaner) cleanupLoop(ctx context.Context) {
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			c.cleanup(ctx)
		case <-c.stopChan:
			return
		}
	}
}

// cleanup удаляет устаревшие коды авторизации и неактивированных пользователей.
// Ошибки не фатальны: следующий тик повторит попытку.
func (c *Cleaner) cleanup(ctx context.Context) {
	if err := c.service.CancelOldAuthCodes(ctx); err != nil {
		c.logger.Error("Failed to cancel old auth codes", zap.Error(err))
	}

	if err := c.service.CancelNotActivated(ctx); err != nil {
		c.logger.Error("Failed to cancel not activated users", zap.Error(err))
	}
}
