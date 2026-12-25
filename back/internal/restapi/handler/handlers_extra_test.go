package handler

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"klubok/internal/application/service/diagram"
	"klubok/internal/domain"
	"klubok/internal/restapi/handler/mocks"
	"klubok/internal/restapi/oas"
)

func TestComment_HandlersCoverage(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diag-1")
		shapeID   = domain.ShapeID("shape-1")
	)

	createdAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	t.Run("CommentCreate success", func(t *testing.T) {
		diagramSvc := mocks.NewDiagramServiceMock(t)
		diagramSvc.EXPECT().
			CommentCreate(mock.Anything, domain.UserID("user-1"), domain.DiagramComment{
				DiagramID:      diagramID,
				DiagramShapeID: shapeID,
				UserID:         "user-1",
				Text:           "hello",
			}).
			Return(domain.DiagramComment{
				ID:        "comment-1",
				UserName:  "alice",
				Text:      "hello",
				IsUnread:  true,
				CreatedAt: createdAt,
			}, nil)

		h := &Comment{
			diagramService: diagramSvc,
			permissionService: allowPerms(t, diagramID, "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionView,
				domain.DiagramCollaboratorPermissionEdit,
			),
			sanitizer: identitySanitizer{},
			log:       zap.NewNop(),
		}

		got, err := h.CommentCreate(userCtx("user-1"),
			&oas.CommentCreateRequest{Text: "hello"},
			oas.CommentCreateParams{DiagramId: "diag-1", DiagramShapeId: "shape-1"},
		)
		require.NoError(t, err)
		res, ok := got.(*oas.CommentCreateResponse)
		require.True(t, ok)
		assert.Equal(t, oas.Ulid("comment-1"), res.Comment.ID)
		assert.Equal(t, oas.Username("alice"), res.Comment.UserName)
		assert.Equal(t, "hello", res.Comment.Text)
		assert.True(t, res.Comment.IsUnread)
		assert.Equal(t, oas.Datetime(createdAt), res.Comment.CreatedAt)
	})

	t.Run("CommentCreate rejects empty text", func(t *testing.T) {
		h := &Comment{
			permissionService: allowPerms(t, diagramID, "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionView,
				domain.DiagramCollaboratorPermissionEdit,
			),
			sanitizer: identitySanitizer{},
			log:       zap.NewNop(),
		}

		got, err := h.CommentCreate(userCtx("user-1"),
			&oas.CommentCreateRequest{Text: ""},
			oas.CommentCreateParams{DiagramId: "diag-1", DiagramShapeId: "shape-1"},
		)
		require.NoError(t, err)
		assert.Equal(t, &oas.CommentCreateBadRequest{}, got)
	})

	t.Run("CommentCreate maps shape not in diagram to bad request", func(t *testing.T) {
		diagramSvc := mocks.NewDiagramServiceMock(t)
		diagramSvc.EXPECT().
			CommentCreate(mock.Anything, domain.UserID("user-1"), mock.Anything).
			Return(domain.DiagramComment{}, diagram.ErrShapeNotInDiagram)

		h := &Comment{
			diagramService: diagramSvc,
			permissionService: allowPerms(t, diagramID, "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionView,
				domain.DiagramCollaboratorPermissionEdit,
			),
			sanitizer: identitySanitizer{},
			log:       zap.NewNop(),
		}

		got, err := h.CommentCreate(userCtx("user-1"),
			&oas.CommentCreateRequest{Text: "hello"},
			oas.CommentCreateParams{DiagramId: "diag-1", DiagramShapeId: "shape-1"},
		)
		require.NoError(t, err)
		assert.Equal(t, &oas.CommentCreateBadRequest{}, got)
	})

	t.Run("CommentList success", func(t *testing.T) {
		diagramSvc := mocks.NewDiagramServiceMock(t)
		diagramSvc.EXPECT().
			CommentList(mock.Anything, domain.UserID("user-1"), diagramID, shapeID).
			Return([]domain.DiagramComment{
				{ID: "comment-1", UserName: "alice", Text: "hello", CreatedAt: createdAt},
			}, nil)

		h := &Comment{
			diagramService: diagramSvc,
			permissionService: allowPerms(t, diagramID, "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionView,
				domain.DiagramCollaboratorPermissionEdit,
			),
			log: zap.NewNop(),
		}

		got, err := h.CommentList(userCtx("user-1"),
			oas.CommentListParams{DiagramId: "diag-1", DiagramShapeId: "shape-1"},
		)
		require.NoError(t, err)
		res, ok := got.(*oas.CommentListResponse)
		require.True(t, ok)
		require.Len(t, res.Comments, 1)
		assert.Equal(t, oas.Ulid("comment-1"), res.Comments[0].ID)
		assert.Equal(t, "hello", res.Comments[0].Text)
	})

	t.Run("CommentMarkRead success", func(t *testing.T) {
		diagramSvc := mocks.NewDiagramServiceMock(t)
		diagramSvc.EXPECT().
			CommentMarkRead(mock.Anything, domain.UserID("user-1"), diagramID, shapeID, domain.CommentID("comment-1")).
			Return(nil)

		h := &Comment{
			diagramService: diagramSvc,
			permissionService: allowPerms(t, diagramID, "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionView,
				domain.DiagramCollaboratorPermissionEdit,
			),
			log: zap.NewNop(),
		}

		got, err := h.CommentMarkRead(userCtx("user-1"),
			&oas.CommentMarkReadRequest{LastCommentId: "comment-1"},
			oas.CommentMarkReadParams{DiagramId: "diag-1", DiagramShapeId: "shape-1"},
		)
		require.NoError(t, err)
		assert.Equal(t, &oas.CommentMarkReadNoContent{}, got)
	})
}

