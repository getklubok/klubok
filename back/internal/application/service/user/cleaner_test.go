package user

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"klubok/internal/application/service/user/mocks"
	"klubok/internal/application/zapctx"
)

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
