package permission

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"klubok/internal/application/tracer"
	"klubok/internal/domain"
)

type Service struct {
	querier Querier
}

func NewService(querier Querier) *Service {
	return &Service{
		querier: querier,
	}
}

func (s *Service) HasDiagramPermission(
	ctx context.Context,
	diagramID domain.DiagramID,
	userID domain.UserID,
	permissions []domain.DiagramCollaboratorPermission,
) (bool, error) {
	ctx, span := tracer.Start(ctx, "permission.HasDiagramPermission")
	defer span.End()

	record, err := s.querier.DiagramCollaboratorExist(ctx, diagramID.String(), userID.String())
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, domain.ErrDiagramNotFound
		}

		return false, fmt.Errorf("check diagram collaborator: %w", err)
	}

	if slices.Contains(permissions, record.Permission) {
		return true, nil
	}

	return false, nil
}

// RequireOwner требует право владельца диаграммы.
func (s *Service) RequireOwner(
	ctx context.Context,
	diagramID domain.DiagramID,
	userID domain.UserID,
) error {
	return s.require(ctx, diagramID, userID, domain.DiagramCollaboratorPermissionOwner)
}

// RequireView требует право чтения диаграммы (OWNER, EDIT или VIEW).
func (s *Service) RequireView(
	ctx context.Context,
	diagramID domain.DiagramID,
	userID domain.UserID,
) error {
	return s.require(ctx, diagramID, userID,
		domain.DiagramCollaboratorPermissionOwner,
		domain.DiagramCollaboratorPermissionEdit,
		domain.DiagramCollaboratorPermissionView,
	)
}

// RequireEdit требует право изменения диаграммы (OWNER или EDIT).
func (s *Service) RequireEdit(
	ctx context.Context,
	diagramID domain.DiagramID,
	userID domain.UserID,
) error {
	return s.require(ctx, diagramID, userID,
		domain.DiagramCollaboratorPermissionOwner,
		domain.DiagramCollaboratorPermissionEdit,
	)
}

// require проверяет, что у пользователя есть одно из указанных прав на диаграмму.
// Возвращает domain.ErrDiagramNotFound, domain.ErrDiagramForbidden или
// завёрнутую внутреннюю ошибку.
func (s *Service) require(
	ctx context.Context,
	diagramID domain.DiagramID,
	userID domain.UserID,
	permissions ...domain.DiagramCollaboratorPermission,
) error {
	ctx, span := tracer.Start(ctx, "permission.Require")
	defer span.End()

	ok, err := s.HasDiagramPermission(ctx, diagramID, userID, permissions)
	if err != nil {
		return err
	}

	if !ok {
		return domain.ErrDiagramForbidden
	}

	return nil
}
