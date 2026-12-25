package diagram

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"klubok/internal/application/service/diagram/mocks"
	"klubok/internal/application/service/image"
	"klubok/internal/application/zapctx"
	"klubok/internal/db"
	"klubok/internal/db/sqlc"
	"klubok/internal/domain"
)

var errQuery = errors.New("query failed")

func wireOf(t *testing.T, shape domain.DiagramShape) domain.DiagramShapeWire {
	t.Helper()

	wire, err := shape.Wire()
	require.NoError(t, err)

	return wire
}

func previewURL(raw string) string {
	return previewDataURLPrefix + base64.StdEncoding.EncodeToString([]byte(raw))
}

func TestService_Create(t *testing.T) {
	tests := []struct {
		name    string
		handler func(t *testing.T) *Service
		want    domain.Diagram
	}{
		{
			name: "Success - creates diagram with owner collaborator",
			handler: func(t *testing.T) *Service {
				t.Helper()

				dbUC := mocks.NewDBUseCaseMock(t)
				dbUC.EXPECT().
					DiagramCreate(mock.Anything, "id-1", "My diagram", sqlc.DiagramCollaboratorUpsertParams{
						ID:         "id-2",
						DiagramID:  "id-1",
						UserID:     "user-1",
						Permission: domain.DiagramCollaboratorPermissionOwner,
					}).
					Return(sqlc.DiagramGetByUserRow{
						ID:         "id-1",
						Title:      "My diagram",
						Permission: domain.DiagramCollaboratorPermissionOwner,
						CreatedAt:  feb1,
						UpdatedAt:  feb1,
					}, nil)

				return &Service{
					dbUseCase: dbUC,
					log:       zapctx.NewLogger(zap.NewNop()),
					idFunc:    seqIDFunc("id"),
				}
			},
			want: domain.Diagram{
				ID:         domain.DiagramID("id-1"),
				Title:      "My diagram",
				Permission: domain.DiagramCollaboratorPermissionOwner,
				CreatedAt:  feb1,
				UpdatedAt:  feb1,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.handler(t).Create(context.Background(), "My diagram", domain.UserID("user-1"))
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestService_List(t *testing.T) {
	tests := []struct {
		name    string
		handler func(t *testing.T) *Service
		want    []domain.Diagram
	}{
		{
			name: "Success - maps all list fields",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramList(mock.Anything, "user-1").
					Return([]sqlc.DiagramListRow{{
						ID:                 "diagram-1",
						Title:              "Title",
						Permission:         domain.DiagramCollaboratorPermissionEdit,
						HasCollaborators:   true,
						HasEmbeds:          true,
						CreatedAt:          feb1,
						UpdatedAt:          feb1,
						UnreadCommentCount: 3,
					}}, nil)

				return &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			},
			want: []domain.Diagram{{
				ID:                 domain.DiagramID("diagram-1"),
				Title:              "Title",
				Permission:         domain.DiagramCollaboratorPermissionEdit,
				HasCollaborators:   true,
				HasEmbeds:          true,
				CreatedAt:          feb1,
				UpdatedAt:          feb1,
				UnreadCommentCount: 3,
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.handler(t).List(context.Background(), domain.UserID("user-1"))
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestService_Delete(t *testing.T) {
	tests := []struct {
		name  string
		blobs []db.ImageBlob
	}{
		{
			name:  "Success - enqueues released blobs",
			blobs: []db.ImageBlob{{Hash: "hash-1", Mime: "image/png"}},
		},
		{
			name:  "Success - no blobs skips cleanup",
			blobs: []db.ImageBlob{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dbUC := mocks.NewDBUseCaseMock(t)
			dbUC.EXPECT().
				DiagramDeleteWithImages(mock.Anything, "diagram-1").
				Return(tt.blobs, nil)

			cleaner := mocks.NewBlobCleanerMock(t)
			if len(tt.blobs) > 0 {
				cleaner.EXPECT().
					EnqueueCleanup(mock.Anything, []image.Blob{{Hash: "hash-1", Mime: "image/png"}}).
					Return()
			}

			svc := &Service{
				dbUseCase:   dbUC,
				blobCleaner: cleaner,
				log:         zapctx.NewLogger(zap.NewNop()),
			}

			assert.NoError(t, svc.Delete(context.Background(), domain.DiagramID("diagram-1")))
		})
	}
}

func TestService_SetTitle(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "Success"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := mocks.NewQuerierMock(t)
			q.EXPECT().
				DiagramSetTitle(mock.Anything, "diagram-1", "New title").
				Return(nil)

			svc := &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			assert.NoError(t, svc.SetTitle(context.Background(), domain.DiagramID("diagram-1"), "New title"))
		})
	}
}

func TestService_Info(t *testing.T) {
	imageShape := domain.DiagramShape{ID: "shape-1", Type: domain.DiagramShapeTypeImage, Img: "img-1"}
	boxShape := domain.DiagramShape{ID: "shape-2", Type: domain.DiagramShapeTypeBox}

	successShapes := func(q *mocks.QuerierMock, shapes []domain.DiagramShape) {
		q.EXPECT().
			DiagramShapeList(mock.Anything, "diagram-1").
			Return([]sqlc.DiagramShape{{
				ID:        shapes[0].ID.String(),
				DiagramID: "diagram-1",
				Data:      shapes[0],
			}, {
				ID:        shapes[1].ID.String(),
				DiagramID: "diagram-1",
				Data:      shapes[1],
			}}, nil)
	}

	tests := []struct {
		name    string
		handler func(t *testing.T) *Service
		want    domain.DiagramInfo
		wantErr error
	}{
		{
			name: "Success - full info with preview enrichment",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramGet(mock.Anything, "diagram-1").
					Return(sqlc.Diagram{ID: "diagram-1", Title: "Title"}, nil)
				successShapes(q, []domain.DiagramShape{imageShape, boxShape})
				q.EXPECT().
					ImagePreviewListByDiagram(mock.Anything, "diagram-1").
					Return([]sqlc.ImagePreviewListByDiagramRow{{ID: "img-1", Preview: []byte("preview-bytes")}}, nil)
				q.EXPECT().
					DiagramConnectionList(mock.Anything, "diagram-1").
					Return([]sqlc.DiagramConnection{{FromShapeID: "shape-1", ToShapeID: "shape-2"}}, nil)
				q.EXPECT().
					DiagramCommentStats(mock.Anything, "diagram-1", (*string)(nil)).
					Return([]sqlc.DiagramCommentStatsRow{{ShapeID: "shape-1", CommentCount: 3, UnreadCount: 2}}, nil)

				return &Service{
					querier: q,
					cfg:     Config{MaxImageShapes: 5},
					log:     zapctx.NewLogger(zap.NewNop()),
				}
			},
			want: domain.DiagramInfo{
				ID:         domain.DiagramID("diagram-1"),
				Title:      "Title",
				Permission: domain.DiagramCollaboratorPermissionView,
				MaxImages:  5,
				Shapes: []domain.DiagramShape{
					{
						ID:   "shape-1",
						Type: domain.DiagramShapeTypeImage,
						Img:  "img-1",
						Pv:   previewURL("preview-bytes"),
					},
					boxShape,
				},
				Connections:       []domain.DiagramConnection{{FromShapeID: "shape-1", ToShapeID: "shape-2"}},
				ShapeCommentStats: []domain.DiagramShapeCommentStat{{ShapeID: "shape-1", CommentCount: 3, UnreadCount: 2}},
			},
		},
		{
			name: "Diagram not found",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramGet(mock.Anything, "diagram-1").
					Return(sqlc.Diagram{}, sql.ErrNoRows)

				return &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			},
			wantErr: domain.ErrDiagramNotFound,
		},
		{
			name: "Shapes no rows returns empty info",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramGet(mock.Anything, "diagram-1").
					Return(sqlc.Diagram{ID: "diagram-1", Title: "Title"}, nil)
				q.EXPECT().
					DiagramShapeList(mock.Anything, "diagram-1").
					Return(nil, sql.ErrNoRows)
				q.EXPECT().
					DiagramConnectionList(mock.Anything, "diagram-1").
					Return(nil, nil)
				q.EXPECT().
					DiagramCommentStats(mock.Anything, "diagram-1", (*string)(nil)).
					Return(nil, nil)

				return &Service{querier: q, cfg: Config{MaxImageShapes: 2}, log: zapctx.NewLogger(zap.NewNop())}
			},
			want: domain.DiagramInfo{
				ID:                domain.DiagramID("diagram-1"),
				Title:             "Title",
				Permission:        domain.DiagramCollaboratorPermissionView,
				MaxImages:         2,
				Shapes:            []domain.DiagramShape{},
				Connections:       []domain.DiagramConnection{},
				ShapeCommentStats: []domain.DiagramShapeCommentStat{},
			},
		},
		{
			name: "Shapes query error",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramGet(mock.Anything, "diagram-1").
					Return(sqlc.Diagram{ID: "diagram-1", Title: "Title"}, nil)
				q.EXPECT().
					DiagramShapeList(mock.Anything, "diagram-1").
					Return(nil, errQuery)

				return &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			},
			wantErr: errQuery,
		},
		{
			name: "Preview no rows returns shapes without previews",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramGet(mock.Anything, "diagram-1").
					Return(sqlc.Diagram{ID: "diagram-1", Title: "Title"}, nil)
				q.EXPECT().
					DiagramShapeList(mock.Anything, "diagram-1").
					Return([]sqlc.DiagramShape{{ID: "shape-1", DiagramID: "diagram-1", Data: imageShape}}, nil)
				q.EXPECT().
					ImagePreviewListByDiagram(mock.Anything, "diagram-1").
					Return(nil, sql.ErrNoRows)
				q.EXPECT().
					DiagramConnectionList(mock.Anything, "diagram-1").
					Return(nil, nil)
				q.EXPECT().
					DiagramCommentStats(mock.Anything, "diagram-1", (*string)(nil)).
					Return(nil, nil)

				return &Service{querier: q, cfg: Config{MaxImageShapes: 2}, log: zapctx.NewLogger(zap.NewNop())}
			},
			want: domain.DiagramInfo{
				ID:                domain.DiagramID("diagram-1"),
				Title:             "Title",
				Permission:        domain.DiagramCollaboratorPermissionView,
				MaxImages:         2,
				Shapes:            []domain.DiagramShape{imageShape},
				Connections:       []domain.DiagramConnection{},
				ShapeCommentStats: []domain.DiagramShapeCommentStat{},
			},
		},
		{
			name: "Preview query error",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramGet(mock.Anything, "diagram-1").
					Return(sqlc.Diagram{ID: "diagram-1", Title: "Title"}, nil)
				q.EXPECT().
					DiagramShapeList(mock.Anything, "diagram-1").
					Return([]sqlc.DiagramShape{{ID: "shape-1", DiagramID: "diagram-1", Data: imageShape}}, nil)
				q.EXPECT().
					ImagePreviewListByDiagram(mock.Anything, "diagram-1").
					Return(nil, errQuery)

				return &Service{querier: q, cfg: Config{MaxImageShapes: 2}, log: zapctx.NewLogger(zap.NewNop())}
			},
			wantErr: errQuery,
		},
		{
			name: "Connections no rows returns empty connections",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramGet(mock.Anything, "diagram-1").
					Return(sqlc.Diagram{ID: "diagram-1", Title: "Title"}, nil)
				q.EXPECT().
					DiagramShapeList(mock.Anything, "diagram-1").
					Return(nil, nil)
				q.EXPECT().
					DiagramConnectionList(mock.Anything, "diagram-1").
					Return(nil, sql.ErrNoRows)
				q.EXPECT().
					DiagramCommentStats(mock.Anything, "diagram-1", (*string)(nil)).
					Return(nil, nil)

				return &Service{querier: q, cfg: Config{MaxImageShapes: 2}, log: zapctx.NewLogger(zap.NewNop())}
			},
			want: domain.DiagramInfo{
				ID:                domain.DiagramID("diagram-1"),
				Title:             "Title",
				Permission:        domain.DiagramCollaboratorPermissionView,
				MaxImages:         2,
				Shapes:            []domain.DiagramShape{},
				Connections:       []domain.DiagramConnection{},
				ShapeCommentStats: []domain.DiagramShapeCommentStat{},
			},
		},
		{
			name: "Connections query error",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramGet(mock.Anything, "diagram-1").
					Return(sqlc.Diagram{ID: "diagram-1", Title: "Title"}, nil)
				q.EXPECT().
					DiagramShapeList(mock.Anything, "diagram-1").
					Return(nil, nil)
				q.EXPECT().
					DiagramConnectionList(mock.Anything, "diagram-1").
					Return(nil, errQuery)

				return &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			},
			wantErr: errQuery,
		},
		{
			name: "Comment stats no rows returns empty stats",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramGet(mock.Anything, "diagram-1").
					Return(sqlc.Diagram{ID: "diagram-1", Title: "Title"}, nil)
				q.EXPECT().
					DiagramShapeList(mock.Anything, "diagram-1").
					Return(nil, nil)
				q.EXPECT().
					DiagramConnectionList(mock.Anything, "diagram-1").
					Return(nil, nil)
				q.EXPECT().
					DiagramCommentStats(mock.Anything, "diagram-1", (*string)(nil)).
					Return(nil, sql.ErrNoRows)

				return &Service{querier: q, cfg: Config{MaxImageShapes: 2}, log: zapctx.NewLogger(zap.NewNop())}
			},
			want: domain.DiagramInfo{
				ID:                domain.DiagramID("diagram-1"),
				Title:             "Title",
				Permission:        domain.DiagramCollaboratorPermissionView,
				MaxImages:         2,
				Shapes:            []domain.DiagramShape{},
				Connections:       []domain.DiagramConnection{},
				ShapeCommentStats: []domain.DiagramShapeCommentStat{},
			},
		},
		{
			name: "Comment stats query error",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramGet(mock.Anything, "diagram-1").
					Return(sqlc.Diagram{ID: "diagram-1", Title: "Title"}, nil)
				q.EXPECT().
					DiagramShapeList(mock.Anything, "diagram-1").
					Return(nil, nil)
				q.EXPECT().
					DiagramConnectionList(mock.Anything, "diagram-1").
					Return(nil, nil)
				q.EXPECT().
					DiagramCommentStats(mock.Anything, "diagram-1", (*string)(nil)).
					Return(nil, errQuery)

				return &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			},
			wantErr: errQuery,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.handler(t).Info(context.Background(), domain.DiagramID("diagram-1"))
			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)

				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestService_InfoByUser(t *testing.T) {
	tests := []struct {
		name    string
		handler func(t *testing.T) *Service
		want    domain.DiagramInfo
		wantErr error
	}{
		{
			name: "Success - returns user permission and unread stats",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramGetByUser(mock.Anything, "user-1", "diagram-1").
					Return(sqlc.DiagramGetByUserRow{
						ID:         "diagram-1",
						Title:      "Title",
						Permission: domain.DiagramCollaboratorPermissionEdit,
					}, nil)
				q.EXPECT().
					DiagramShapeList(mock.Anything, "diagram-1").
					Return(nil, nil)
				q.EXPECT().
					DiagramConnectionList(mock.Anything, "diagram-1").
					Return(nil, nil)
				q.EXPECT().
					DiagramCommentStats(mock.Anything, "diagram-1", new("user-1")).
					Return([]sqlc.DiagramCommentStatsRow{{ShapeID: "shape-1", CommentCount: 1, UnreadCount: 1}}, nil)

				return &Service{querier: q, cfg: Config{MaxImageShapes: 4}, log: zapctx.NewLogger(zap.NewNop())}
			},
			want: domain.DiagramInfo{
				ID:                domain.DiagramID("diagram-1"),
				Title:             "Title",
				Permission:        domain.DiagramCollaboratorPermissionEdit,
				MaxImages:         4,
				Shapes:            []domain.DiagramShape{},
				Connections:       []domain.DiagramConnection{},
				ShapeCommentStats: []domain.DiagramShapeCommentStat{{ShapeID: "shape-1", CommentCount: 1, UnreadCount: 1}},
			},
		},
		{
			name: "Diagram not found",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramGetByUser(mock.Anything, "user-1", "diagram-1").
					Return(sqlc.DiagramGetByUserRow{}, sql.ErrNoRows)

				return &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			},
			wantErr: domain.ErrDiagramNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.handler(t).InfoByUser(
				context.Background(),
				domain.DiagramID("diagram-1"),
				domain.UserID("user-1"),
			)
			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)

				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestService_ShapeUpsert(t *testing.T) {
	imageShape := domain.DiagramShape{ID: "shape-1", Type: domain.DiagramShapeTypeImage, Img: "img-1"}
	boxShape := domain.DiagramShape{ID: "shape-2", Type: domain.DiagramShapeTypeBox}
	unknownShape := domain.DiagramShape{ID: "shape-3", Type: domain.DiagramShapeType("UNKNOWN")}

	tests := []struct {
		name    string
		shape   domain.DiagramShape
		handler func(t *testing.T) *Service
		wantErr error
	}{
		{
			name:  "Image shape success with preview",
			shape: imageShape,
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					ImageCountInDiagram(mock.Anything, "diagram-1", []string{"img-1"}).
					Return(int32(1), nil)
				q.EXPECT().
					DiagramShapeImageCountExcluding(mock.Anything, "diagram-1", []string{"shape-1"}).
					Return(int32(0), nil)
				q.EXPECT().
					DiagramShapeUpsert(mock.Anything, sqlc.DiagramShapeUpsertParams{
						ID:        "shape-1",
						DiagramID: "diagram-1",
						Data:      imageShape,
					}).
					Return(nil)
				q.EXPECT().
					ImagePreviewListByDiagram(mock.Anything, "diagram-1").
					Return([]sqlc.ImagePreviewListByDiagramRow{{ID: "img-1", Preview: []byte("preview-bytes")}}, nil)

				wire := wireOf(t, imageShape)
				wire.Pv = previewURL("preview-bytes")

				ws := mocks.NewWebSocketManagerMock(t)
				expectBroadcast(
					t,
					ws,
					domain.DiagramID("diagram-1"),
					domain.WebSocketMessageTypeShapeUpserted,
					wire,
					domain.UserID("user-1"),
				)

				return &Service{
					querier:   q,
					wsManager: ws,
					cfg:       Config{MaxImageShapes: 1},
					log:       zapctx.NewLogger(zap.NewNop()),
					nowFunc:   func() time.Time { return testNow },
				}
			},
		},
		{
			name:  "Non-image shape does not check images",
			shape: boxShape,
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramShapeUpsert(mock.Anything, sqlc.DiagramShapeUpsertParams{
						ID:        "shape-2",
						DiagramID: "diagram-1",
						Data:      boxShape,
					}).
					Return(nil)

				ws := mocks.NewWebSocketManagerMock(t)
				expectBroadcast(
					t,
					ws,
					domain.DiagramID("diagram-1"),
					domain.WebSocketMessageTypeShapeUpserted,
					wireOf(t, boxShape),
					domain.UserID("user-1"),
				)

				return &Service{
					querier:   q,
					wsManager: ws,
					cfg:       Config{MaxImageShapes: 0},
					log:       zapctx.NewLogger(zap.NewNop()),
					nowFunc:   func() time.Time { return testNow },
				}
			},
		},
		{
			name:  "Image not in diagram",
			shape: imageShape,
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					ImageCountInDiagram(mock.Anything, "diagram-1", []string{"img-1"}).
					Return(int32(0), nil)

				return &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			},
			wantErr: ErrImageNotInDiagram,
		},
		{
			name:  "Image limit exceeded",
			shape: imageShape,
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					ImageCountInDiagram(mock.Anything, "diagram-1", []string{"img-1"}).
					Return(int32(1), nil)
				q.EXPECT().
					DiagramShapeImageCountExcluding(mock.Anything, "diagram-1", []string{"shape-1"}).
					Return(int32(1), nil)

				return &Service{
					querier: q,
					cfg:     Config{MaxImageShapes: 1},
					log:     zapctx.NewLogger(zap.NewNop()),
				}
			},
			wantErr: ErrImageLimitExceeded,
		},
		{
			name:  "Wire conversion error skips broadcast",
			shape: unknownShape,
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramShapeUpsert(mock.Anything, sqlc.DiagramShapeUpsertParams{
						ID:        "shape-3",
						DiagramID: "diagram-1",
						Data:      unknownShape,
					}).
					Return(nil)

				return &Service{
					querier:   q,
					wsManager: mocks.NewWebSocketManagerMock(t),
					log:       zapctx.NewLogger(zap.NewNop()),
					nowFunc:   func() time.Time { return testNow },
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.handler(t).ShapeUpsert(
				context.Background(),
				domain.UserID("user-1"),
				domain.DiagramID("diagram-1"),
				tt.shape,
			)
			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)

				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestService_ShapeBatchUpsert(t *testing.T) {
	image1 := domain.DiagramShape{ID: "shape-1", Type: domain.DiagramShapeTypeImage, Img: "img-1"}
	box := domain.DiagramShape{ID: "shape-2", Type: domain.DiagramShapeTypeBox}
	image2 := domain.DiagramShape{ID: "shape-3", Type: domain.DiagramShapeTypeImage, Img: "img-2"}

	tests := []struct {
		name    string
		shapes  []domain.DiagramShape
		handler func(t *testing.T) *Service
		wantErr error
	}{
		{
			name:   "Empty list returns without calls",
			shapes: nil,
			handler: func(t *testing.T) *Service {
				t.Helper()

				return &Service{
					querier:   mocks.NewQuerierMock(t),
					dbUseCase: mocks.NewDBUseCaseMock(t),
					wsManager: mocks.NewWebSocketManagerMock(t),
					log:       zapctx.NewLogger(zap.NewNop()),
				}
			},
		},
		{
			name:   "Success - validates images, saves and broadcasts enriched shapes",
			shapes: []domain.DiagramShape{image1, box, image2},
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					ImageCountInDiagram(mock.Anything, "diagram-1", []string{"img-1", "img-2"}).
					Return(int32(2), nil)
				q.EXPECT().
					DiagramShapeImageCountExcluding(mock.Anything, "diagram-1", []string{"shape-1", "shape-2", "shape-3"}).
					Return(int32(1), nil)
				q.EXPECT().
					ImagePreviewListByDiagram(mock.Anything, "diagram-1").
					Return([]sqlc.ImagePreviewListByDiagramRow{
						{ID: "img-1", Preview: []byte("preview-1")},
						{ID: "img-2", Preview: []byte("preview-2")},
					}, nil)

				dbUC := mocks.NewDBUseCaseMock(t)
				dbUC.EXPECT().
					DiagramShapeBatchUpsert(mock.Anything, "diagram-1", []domain.DiagramShape{image1, box, image2}).
					Return(nil)

				ws := mocks.NewWebSocketManagerMock(t)

				enriched1 := image1
				enriched1.Pv = previewURL("preview-1")
				enriched2 := image2
				enriched2.Pv = previewURL("preview-2")

				expectBroadcast(t, ws, "diagram-1", domain.WebSocketMessageTypeShapeUpserted, wireOf(t, enriched1), "user-1")
				expectBroadcast(t, ws, "diagram-1", domain.WebSocketMessageTypeShapeUpserted, wireOf(t, box), "user-1")
				expectBroadcast(t, ws, "diagram-1", domain.WebSocketMessageTypeShapeUpserted, wireOf(t, enriched2), "user-1")

				return &Service{
					querier:   q,
					dbUseCase: dbUC,
					wsManager: ws,
					cfg:       Config{MaxImageShapes: 3},
					log:       zapctx.NewLogger(zap.NewNop()),
					nowFunc:   func() time.Time { return testNow },
				}
			},
		},
		{
			name:   "Image not in diagram",
			shapes: []domain.DiagramShape{image1},
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					ImageCountInDiagram(mock.Anything, "diagram-1", []string{"img-1"}).
					Return(int32(0), nil)

				return &Service{
					querier:   q,
					dbUseCase: mocks.NewDBUseCaseMock(t),
					log:       zapctx.NewLogger(zap.NewNop()),
				}
			},
			wantErr: ErrImageNotInDiagram,
		},
		{
			name:   "Image limit exceeded counts incoming image shapes",
			shapes: []domain.DiagramShape{image1},
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					ImageCountInDiagram(mock.Anything, "diagram-1", []string{"img-1"}).
					Return(int32(1), nil)
				q.EXPECT().
					DiagramShapeImageCountExcluding(mock.Anything, "diagram-1", []string{"shape-1"}).
					Return(int32(1), nil)

				return &Service{
					querier:   q,
					dbUseCase: mocks.NewDBUseCaseMock(t),
					cfg:       Config{MaxImageShapes: 1},
					log:       zapctx.NewLogger(zap.NewNop()),
				}
			},
			wantErr: ErrImageLimitExceeded,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.handler(t).ShapeBatchUpsert(
				context.Background(),
				domain.UserID("user-1"),
				domain.DiagramID("diagram-1"),
				tt.shapes,
			)
			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)

				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestService_ConnectionBatchUpsert(t *testing.T) {
	conn1 := domain.DiagramConnection{FromShapeID: "shape-1", ToShapeID: "shape-2"}
	conn2 := domain.DiagramConnection{FromShapeID: "shape-2", ToShapeID: "shape-3"}

	tests := []struct {
		name        string
		connections []domain.DiagramConnection
		handler     func(t *testing.T) *Service
		wantErr     error
	}{
		{
			name:        "Empty list returns without calls",
			connections: nil,
			handler: func(t *testing.T) *Service {
				t.Helper()

				return &Service{
					querier:   mocks.NewQuerierMock(t),
					dbUseCase: mocks.NewDBUseCaseMock(t),
					wsManager: mocks.NewWebSocketManagerMock(t),
					log:       zapctx.NewLogger(zap.NewNop()),
				}
			},
		},
		{
			name:        "Success - validates shapes, saves and broadcasts",
			connections: []domain.DiagramConnection{conn1, conn2},
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramShapeCountInDiagram(mock.Anything, "diagram-1", []string{"shape-1", "shape-2", "shape-3"}).
					Return(int32(3), nil)

				dbUC := mocks.NewDBUseCaseMock(t)
				dbUC.EXPECT().
					DiagramConnectionBatchUpsert(mock.Anything, "diagram-1", []domain.DiagramConnection{conn1, conn2}).
					Return(nil)

				ws := mocks.NewWebSocketManagerMock(t)
				expectBroadcast(t, ws, "diagram-1", domain.WebSocketMessageTypeConnectionUpserted, conn1, "user-1")
				expectBroadcast(t, ws, "diagram-1", domain.WebSocketMessageTypeConnectionUpserted, conn2, "user-1")

				return &Service{
					querier:   q,
					dbUseCase: dbUC,
					wsManager: ws,
					log:       zapctx.NewLogger(zap.NewNop()),
					nowFunc:   func() time.Time { return testNow },
				}
			},
		},
		{
			name:        "Shape not in diagram",
			connections: []domain.DiagramConnection{conn1},
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramShapeCountInDiagram(mock.Anything, "diagram-1", []string{"shape-1", "shape-2"}).
					Return(int32(1), nil)

				return &Service{
					querier:   q,
					dbUseCase: mocks.NewDBUseCaseMock(t),
					log:       zapctx.NewLogger(zap.NewNop()),
				}
			},
			wantErr: ErrShapeNotInDiagram,
		},
		{
			name:        "Broadcast error does not fail operation",
			connections: []domain.DiagramConnection{conn1},
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramShapeCountInDiagram(mock.Anything, "diagram-1", []string{"shape-1", "shape-2"}).
					Return(int32(2), nil)

				dbUC := mocks.NewDBUseCaseMock(t)
				dbUC.EXPECT().
					DiagramConnectionBatchUpsert(mock.Anything, "diagram-1", []domain.DiagramConnection{conn1}).
					Return(nil)

				ws := mocks.NewWebSocketManagerMock(t)
				ws.EXPECT().
					BroadcastToDiagram(mock.Anything, mock.Anything, mock.Anything).
					Return(errBroadcast)

				return &Service{
					querier:   q,
					dbUseCase: dbUC,
					wsManager: ws,
					log:       zapctx.NewLogger(zap.NewNop()),
					nowFunc:   func() time.Time { return testNow },
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.handler(t).ConnectionBatchUpsert(
				context.Background(),
				domain.UserID("user-1"),
				domain.DiagramID("diagram-1"),
				tt.connections,
			)
			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)

				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestService_ConnectionDelete(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "Success"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conn := domain.DiagramConnection{FromShapeID: "shape-1", ToShapeID: "shape-2"}

			q := mocks.NewQuerierMock(t)
			q.EXPECT().
				DiagramConnectionDelete(mock.Anything, sqlc.DiagramConnectionDeleteParams{
					DiagramID:   "diagram-1",
					FromShapeID: "shape-1",
					ToShapeID:   "shape-2",
				}).
				Return(nil)

			ws := mocks.NewWebSocketManagerMock(t)
			expectBroadcast(t, ws, "diagram-1", domain.WebSocketMessageTypeConnectionDeleted, conn, "user-1")

			svc := &Service{
				querier:   q,
				wsManager: ws,
				log:       zapctx.NewLogger(zap.NewNop()),
				nowFunc:   func() time.Time { return testNow },
			}

			assert.NoError(t, svc.ConnectionDelete(
				context.Background(),
				domain.UserID("user-1"),
				domain.DiagramID("diagram-1"),
				conn,
			))
		})
	}
}

