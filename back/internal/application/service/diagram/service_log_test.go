package diagram

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"klubok/internal/application/service/diagram/mocks"
	"klubok/internal/application/zapctx"
	"klubok/internal/db"
	"klubok/internal/db/sqlc"
	"klubok/internal/domain"
)

func newObservedLogger() (*zapctx.Logger, *observer.ObservedLogs) {
	core, logs := observer.New(zapcore.DebugLevel)

	return zapctx.NewLogger(zap.New(core)), logs
}

func TestService_ShapeUpsert_LogsEnrichPreviewError(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		userID    = domain.UserID("user-1")
	)

	shapeWithImage := domain.DiagramShape{ID: "shape-1", Type: domain.DiagramShapeTypeBox, Img: "img-1"}
	shapeWithoutImage := domain.DiagramShape{ID: "shape-1", Type: domain.DiagramShapeTypeBox}

	tests := []struct {
		name       string
		shape      domain.DiagramShape
		previewErr error
		wantWarn   int
	}{
		{
			name:       "Enrich error logs warning",
			shape:      shapeWithImage,
			previewErr: errQuery,
			wantWarn:   1,
		},
		{
			name:       "Successful enrich does not warn",
			shape:      shapeWithoutImage,
			previewErr: nil,
			wantWarn:   0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := mocks.NewQuerierMock(t)
			q.EXPECT().
				DiagramShapeUpsert(mock.Anything, sqlc.DiagramShapeUpsertParams{
					ID:        tt.shape.ID.String(),
					DiagramID: diagramID.String(),
					Data:      tt.shape,
				}).
				Return(nil)
			if tt.previewErr != nil {
				q.EXPECT().
					ImagePreviewListByDiagram(mock.Anything, diagramID.String()).
					Return(nil, tt.previewErr)
			}

			ws := mocks.NewWebSocketManagerMock(t)
			expectBroadcast(t, ws, diagramID, domain.WebSocketMessageTypeShapeUpserted,
				wireOf(t, tt.shape), userID)

			log, logs := newObservedLogger()
			svc := &Service{
				querier:   q,
				wsManager: ws,
				cfg:       Config{MaxImageShapes: 5},
				log:       log,
				nowFunc:   func() time.Time { return testNow },
			}

			require.NoError(t, svc.ShapeUpsert(context.Background(), userID, diagramID, tt.shape))
			assert.Len(t, logs.FilterMessage("Enrich shape preview").All(), tt.wantWarn)
		})
	}
}

func TestService_ShapeBatchUpsert_LogsEnrichPreviewsError(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		userID    = domain.UserID("user-1")
	)

	shapesWithImage := []domain.DiagramShape{
		{ID: "shape-1", Type: domain.DiagramShapeTypeBox, Img: "img-1"},
	}
	shapesWithoutImage := []domain.DiagramShape{
		{ID: "shape-1", Type: domain.DiagramShapeTypeBox},
	}

	tests := []struct {
		name       string
		shapes     []domain.DiagramShape
		previewErr error
		wantWarn   int
	}{
		{
			name:       "Enrich error logs warning",
			shapes:     shapesWithImage,
			previewErr: errQuery,
			wantWarn:   1,
		},
		{
			name:       "Successful enrich does not warn",
			shapes:     shapesWithoutImage,
			previewErr: nil,
			wantWarn:   0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := mocks.NewQuerierMock(t)
			if tt.previewErr != nil {
				q.EXPECT().
					ImagePreviewListByDiagram(mock.Anything, diagramID.String()).
					Return(nil, tt.previewErr)
			}

			dbUC := mocks.NewDBUseCaseMock(t)
			dbUC.EXPECT().
				DiagramShapeBatchUpsert(mock.Anything, diagramID.String(), tt.shapes).
				Return(nil)

			ws := mocks.NewWebSocketManagerMock(t)
			for _, shape := range tt.shapes {
				expectBroadcast(t, ws, diagramID, domain.WebSocketMessageTypeShapeUpserted,
					wireOf(t, shape), userID)
			}

			log, logs := newObservedLogger()
			svc := &Service{
				querier:   q,
				dbUseCase: dbUC,
				wsManager: ws,
				cfg:       Config{MaxImageShapes: 5},
				log:       log,
				nowFunc:   func() time.Time { return testNow },
			}

			require.NoError(t, svc.ShapeBatchUpsert(context.Background(), userID, diagramID, tt.shapes))
			assert.Len(t, logs.FilterMessage("Enrich shapes previews").All(), tt.wantWarn)
		})
	}
}

