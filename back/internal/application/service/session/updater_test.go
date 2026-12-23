package session

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"klubok/internal/application/service/session/mocks"
	"klubok/internal/db/sqlc"
	"klubok/internal/domain"
)

// timeout — потолок ожидания сигнала от горутины Updater.
const timeout = 5 * time.Second

func TestUpdater_UpdateTime(t *testing.T) {
	const sessionID = domain.SessionID("01JHHXTMRFMJ4DQJVTVCHZSZX3")

	checkedAt := time.Date(2024, 12, 18, 14, 20, 0, 0, time.UTC)

	querier := mocks.NewQuerierMock(t)
	querier.EXPECT().
		SessionUpdateCheckedAt(mock.Anything, sessionID.String(), checkedAt).
		Return(sqlc.Session{ID: sessionID.String()}, nil).
		Once()

	// Через публичный UpdateTime: время попадает в pending-обновления и
	// сохраняется в БД при следующем save.
	su := NewUpdater(context.Background(), &Service{querier: querier}, 7, zap.NewNop())
	defer su.Stop()

	su.nowFunc = func() time.Time { return checkedAt }
	su.UpdateTime(sessionID)

	su.save(context.Background())
	su.saveWG.Wait()

	// Повторный save не должен отправлять ту же сессию ещё раз.
	su.save(context.Background())
	su.saveWG.Wait()
}

func TestUpdater_StopSavesPendingUpdates(t *testing.T) {
	const sessionID = domain.SessionID("01JHHXTMRFMJ4DQJVTVCHZSZX3")

	checkedAt := time.Date(2024, 12, 18, 14, 15, 0, 0, time.UTC)
	started := make(chan struct{})
	release := make(chan struct{})

	var releaseOnce sync.Once
	releaseSave := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseSave)

	querier := mocks.NewQuerierMock(t)
	querier.EXPECT().
		SessionUpdateCheckedAt(mock.Anything, sessionID.String(), checkedAt).
		Run(func(context.Context, string, time.Time) {
			close(started)
			<-release
		}).
		Return(sqlc.Session{ID: sessionID.String()}, nil)

	su := NewUpdater(context.Background(), &Service{querier: querier}, 7, zap.NewNop())
	su.nowFunc = func() time.Time { return checkedAt }
	su.UpdateTime(sessionID)

	stopped := make(chan struct{})
	go func() {
		su.Stop()
		close(stopped)
	}()

	select {
	case <-started:
	case <-time.After(timeout):
		t.Fatal("save не дошёл до SessionUpdateCheckedAt")
	}

	select {
	case <-stopped:
		t.Fatal("Stop вернул до завершения сохранения")
	default:
	}

	releaseSave()

	select {
	case <-stopped:
	case <-time.After(timeout):
		t.Fatal("Stop не вернулся после завершения сохранения")
	}
}

func TestUpdater_saveLoop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		testSaveInterval := 3 * time.Second
		now := time.Date(2024, 12, 18, 14, 20, 0, 0, time.UTC)

		querier := mocks.NewQuerierMock(t)
		// Ненулевой expiresDays: проверяем расчёт срока хранения старых сессий.
		querier.EXPECT().
			SessionCancelOld(mock.Anything, now.AddDate(0, 0, -7)).
			Return(nil)

		su := &Updater{
			service: &Service{
				querier: querier,
			},
			expiresDays: 7,
			logger:      zap.NewNop(),

			saveInterval: testSaveInterval,
			stopChan:     make(chan struct{}),

			nowFunc: func() time.Time { return now },
		}

		go su.saveLoop(context.Background())
		synctest.Wait() // goroutine blocked on ticker.C

		time.Sleep(testSaveInterval) // virtual clock advances, ticker fires
		synctest.Wait()              // goroutine finished processing tick

		su.Stop()
	})
}

func TestUpdater_save(t *testing.T) {
	const (
		firstSession  = domain.SessionID("01JHHXTMRFMJ4DQJVTVCHZSZX3")
		secondSession = domain.SessionID("01JHHXTMRFMJ4DQJVTVCHZSZX4")
		thirdSession  = domain.SessionID("01JHHXTMRFMJ4DQJVTVCHZSZX5")
	)

	first := time.Date(2024, 12, 18, 14, 15, 0, 0, time.UTC)
	second := time.Date(2024, 12, 18, 14, 16, 0, 0, time.UTC)
	third := time.Date(2024, 12, 18, 14, 17, 0, 0, time.UTC)

	tests := []struct {
		name    string
		srvFunc func(t *testing.T) *Updater
	}{
		{
			name: "Successful save",
			srvFunc: func(t *testing.T) *Updater {
				t.Helper()

				querier := mocks.NewQuerierMock(t)
				querier.EXPECT().
					SessionUpdateCheckedAt(mock.Anything, firstSession.String(), first).
					Return(sqlc.Session{
						ID:        firstSession.String(),
						Cid:       "cid",
						Uid:       "uid",
						CheckedAt: first,
					}, nil).
					Once()

				su := NewUpdater(context.Background(), &Service{querier: querier}, 7, zap.NewNop())
				su.nowFunc = func() time.Time { return first }
				su.UpdateTime(firstSession)

				return su
			},
		},
		{
			name: "One error does not stop saving other sessions",
			srvFunc: func(t *testing.T) *Updater {
				t.Helper()

				querier := mocks.NewQuerierMock(t)
				querier.EXPECT().
					SessionUpdateCheckedAt(mock.Anything, firstSession.String(), first).
					Return(sqlc.Session{ID: firstSession.String()}, nil).
					Times(1)
				querier.EXPECT().
					SessionUpdateCheckedAt(mock.Anything, secondSession.String(), second).
					Return(sqlc.Session{}, errDB).
					Times(1)
				querier.EXPECT().
					SessionUpdateCheckedAt(mock.Anything, thirdSession.String(), third).
					Return(sqlc.Session{ID: thirdSession.String()}, nil).
					Times(1)

				su := NewUpdater(context.Background(), &Service{querier: querier}, 7, zap.NewNop())
				for _, pending := range []struct {
					id        domain.SessionID
					checkedAt time.Time
				}{
					{firstSession, first},
					{secondSession, second},
					{thirdSession, third},
				} {
					su.nowFunc = func() time.Time { return pending.checkedAt }
					su.UpdateTime(pending.id)
				}

				return su
			},
		},
		{
			name: "Empty cache",
			srvFunc: func(t *testing.T) *Updater {
				t.Helper()

				return NewUpdater(context.Background(), &Service{querier: mocks.NewQuerierMock(t)}, 7, zap.NewNop())
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := tt.srvFunc(t)
			defer srv.Stop() // на случай если тест упадет

			srv.save(context.Background())
			srv.saveWG.Wait()

			// После save кэш пуст: повторный save не делает новых запросов
			// (ожидания моков заданы с Times(1)).
			srv.save(context.Background())
			srv.saveWG.Wait()
		})
	}
}