func TestService_CommentCreate(t *testing.T) {
	comment := domain.DiagramComment{
		DiagramID:      domain.DiagramID("diagram-1"),
		DiagramShapeID: domain.ShapeID("shape-1"),
		UserID:         domain.UserID("comment-user"),
		Text:           "Hello",
	}

	tests := []struct {
		name    string
		userID  domain.UserID
		handler func(t *testing.T) *Service
		want    domain.DiagramComment
		wantErr error
	}{
		{
			name:   "Success",
			userID: domain.UserID("user-1"),
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramShapeCountInDiagram(mock.Anything, "diagram-1", []string{"shape-1"}).
					Return(int32(1), nil)
				q.EXPECT().
					DiagramCommentCreate(mock.Anything, sqlc.DiagramCommentCreateParams{
						ID:             "comment-1",
						DiagramID:      "diagram-1",
						DiagramShapeID: "shape-1",
						UserID:         "comment-user",
						Text:           "Hello",
					}).
					Return(sqlc.DiagramComment{
						ID:             "comment-1",
						DiagramID:      "diagram-1",
						DiagramShapeID: "shape-1",
						UserID:         "comment-user",
						Text:           "Hello",
						CreatedAt:      feb1,
					}, nil)

				ws := mocks.NewWebSocketManagerMock(t)
				expectBroadcast(
					t,
					ws,
					domain.DiagramID("diagram-1"),
					domain.WebSocketMessageTypeCommentAdded,
					domain.ShapeID("shape-1"),
					domain.UserID("user-1"),
				)

				return &Service{
					querier:   q,
					wsManager: ws,
					log:       zapctx.NewLogger(zap.NewNop()),
					idFunc:    constID("comment-1"),
					nowFunc:   func() time.Time { return testNow },
				}
			},
			want: domain.DiagramComment{
				ID:             domain.CommentID("comment-1"),
				DiagramID:      domain.DiagramID("diagram-1"),
				DiagramShapeID: domain.ShapeID("shape-1"),
				UserID:         domain.UserID("comment-user"),
				Text:           "Hello",
				CreatedAt:      feb1,
			},
		},
		{
			name:   "Shape not in diagram",
			userID: domain.UserID("user-1"),
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramShapeCountInDiagram(mock.Anything, "diagram-1", []string{"shape-1"}).
					Return(int32(0), nil)

				return &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			},
			wantErr: ErrShapeNotInDiagram,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.handler(t).CommentCreate(context.Background(), tt.userID, comment)
			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)

				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestService_CommentList(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "Success"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := mocks.NewQuerierMock(t)
			q.EXPECT().
				DiagramCommentList(mock.Anything, sqlc.DiagramCommentListParams{
					DiagramID:      "diagram-1",
					DiagramShapeID: "shape-1",
					UserID:         "user-1",
				}).
				Return([]sqlc.DiagramCommentListRow{{
					ID:             "comment-1",
					DiagramID:      "diagram-1",
					DiagramShapeID: "shape-1",
					UserID:         "user-2",
					UserName:       "Bob",
					Text:           "Hello",
					CreatedAt:      feb1,
					IsUnread:       true,
				}}, nil)

			svc := &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			got, err := svc.CommentList(
				context.Background(),
				domain.UserID("user-1"),
				domain.DiagramID("diagram-1"),
				domain.ShapeID("shape-1"),
			)
			assert.NoError(t, err)
			assert.Equal(t, []domain.DiagramComment{{
				ID:             domain.CommentID("comment-1"),
				DiagramID:      domain.DiagramID("diagram-1"),
				DiagramShapeID: domain.ShapeID("shape-1"),
				UserID:         domain.UserID("user-2"),
				UserName:       "Bob",
				Text:           "Hello",
				CreatedAt:      feb1,
				IsUnread:       true,
			}}, got)
		})
	}
}