func TestConnection_HandlersCoverage(t *testing.T) {
	const diagramID = domain.DiagramID("diag-1")

	t.Run("ConnectionUpsert success", func(t *testing.T) {
		diagramSvc := mocks.NewDiagramServiceMock(t)
		diagramSvc.EXPECT().
			ConnectionUpsert(mock.Anything, domain.UserID("user-1"), diagramID, domain.DiagramConnection{
				FromShapeID: "from-1",
				ToShapeID:   "to-1",
			}).
			Return(nil)

		h := &Connection{
			diagramService: diagramSvc,
			permissionService: allowPerms(t, diagramID, "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionEdit,
			),
			log: zap.NewNop(),
		}

		got, err := h.ConnectionUpsert(userCtx("user-1"),
			&oas.ConnectionUpsertRequest{Connection: oas.DiagramConnection{Fid: "from-1", Tid: "to-1"}},
			oas.ConnectionUpsertParams{DiagramId: "diag-1"},
		)
		require.NoError(t, err)
		assert.Equal(t, &oas.ConnectionUpsertNoContent{}, got)
	})

	t.Run("ConnectionDelete success", func(t *testing.T) {
		diagramSvc := mocks.NewDiagramServiceMock(t)
		diagramSvc.EXPECT().
			ConnectionDelete(mock.Anything, domain.UserID("user-1"), diagramID, domain.DiagramConnection{
				FromShapeID: "from-1",
				ToShapeID:   "to-1",
			}).
			Return(nil)

		h := &Connection{
			diagramService: diagramSvc,
			permissionService: allowPerms(t, diagramID, "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionEdit,
			),
			log: zap.NewNop(),
		}

		got, err := h.ConnectionDelete(userCtx("user-1"), oas.ConnectionDeleteParams{
			DiagramId:   "diag-1",
			FromShapeId: "from-1",
			ToShapeId:   "to-1",
		})
		require.NoError(t, err)
		assert.Equal(t, &oas.ConnectionDeleteNoContent{}, got)
	})

	t.Run("conversions", func(t *testing.T) {
		assert.Nil(t, diagramConnectionsFromDomain(nil))

		got := diagramConnectionsFromDomain([]domain.DiagramConnection{
			{FromShapeID: "from-1", ToShapeID: "to-1"},
		})
		assert.Equal(t, []oas.DiagramConnection{{Fid: "from-1", Tid: "to-1"}}, got)

		domainConn := diagramConnectionToDomain(oas.DiagramConnection{Fid: "from-1", Tid: "to-1"})
		assert.Equal(t, domain.DiagramConnection{FromShapeID: "from-1", ToShapeID: "to-1"}, domainConn)
	})
}