func runBroadcastLogCases(
	t *testing.T,
	warnMsg string,
	call func(ctx context.Context, svc *Service) error,
	build func(t *testing.T, ws *mocks.WebSocketManagerMock, log *zapctx.Logger) *Service,
) {
	t.Helper()

	tests := []struct {
		name         string
		broadcastErr error
		wantWarn     int
	}{
		{
			name:         "Successful broadcast does not warn",
			broadcastErr: nil,
			wantWarn:     0,
		},
		{
			name:         "Broadcast error warns",
			broadcastErr: errBroadcast,
			wantWarn:     1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ws := mocks.NewWebSocketManagerMock(t)
			ws.EXPECT().
				BroadcastToDiagram(mock.Anything, mock.Anything, mock.Anything).
				Return(tt.broadcastErr)

			log, logs := newObservedLogger()
			svc := build(t, ws, log)

			require.NoError(t, call(context.Background(), svc))
			assert.Len(t, logs.FilterMessage(warnMsg).All(), tt.wantWarn)
		})
	}
}

func TestService_ShapeDelete_LogsBroadcastError(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		userID    = domain.UserID("user-1")
		shapeID   = domain.ShapeID("shape-1")
	)

	runBroadcastLogCases(t, "Broadcast to diagram",
		func(ctx context.Context, svc *Service) error {
			return svc.ShapeDelete(ctx, userID, diagramID, shapeID)
		},
		func(t *testing.T, ws *mocks.WebSocketManagerMock, log *zapctx.Logger) *Service {
			t.Helper()

			dbUC := mocks.NewDBUseCaseMock(t)
			dbUC.EXPECT().
				DiagramShapeDeleteWithImage(mock.Anything, diagramID.String(), shapeID.String()).
				Return([]db.ImageBlob{}, nil)

			return &Service{
				dbUseCase:   dbUC,
				wsManager:   ws,
				blobCleaner: mocks.NewBlobCleanerMock(t),
				log:         log,
				nowFunc:     func() time.Time { return testNow },
			}
		})
}

func TestService_ConnectionUpsert_LogsBroadcastError(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		userID    = domain.UserID("user-1")
	)

	connection := domain.DiagramConnection{
		FromShapeID: domain.ShapeID("shape-1"),
		ToShapeID:   domain.ShapeID("shape-2"),
	}

	runBroadcastLogCases(t, "Broadcast to diagram",
		func(ctx context.Context, svc *Service) error {
			return svc.ConnectionUpsert(ctx, userID, diagramID, connection)
		},
		func(t *testing.T, ws *mocks.WebSocketManagerMock, log *zapctx.Logger) *Service {
			t.Helper()

			q := mocks.NewQuerierMock(t)
			q.EXPECT().
				DiagramShapeCountInDiagram(mock.Anything, diagramID.String(), []string{"shape-1", "shape-2"}).
				Return(int32(2), nil)
			q.EXPECT().
				DiagramConnectionUpsert(mock.Anything, sqlc.DiagramConnectionUpsertParams{
					DiagramID:   diagramID.String(),
					FromShapeID: "shape-1",
					ToShapeID:   "shape-2",
				}).
				Return(nil)

			return &Service{
				querier:   q,
				wsManager: ws,
				log:       log,
				nowFunc:   func() time.Time { return testNow },
			}
		})
}