func TestService_CommentMarkRead(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "Success"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := mocks.NewQuerierMock(t)
			q.EXPECT().
				DiagramCommentReadUpsert(mock.Anything, sqlc.DiagramCommentReadUpsertParams{
					ID:             "comment-1",
					DiagramID:      "diagram-1",
					DiagramShapeID: "shape-1",
					UserID:         "user-1",
				}).
				Return(nil)

			svc := &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			assert.NoError(t, svc.CommentMarkRead(
				context.Background(),
				domain.UserID("user-1"),
				domain.DiagramID("diagram-1"),
				domain.ShapeID("shape-1"),
				domain.CommentID("comment-1"),
			))
		})
	}
}

func TestService_CollaboratorUpsert(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "Success"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := mocks.NewQuerierMock(t)
			q.EXPECT().
				DiagramCollaboratorUpsert(mock.Anything, sqlc.DiagramCollaboratorUpsertParams{
					ID:         "collab-1",
					DiagramID:  "diagram-1",
					UserID:     "user-1",
					Permission: domain.DiagramCollaboratorPermissionEdit,
				}).
				Return(sqlc.DiagramCollaborator{
					ID:         "collab-1",
					DiagramID:  "diagram-1",
					UserID:     "user-1",
					Permission: domain.DiagramCollaboratorPermissionEdit,
					CreatedAt:  feb1,
					UpdatedAt:  feb1,
				}, nil)

			svc := &Service{
				querier: q,
				log:     zapctx.NewLogger(zap.NewNop()),
				idFunc:  constID("collab-1"),
			}
			got, err := svc.CollaboratorUpsert(context.Background(), domain.DiagramCollaborator{
				DiagramID:  domain.DiagramID("diagram-1"),
				UserID:     domain.UserID("user-1"),
				Permission: domain.DiagramCollaboratorPermissionEdit,
			})
			assert.NoError(t, err)
			assert.Equal(t, domain.DiagramCollaborator{
				ID:         domain.CollaboratorID("collab-1"),
				DiagramID:  domain.DiagramID("diagram-1"),
				UserID:     domain.UserID("user-1"),
				Permission: domain.DiagramCollaboratorPermissionEdit,
				CreatedAt:  feb1,
				UpdatedAt:  feb1,
			}, got)
		})
	}
}