func TestShape_HandlersCoverage(t *testing.T) {
	const diagramID = domain.DiagramID("diag-1")

	apiShape := oas.DiagramShape{
		ID:  "shape-1",
		Tp:  oas.DiagramShapeTypeEnumS,
		L:   1,
		T:   2,
		W:   10,
		H:   20,
		Txt: "hello",
	}
	domainShape := domain.DiagramShape{
		ID:     "shape-1",
		Type:   domain.DiagramShapeTypeSquare,
		Left:   1,
		Top:    2,
		Width:  10,
		Height: 20,
		Text:   "hello",
		// text align defaults to center
		TextAlign: domain.DiagramShapeTextAlignCenter,
	}

	t.Run("ShapeUpsert success", func(t *testing.T) {
		diagramSvc := mocks.NewDiagramServiceMock(t)
		diagramSvc.EXPECT().
			ShapeUpsert(mock.Anything, domain.UserID("user-1"), diagramID, domainShape).
			Return(nil)

		h := &Shape{
			diagramService: diagramSvc,
			permissionService: allowPerms(t, diagramID, "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionEdit,
			),
			sanitizer: identitySanitizer{},
			log:       zap.NewNop(),
		}

		got, err := h.ShapeUpsert(userCtx("user-1"),
			&oas.ShapeUpsertRequest{Shape: apiShape},
			oas.ShapeUpsertParams{DiagramId: "diag-1"},
		)
		require.NoError(t, err)
		assert.Equal(t, &oas.ShapeUpsertNoContent{}, got)
	})

	t.Run("ShapeUpsert rejects empty text", func(t *testing.T) {
		h := &Shape{
			permissionService: allowPerms(t, diagramID, "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionEdit,
			),
			sanitizer: identitySanitizer{},
			log:       zap.NewNop(),
		}

		got, err := h.ShapeUpsert(userCtx("user-1"),
			&oas.ShapeUpsertRequest{Shape: oas.DiagramShape{ID: "shape-1", Tp: oas.DiagramShapeTypeEnumS}},
			oas.ShapeUpsertParams{DiagramId: "diag-1"},
		)
		require.NoError(t, err)
		assert.Equal(t, &oas.ShapeUpsertBadRequest{}, got)
	})

	t.Run("ShapeUpsert maps image validation errors to bad request", func(t *testing.T) {
		for _, svcErr := range []error{diagram.ErrImageLimitExceeded, diagram.ErrImageNotInDiagram} {
			diagramSvc := mocks.NewDiagramServiceMock(t)
			diagramSvc.EXPECT().
				ShapeUpsert(mock.Anything, domain.UserID("user-1"), diagramID, domainShape).
				Return(svcErr)

			h := &Shape{
				diagramService: diagramSvc,
				permissionService: allowPerms(t, diagramID, "user-1", true, nil,
					domain.DiagramCollaboratorPermissionOwner,
					domain.DiagramCollaboratorPermissionEdit,
				),
				sanitizer: identitySanitizer{},
				log:       zap.NewNop(),
			}

			got, err := h.ShapeUpsert(userCtx("user-1"),
				&oas.ShapeUpsertRequest{Shape: apiShape},
				oas.ShapeUpsertParams{DiagramId: "diag-1"},
			)
			require.NoError(t, err)
			assert.Equal(t, &oas.ShapeUpsertBadRequest{}, got, "err=%v", svcErr)
		}
	})

	t.Run("ShapeBatchUpsert success with non-empty shapes", func(t *testing.T) {
		diagramSvc := mocks.NewDiagramServiceMock(t)
		diagramSvc.EXPECT().
			ShapeBatchUpsert(mock.Anything, domain.UserID("user-1"), diagramID, []domain.DiagramShape{domainShape}).
			Return(nil)

		h := &Shape{
			diagramService: diagramSvc,
			permissionService: allowPerms(t, diagramID, "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionEdit,
			),
			sanitizer: identitySanitizer{},
			log:       zap.NewNop(),
		}

		got, err := h.ShapeBatchUpsert(userCtx("user-1"),
			&oas.ShapeBatchUpsertRequest{Shapes: []oas.DiagramShape{apiShape}},
			oas.ShapeBatchUpsertParams{DiagramId: "diag-1"},
		)
		require.NoError(t, err)
		assert.Equal(t, &oas.ShapeBatchUpsertNoContent{}, got)
	})

	t.Run("ShapeBatchUpsert rejects empty shape text", func(t *testing.T) {
		h := &Shape{
			permissionService: allowPerms(t, diagramID, "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionEdit,
			),
			sanitizer: identitySanitizer{},
			log:       zap.NewNop(),
		}

		got, err := h.ShapeBatchUpsert(userCtx("user-1"),
			&oas.ShapeBatchUpsertRequest{Shapes: []oas.DiagramShape{{ID: "shape-1", Tp: oas.DiagramShapeTypeEnumS}}},
			oas.ShapeBatchUpsertParams{DiagramId: "diag-1"},
		)
		require.NoError(t, err)
		assert.Equal(t, &oas.ShapeBatchUpsertBadRequest{}, got)
	})

	t.Run("ShapeBatchUpsert maps image validation errors to bad request", func(t *testing.T) {
		for _, svcErr := range []error{diagram.ErrImageLimitExceeded, diagram.ErrImageNotInDiagram} {
			diagramSvc := mocks.NewDiagramServiceMock(t)
			diagramSvc.EXPECT().
				ShapeBatchUpsert(mock.Anything, domain.UserID("user-1"), diagramID, []domain.DiagramShape{domainShape}).
				Return(svcErr)

			h := &Shape{
				diagramService: diagramSvc,
				permissionService: allowPerms(t, diagramID, "user-1", true, nil,
					domain.DiagramCollaboratorPermissionOwner,
					domain.DiagramCollaboratorPermissionEdit,
				),
				sanitizer: identitySanitizer{},
				log:       zap.NewNop(),
			}

			got, err := h.ShapeBatchUpsert(userCtx("user-1"),
				&oas.ShapeBatchUpsertRequest{Shapes: []oas.DiagramShape{apiShape}},
				oas.ShapeBatchUpsertParams{DiagramId: "diag-1"},
			)
			require.NoError(t, err)
			assert.Equal(t, &oas.ShapeBatchUpsertBadRequest{}, got, "err=%v", svcErr)
		}
	})

	t.Run("ShapeDelete success", func(t *testing.T) {
		diagramSvc := mocks.NewDiagramServiceMock(t)
		diagramSvc.EXPECT().
			ShapeDelete(mock.Anything, domain.UserID("user-1"), diagramID, domain.ShapeID("shape-1")).
			Return(nil)

		h := &Shape{
			diagramService: diagramSvc,
			permissionService: allowPerms(t, diagramID, "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionEdit,
			),
			log: zap.NewNop(),
		}

		got, err := h.ShapeDelete(userCtx("user-1"), oas.ShapeDeleteParams{
			DiagramId:      "diag-1",
			DiagramShapeId: "shape-1",
		})
		require.NoError(t, err)
		assert.Equal(t, &oas.ShapeDeleteNoContent{}, got)
	})

	t.Run("diagramShapesFromDomain skips unknown shapes and handles nil", func(t *testing.T) {
		assert.Nil(t, diagramShapesFromDomain(nil))

		got := diagramShapesFromDomain([]domain.DiagramShape{
			domainShape,
			{ID: "bad", Type: domain.DiagramShapeType("UNKNOWN")},
		})
		require.Len(t, got, 1)
		assert.Equal(t, oas.Ulid("shape-1"), got[0].ID)
		assert.Equal(t, oas.DiagramShapeTypeEnumS, got[0].Tp)
		assert.Equal(t, "hello", got[0].Txt)
	})
}

