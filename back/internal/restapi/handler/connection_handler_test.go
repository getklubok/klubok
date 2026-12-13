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

func TestConnection_ConnectionBatchUpsert_EmptyList(t *testing.T) {
	diagramSvc := mocks.NewDiagramServiceMock(t)
	diagramSvc.EXPECT().
		ConnectionBatchUpsert(mock.Anything, domain.UserID("user-1"), domain.DiagramID("diag-1"), []domain.DiagramConnection{}).
		Return(nil)

	h := &Connection{
		diagramService: diagramSvc,
		permissionService: allowPerms(t, "diag-1", "user-1", true, nil,
			domain.DiagramCollaboratorPermissionOwner,
			domain.DiagramCollaboratorPermissionEdit,
		),
		log: zap.NewNop(),
	}

	got, err := h.ConnectionBatchUpsert(userCtx("user-1"),
		&oas.ConnectionBatchUpsertRequest{Connections: []oas.DiagramConnection{}},
		oas.ConnectionBatchUpsertParams{DiagramId: "diag-1"},
	)

	assert.NoError(t, err)
	assert.Equal(t, &oas.ConnectionBatchUpsertNoContent{}, got)
}
