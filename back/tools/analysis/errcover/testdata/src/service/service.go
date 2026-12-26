package service // want package:"service"

import (
	"context"
	"errors"
	"fmt"

	"domain"
	"repo"
)

type Repo interface {
	Find(ctx context.Context, id string) (string, error)
}

var _ Repo = (*repo.DB)(nil)

type Service struct {
	repo Repo
}

// Get возвращает элемент; для id "forbidden" – ErrForbidden.
func (s *Service) Get(ctx context.Context, id string) (string, error) {
	if id == "forbidden" {
		return "", domain.ErrForbidden
	}

	item, err := s.repo.Find(ctx, id)
	if err != nil {
		return "", fmt.Errorf("find: %w", err)
	}

	return item, nil
}

func (s *Service) Plain(ctx context.Context) error {
	return errors.New("boom")
}

func (s *Service) Typed(ctx context.Context) error {
	return errors.Join(domain.ErrForbidden, errors.New("boom"))
}

// Lookup не возвращает ErrNotFound: ветка с return исключает её условием.
func (s *Service) Lookup(ctx context.Context, id string) (string, error) {
	_, err := s.repo.Find(ctx, id)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return "", fmt.Errorf("find: %w", err)
	}

	return "ok", nil
}