func TestCollaborator_HandlersCoverage(t *testing.T) {
	const diagramID = domain.DiagramID("diag-1")
	createdAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	t.Run("CollaboratorUpsert success", func(t *testing.T) {
		userSvc := mocks.NewUserServiceMock(t)
		userSvc.EXPECT().
			FindByName(mock.Anything, "bob").
			Return(&domain.User{ID: "user-2", Username: "bob"}, nil)

		diagramSvc := mocks.NewDiagramServiceMock(t)
		diagramSvc.EXPECT().
			CollaboratorUpsert(mock.Anything, domain.DiagramCollaborator{
				DiagramID:  diagramID,
				UserID:     "user-2",
				Permission: domain.DiagramCollaboratorPermissionView,
			}).
			Return(domain.DiagramCollaborator{
				ID:         "collab-1",
				DiagramID:  diagramID,
				UserID:     "user-2",
				Permission: domain.DiagramCollaboratorPermissionView,
				CreatedAt:  createdAt,
				UpdatedAt:  createdAt,
			}, nil)

		h := &Collaborator{
			diagramService:    diagramSvc,
			userService:       userSvc,
			permissionService: allowPerms(t, diagramID, "user-1", true, nil, domain.DiagramCollaboratorPermissionOwner),
			log:               zap.NewNop(),
		}

		got, err := h.CollaboratorUpsert(userCtx("user-1"),
			&oas.CollaboratorUpsertRequest{
				UserNameOrEmail: "bob",
				Permission:      oas.DiagramCollaboratorPermissionEnumVIEW,
			},
			oas.CollaboratorUpsertParams{DiagramId: "diag-1"},
		)
		require.NoError(t, err)
		res, ok := got.(*oas.CollaboratorUpsertResponse)
		require.True(t, ok)
		assert.Equal(t, oas.Ulid("collab-1"), res.Collaborator.ID)
		assert.Equal(t, oas.Ulid("diag-1"), res.Collaborator.DiagramId)
		assert.Equal(t, oas.Username("bob"), res.Collaborator.UserName)
		assert.Equal(t, oas.DiagramCollaboratorPermissionEnumVIEW, res.Collaborator.Permission)
		assert.Equal(t, oas.Datetime(createdAt), res.Collaborator.CreatedAt)
		assert.Equal(t, oas.Datetime(createdAt), res.Collaborator.UpdatedAt)
	})

	t.Run("CollaboratorUpsert rejects self and owner permission", func(t *testing.T) {
		tests := []struct {
			name string
			req  *oas.CollaboratorUpsertRequest
			user *domain.User
		}{
			{
				name: "self",
				req:  &oas.CollaboratorUpsertRequest{UserNameOrEmail: "alice", Permission: oas.DiagramCollaboratorPermissionEnumVIEW},
				user: &domain.User{ID: "user-1", Username: "alice"},
			},
			{
				name: "owner permission",
				req:  &oas.CollaboratorUpsertRequest{UserNameOrEmail: "bob", Permission: oas.DiagramCollaboratorPermissionEnumOWNER},
				user: &domain.User{ID: "user-2", Username: "bob"},
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				userSvc := mocks.NewUserServiceMock(t)
				userSvc.EXPECT().FindByName(mock.Anything, tt.req.UserNameOrEmail).Return(tt.user, nil)

				h := &Collaborator{
					userService:       userSvc,
					permissionService: allowPerms(t, diagramID, "user-1", true, nil, domain.DiagramCollaboratorPermissionOwner),
					log:               zap.NewNop(),
				}

				got, err := h.CollaboratorUpsert(userCtx("user-1"), tt.req, oas.CollaboratorUpsertParams{DiagramId: "diag-1"})
				require.NoError(t, err)
				assert.Equal(t, &oas.CollaboratorUpsertForbidden{}, got)
			})
		}
	})

	t.Run("CollaboratorList success", func(t *testing.T) {
		diagramSvc := mocks.NewDiagramServiceMock(t)
		diagramSvc.EXPECT().
			CollaboratorList(mock.Anything, diagramID).
			Return([]domain.DiagramCollaborator{
				{
					ID:         "collab-1",
					DiagramID:  diagramID,
					UserName:   "bob",
					Permission: domain.DiagramCollaboratorPermissionView,
				},
			}, nil)

		h := &Collaborator{
			diagramService:    diagramSvc,
			permissionService: allowPerms(t, diagramID, "user-1", true, nil, domain.DiagramCollaboratorPermissionOwner),
			log:               zap.NewNop(),
		}

		got, err := h.CollaboratorList(userCtx("user-1"), oas.CollaboratorListParams{DiagramId: "diag-1"})
		require.NoError(t, err)
		res, ok := got.(*oas.CollaboratorListResponse)
		require.True(t, ok)
		require.Len(t, res.Collaborators, 1)
		assert.Equal(t, oas.Ulid("collab-1"), res.Collaborators[0].ID)
		assert.Equal(t, oas.Username("bob"), res.Collaborators[0].UserName)
	})

	t.Run("CollaboratorDelete success", func(t *testing.T) {
		diagramSvc := mocks.NewDiagramServiceMock(t)
		diagramSvc.EXPECT().
			CollaboratorDelete(mock.Anything, diagramID, domain.CollaboratorID("collab-1")).
			Return(nil)

		h := &Collaborator{
			diagramService:    diagramSvc,
			permissionService: allowPerms(t, diagramID, "user-1", true, nil, domain.DiagramCollaboratorPermissionOwner),
			log:               zap.NewNop(),
		}

		got, err := h.CollaboratorDelete(userCtx("user-1"), oas.CollaboratorDeleteParams{
			DiagramId:      "diag-1",
			CollaboratorId: "collab-1",
		})
		require.NoError(t, err)
		assert.Equal(t, &oas.CollaboratorDeleteNoContent{}, got)
	})

	t.Run("CollaboratorDelete rejects deleting self", func(t *testing.T) {
		h := &Collaborator{log: zap.NewNop()}

		got, err := h.CollaboratorDelete(userCtx("user-1"), oas.CollaboratorDeleteParams{
			DiagramId:      "diag-1",
			CollaboratorId: "user-1",
		})
		require.NoError(t, err)
		assert.Equal(t, &oas.CollaboratorDeleteForbidden{}, got)
	})

	t.Run("conversions", func(t *testing.T) {
		assert.Nil(t, diagramCollaboratorsFromDomain(nil))
		assert.Nil(t, diagramCommentsFromDomain(nil))

		got := diagramCollaboratorsFromDomain([]domain.DiagramCollaborator{
			{ID: "collab-1", DiagramID: diagramID, UserName: "bob", Permission: domain.DiagramCollaboratorPermissionView},
			{ID: "bad", Permission: domain.DiagramCollaboratorPermission("UNKNOWN")},
		})
		require.Len(t, got, 1)
		assert.Equal(t, oas.Ulid("collab-1"), got[0].ID)
		assert.Equal(t, oas.DiagramCollaboratorPermissionEnumVIEW, got[0].Permission)

		comments := diagramCommentsFromDomain([]domain.DiagramComment{
			{ID: "comment-1", UserName: "alice", Text: "hello", IsUnread: true, CreatedAt: createdAt},
		})
		require.Len(t, comments, 1)
		assert.Equal(t, oas.Ulid("comment-1"), comments[0].ID)
		assert.True(t, comments[0].IsUnread)
	})
}