func TestService_CollaboratorList(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "Success"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := mocks.NewQuerierMock(t)
			q.EXPECT().
				DiagramCollaboratorList(mock.Anything, "diagram-1").
				Return([]sqlc.DiagramCollaboratorListRow{{
					ID:         "collab-1",
					DiagramID:  "diagram-1",
					UserID:     "user-1",
					Permission: domain.DiagramCollaboratorPermissionView,
					CreatedAt:  feb1,
					UpdatedAt:  feb1,
					UserName:   "Bob",
				}}, nil)

			svc := &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			got, err := svc.CollaboratorList(context.Background(), domain.DiagramID("diagram-1"))
			assert.NoError(t, err)
			assert.Equal(t, []domain.DiagramCollaborator{{
				ID:         domain.CollaboratorID("collab-1"),
				DiagramID:  domain.DiagramID("diagram-1"),
				UserID:     domain.UserID("user-1"),
				Permission: domain.DiagramCollaboratorPermissionView,
				CreatedAt:  feb1,
				UpdatedAt:  feb1,
				UserName:   "Bob",
			}}, got)
		})
	}
}

func TestService_CollaboratorDelete(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "Success"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := mocks.NewQuerierMock(t)
			q.EXPECT().
				DiagramCollaboratorDelete(mock.Anything, "diagram-1", "collab-1").
				Return(nil)

			svc := &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			assert.NoError(t, svc.CollaboratorDelete(
				context.Background(),
				domain.DiagramID("diagram-1"),
				domain.CollaboratorID("collab-1"),
			))
		})
	}
}

