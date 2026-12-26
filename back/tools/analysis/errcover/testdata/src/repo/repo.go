package repo // want package:"repo"

import (
	"context"

	"domain"
)

type DB struct{}

func (r *DB) Find(ctx context.Context, id string) (string, error) {
	return "", domain.ErrNotFound
}