func TestEmbed_HandlersCoverage(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diag-1")
		embedID   = domain.EmbedID("embed-1")
	)

	viewedAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	t.Run("EmbedCreate success", func(t *testing.T) {
		embedSvc := mocks.NewEmbedServiceMock(t)
		embedSvc.EXPECT().
			Create(mock.Anything, diagramID, domain.UserID("user-1")).
			Return(domain.DiagramEmbedInfo{
				ID:         embedID,
				DiagramID:  diagramID,
				EmbedCode:  "code-1",
				IsActive:   true,
				ViewsCount: 3,
			}, nil)

		h := &Embed{
			embedService:      embedSvc,
			permissionService: allowPerms(t, diagramID, "user-1", true, nil, domain.DiagramCollaboratorPermissionOwner),
			log:               zap.NewNop(),
		}

		got, err := h.EmbedCreate(userCtx("user-1"), oas.EmbedCreateParams{DiagramId: "diag-1"})
		require.NoError(t, err)
		res, ok := got.(*oas.EmbedInfoResponse)
		require.True(t, ok)
		assert.Equal(t, oas.Ulid("embed-1"), res.Embed.ID)
		assert.Equal(t, "code-1", res.Embed.EmbedCode)
		assert.True(t, res.Embed.IsActive)
		assert.Equal(t, int32(3), res.Embed.ViewsCount)
		assert.False(t, res.Embed.LastViewedAt.Set)
	})

	t.Run("EmbedList success with and without LastViewedAt", func(t *testing.T) {
		embedSvc := mocks.NewEmbedServiceMock(t)
		embedSvc.EXPECT().
			List(mock.Anything, diagramID).
			Return([]domain.DiagramEmbedInfo{
				{ID: "embed-1", DiagramID: diagramID, LastViewedAt: &viewedAt},
				{ID: "embed-2", DiagramID: diagramID},
			}, nil)

		h := &Embed{
			embedService:      embedSvc,
			permissionService: allowPerms(t, diagramID, "user-1", true, nil, domain.DiagramCollaboratorPermissionOwner),
			log:               zap.NewNop(),
		}

		got, err := h.EmbedList(userCtx("user-1"), oas.EmbedListParams{DiagramId: "diag-1"})
		require.NoError(t, err)
		res, ok := got.(*oas.EmbedListResponse)
		require.True(t, ok)
		require.Len(t, res.Embeds, 2)
		assert.True(t, res.Embeds[0].LastViewedAt.Set)
		assert.Equal(t, oas.Datetime(viewedAt), res.Embeds[0].LastViewedAt.Value)
		assert.False(t, res.Embeds[1].LastViewedAt.Set)
	})

	t.Run("EmbedGet success", func(t *testing.T) {
		embedSvc := mocks.NewEmbedServiceMock(t)
		embedSvc.EXPECT().
			GetByID(mock.Anything, embedID).
			Return(domain.DiagramEmbedInfo{ID: embedID, DiagramID: diagramID, EmbedCode: "code-1"}, nil)

		h := &Embed{
			embedService:      embedSvc,
			permissionService: allowPerms(t, diagramID, "user-1", true, nil, domain.DiagramCollaboratorPermissionOwner),
			log:               zap.NewNop(),
		}

		got, err := h.EmbedGet(userCtx("user-1"), oas.EmbedGetParams{DiagramId: "diag-1", EmbedId: "embed-1"})
		require.NoError(t, err)
		res, ok := got.(*oas.EmbedInfoResponse)
		require.True(t, ok)
		assert.Equal(t, oas.Ulid("embed-1"), res.Embed.ID)
	})

	t.Run("EmbedDelete success", func(t *testing.T) {
		embedSvc := mocks.NewEmbedServiceMock(t)
		embedSvc.EXPECT().
			GetByID(mock.Anything, embedID).
			Return(domain.DiagramEmbedInfo{ID: embedID, DiagramID: diagramID}, nil)
		embedSvc.EXPECT().
			SoftDelete(mock.Anything, embedID).
			Return(nil)

		h := &Embed{
			embedService:      embedSvc,
			permissionService: allowPerms(t, diagramID, "user-1", true, nil, domain.DiagramCollaboratorPermissionOwner),
			log:               zap.NewNop(),
		}

		got, err := h.EmbedDelete(userCtx("user-1"), oas.EmbedDeleteParams{DiagramId: "diag-1", EmbedId: "embed-1"})
		require.NoError(t, err)
		assert.Equal(t, &oas.EmbedDeleteNoContent{}, got)
	})

	t.Run("findEmbed errors", func(t *testing.T) {
		missing := errors.New("missing")
		embedSvc := mocks.NewEmbedServiceMock(t)
		embedSvc.EXPECT().GetByID(mock.Anything, embedID).Return(domain.DiagramEmbedInfo{}, missing)

		h := &Embed{embedService: embedSvc, log: zap.NewNop()}

		_, err := h.findEmbed(context.Background(), zap.NewNop(), diagramID, embedID)
		require.ErrorIs(t, err, missing)
	})
}

