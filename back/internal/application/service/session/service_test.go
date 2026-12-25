package session

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"klubok/internal/application/service/session/mocks"
	"klubok/internal/application/zapctx"
	"klubok/internal/db/sqlc"
	"klubok/internal/domain"
)

var errDB = errors.New("db error")

func TestService_Create(t *testing.T) {
	tests := []struct {
		name         string
		lastLoginErr error
		wantLogs     int
	}{
		{name: "Success"},
		{
			// Обновление last_login_at не критично: сессия уже создана и возвращается.
			name:         "UserUpdateLastLoginAt error - session returned",
			lastLoginErr: errDB,
			wantLogs:     1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := domain.Session{
				ID:        domain.SessionID("01JHHXTMRFMJ4DQJVTVCHZSZX3"),
				CookieID:  domain.CookieID("cid-123"),
				UserID:    domain.UserID("uid-456"),
				CheckedAt: time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC),
			}

			q := mocks.NewQuerierMock(t)
			q.EXPECT().
				SessionCreate(mock.Anything, sqlc.SessionCreateParams{
					ID:        "01JHHXTMRFMJ4DQJVTVCHZSZX3",
					Cid:       "cid-123",
					Uid:       "uid-456",
					CheckedAt: input.CheckedAt,
				}).
				Return(sqlc.Session{
					ID:        "01JHHXTMRFMJ4DQJVTVCHZSZX3",
					Cid:       "cid-123",
					Uid:       "uid-456",
					CheckedAt: input.CheckedAt,
				}, nil)
			q.EXPECT().
				UserUpdateLastLoginAt(mock.Anything, "uid-456").
				Return(tt.lastLoginErr)

			core, logs := observer.New(zapcore.ErrorLevel)
			svc := &Service{querier: q, log: zapctx.NewLogger(zap.New(core))}
			got, err := svc.Create(context.Background(), input)

			assert.NoError(t, err)
			assert.Equal(t, input, got)
			assert.Equal(t, tt.wantLogs, logs.FilterMessage("Failed to update last login").Len())
		})
	}
}

func TestService_UpdateCheckedAt(t *testing.T) {
	checkedAt := time.Date(2024, 12, 18, 14, 20, 0, 0, time.UTC)

	q := mocks.NewQuerierMock(t)
	q.EXPECT().
		SessionUpdateCheckedAt(mock.Anything, "sid-1", checkedAt).
		Return(sqlc.Session{ID: "sid-1"}, nil)

	svc := &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
	assert.NoError(t, svc.UpdateCheckedAt(context.Background(), domain.SessionID("sid-1"), checkedAt))
}

func TestService_DeleteByID(t *testing.T) {
	q := mocks.NewQuerierMock(t)
	q.EXPECT().
		SessionDeleteByID(mock.Anything, "sid-1").
		Return(nil)

	svc := &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
	assert.NoError(t, svc.DeleteByID(context.Background(), domain.SessionID("sid-1")))
}

func TestService_CancelOld(t *testing.T) {
	olderThan := time.Date(2024, 12, 11, 14, 0, 0, 0, time.UTC)

	q := mocks.NewQuerierMock(t)
	q.EXPECT().
		SessionCancelOld(mock.Anything, olderThan).
		Return(nil)

	svc := &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
	assert.NoError(t, svc.CancelOld(context.Background(), olderThan))
}

func TestService_FindByID(t *testing.T) {
	checkedAt := time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		handler func(t *testing.T) *Service
		want    domain.Session
		wantErr error
	}{
		{
			name: "Success",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					SessionFindByID(mock.Anything, "sid-1").
					Return(sqlc.Session{
						ID:        "sid-1",
						Cid:       "cid-1",
						Uid:       "uid-1",
						CheckedAt: checkedAt,
					}, nil)

				return &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			},
			want: domain.Session{
				ID:        domain.SessionID("sid-1"),
				CookieID:  domain.CookieID("cid-1"),
				UserID:    domain.UserID("uid-1"),
				CheckedAt: checkedAt,
			},
		},
		{
			name: "Not found",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					SessionFindByID(mock.Anything, "sid-1").
					Return(sqlc.Session{}, sql.ErrNoRows)

				return &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			},
			wantErr: domain.ErrSessionNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.handler(t).FindByID(context.Background(), domain.SessionID("sid-1"))
			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)

				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestService_FindByCID(t *testing.T) {
	checkedAt := time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		handler func(t *testing.T) *Service
		want    domain.Session
		wantErr error
	}{
		{
			name: "Success",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					SessionFindByCID(mock.Anything, "cid-1").
					Return(sqlc.Session{
						ID:        "sid-1",
						Cid:       "cid-1",
						Uid:       "uid-1",
						CheckedAt: checkedAt,
					}, nil)

				return &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			},
			want: domain.Session{
				ID:        domain.SessionID("sid-1"),
				CookieID:  domain.CookieID("cid-1"),
				UserID:    domain.UserID("uid-1"),
				CheckedAt: checkedAt,
			},
		},
		{
			name: "Not found",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					SessionFindByCID(mock.Anything, "cid-1").
					Return(sqlc.Session{}, sql.ErrNoRows)

				return &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			},
			wantErr: domain.ErrSessionNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.handler(t).FindByCID(context.Background(), domain.CookieID("cid-1"))
			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)

				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestService_FindByUID(t *testing.T) {
	first := time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC)
	second := first.Add(time.Hour)

	q := mocks.NewQuerierMock(t)
	q.EXPECT().
		SessionFindByUID(mock.Anything, "uid-1").
		Return([]sqlc.Session{
			{ID: "sid-1", Cid: "cid-1", Uid: "uid-1", CheckedAt: first},
			{ID: "sid-2", Cid: "cid-2", Uid: "uid-1", CheckedAt: second},
		}, nil)

	svc := &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
	got, err := svc.FindByUID(context.Background(), domain.UserID("uid-1"))
	assert.NoError(t, err)
	assert.Equal(t, []domain.Session{
		{ID: domain.SessionID("sid-1"), CookieID: domain.CookieID("cid-1"), UserID: domain.UserID("uid-1"), CheckedAt: first},
		{ID: domain.SessionID("sid-2"), CookieID: domain.CookieID("cid-2"), UserID: domain.UserID("uid-1"), CheckedAt: second},
	}, got)
}
