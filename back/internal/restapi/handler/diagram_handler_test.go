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

func TestDiagram_DiagramList_UnknownPermissionIsSkipped(t *testing.T) {
	diagramSvc := mocks.NewDiagramServiceMock(t)
	diagramSvc.EXPECT().
		List(mock.Anything, domain.UserID("user-1")).
		Return([]domain.Diagram{
			{ID: "diag-1", Title: "Diagram 1", Permission: domain.DiagramCollaboratorPermission("FOO")},
			{ID: "diag-2", Title: "Diagram 2", Permission: domain.DiagramCollaboratorPermissionView},
		}, nil)

	h := &Diagram{diagramService: diagramSvc, log: zap.NewNop()}

	got, err := h.DiagramList(userCtx("user-1"))

	assert.NoError(t, err)
	assert.Equal(t, &oas.DiagramListResponse{
		Diagrams: []oas.Diagram{
			{
				ID:         oas.Ulid("diag-2"),
				Title:      oas.DiagramTitle("Diagram 2"),
				Permission: oas.DiagramCollaboratorPermissionEnumVIEW,
			},
		},
	}, got)
}