func TestEmbedPublic_EmbedData(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diag-1")
		embedID   = domain.EmbedID("embed-1")
		token     = "token-1"
	)

	embedSvc := mocks.NewEmbedServiceMock(t)
	embedSvc.EXPECT().
		GetByToken(mock.Anything, token).
		Return(domain.DiagramEmbedInfo{ID: embedID, DiagramID: diagramID}, nil)
	embedSvc.EXPECT().
		IncrementViews(mock.Anything, embedID).
		Return(nil)

	diagramSvc := mocks.NewDiagramServiceMock(t)
	diagramSvc.EXPECT().
		Info(mock.Anything, diagramID).
		Return(domain.DiagramInfo{
			ID:         diagramID,
			Title:      "Title",
			Permission: domain.DiagramCollaboratorPermissionOwner,
		}, nil)

	h := &EmbedPublic{
		diagramService: diagramSvc,
		embedService:   embedSvc,
		log:            zap.NewNop(),
	}

	got, err := h.EmbedData(context.Background(), oas.EmbedDataParams{Token: token})
	require.NoError(t, err)
	res, ok := got.(*oas.EmbedDataResponse)
	require.True(t, ok)
	assert.Equal(t, oas.Ulid("diag-1"), res.DiagramInfo.ID)
	assert.Equal(t, oas.DiagramTitle("Title"), res.DiagramInfo.Title)
	assert.Equal(t, oas.DiagramCollaboratorPermissionEnumOWNER, res.DiagramInfo.Permission)
}

