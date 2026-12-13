//go:build integration && postgres

package db

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/db/sqlc"
	"klubok/internal/domain"
)

// Окно повторной отправки кода авторизации, см. authCodeResendInterval в
// internal/application/service/user/service.go.
const testAuthCodeResendInterval = 60 * time.Second

// TestIntegration_AuthCodeUpsert проверяет условный upsert кода авторизации
// на реальной БД: окно повторной отправки и refresh created_at.
func TestIntegration_AuthCodeUpsert(t *testing.T) {
	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "First upsert inserts code",
			run: func(t *testing.T) {
				uc := setup(t)
				queries := sqlc.New(testDB.Pool())

				user := createUser(t, uc, "auth-code-first@example.com")

				rows, err := queries.AuthCodeUpsert(testCtx, sqlc.AuthCodeUpsertParams{
					ID:            domain.NewID(),
					UserID:        user.ID,
					UserEmail:     user.Email,
					Code:          "111111",
					CreatedBefore: time.Now(),
				})
				require.NoError(t, err)
				assert.Equal(t, int64(1), rows)

				_, err = queries.AuthCodeFind(testCtx, user.Email, "111111")
				require.NoError(t, err)
			},
		},
		{
			name: "Resend inside interval is throttled and keeps old code",
			run: func(t *testing.T) {
				uc := setup(t)
				queries := sqlc.New(testDB.Pool())

				user := createUser(t, uc, "auth-code-throttle@example.com")

				_, err := queries.AuthCodeUpsert(testCtx, sqlc.AuthCodeUpsertParams{
					ID:            domain.NewID(),
					UserID:        user.ID,
					UserEmail:     user.Email,
					Code:          "222222",
					CreatedBefore: time.Now(),
				})
				require.NoError(t, err)

				rows, err := queries.AuthCodeUpsert(testCtx, sqlc.AuthCodeUpsertParams{
					ID:            domain.NewID(),
					UserID:        user.ID,
					UserEmail:     user.Email,
					Code:          "333333",
					CreatedBefore: time.Now().Add(-testAuthCodeResendInterval),
				})
				require.NoError(t, err)
				assert.Equal(t, int64(0), rows)

				// Старый код остался действующим, новый не записался.
				_, err = queries.AuthCodeFind(testCtx, user.Email, "222222")
				require.NoError(t, err)
				_, err = queries.AuthCodeFind(testCtx, user.Email, "333333")
				require.ErrorIs(t, err, pgx.ErrNoRows)
			},
		},
		{
			name: "Resend after interval updates code and refreshes created_at",
			run: func(t *testing.T) {
				uc := setup(t)
				queries := sqlc.New(testDB.Pool())

				user := createUser(t, uc, "auth-code-resend@example.com")

				_, err := queries.AuthCodeUpsert(testCtx, sqlc.AuthCodeUpsertParams{
					ID:            domain.NewID(),
					UserID:        user.ID,
					UserEmail:     user.Email,
					Code:          "444444",
					CreatedBefore: time.Now(),
				})
				require.NoError(t, err)

				// Симулируем, что окно уже прошло: сдвигаем created_at назад.
				staleTime := time.Now().Add(-2 * testAuthCodeResendInterval)
				_, err = testDB.Pool().Exec(testCtx,
					"UPDATE auth_codes SET created_at = $1 WHERE user_id = $2",
					staleTime, user.ID,
				)
				require.NoError(t, err)

				rows, err := queries.AuthCodeUpsert(testCtx, sqlc.AuthCodeUpsertParams{
					ID:            domain.NewID(),
					UserID:        user.ID,
					UserEmail:     user.Email,
					Code:          "555555",
					CreatedBefore: time.Now().Add(-testAuthCodeResendInterval),
				})
				require.NoError(t, err)
				assert.Equal(t, int64(1), rows)

				_, err = queries.AuthCodeFind(testCtx, user.Email, "555555")
				require.NoError(t, err)

				var refreshed bool
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT created_at > now() - interval '10 seconds' FROM auth_codes WHERE user_email = $1",
					user.Email,
				).Scan(&refreshed)
				require.NoError(t, err)
				assert.True(t, refreshed, "created_at should be refreshed on resend")
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.run(t)
		})
	}
}