func TestService_Import(t *testing.T) {
	box := domain.DiagramShape{
		ID:        "old-box",
		Type:      domain.DiagramShapeTypeBox,
		Left:      1,
		Top:       2,
		Width:     3,
		Height:    4,
		ScaleX:    5,
		ScaleY:    6,
		Fill:      "#fff",
		Stroke:    "#000",
		Text:      "hello",
		TextAlign: domain.DiagramShapeTextAlignCenter,
		Order:     "1",
		Img:       "ignored",
		Pv:        "ignored",
	}
	imageShape := domain.DiagramShape{ID: "old-image", Type: domain.DiagramShapeTypeImage, Img: "img-1"}
	text := domain.DiagramShape{ID: "old-text", Type: domain.DiagramShapeTypeText, Text: "world"}

	tests := []struct {
		name    string
		info    domain.DiagramInfo
		handler func(t *testing.T) *Service
		want    domain.Diagram
	}{
		{
			name: "Success - skips images and dangling connections",
			info: domain.DiagramInfo{
				Title: "Original",
				Shapes: []domain.DiagramShape{
					box,
					imageShape,
					text,
				},
				Connections: []domain.DiagramConnection{
					{FromShapeID: "old-box", ToShapeID: "old-text"},
					{FromShapeID: "old-box", ToShapeID: "old-image"},
					{FromShapeID: "old-image", ToShapeID: "old-box"},
				},
			},
			handler: func(t *testing.T) *Service {
				t.Helper()

				expectedShapes := []db.DiagramShapeClone{
					{
						ID: "id-1",
						Data: domain.DiagramShape{
							ID:        "id-1",
							Type:      domain.DiagramShapeTypeBox,
							Left:      1,
							Top:       2,
							Width:     3,
							Height:    4,
							ScaleX:    5,
							ScaleY:    6,
							Fill:      "#fff",
							Stroke:    "#000",
							Text:      "hello",
							TextAlign: domain.DiagramShapeTextAlignCenter,
							Order:     "1",
						},
					},
					{
						ID: "id-2",
						Data: domain.DiagramShape{
							ID:   "id-2",
							Type: domain.DiagramShapeTypeText,
							Text: "world",
						},
					},
				}

				dbUC := mocks.NewDBUseCaseMock(t)
				dbUC.EXPECT().
					DiagramClone(mock.Anything, db.DiagramCloneParams{
						NewDiagramID: "id-3",
						NewTitle:     "Original (imported 2024-12-18 14:00)",
						OwnerUserID:  "user-1",
						Shapes:       expectedShapes,
						Connections:  []db.DiagramConnectionClone{{FromShapeID: "id-1", ToShapeID: "id-2"}},
					}).
					Return(sqlc.DiagramGetByUserRow{
						ID:         "id-3",
						Title:      "Original (imported 2024-12-18 14:00)",
						Permission: domain.DiagramCollaboratorPermissionOwner,
						CreatedAt:  feb1,
						UpdatedAt:  feb1,
					}, nil)

				return &Service{
					dbUseCase: dbUC,
					log:       zapctx.NewLogger(zap.NewNop()),
					idFunc:    seqIDFunc("id"),
					nowFunc:   func() time.Time { return testNow },
				}
			},
			want: domain.Diagram{
				ID:         domain.DiagramID("id-3"),
				Title:      "Original (imported 2024-12-18 14:00)",
				Permission: domain.DiagramCollaboratorPermissionOwner,
				CreatedAt:  feb1,
				UpdatedAt:  feb1,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.handler(t).Import(context.Background(), domain.UserID("user-1"), tt.info)
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func Test_shapeImageIDs(t *testing.T) {
	tests := []struct {
		name   string
		shapes []domain.DiagramShape
		want   []string
	}{
		{
			name:   "Empty shapes",
			shapes: nil,
			want:   []string{},
		},
		{
			name:   "Image shape with img is included",
			shapes: []domain.DiagramShape{{Type: domain.DiagramShapeTypeImage, Img: "img-1"}},
			want:   []string{"img-1"},
		},
		{
			name:   "Non-image shape with img is ignored",
			shapes: []domain.DiagramShape{{Type: domain.DiagramShapeTypeBox, Img: "img-1"}},
			want:   []string{},
		},
		{
			name:   "Image shape without img is ignored",
			shapes: []domain.DiagramShape{{Type: domain.DiagramShapeTypeImage, Img: ""}},
			want:   []string{},
		},
		{
			name: "Duplicates are removed preserving order",
			shapes: []domain.DiagramShape{
				{Type: domain.DiagramShapeTypeImage, Img: "img-b"},
				{Type: domain.DiagramShapeTypeBox, Img: "img-ignored"},
				{Type: domain.DiagramShapeTypeImage, Img: "img-a"},
				{Type: domain.DiagramShapeTypeImage, Img: "img-b"},
			},
			want: []string{"img-b", "img-a"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, shapeImageIDs(tt.shapes))
		})
	}
}

func TestService_checkImageLimit(t *testing.T) {
	tests := []struct {
		name           string
		existing       int32
		incomingIDs    []string
		incomingImages int
		maxImages      int
		queryErr       error
		wantErr        error
	}{
		{
			name:           "No incoming images skips query",
			incomingIDs:    []string{"shape-1"},
			incomingImages: 0,
			maxImages:      0,
		},
		{
			name:           "Exactly at limit is allowed",
			existing:       0,
			incomingIDs:    []string{"shape-1"},
			incomingImages: 1,
			maxImages:      1,
		},
		{
			name:           "At limit with existing images is allowed",
			existing:       1,
			incomingIDs:    []string{"shape-1"},
			incomingImages: 1,
			maxImages:      2,
		},
		{
			name:           "Exceeding limit returns error",
			existing:       1,
			incomingIDs:    []string{"shape-1"},
			incomingImages: 1,
			maxImages:      1,
			wantErr:        ErrImageLimitExceeded,
		},
		{
			name:           "Multiple incoming images counted",
			existing:       2,
			incomingIDs:    []string{"shape-1", "shape-2"},
			incomingImages: 2,
			maxImages:      3,
			wantErr:        ErrImageLimitExceeded,
		},
		{
			name:           "Zero max rejects any image",
			existing:       0,
			incomingIDs:    []string{"shape-1"},
			incomingImages: 1,
			maxImages:      0,
			wantErr:        ErrImageLimitExceeded,
		},
		{
			name:           "Count query error",
			incomingIDs:    []string{"shape-1"},
			incomingImages: 1,
			maxImages:      5,
			queryErr:       errQuery,
			wantErr:        errQuery,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := mocks.NewQuerierMock(t)
			if tt.incomingImages != 0 {
				q.EXPECT().
					DiagramShapeImageCountExcluding(mock.Anything, "diagram-1", tt.incomingIDs).
					Return(tt.existing, tt.queryErr)
			}

			svc := &Service{querier: q, cfg: Config{MaxImageShapes: tt.maxImages}}
			err := svc.checkImageLimit(
				context.Background(),
				domain.DiagramID("diagram-1"),
				tt.incomingIDs,
				tt.incomingImages,
			)
			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)

				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestService_checkImagesInDiagram(t *testing.T) {
	tests := []struct {
		name     string
		imageIDs []string
		count    int32
		queryErr error
		wantErr  error
	}{
		{
			name:     "Empty ids skips query",
			imageIDs: nil,
		},
		{
			name:     "All images belong to diagram",
			imageIDs: []string{"img-1"},
			count:    1,
		},
		{
			name:     "Missing image returns error",
			imageIDs: []string{"img-1", "img-2"},
			count:    1,
			wantErr:  ErrImageNotInDiagram,
		},
		{
			name:     "Query error",
			imageIDs: []string{"img-1"},
			queryErr: errQuery,
			wantErr:  errQuery,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := mocks.NewQuerierMock(t)
			if len(tt.imageIDs) > 0 {
				q.EXPECT().
					ImageCountInDiagram(mock.Anything, "diagram-1", tt.imageIDs).
					Return(tt.count, tt.queryErr)
			}

			svc := &Service{querier: q}
			err := svc.checkImagesInDiagram(
				context.Background(),
				domain.DiagramID("diagram-1"),
				tt.imageIDs,
			)
			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)

				return
			}
			assert.NoError(t, err)
		})
	}
}
