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
	"github.com/stretchr/testify/require"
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

func TestService_ApplyChanges(t *testing.T) {
	newShape := domain.DiagramShape{Type: domain.DiagramShapeTypeBox, Text: "new"}
	resolvedNewShape := newShape
	resolvedNewShape.ID = "new-shape-1"

	existingShape := domain.DiagramShape{ID: "shape-existing", Type: domain.DiagramShapeTypeBox, Text: "old"}

	resolvedConn := domain.DiagramConnection{
		FromShapeID: "new-shape-1",
		ToShapeID:   "shape-other",
	}
	explicitDeletedConn := domain.DiagramConnection{
		FromShapeID: "shape-existing",
		ToShapeID:   "shape-other",
	}
	incidentDeletedConn := domain.DiagramConnection{
		FromShapeID: "shape-old",
		ToShapeID:   "shape-other",
	}

	tests := []struct {
		name       string
		changes    BatchChanges
		handler    func(t *testing.T) *Service
		want       BatchResult
		wantErr    error
		wantErrMsg string
	}{
		{
			name: "Success - assigns ids, maps keys and broadcasts wire events after commit",
			changes: BatchChanges{
				UpsertShapes: []BatchShapeChange{
					{Key: "new-key", Shape: newShape},
					{Shape: existingShape},
				},
				DeleteShapeIDs: []domain.ShapeID{"shape-old"},
				UpsertConnections: []BatchConnectionChange{
					{From: "new-key", To: "shape-other"},
				},
				DeleteConnections: []domain.DiagramConnection{explicitDeletedConn},
			},
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramShapeCountInDiagram(mock.Anything, "diagram-1", []string{"shape-other"}).
					Return(int32(1), nil)

				dbUC := mocks.NewDBUseCaseMock(t)
				dbUC.EXPECT().
					DiagramBatchApply(mock.Anything, db.DiagramBatchApplyParams{
						DiagramID:         "diagram-1",
						UpsertShapes:      []domain.DiagramShape{resolvedNewShape, existingShape},
						DeleteShapeIDs:    []string{"shape-old"},
						UpsertConnections: []domain.DiagramConnection{resolvedConn},
						DeleteConnections: []domain.DiagramConnection{explicitDeletedConn},
					}).
					Return(db.DiagramBatchApplyResult{
						DeletedConnections: []domain.DiagramConnection{explicitDeletedConn, incidentDeletedConn},
						ImageBlobs:         []db.ImageBlob{{Hash: "hash-1", Mime: "image/png"}},
					}, nil)

				cleaner := mocks.NewBlobCleanerMock(t)
				cleaner.EXPECT().
					EnqueueCleanup(mock.Anything, []image.Blob{{Hash: "hash-1", Mime: "image/png"}}).
					Return()

				ws := mocks.NewWebSocketManagerMock(t)
				expectBroadcast(t, ws, "diagram-1", domain.WebSocketMessageTypeShapeUpserted, wireOf(t, resolvedNewShape), "user-1")
				expectBroadcast(t, ws, "diagram-1", domain.WebSocketMessageTypeShapeUpserted, wireOf(t, existingShape), "user-1")
				expectBroadcast(t, ws, "diagram-1", domain.WebSocketMessageTypeShapeDeleted, domain.ShapeID("shape-old"), "user-1")
				expectBroadcast(t, ws, "diagram-1", domain.WebSocketMessageTypeConnectionDeleted, explicitDeletedConn, "user-1")
				expectBroadcast(t, ws, "diagram-1", domain.WebSocketMessageTypeConnectionDeleted, incidentDeletedConn, "user-1")
				expectBroadcast(t, ws, "diagram-1", domain.WebSocketMessageTypeConnectionUpserted, resolvedConn, "user-1")

				return &Service{
					querier:     q,
					dbUseCase:   dbUC,
					wsManager:   ws,
					blobCleaner: cleaner,
					cfg:         Config{MaxImageShapes: 0},
					log:         zapctx.NewLogger(zap.NewNop()),
					idFunc:      constID("new-shape-1"),
					nowFunc:     func() time.Time { return testNow },
				}
			},
			want: BatchResult{ShapeIDs: map[string]domain.ShapeID{"new-key": "new-shape-1"}},
		},
		{
			name: "DB error - no broadcasts and no cleanup",
			changes: BatchChanges{
				UpsertShapes: []BatchShapeChange{{Key: "new-key", Shape: newShape}},
			},
			handler: func(t *testing.T) *Service {
				t.Helper()

				dbUC := mocks.NewDBUseCaseMock(t)
				dbUC.EXPECT().
					DiagramBatchApply(mock.Anything, db.DiagramBatchApplyParams{
						DiagramID:         "diagram-1",
						UpsertShapes:      []domain.DiagramShape{resolvedNewShape},
						DeleteShapeIDs:    []string{},
						UpsertConnections: []domain.DiagramConnection{},
						DeleteConnections: nil,
					}).
					Return(db.DiagramBatchApplyResult{}, errors.New("db failed"))

				return &Service{
					dbUseCase:   dbUC,
					wsManager:   mocks.NewWebSocketManagerMock(t),
					blobCleaner: mocks.NewBlobCleanerMock(t),
					cfg:         Config{MaxImageShapes: 0},
					log:         zapctx.NewLogger(zap.NewNop()),
					idFunc:      constID("new-shape-1"),
					nowFunc:     func() time.Time { return testNow },
				}
			},
			wantErrMsg: "apply diagram changes",
		},
		{
			name: "Duplicate key rejected before write",
			changes: BatchChanges{
				UpsertShapes: []BatchShapeChange{
					{Key: "dup", Shape: newShape},
					{Key: "dup", Shape: newShape},
				},
			},
			handler: func(t *testing.T) *Service {
				t.Helper()

				return &Service{
					dbUseCase:   mocks.NewDBUseCaseMock(t),
					wsManager:   mocks.NewWebSocketManagerMock(t),
					blobCleaner: mocks.NewBlobCleanerMock(t),
					log:         zapctx.NewLogger(zap.NewNop()),
					idFunc:      seqIDFunc("shape"),
				}
			},
			wantErr: domain.ErrInvalidShape,
		},
		{
			name: "Connection to missing shape rejected before write",
			changes: BatchChanges{
				UpsertConnections: []BatchConnectionChange{
					{From: "shape-existing", To: "missing-shape"},
				},
			},
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramShapeCountInDiagram(mock.Anything, "diagram-1", []string{"shape-existing", "missing-shape"}).
					Return(int32(1), nil)

				return &Service{
					querier:     q,
					dbUseCase:   mocks.NewDBUseCaseMock(t),
					wsManager:   mocks.NewWebSocketManagerMock(t),
					blobCleaner: mocks.NewBlobCleanerMock(t),
					log:         zapctx.NewLogger(zap.NewNop()),
				}
			},
			wantErr: ErrShapeNotInDiagram,
		},
		{
			name: "Connection to shape deleted in the same batch is rejected",
			changes: BatchChanges{
				DeleteShapeIDs: []domain.ShapeID{"shape-1"},
				UpsertConnections: []BatchConnectionChange{
					{From: "shape-1", To: "shape-2"},
				},
			},
			handler: func(t *testing.T) *Service {
				t.Helper()

				return &Service{
					querier:     mocks.NewQuerierMock(t),
					dbUseCase:   mocks.NewDBUseCaseMock(t),
					wsManager:   mocks.NewWebSocketManagerMock(t),
					blobCleaner: mocks.NewBlobCleanerMock(t),
					log:         zapctx.NewLogger(zap.NewNop()),
				}
			},
			wantErr: ErrShapeNotInDiagram,
		},
		{
			name:    "Empty changes return without calls",
			changes: BatchChanges{},
			handler: func(t *testing.T) *Service {
				t.Helper()

				return &Service{
					querier:     mocks.NewQuerierMock(t),
					dbUseCase:   mocks.NewDBUseCaseMock(t),
					wsManager:   mocks.NewWebSocketManagerMock(t),
					blobCleaner: mocks.NewBlobCleanerMock(t),
					log:         zapctx.NewLogger(zap.NewNop()),
				}
			},
			want: BatchResult{ShapeIDs: map[string]domain.ShapeID{}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.handler(t).ApplyChanges(
				context.Background(),
				domain.UserID("user-1"),
				domain.DiagramID("diagram-1"),
				tt.changes,
			)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)

				return
			}
			if tt.wantErrMsg != "" {
				require.ErrorContains(t, err, tt.wantErrMsg)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestService_ShapeDeleteWithConnections(t *testing.T) {
	shapeID := domain.ShapeID("shape-1")
	conn1 := domain.DiagramConnection{FromShapeID: "shape-1", ToShapeID: "shape-2"}
	conn2 := domain.DiagramConnection{FromShapeID: "shape-3", ToShapeID: "shape-1"}

	tests := []struct {
		name       string
		handler    func(t *testing.T) *Service
		wantErrMsg string
	}{
		{
			name: "Success - broadcasts shape and incident connection deletions after commit",
			handler: func(t *testing.T) *Service {
				t.Helper()

				dbUC := mocks.NewDBUseCaseMock(t)
				dbUC.EXPECT().
					DiagramBatchApply(mock.Anything, db.DiagramBatchApplyParams{
						DiagramID:      "diagram-1",
						DeleteShapeIDs: []string{"shape-1"},
					}).
					Return(db.DiagramBatchApplyResult{
						DeletedConnections: []domain.DiagramConnection{conn1, conn2},
						ImageBlobs:         []db.ImageBlob{{Hash: "hash-1", Mime: "image/png"}},
					}, nil)

				cleaner := mocks.NewBlobCleanerMock(t)
				cleaner.EXPECT().
					EnqueueCleanup(mock.Anything, []image.Blob{{Hash: "hash-1", Mime: "image/png"}}).
					Return()

				ws := mocks.NewWebSocketManagerMock(t)
				expectBroadcast(t, ws, "diagram-1", domain.WebSocketMessageTypeShapeDeleted, shapeID, "user-1")
				expectBroadcast(t, ws, "diagram-1", domain.WebSocketMessageTypeConnectionDeleted, conn1, "user-1")
				expectBroadcast(t, ws, "diagram-1", domain.WebSocketMessageTypeConnectionDeleted, conn2, "user-1")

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
			name: "DB error - no broadcasts and no cleanup",
			handler: func(t *testing.T) *Service {
				t.Helper()

				dbUC := mocks.NewDBUseCaseMock(t)
				dbUC.EXPECT().
					DiagramBatchApply(mock.Anything, db.DiagramBatchApplyParams{
						DiagramID:      "diagram-1",
						DeleteShapeIDs: []string{"shape-1"},
					}).
					Return(db.DiagramBatchApplyResult{}, errors.New("db failed"))

				return &Service{
					dbUseCase:   dbUC,
					wsManager:   mocks.NewWebSocketManagerMock(t),
					blobCleaner: mocks.NewBlobCleanerMock(t),
					log:         zapctx.NewLogger(zap.NewNop()),
					nowFunc:     func() time.Time { return testNow },
				}
			},
			wantErrMsg: "delete diagram shape",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.handler(t).ShapeDeleteWithConnections(
				context.Background(),
				domain.UserID("user-1"),
				domain.DiagramID("diagram-1"),
				shapeID,
			)
			if tt.wantErrMsg != "" {
				require.ErrorContains(t, err, tt.wantErrMsg)

				return
			}

			require.NoError(t, err)
		})
	}
}
