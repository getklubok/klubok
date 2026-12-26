package b // want package:"b"

import (
	"context"
	"errors"

	"domain"
	"service"
)

type ItemHandler interface {
	Checked(ctx context.Context, id string) (string, error)
	Swallowed(ctx context.Context, id string) (string, error)
	Helper(ctx context.Context, id string) (string, error)
	WrapHelper(ctx context.Context, id string) (string, error)
	Message(ctx context.Context, id string) (string, error)
	Plain(ctx context.Context) (string, error)
	Negated(ctx context.Context, id string) (string, error)
}

type Service interface {
	Get(ctx context.Context, id string) (string, error)
	Plain(ctx context.Context) error
	Lookup(ctx context.Context, id string) (string, error)
}

type Handler struct {
	svc Service
}

var _ Service = (*service.Service)(nil)

func (h *Handler) Checked(ctx context.Context, id string) (string, error) {
	item, err := h.svc.Get(ctx, id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrForbidden) {
			return "", nil
		}

		return "", err
	}

	return item, nil
}

// Swallowed только логирует ошибку: ответ не зависит от неё.
func (h *Handler) Swallowed(ctx context.Context, id string) (string, error) {
	if _, err := h.svc.Get(ctx, id); err != nil {
		h.log(err)
	}

	return "", nil
}

// Helper проверяет ошибку в функции своего пакета.
func (h *Handler) Helper(ctx context.Context, id string) (string, error) {
	_, err := h.svc.Get(ctx, id)
	if err != nil {
		return h.code(err), nil
	}

	return "", nil
}

// WrapHelper передаёт ошибку в функцию своего пакета.
func (h *Handler) WrapHelper(ctx context.Context, id string) (string, error) {
	_, err := h.svc.Get(ctx, id)
	if err != nil {
		return wrap(err), nil
	}

	return "", nil
}

// Message подставляет ошибку в текст ответа.
func (h *Handler) Message(ctx context.Context, id string) (string, error) {
	_, err := h.svc.Get(ctx, id)
	if err != nil {
		return domain.ErrForbidden.Error() + domain.ErrNotFound.Error(), nil
	}

	return "", nil
}

// Plain – сервис без доменных ошибок.
func (h *Handler) Plain(ctx context.Context) (string, error) {
	if err := h.svc.Plain(ctx); err != nil {
		return "", err
	}

	return "", nil
}

// notHandler – обычный метод, не endpoint.
func (h *Handler) notHandler(ctx context.Context, id string) error {
	_, err := h.svc.Get(ctx, id)

	return err
}

func (h *Handler) log(err error) {}

func (h *Handler) code(err error) string {
	if errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrForbidden) {
		return "404"
	}

	return "500"
}

func wrap(err error) string {
	if errors.Is(err, domain.ErrForbidden) || errors.Is(err, domain.ErrNotFound) {
		return "403"
	}

	return "500"
}

// Negated – сервис исключает доменную ошибку условием, возвращать её не может.
func (h *Handler) Negated(ctx context.Context, id string) (string, error) {
	if item, err := h.svc.Lookup(ctx, id); err != nil {
		return "", err
	} else if item == "" {
		return "", nil
	}

	return "", nil
}