func TestService_ConnectionBatchUpsert_LogsBroadcastError(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		userID    = domain.UserID("user-1")
	)

	connection := domain.DiagramConnection{
		FromShapeID: domain.ShapeID("shape-1"),
		ToShapeID:   domain.ShapeID("shape-2"),
	}

	runBroadcastLogCases(t, "Broadcast connection upsert",
		func(ctx context.Context, svc *Service) error {
			return svc.ConnectionBatchUpsert(ctx, userID, diagramID,
				[]domain.DiagramConnection{connection})
		},
		func(t *testing.T, ws *mocks.WebSocketManagerMock, log *zapctx.Logger) *Service {
			t.Helper()

			q := mocks.NewQuerierMock(t)
			q.EXPECT().
				DiagramShapeCountInDiagram(mock.Anything, diagramID.String(), []string{"shape-1", "shape-2"}).
				Return(int32(2), nil)

			dbUC := mocks.NewDBUseCaseMock(t)
			dbUC.EXPECT().
				DiagramConnectionBatchUpsert(mock.Anything, diagramID.String(),
					[]domain.DiagramConnection{connection}).
				Return(nil)

			return &Service{
				querier:   q,
				dbUseCase: dbUC,
				wsManager: ws,
				log:       log,
				nowFunc:   func() time.Time { return testNow },
			}
		})
}

func TestService_ConnectionDelete_LogsBroadcastError(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		userID    = domain.UserID("user-1")
	)

	connection := domain.DiagramConnection{
		FromShapeID: domain.ShapeID("shape-1"),
		ToShapeID:   domain.ShapeID("shape-2"),
	}

	runBroadcastLogCases(t, "Broadcast to diagram",
		func(ctx context.Context, svc *Service) error {
			return svc.ConnectionDelete(ctx, userID, diagramID, connection)
		},
		func(t *testing.T, ws *mocks.WebSocketManagerMock, log *zapctx.Logger) *Service {
			t.Helper()

			q := mocks.NewQuerierMock(t)
			q.EXPECT().
				DiagramConnectionDelete(mock.Anything, sqlc.DiagramConnectionDeleteParams{
					DiagramID:   diagramID.String(),
					FromShapeID: "shape-1",
					ToShapeID:   "shape-2",
				}).
				Return(nil)

			return &Service{
				querier:   q,
				wsManager: ws,
				log:       log,
				nowFunc:   func() time.Time { return testNow },
			}
		})
}

func TestService_CommentCreate_LogsBroadcastError(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		userID    = domain.UserID("user-1")
	)

	comment := domain.DiagramComment{
		DiagramID:      diagramID,
		DiagramShapeID: domain.ShapeID("shape-1"),
		UserID:         domain.UserID("comment-user"),
		Text:           "Hello",
	}

	runBroadcastLogCases(t, "Broadcast to diagram",
		func(ctx context.Context, svc *Service) error {
			_, err := svc.CommentCreate(ctx, userID, comment)

			return err
		},
		func(t *testing.T, ws *mocks.WebSocketManagerMock, log *zapctx.Logger) *Service {
			t.Helper()

			q := mocks.NewQuerierMock(t)
			q.EXPECT().
				DiagramShapeCountInDiagram(mock.Anything, diagramID.String(), []string{"shape-1"}).
				Return(int32(1), nil)
			q.EXPECT().
				DiagramCommentCreate(mock.Anything, sqlc.DiagramCommentCreateParams{
					ID:             "comment-1",
					DiagramID:      diagramID.String(),
					DiagramShapeID: "shape-1",
					UserID:         "comment-user",
					Text:           "Hello",
				}).
				Return(sqlc.DiagramComment{
					ID:             "comment-1",
					DiagramID:      diagramID.String(),
					DiagramShapeID: "shape-1",
					UserID:         "comment-user",
					Text:           "Hello",
					CreatedAt:      feb1,
				}, nil)

			return &Service{
				querier:   q,
				wsManager: ws,
				log:       log,
				idFunc:    constID("comment-1"),
				nowFunc:   func() time.Time { return testNow },
			}
		})
}

func TestService_broadcastShape_LogsBroadcastError(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		userID    = domain.UserID("user-1")
	)

	shape := domain.DiagramShape{ID: "shape-1", Type: domain.DiagramShapeTypeBox}

	runBroadcastLogCases(t, "Broadcast shape upsert",
		func(ctx context.Context, svc *Service) error {
			svc.broadcastShape(ctx, userID, diagramID, domain.WebSocketMessageTypeShapeUpserted, shape)

			return nil
		},
		func(t *testing.T, ws *mocks.WebSocketManagerMock, log *zapctx.Logger) *Service {
			t.Helper()

			return &Service{
				wsManager: ws,
				log:       log,
				nowFunc:   func() time.Time { return testNow },
			}
		})
}
