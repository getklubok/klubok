package diagram

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"klubok/internal/application/service/diagram/mocks"
	"klubok/internal/application/service/image"
	"klubok/internal/application/websocket"
	"klubok/internal/application/zapctx"
	"klubok/internal/db"
	"klubok/internal/db/sqlc"
	"klubok/internal/domain"
)

// seqIDFunc возвращает генератор уникальных id с префиксом: "id-1", "id-2", ...
func seqIDFunc(prefix string) func() string {
	seq := 0

	return func() string {
		seq++

		return fmt.Sprintf("%s-%d", prefix, seq)
	}
}

// Фиксированное время в тестах: jan1 — время создания, feb1 — время клона.
var (
	feb1 = time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC) //nolint:gochecknoglobals // it's ok

	// testNow — время nowFunc: попадает в timestamp рассылок и в генерируемые заголовки.
	testNow = time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC) //nolint:gochecknoglobals // it's ok

	// errBroadcast — ошибка рассылки: операция всё равно должна завершиться успешно.
	errBroadcast = errors.New("broadcast failed")
)

// constID возвращает генератор, всегда отдающий id.
func constID(id string) func() string {
	return func() string { return id }
}

// infoStubs настраивает в q чтения Info, не влияющие на результат по отдельности: связи и статистика комментариев.
func infoStubs(
	q *mocks.QuerierMock,
	diagramID string,
	userID *string,
	conns []sqlc.DiagramConnection,
	stats []sqlc.DiagramCommentStatsRow,
) {
	q.EXPECT().
		DiagramConnectionList(mock.Anything, diagramID).
		Return(conns, nil)
	q.EXPECT().
		DiagramCommentStats(mock.Anything, diagramID, userID).
		Return(stats, nil)
}

// expectBroadcast настраивает ожидание BroadcastToDiagram и сверяет все параметры.
func expectBroadcast(
	t *testing.T,
	ws *mocks.WebSocketManagerMock,
	diagramID domain.DiagramID,
	msgType domain.WebSocketMessageType,
	data any,
	notForUserID domain.UserID,
) {
	t.Helper()

	want := websocket.Message{
		Type:      msgType,
		DiagramID: diagramID,
		Timestamp: testNow.Unix(),
		Data:      data,
	}

	ws.EXPECT().
		BroadcastToDiagram(mock.Anything, mock.Anything, mock.Anything).
		Run(func(gotDiagramID domain.DiagramID, gotMsg websocket.Message, gotNotForUserID *domain.UserID) {
			assert.Equal(t, diagramID, gotDiagramID)
			assert.Equal(t, want, gotMsg)
			assert.Equal(t, &notForUserID, gotNotForUserID)
		}).
		Return(nil).
		Once()
}

