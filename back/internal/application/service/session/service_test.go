package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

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
	}{
		{name: "Success"},
		{
			// Обновление last_login_at не критично: сессия уже создана и возвращается.
			name:         "UserUpdateLastLoginAt error - session returned",
			lastLoginErr: errDB,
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

			svc := &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			got, err := svc.Create(context.Background(), input)

			assert.NoError(t, err)
			assert.Equal(t, input, got)
		})
	}
}
