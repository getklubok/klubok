package handler

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"klubok/internal/domain"
	"klubok/internal/restapi/handler/mocks"
	"klubok/internal/restapi/oas"
)

func TestDiagram_HandlersCoverage(t *testing.T) {
	t.Run("Create success", func(t *testing.T) {
		svc := mocks.NewDiagramServiceMock(t)
		svc.EXPECT().
			Create(mock.Anything, "Title", domain.UserID("user-1")).
			Return(domain.Diagram{
				ID:         "diag-1",
				Title:      "Title",
				Permission: domain.DiagramCollaboratorPermissionOwner,
			}, nil)

		h := &Diagram{diagramService: svc, sanitizer: identitySanitizer{}, log: zap.NewNop()}
		got, err := h.DiagramCreate(userCtx("user-1"), &oas.DiagramCreateRequest{Title: "Title"})
		require.NoError(t, err)
		res, ok := got.(*oas.DiagramResponse)
		require.True(t, ok)
		assert.Equal(t, oas.Ulid("diag-1"), res.Diagram.ID)
		assert.Equal(t, oas.DiagramTitle("Title"), res.Diagram.Title)
		assert.Equal(t, oas.DiagramCollaboratorPermissionEnumOWNER, res.Diagram.Permission)
	})

	t.Run("Delete success", func(t *testing.T) {
		svc := mocks.NewDiagramServiceMock(t)
		svc.EXPECT().Delete(mock.Anything, domain.DiagramID("diag-1")).Return(nil)

		h := &Diagram{
			diagramService:    svc,
			permissionService: allowPerms(t, "diag-1", "user-1", true, nil, domain.DiagramCollaboratorPermissionOwner),
			log:               zap.NewNop(),
		}
		got, err := h.DiagramDelete(userCtx("user-1"), oas.DiagramDeleteParams{DiagramId: "diag-1"})
		require.NoError(t, err)
		assert.Equal(t, &oas.DiagramDeleteNoContent{}, got)
	})

	t.Run("SetTitle success", func(t *testing.T) {
		svc := mocks.NewDiagramServiceMock(t)
		svc.EXPECT().
			SetTitle(mock.Anything, domain.DiagramID("diag-1"), "New").
			Return(nil)

		h := &Diagram{
			diagramService: svc,
			permissionService: allowPerms(t, "diag-1", "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionEdit,
			),
			sanitizer: identitySanitizer{},
			log:       zap.NewNop(),
		}
		got, err := h.DiagramSetTitle(userCtx("user-1"), &oas.DiagramSetTitleRequest{Title: "New"}, oas.DiagramSetTitleParams{DiagramId: "diag-1"})
		require.NoError(t, err)
		assert.Equal(t, &oas.DiagramSetTitleNoContent{}, got)
	})

	t.Run("Info success", func(t *testing.T) {
		svc := mocks.NewDiagramServiceMock(t)
		svc.EXPECT().
			InfoByUser(mock.Anything, domain.DiagramID("diag-1"), domain.UserID("user-1")).
			Return(domain.DiagramInfo{
				ID:         "diag-1",
				Title:      "Title",
				Permission: domain.DiagramCollaboratorPermissionView,
				MaxImages:  10,
			}, nil)

		h := &Diagram{
			diagramService: svc,
			permissionService: allowPerms(t, "diag-1", "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionView,
				domain.DiagramCollaboratorPermissionEdit,
			),
			log: zap.NewNop(),
		}
		got, err := h.DiagramInfo(userCtx("user-1"), oas.DiagramInfoParams{DiagramId: "diag-1"})
		require.NoError(t, err)
		res, ok := got.(*oas.DiagramInfoResponse)
		require.True(t, ok)
		assert.Equal(t, oas.DiagramTitle("Title"), res.DiagramInfo.Title)
		assert.Equal(t, int(10), res.DiagramInfo.MaxImages)
	})

	t.Run("Stat success", func(t *testing.T) {
		ws := mocks.NewWebSocketManagerMock(t)
		ws.EXPECT().
			GetDiagramStats(domain.DiagramID("diag-1")).
			Return(domain.WebSocketStatDiagram{
				Connections: 2,
				CursorPositions: []domain.WebSocketCursorPosition{
					{UserID: "user-2", Username: "bob", X: 1, Y: 2},
				},
			})

		h := &Diagram{
			permissionService: allowPerms(t, "diag-1", "user-1", true, nil, domain.DiagramCollaboratorPermissionOwner),
			wsManager:         ws,
			log:               zap.NewNop(),
		}
		got, err := h.DiagramStat(userCtx("user-1"), oas.DiagramStatParams{DiagramId: "diag-1"})
		require.NoError(t, err)
		res, ok := got.(*oas.DiagramStatResponse)
		require.True(t, ok)
		assert.Equal(t, int32(2), res.WebsocketConnections)
		require.Len(t, res.CursorPositions, 1)
		assert.Equal(t, oas.Ulid("user-2"), res.CursorPositions[0].UserId)
	})

	t.Run("OnlineUsers success", func(t *testing.T) {
		svc := mocks.NewDiagramServiceMock(t)
		svc.EXPECT().
			OnlineUsers(mock.Anything, domain.DiagramID("diag-1")).
			Return([]domain.WebSocketUser{{ID: "user-2", Username: "bob"}})

		h := &Diagram{
			diagramService: svc,
			permissionService: allowPerms(t, "diag-1", "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionView,
				domain.DiagramCollaboratorPermissionEdit,
			),
			log: zap.NewNop(),
		}
		got, err := h.DiagramOnlineUsers(userCtx("user-1"), oas.DiagramOnlineUsersParams{DiagramId: "diag-1"})
		require.NoError(t, err)
		res, ok := got.(*oas.DiagramOnlineUsersResponse)
		require.True(t, ok)
		require.Len(t, res.OnlineUsers, 1)
		assert.Equal(t, oas.Username("bob"), res.OnlineUsers[0].UserName)
	})

	t.Run("Clone success", func(t *testing.T) {
		svc := mocks.NewDiagramServiceMock(t)
		svc.EXPECT().
			Clone(mock.Anything, domain.DiagramID("diag-1"), domain.UserID("user-1")).
			Return(domain.Diagram{
				ID:         "diag-2",
				Title:      "Copy",
				Permission: domain.DiagramCollaboratorPermissionOwner,
			}, nil)

		h := &Diagram{
			diagramService: svc,
			permissionService: allowPerms(t, "diag-1", "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionEdit,
			),
			log: zap.NewNop(),
		}
		got, err := h.DiagramClone(userCtx("user-1"), oas.DiagramCloneParams{DiagramId: "diag-1"})
		require.NoError(t, err)
		res, ok := got.(*oas.DiagramResponse)
		require.True(t, ok)
		assert.Equal(t, oas.Ulid("diag-2"), res.Diagram.ID)
	})

	t.Run("Import success", func(t *testing.T) {
		svc := mocks.NewDiagramServiceMock(t)
		svc.EXPECT().
			Import(mock.Anything, domain.UserID("user-1"), mock.Anything).
			Run(func(_ context.Context, _ domain.UserID, info domain.DiagramInfo) {
				assert.Equal(t, "Imported", info.Title)
				assert.Equal(t, domain.DiagramCollaboratorPermissionOwner, info.Permission)
				require.Len(t, info.Shapes, 1)
				assert.Equal(t, domain.ShapeID("shape-1"), info.Shapes[0].ID)
				assert.Equal(t, domain.DiagramShapeTypeSquare, info.Shapes[0].Type)
			}).
			Return(domain.Diagram{
				ID:         "diag-2",
				Title:      "Imported",
				Permission: domain.DiagramCollaboratorPermissionOwner,
			}, nil)

		h := &Diagram{diagramService: svc, sanitizer: identitySanitizer{}, log: zap.NewNop()}
		got, err := h.DiagramImport(userCtx("user-1"), &oas.DiagramImportRequest{
			Title: "Imported",
			Shapes: []oas.DiagramShape{
				{ID: "shape-1", Tp: oas.DiagramShapeTypeEnumS, Txt: "text"},
			},
			Connections: []oas.DiagramConnection{{Fid: "shape-1", Tid: "shape-2"}},
		})
		require.NoError(t, err)
		res, ok := got.(*oas.DiagramResponse)
		require.True(t, ok)
		assert.Equal(t, oas.Ulid("diag-2"), res.Diagram.ID)
	})

	t.Run("Import rejects empty shape text", func(t *testing.T) {
		h := &Diagram{sanitizer: identitySanitizer{}, log: zap.NewNop()}
		got, err := h.DiagramImport(userCtx("user-1"), &oas.DiagramImportRequest{
			Title:  "Imported",
			Shapes: []oas.DiagramShape{{ID: "shape-1", Tp: oas.DiagramShapeTypeEnumS}},
		})
		require.NoError(t, err)
		assert.Equal(t, &oas.DiagramImportBadRequest{}, got)
	})
}
