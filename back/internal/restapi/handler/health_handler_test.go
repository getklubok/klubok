package handler

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"klubok/internal/restapi/handler/mocks"
	"klubok/internal/restapi/oas"
)

// Readiness-проба должна ограничивать ping БД дедлайном и отдавать 503,
// когда БД недоступна или не уложилась в healthReadyTimeout.
func TestHealth_HealthReady(t *testing.T) {
	tests := []struct {
		name string
		ctx  func(t *testing.T) context.Context
		ping func(t *testing.T, ctx context.Context) error
		want oas.HealthReadyRes
	}{
		{
			name: "DB ping error returns unavailable",
			ctx:  func(*testing.T) context.Context { return context.Background() },
			ping: func(*testing.T, context.Context) error { return errors.New("db unavailable") },
			want: &oas.HealthReadyServiceUnavailable{},
		},
		{
			name: "ping receives deadline bounded by healthReadyTimeout",
			ctx:  func(*testing.T) context.Context { return context.Background() },
			ping: func(t *testing.T, ctx context.Context) error {
				t.Helper()

				deadline, ok := ctx.Deadline()
				assert.True(t, ok)
				assert.Positive(t, time.Until(deadline))
				assert.LessOrEqual(t, time.Until(deadline), healthReadyTimeout)

				return context.DeadlineExceeded
			},
			want: &oas.HealthReadyServiceUnavailable{},
		},
		{
			name: "parent deadline cancels ping and returns unavailable",
			ctx: func(t *testing.T) context.Context {
				t.Helper()

				ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
				t.Cleanup(cancel)

				return ctx
			},
			ping: func(t *testing.T, ctx context.Context) error {
				t.Helper()

				<-ctx.Done()
				assert.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)

				return ctx.Err()
			},
			want: &oas.HealthReadyServiceUnavailable{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := mocks.NewDBHealthCheckerMock(t)
			db.EXPECT().
				Ping(mock.Anything).
				RunAndReturn(func(ctx context.Context) error {
					return tt.ping(t, ctx)
				}).
				Once()

			got, err := NewHealth(db).HealthReady(tt.ctx(t))

			assert.NoError(t, err)
			assert.IsType(t, tt.want, got)
		})
	}
}