func TestEmbedPublic_EmbedDataIncrementViewsLog(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diag-1")
		embedID   = domain.EmbedID("embed-1")
		token     = "token-1"
	)

	tests := []struct {
		name     string
		incErr   error
		wantWarn bool
	}{
		{
			name:     "success does not warn",
			incErr:   nil,
			wantWarn: false,
		},
		{
			name:     "error logs warning",
			incErr:   assert.AnError,
			wantWarn: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			core, logs := observer.New(zapcore.WarnLevel)

			embedSvc := mocks.NewEmbedServiceMock(t)
			embedSvc.EXPECT().
				GetByToken(mock.Anything, token).
				Return(domain.DiagramEmbedInfo{ID: embedID, DiagramID: diagramID}, nil)
			embedSvc.EXPECT().
				IncrementViews(mock.Anything, embedID).
				Return(tt.incErr)

			diagramSvc := mocks.NewDiagramServiceMock(t)
			diagramSvc.EXPECT().
				Info(mock.Anything, diagramID).
				Return(domain.DiagramInfo{
					ID:         diagramID,
					Title:      "Title",
					Permission: domain.DiagramCollaboratorPermissionOwner,
				}, nil)

			h := &EmbedPublic{
				diagramService: diagramSvc,
				embedService:   embedSvc,
				log:            zap.New(core),
			}

			got, err := h.EmbedData(context.Background(), oas.EmbedDataParams{Token: token})
			require.NoError(t, err)
			assert.IsType(t, &oas.EmbedDataResponse{}, got)

			warnLogs := logs.FilterMessage("Increment embed views")
			if tt.wantWarn {
				require.Equal(t, 1, warnLogs.Len())
			} else {
				assert.Zero(t, warnLogs.Len())
			}
		})
	}
}

