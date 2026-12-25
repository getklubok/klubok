package session

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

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

func TestUpdater_saveLoop_LogsCancelOldError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		testSaveInterval := 3 * time.Second
		now := time.Date(2024, 12, 18, 14, 20, 0, 0, time.UTC)

		querier := mocks.NewQuerierMock(t)
		querier.EXPECT().
			SessionCancelOld(mock.Anything, now.AddDate(0, 0, -7)).
			Return(errDB)

		core, logs := observer.New(zapcore.DebugLevel)
		su := &Updater{
			service:      &Service{querier: querier},
			expiresDays:  7,
			logger:       zap.New(core),
			saveInterval: testSaveInterval,
			stopChan:     make(chan struct{}),
			nowFunc:      func() time.Time { return now },
		}

		go su.saveLoop(context.Background())
		synctest.Wait()

		time.Sleep(testSaveInterval)
		synctest.Wait()

		entries := logs.FilterMessage("Failed to cancel old sessions").All()
		require.Len(t, entries, 1)
		assert.Equal(t, zapcore.ErrorLevel, entries[0].Level)

		su.Stop()
	})
}

func TestUpdater_saveTimeoutScalesWithSessionCount(t *testing.T) {
	base := time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC)

	tests := []struct {
		name       string
		sessions   int
		minTimeout time.Duration
		maxTimeout time.Duration
	}{
		{
			name:       "single session timeout is three seconds",
			sessions:   1,
			minTimeout: 2 * time.Second,
			maxTimeout: 5 * time.Second,
		},
		{
			name:       "multiple sessions scale timeout",
			sessions:   3,
			minTimeout: 5 * time.Second,
			maxTimeout: 12 * time.Second,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			querier := mocks.NewQuerierMock(t)
			cache := make(map[domain.SessionID]time.Time, tt.sessions)

			var (
				once     sync.Once
				deadline time.Time
			)

			for i := range tt.sessions {
				id := domain.SessionID(fmt.Sprintf("01JHHXTMRFMJ4DQJVTVCHZSZX%d", i))
				checkedAt := base.Add(time.Duration(i) * time.Minute)
				cache[id] = checkedAt

				querier.EXPECT().
					SessionUpdateCheckedAt(mock.Anything, id.String(), checkedAt).
					Run(func(ctx context.Context, _ string, _ time.Time) {
						once.Do(func() {
							deadline, _ = ctx.Deadline()
						})
					}).
					Return(sqlc.Session{ID: id.String()}, nil).
					Once()
			}

			su := &Updater{
				service: &Service{querier: querier},
				logger:  zap.NewNop(),
				cache:   cache,
			}

			su.save(context.Background())
			su.saveWG.Wait()

			require.False(t, deadline.IsZero(), "save context must have a deadline")

			remaining := time.Until(deadline)
			assert.GreaterOrEqual(t, remaining, tt.minTimeout)
			assert.LessOrEqual(t, remaining, tt.maxTimeout)
		})
	}
}

func TestUpdater_save_LogsUpdateError(t *testing.T) {
	const sessionID = domain.SessionID("01JHHXTMRFMJ4DQJVTVCHZSZX3")

	checkedAt := time.Date(2024, 12, 18, 14, 15, 0, 0, time.UTC)

	querier := mocks.NewQuerierMock(t)
	querier.EXPECT().
		SessionUpdateCheckedAt(mock.Anything, sessionID.String(), checkedAt).
		Return(sqlc.Session{}, errDB).
		Once()

	core, logs := observer.New(zapcore.DebugLevel)
	su := &Updater{
		service: &Service{querier: querier},
		logger:  zap.New(core),
		cache: map[domain.SessionID]time.Time{
			sessionID: checkedAt,
		},
	}

	su.save(context.Background())
	su.saveWG.Wait()

	entries := logs.FilterMessage("Failed to update session").All()
	require.Len(t, entries, 1)
	assert.Equal(t, zapcore.ErrorLevel, entries[0].Level)

	fields := entries[0].ContextMap()
	assert.Contains(t, fields, "part_session_id")
	assert.Contains(t, fields, "error")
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

func TestUpdater_DefaultSaveTimeout(t *testing.T) {
	assert.Equal(t, 10*time.Second, defaultSaveTimeout)
}