func TestService_ShapeDelete(t *testing.T) {
	tests := []struct {
		name      string
		userID    domain.UserID
		diagramID domain.DiagramID
		shapeID   domain.ShapeID
		handler   func(t *testing.T) *Service
		wantErr   error
	}{
		{
			name:      "Success - image shape enqueues cleanup",
			userID:    domain.UserID("user-1"),
			diagramID: domain.DiagramID("diagram-1"),
			shapeID:   domain.ShapeID("shape-1"),
			handler: func(t *testing.T) *Service {
				t.Helper()

				dbUC := mocks.NewDBUseCaseMock(t)
				dbUC.EXPECT().
					DiagramShapeDeleteWithImage(mock.Anything, "diagram-1", "shape-1").
					Return([]db.ImageBlob{{Hash: "hash-1", Mime: "image/png"}}, nil)

				ws := mocks.NewWebSocketManagerMock(t)
				expectBroadcast(
					t,
					ws,
					domain.DiagramID("diagram-1"),
					domain.WebSocketMessageTypeShapeDeleted,
					domain.ShapeID("shape-1"),
					domain.UserID("user-1"),
				)

				cleaner := mocks.NewBlobCleanerMock(t)
				cleaner.EXPECT().
					EnqueueCleanup(mock.Anything, []image.Blob{{Hash: "hash-1", Mime: "image/png"}}).
					Return()

				return &Service{
					dbUseCase:   dbUC,
					wsManager:   ws,
					blobCleaner: cleaner,
					log:         zapctx.NewLogger(zap.NewNop()),
					nowFunc:     func() time.Time { return testNow },
				}
			},
		},
		{
			name:      "Success - other shape types do not touch images",
			userID:    domain.UserID("user-1"),
			diagramID: domain.DiagramID("diagram-1"),
			shapeID:   domain.ShapeID("shape-1"),
			handler: func(t *testing.T) *Service {
				t.Helper()

				dbUC := mocks.NewDBUseCaseMock(t)
				dbUC.EXPECT().
					DiagramShapeDeleteWithImage(mock.Anything, "diagram-1", "shape-1").
					Return([]db.ImageBlob{}, nil)

				ws := mocks.NewWebSocketManagerMock(t)
				expectBroadcast(
					t,
					ws,
					domain.DiagramID("diagram-1"),
					domain.WebSocketMessageTypeShapeDeleted,
					domain.ShapeID("shape-1"),
					domain.UserID("user-1"),
				)

				return &Service{
					dbUseCase:   dbUC,
					wsManager:   ws,
					blobCleaner: mocks.NewBlobCleanerMock(t),
					log:         zapctx.NewLogger(zap.NewNop()),
					nowFunc:     func() time.Time { return testNow },
				}
			},
		},
		{
			name:      "Broadcast error does not fail the operation",
			userID:    domain.UserID("user-1"),
			diagramID: domain.DiagramID("diagram-1"),
			shapeID:   domain.ShapeID("shape-1"),
			handler: func(t *testing.T) *Service {
				t.Helper()

				dbUC := mocks.NewDBUseCaseMock(t)
				dbUC.EXPECT().
					DiagramShapeDeleteWithImage(mock.Anything, "diagram-1", "shape-1").
					Return([]db.ImageBlob{}, nil)

				ws := mocks.NewWebSocketManagerMock(t)
				ws.EXPECT().
					BroadcastToDiagram(mock.Anything, mock.Anything, mock.Anything).
					Return(errBroadcast)

				return &Service{
					dbUseCase:   dbUC,
					wsManager:   ws,
					blobCleaner: mocks.NewBlobCleanerMock(t),
					log:         zapctx.NewLogger(zap.NewNop()),
					nowFunc:     func() time.Time { return testNow },
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := tt.handler(t)
			err := svc.ShapeDelete(context.Background(), tt.userID, tt.diagramID, tt.shapeID)
			if tt.wantErr != nil {
				assert.EqualError(t, err, tt.wantErr.Error())
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestService_ConnectionUpsert(t *testing.T) {
	tests := []struct {
		name       string
		userID     domain.UserID
		diagramID  domain.DiagramID
		connection domain.DiagramConnection
		handler    func(t *testing.T) *Service
		wantErr    error
	}{
		{
			name:      "Shape from another diagram",
			userID:    domain.UserID("user-1"),
			diagramID: domain.DiagramID("diagram-1"),
			connection: domain.DiagramConnection{
				FromShapeID: domain.ShapeID("shape-1"),
				ToShapeID:   domain.ShapeID("shape-2"),
			},
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramShapeCountInDiagram(mock.Anything, "diagram-1", []string{"shape-1", "shape-2"}).
					Return(int32(1), nil)

				return &Service{
					querier: q,
					log:     zapctx.NewLogger(zap.NewNop()),
				}
			},
			wantErr: ErrShapeNotInDiagram,
		},
		{
			name:      "Self loop counts its shape once",
			userID:    domain.UserID("user-1"),
			diagramID: domain.DiagramID("diagram-1"),
			connection: domain.DiagramConnection{
				FromShapeID: domain.ShapeID("shape-1"),
				ToShapeID:   domain.ShapeID("shape-1"),
			},
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				// Петля ссылается на один шейп: в запросе он должен быть ровно один раз.
				q.EXPECT().
					DiagramShapeCountInDiagram(mock.Anything, "diagram-1", []string{"shape-1"}).
					Return(int32(1), nil)
				q.EXPECT().
					DiagramConnectionUpsert(mock.Anything, sqlc.DiagramConnectionUpsertParams{
						DiagramID:   "diagram-1",
						FromShapeID: "shape-1",
						ToShapeID:   "shape-1",
					}).
					Return(nil)

				ws := mocks.NewWebSocketManagerMock(t)
				expectBroadcast(
					t,
					ws,
					domain.DiagramID("diagram-1"),
					domain.WebSocketMessageTypeConnectionUpserted,
					domain.DiagramConnection{
						FromShapeID: domain.ShapeID("shape-1"),
						ToShapeID:   domain.ShapeID("shape-1"),
					},
					domain.UserID("user-1"),
				)

				return &Service{
					querier:   q,
					wsManager: ws,
					log:       zapctx.NewLogger(zap.NewNop()),
					nowFunc:   func() time.Time { return testNow },
				}
			},
		},
		{
			name:      "Broadcast error does not fail the operation",
			userID:    domain.UserID("user-1"),
			diagramID: domain.DiagramID("diagram-1"),
			connection: domain.DiagramConnection{
				FromShapeID: domain.ShapeID("shape-1"),
				ToShapeID:   domain.ShapeID("shape-2"),
			},
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramShapeCountInDiagram(mock.Anything, "diagram-1", []string{"shape-1", "shape-2"}).
					Return(int32(2), nil)
				q.EXPECT().
					DiagramConnectionUpsert(mock.Anything, mock.Anything).
					Return(nil)

				ws := mocks.NewWebSocketManagerMock(t)
				ws.EXPECT().
					BroadcastToDiagram(mock.Anything, mock.Anything, mock.Anything).
					Return(errBroadcast)

				return &Service{
					querier:   q,
					wsManager: ws,
					log:       zapctx.NewLogger(zap.NewNop()),
					nowFunc:   func() time.Time { return testNow },
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := tt.handler(t)
			err := svc.ConnectionUpsert(context.Background(), tt.userID, tt.diagramID, tt.connection)
			if tt.wantErr != nil {
				assert.EqualError(t, err, tt.wantErr.Error())
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestService_Clone(t *testing.T) {
	tests := []struct {
		name      string
		diagramID domain.DiagramID
		userID    domain.UserID
		handler   func(t *testing.T) *Service
		want      domain.Diagram
		wantErr   error
	}{
		{
			name:      "Success - skips OWNER and current user from collaborators",
			diagramID: domain.DiagramID("src-diagram-1"),
			userID:    domain.UserID("user-1"),
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramGetByUser(mock.Anything, "user-1", "src-diagram-1").
					Return(sqlc.DiagramGetByUserRow{
						ID:         "src-diagram-1",
						Title:      "Original",
						Permission: domain.DiagramCollaboratorPermissionOwner,
					}, nil)
				q.EXPECT().
					DiagramShapeList(mock.Anything, "src-diagram-1").
					Return([]sqlc.DiagramShape{}, nil)
				infoStubs(q, "src-diagram-1", new("user-1"), []sqlc.DiagramConnection{}, []sqlc.DiagramCommentStatsRow{})
				q.EXPECT().
					DiagramCommentFlatList(mock.Anything, "src-diagram-1").
					Return([]sqlc.DiagramComment{}, nil)
				q.EXPECT().
					DiagramCollaboratorFlatList(mock.Anything, "src-diagram-1").
					Return([]sqlc.DiagramCollaborator{
						{
							ID:         "collab-owner",
							DiagramID:  "src-diagram-1",
							UserID:     "user-99",
							Permission: domain.DiagramCollaboratorPermissionOwner,
						},
						{
							ID:         "collab-same-user",
							DiagramID:  "src-diagram-1",
							UserID:     "user-1",
							Permission: domain.DiagramCollaboratorPermissionEdit,
						},
						{
							ID:         "collab-viewer",
							DiagramID:  "src-diagram-1",
							UserID:     "user-3",
							Permission: domain.DiagramCollaboratorPermissionView,
						},
					}, nil)

				q.EXPECT().
					ImageListByDiagram(mock.Anything, "src-diagram-1").
					Return([]sqlc.Image{}, nil)

				wantParams := db.DiagramCloneParams{
					NewDiagramID: "generated-id",
					NewTitle:     "Original (copy)",
					OwnerUserID:  "user-1",
					Shapes:       []db.DiagramShapeClone{},
					Connections:  []db.DiagramConnectionClone{},
					Comments:     []db.DiagramCommentClone{},
					Collaborators: []db.DiagramCollaboratorClone{{
						ID:         "generated-id",
						UserID:     "user-3",
						Permission: domain.DiagramCollaboratorPermissionView,
					}},
					Images: []db.ImageClone{},
				}

				dbUC := mocks.NewDBUseCaseMock(t)
				dbUC.EXPECT().
					DiagramClone(mock.Anything, mock.Anything).
					Run(func(_ context.Context, params db.DiagramCloneParams) {
						assert.Equal(t, wantParams, params)
					}).
					Return(sqlc.DiagramGetByUserRow{
						ID:         "new-diagram-1",
						Title:      "Original (copy)",
						Permission: domain.DiagramCollaboratorPermissionOwner,
						CreatedAt:  feb1,
						UpdatedAt:  feb1,
					}, nil)

				return &Service{
					querier:   q,
					dbUseCase: dbUC,
					log:       zapctx.NewLogger(zap.NewNop()),
					idFunc:    constID("generated-id"),
				}
			},
			want: domain.Diagram{
				ID:         domain.DiagramID("new-diagram-1"),
				Title:      "Original (copy)",
				Permission: domain.DiagramCollaboratorPermissionOwner,
				CreatedAt:  feb1,
				UpdatedAt:  feb1,
			},
		},
		{
			name:      "Viewer clones without rechecking permissions",
			diagramID: domain.DiagramID("src-diagram-1"),
			userID:    domain.UserID("user-1"),
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				// Контракт: право на клонирование (Owner/Edit) проверяет handler,
				// сервис не перепроверяет Permission из InfoByUser.
				q.EXPECT().
					DiagramGetByUser(mock.Anything, "user-1", "src-diagram-1").
					Return(sqlc.DiagramGetByUserRow{
						ID:         "src-diagram-1",
						Title:      "Viewable",
						Permission: domain.DiagramCollaboratorPermissionView,
					}, nil)
				q.EXPECT().
					DiagramShapeList(mock.Anything, "src-diagram-1").
					Return([]sqlc.DiagramShape{}, nil)
				infoStubs(q, "src-diagram-1", new("user-1"), []sqlc.DiagramConnection{}, []sqlc.DiagramCommentStatsRow{})
				q.EXPECT().
					DiagramCommentFlatList(mock.Anything, "src-diagram-1").
					Return([]sqlc.DiagramComment{}, nil)
				q.EXPECT().
					DiagramCollaboratorFlatList(mock.Anything, "src-diagram-1").
					Return([]sqlc.DiagramCollaborator{}, nil)
				q.EXPECT().
					ImageListByDiagram(mock.Anything, "src-diagram-1").
					Return([]sqlc.Image{}, nil)

				dbUC := mocks.NewDBUseCaseMock(t)
				dbUC.EXPECT().
					DiagramClone(mock.Anything, db.DiagramCloneParams{
						NewDiagramID:  "generated-id",
						NewTitle:      "Viewable (copy)",
						OwnerUserID:   "user-1",
						Shapes:        []db.DiagramShapeClone{},
						Connections:   []db.DiagramConnectionClone{},
						Comments:      []db.DiagramCommentClone{},
						Collaborators: []db.DiagramCollaboratorClone{},
						Images:        []db.ImageClone{},
					}).
					Return(sqlc.DiagramGetByUserRow{
						ID:         "generated-id",
						Title:      "Viewable (copy)",
						Permission: domain.DiagramCollaboratorPermissionOwner,
					}, nil)

				return &Service{
					querier:   q,
					dbUseCase: dbUC,
					log:       zapctx.NewLogger(zap.NewNop()),
					idFunc:    constID("generated-id"),
				}
			},
			want: domain.Diagram{
				ID:         domain.DiagramID("generated-id"),
				Title:      "Viewable (copy)",
				Permission: domain.DiagramCollaboratorPermissionOwner,
			},
		},
		{
			name:      "Source lists return no rows",
			diagramID: domain.DiagramID("src-diagram-1"),
			userID:    domain.UserID("user-1"),
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramGetByUser(mock.Anything, "user-1", "src-diagram-1").
					Return(sqlc.DiagramGetByUserRow{
						ID:         "src-diagram-1",
						Title:      "Original",
						Permission: domain.DiagramCollaboratorPermissionOwner,
					}, nil)
				q.EXPECT().
					DiagramShapeList(mock.Anything, "src-diagram-1").
					Return([]sqlc.DiagramShape{}, nil)
				infoStubs(q, "src-diagram-1", new("user-1"), []sqlc.DiagramConnection{}, []sqlc.DiagramCommentStatsRow{})
				q.EXPECT().
					DiagramCommentFlatList(mock.Anything, "src-diagram-1").
					Return(nil, sql.ErrNoRows)
				q.EXPECT().
					DiagramCollaboratorFlatList(mock.Anything, "src-diagram-1").
					Return(nil, sql.ErrNoRows)
				q.EXPECT().
					ImageListByDiagram(mock.Anything, "src-diagram-1").
					Return(nil, sql.ErrNoRows)

				dbUC := mocks.NewDBUseCaseMock(t)
				dbUC.EXPECT().
					DiagramClone(mock.Anything, db.DiagramCloneParams{
						NewDiagramID:  "id-1",
						NewTitle:      "Original (copy)",
						OwnerUserID:   "user-1",
						Shapes:        []db.DiagramShapeClone{},
						Connections:   []db.DiagramConnectionClone{},
						Comments:      []db.DiagramCommentClone{},
						Collaborators: []db.DiagramCollaboratorClone{},
						Images:        []db.ImageClone{},
					}).
					Return(sqlc.DiagramGetByUserRow{ID: "new-diagram-1", Title: "Original (copy)"}, nil)

				return &Service{
					querier:   q,
					dbUseCase: dbUC,
					log:       zapctx.NewLogger(zap.NewNop()),
					idFunc:    seqIDFunc("id"),
				}
			},
			want: domain.Diagram{
				ID:    domain.DiagramID("new-diagram-1"),
				Title: "Original (copy)",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := tt.handler(t)
			got, err := svc.Clone(context.Background(), tt.diagramID, tt.userID)
			if tt.wantErr != nil {
				assert.EqualError(t, err, tt.wantErr.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}
