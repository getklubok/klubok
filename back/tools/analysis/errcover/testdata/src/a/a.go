package a // want package:"a"

import (
	"context"
	"errors"

	"domain"
	"service"
)

type ItemHandler interface {
	Bad(ctx context.Context, id string) (string, error)
	Partial(ctx context.Context, id string) (string, error)
	Direct(ctx context.Context, id string) (string, error)
	Switch(ctx context.Context, id string) (string, error)
	Closure(ctx context.Context, id string) (string, error)
	Typed(ctx context.Context) error
}

type Service interface {
	Get(ctx context.Context, id string) (string, error)
	Plain(ctx context.Context) error
	Typed(ctx context.Context) error
}

type Handler struct {
	svc Service
}

var _ Service = (*service.Service)(nil)

func (h *Handler) Bad(ctx context.Context, id string) (string, error) {
	item, err := h.svc.Get(ctx, id) // want `Bad calls h\.svc\.Get which can return domain\.ErrNotFound` `Bad calls h\.svc\.Get which can return domain\.ErrForbidden`
	if err != nil {
		return "", err
	}

	return item, nil
}

func (h *Handler) Partial(ctx context.Context, id string) (string, error) {
	item, err := h.svc.Get(ctx, id) // want `Partial calls h\.svc\.Get which can return domain\.ErrForbidden, but the handler never checks it and answers 500`
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return "", nil
		}

		return "", err
	}

	return item, nil
}

func (h *Handler) Direct(ctx context.Context, id string) (string, error) {
	return h.svc.Get(ctx, id) // want `Direct calls h\.svc\.Get which can return domain\.ErrNotFound` `Direct calls h\.svc\.Get which can return domain\.ErrForbidden`
}

func (h *Handler) Switch(ctx context.Context, id string) (string, error) {
	_, err := h.svc.Get(ctx, id) // want `Switch calls h\.svc\.Get which can return domain\.ErrForbidden, but the handler never checks it and answers 500`
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return "", nil
	default:
		return "", err
	}
}

func (h *Handler) Closure(ctx context.Context, id string) (string, error) {
	_, err := h.svc.Get(ctx, id) // want `Closure calls h\.svc\.Get which can return domain\.ErrNotFound` `Closure calls h\.svc\.Get which can return domain\.ErrForbidden`
	if err := func() error {
		if err != nil {
			return err
		}

		return nil
	}(); err != nil {
		return "", err
	}

	return "", nil
}

func (h *Handler) Typed(ctx context.Context) error {
	if err := h.svc.Typed(ctx); err != nil { // want `Typed calls h\.svc\.Typed which can return domain\.ErrForbidden, but the handler never checks it and answers 500`
		return err
	}

	return nil
}
