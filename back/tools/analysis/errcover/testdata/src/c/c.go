package c // want package:"c"

import (
	"context"

	"service"
)

type ItemHandler interface {
	ByFlag(ctx context.Context) error
	ByDirective(ctx context.Context) error
}

type Service interface {
	Typed(ctx context.Context) error
}

var _ Service = (*service.Service)(nil)

type Handler struct {
	svc Service
}

// ByFlag исключён флагом -allow.
func (h *Handler) ByFlag(ctx context.Context) error {
	if err := h.svc.Typed(ctx); err != nil {
		return err
	}

	return nil
}

// ByDirective пропускает проверку.
//
//errcover:allow 500 здесь допустим.
func (h *Handler) ByDirective(ctx context.Context) error {
	if err := h.svc.Typed(ctx); err != nil {
		return err
	}

	return nil
}
