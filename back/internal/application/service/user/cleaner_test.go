package user

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"klubok/internal/application/service/user/mocks"
	"klubok/internal/application/zapctx"
)

func TestCleaner_cleanupErrorLogs(t *testing.T) {
	testNow := time.Date(2024, 12, 18, 14, 20, 0, 0, time.UTC)

	querier := mocks.NewQuerierMock(t)
	querier.EXPECT().
		AuthCodeCancelOld(mock.Anything, testNow.Add(-authCodeExpires)).
		Return(errDB)
	querier.EXPECT().
		UserDeleteNotActivated(mock.Anything, testNow.Add(-activateCodeExpires)).
		Return(errDB)

	core, logs := observer.New(zapcore.ErrorLevel)
	c := &Cleaner{
		service: &Service{
			querier: querier,
			log:     zapctx.NewLogger(zap.NewNop()),
			nowFunc: func() time.Time { return testNow },
		},
		logger:   zap.New(core),
		interval: cleanupInterval,
		stopChan: make(chan struct{}),
	}

	c.cleanup(context.Background())

	assert.Equal(t, 1, logs.FilterMessage("Failed to cancel old auth codes").Len())
	assert.Equal(t, 1, logs.FilterMessage("Failed to cancel not activated users").Len())
}

func TestCleaner_cleanup(t *testing.T) {
	testNow := time.Date(2024, 12, 18, 14, 20, 0, 0, time.UTC)

	tests := []struct {
		name    string
		srvFunc func(t *testing.T) *Service
	}{
		{
			name: "Successful cleanup",
			srvFunc: func(t *testing.T) *Service {
				t.Helper()

				querier := mocks.NewQuerierMock(t)
				querier.EXPECT().
					AuthCodeCancelOld(mock.Anything, testNow.Add(-authCodeExpires)).
					Return(nil).
					Times(1)
				querier.EXPECT().
					UserDeleteNotActivated(mock.Anything, testNow.Add(-activateCodeExpires)).
					Return(nil).
					Times(1)

				return &Service{
					querier: querier,
					log:     zapctx.NewLogger(zap.NewNop()),
					nowFunc: func() time.Time { return testNow },
				}
			},
		},
		{
			// Ошибка чистки кодов не мешает чистке неактивированных пользователей.
			name: "AuthCodeCancelOld error does not stop UserDeleteNotActivated",
			srvFunc: func(t *testing.T) *Service {
				t.Helper()

				querier := mocks.NewQuerierMock(t)
				querier.EXPECT().
					AuthCodeCancelOld(mock.Anything, testNow.Add(-authCodeExpires)).
					Return(errDB).
					Times(1)
				querier.EXPECT().
					UserDeleteNotActivated(mock.Anything, testNow.Add(-activateCodeExpires)).
					Return(nil).
					Times(1)

				return &Service{
					querier: querier,
					log:     zapctx.NewLogger(zap.NewNop()),
					nowFunc: func() time.Time { return testNow },
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Cleaner{
				service:  tt.srvFunc(t),
				logger:   zap.NewNop(),
				interval: cleanupInterval,
				stopChan: make(chan struct{}),
			}

			c.cleanup(context.Background())
		})
	}
}

func TestCleaner_cleanupLoop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		testNow := time.Date(2024, 12, 18, 14, 20, 0, 0, time.UTC)

		querier := mocks.NewQuerierMock(t)
		querier.EXPECT().
			AuthCodeCancelOld(mock.Anything, testNow.Add(-authCodeExpires)).
			Return(nil).
			Times(1)
		querier.EXPECT().
			UserDeleteNotActivated(mock.Anything, testNow.Add(-activateCodeExpires)).
			Return(nil).
			Times(1)

		c := NewCleaner(context.Background(), &Service{
			querier: querier,
			log:     zapctx.NewLogger(zap.NewNop()),
			nowFunc: func() time.Time { return testNow },
		}, zap.NewNop())
		synctest.Wait() // goroutine blocked on ticker.C

		time.Sleep(cleanupInterval) // virtual clock advances, ticker fires
		synctest.Wait()             // goroutine finished processing tick

		c.Stop()
	})
}