func TestDiagram_ConversionAndImportValidation(t *testing.T) {
	t.Run("DiagramList returns diagrams", func(t *testing.T) {
		diagramSvc := mocks.NewDiagramServiceMock(t)
		diagramSvc.EXPECT().
			List(mock.Anything, domain.UserID("user-1")).
			Return([]domain.Diagram{
				{ID: "diag-1", Title: "First", Permission: domain.DiagramCollaboratorPermissionOwner},
			}, nil)

		h := &Diagram{diagramService: diagramSvc, log: zap.NewNop()}

		got, err := h.DiagramList(userCtx("user-1"))
		require.NoError(t, err)
		res, ok := got.(*oas.DiagramListResponse)
		require.True(t, ok)
		require.Len(t, res.Diagrams, 1)
		assert.Equal(t, oas.Ulid("diag-1"), res.Diagrams[0].ID)
	})

	t.Run("DiagramCreate rejects empty title", func(t *testing.T) {
		h := &Diagram{sanitizer: identitySanitizer{}, log: zap.NewNop()}

		got, err := h.DiagramCreate(userCtx("user-1"), &oas.DiagramCreateRequest{Title: ""})
		require.NoError(t, err)
		assert.Equal(t, &oas.DiagramCreateBadRequest{}, got)
	})

	t.Run("DiagramSetTitle rejects empty title", func(t *testing.T) {
		h := &Diagram{
			permissionService: allowPerms(t, "diag-1", "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionEdit,
			),
			sanitizer: identitySanitizer{},
			log:       zap.NewNop(),
		}

		got, err := h.DiagramSetTitle(userCtx("user-1"),
			&oas.DiagramSetTitleRequest{Title: ""},
			oas.DiagramSetTitleParams{DiagramId: "diag-1"},
		)
		require.NoError(t, err)
		assert.Equal(t, &oas.DiagramSetTitleBadRequest{}, got)
	})

	t.Run("DiagramImport rejects empty title", func(t *testing.T) {
		h := &Diagram{sanitizer: identitySanitizer{}, log: zap.NewNop()}

		got, err := h.DiagramImport(userCtx("user-1"), &oas.DiagramImportRequest{Title: ""})
		require.NoError(t, err)
		assert.Equal(t, &oas.DiagramImportBadRequest{}, got)
	})

	t.Run("nil slices convert to nil", func(t *testing.T) {
		assert.Nil(t, diagramCursorPositionsFromDomain(nil))
		assert.Nil(t, diagramOnlineUsersFromDomain(nil))
		assert.Nil(t, diagramShapesFromDomain(nil))
		assert.Nil(t, diagramConnectionsFromDomain(nil))
		assert.Nil(t, diagramCommentsFromDomain(nil))
		assert.Nil(t, diagramCollaboratorsFromDomain(nil))
	})

	t.Run("diagramInfo conversion includes nested slices", func(t *testing.T) {
		info, err := diagramInfoFromDomain(domain.DiagramInfo{
			ID:         "diag-1",
			Title:      "Title",
			Permission: domain.DiagramCollaboratorPermissionOwner,
			Shapes: []domain.DiagramShape{
				{ID: "shape-1", Type: domain.DiagramShapeTypeSquare, Text: "txt"},
			},
			Connections: []domain.DiagramConnection{{FromShapeID: "shape-1", ToShapeID: "shape-2"}},
			ShapeCommentStats: []domain.DiagramShapeCommentStat{
				{ShapeID: "shape-1", CommentCount: 2, UnreadCount: 1},
			},
		})
		require.NoError(t, err)
		require.Len(t, info.Shapes, 1)
		assert.Equal(t, oas.Ulid("shape-1"), info.Shapes[0].ID)
		require.Len(t, info.Connections, 1)
		assert.Equal(t, oas.Ulid("shape-1"), info.Connections[0].Fid)
		require.Len(t, info.ShapeCommentStats, 1)
		assert.Equal(t, int32(2), info.ShapeCommentStats[0].CommentCount)
	})
}
