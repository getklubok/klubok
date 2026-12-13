package handler

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"klubok/internal/domain"
	"klubok/internal/restapi/handler/mocks"
	"klubok/internal/restapi/oas"
)

func TestShape_ShapeBatchUpsert_EmptyList(t *testing.T) {
	diagramSvc := mocks.NewDiagramServiceMock(t)
	diagramSvc.EXPECT().
		ShapeBatchUpsert(mock.Anything, domain.UserID("user-1"), domain.DiagramID("diag-1"), []domain.DiagramShape{}).
		Return(nil)

	h := &Shape{
		diagramService: diagramSvc,
		permissionService: allowPerms(t, "diag-1", "user-1", true, nil,
			domain.DiagramCollaboratorPermissionOwner,
			domain.DiagramCollaboratorPermissionEdit,
		),
		log: zap.NewNop(),
	}

	got, err := h.ShapeBatchUpsert(userCtx("user-1"),
		&oas.ShapeBatchUpsertRequest{Shapes: []oas.DiagramShape{}},
		oas.ShapeBatchUpsertParams{DiagramId: "diag-1"},
	)

	assert.NoError(t, err)
	assert.Equal(t, &oas.ShapeBatchUpsertNoContent{}, got)
}
