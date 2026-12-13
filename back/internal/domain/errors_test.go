package domain

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
)

func TestIsErrors(t *testing.T) {
	pgerr := func(code string) error {
		return &pgconn.PgError{Code: code}
	}

	tests := []struct {
		name        string
		err         error
		wantFailed  bool
		wantTooMany bool
		wantUnique  bool
	}{
		{
			name: "nil",
			err:  nil,
		},
		{
			name:       "failed precondition",
			err:        NewFailedPreconditionError("precondition"),
			wantFailed: true,
		},
		{
			name:       "wrapped failed precondition",
			err:        fmt.Errorf("wrap: %w", NewFailedPreconditionError("precondition")),
			wantFailed: true,
		},
		{
			name:        "too many requests",
			err:         NewTooManyRequestsError("too many"),
			wantTooMany: true,
		},
		{
			name:        "wrapped too many requests",
			err:         fmt.Errorf("wrap: %w", NewTooManyRequestsError("too many")),
			wantTooMany: true,
		},
		{
			name: "foreign error type",
			err:  errors.New("other"),
		},
		{
			name:       "unique violation",
			err:        pgerr("23505"),
			wantUnique: true,
		},
		{
			name:       "wrapped unique violation",
			err:        fmt.Errorf("wrap: %w", pgerr("23505")),
			wantUnique: true,
		},
		{
			name: "foreign key violation",
			err:  pgerr("23503"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.wantFailed, IsFailedPreconditionError(tt.err))
			assert.Equal(t, tt.wantTooMany, IsTooManyRequestsError(tt.err))
			assert.Equal(t, tt.wantUnique, IsDBUniqueViolationError(tt.err))
		})
	}
}
