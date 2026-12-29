package diagram

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"

	"klubok/internal/application/service/image"
	"klubok/internal/application/tracer"
	"klubok/internal/application/websocket"
	"klubok/internal/application/zapctx"
	"klubok/internal/db"
	"klubok/internal/db/sqlc"
	"klubok/internal/domain"
)

// previewDataURLPrefix — префикс data URL для preview, который подставляется в pv шейпа.
const previewDataURLPrefix = "data:image/jpeg;base64,"

// ErrImageLimitExceeded — превышен лимит Image-элементов в диаграмме.
var ErrImageLimitExceeded = errors.New("diagram image shapes limit exceeded")

// ErrImageNotInDiagram — изображение не принадлежит диаграмме.
var ErrImageNotInDiagram = errors.New("image not in diagram")

// ErrShapeNotInDiagram — шейп не принадлежит диаграмме.
var ErrShapeNotInDiagram = errors.New("shape not in diagram")

// Config задаёт ограничения диаграмм.
type Config struct {
	MaxImageShapes int
}

// BatchShapeChange — шейп в пакетном изменении. Для нового шейпа задаётся Key,
// к нему маппится назначенный сервисом ULID.
type BatchShapeChange struct {
	Key   string
	Shape domain.DiagramShape
}

// BatchConnectionChange — связь в пакетном изменении; From и To — key нового
// шейпа из этого же пакета или id существующего шейпа.
type BatchConnectionChange struct {
	From string
	To   string
}

// BatchChanges — атомарный набор изменений шейпов и связей диаграммы.
type BatchChanges struct {
	UpsertShapes      []BatchShapeChange
	DeleteShapeIDs    []domain.ShapeID
	UpsertConnections []BatchConnectionChange
	DeleteConnections []domain.DiagramConnection
}

// BatchResult — идентификаторы, назначенные новым шейпам в пакете (key -> id).
type BatchResult struct {
	ShapeIDs map[string]domain.ShapeID
}

type shConCom struct {
	shapes            []domain.DiagramShape
	connections       []domain.DiagramConnection
	shapeCommentStats []domain.DiagramShapeCommentStat
}

type Service struct {
	querier     Querier
	dbUseCase   DBUseCase
	wsManager   WebSocketManager
	blobCleaner BlobCleaner
	cfg         Config

	log zapctx.Logging

	idFunc  func() string
	nowFunc func() time.Time
}

func NewService(
	querier Querier,
	dbUseCase DBUseCase,
	wsManager WebSocketManager,
	blobCleaner BlobCleaner,
	cfg Config,
	log zapctx.Logging,
) *Service {
	return &Service{
		querier:     querier,
		dbUseCase:   dbUseCase,
		wsManager:   wsManager,
		blobCleaner: blobCleaner,
		cfg:         cfg,

		log: log.Named("diagram_service"),

		idFunc:  domain.NewID,
		nowFunc: time.Now,
	}
}

func (s *Service) Create(ctx context.Context, title string, userID domain.UserID) (domain.Diagram, error) {
	ctx, span := tracer.Start(ctx, "diagram.Create")
	defer span.End()

	id := s.idFunc()

	d, err := s.dbUseCase.DiagramCreate(ctx, id, title, sqlc.DiagramCollaboratorUpsertParams{
		ID:         s.idFunc(),
		DiagramID:  id,
		UserID:     userID.String(),
		Permission: domain.DiagramCollaboratorPermissionOwner,
	})
	if err != nil {
		return domain.Diagram{}, fmt.Errorf("create diagram: %w", err)
	}

	return diagramToDomain(d), nil
}

func (s *Service) List(ctx context.Context, userID domain.UserID) ([]domain.Diagram, error) {
	ctx, span := tracer.Start(ctx, "diagram.List")
	defer span.End()

	ds, err := s.querier.DiagramList(ctx, userID.String())
	if err != nil {
		return nil, fmt.Errorf("find diagrams: %w", err)
	}

	return diagramListRowsToDomains(ds), nil
}

func (s *Service) Delete(ctx context.Context, diagramID domain.DiagramID) error {
	ctx, span := tracer.Start(ctx, "diagram.Delete")
	defer span.End()

	blobs, err := s.dbUseCase.DiagramDeleteWithImages(ctx, diagramID.String())
	if err != nil {
		return fmt.Errorf("delete diagram: %w", err)
	}

	s.enqueueCleanup(ctx, blobs)

	return nil
}

func (s *Service) SetTitle(ctx context.Context, id domain.DiagramID, title string) error {
	ctx, span := tracer.Start(ctx, "diagram.SetTitle")
	defer span.End()

	err := s.querier.DiagramSetTitle(ctx, id.String(), title)
	if err != nil {
		return fmt.Errorf("set title diagram: %w", err)
	}

	return nil
}

func (s *Service) Info(ctx context.Context, diagramID domain.DiagramID) (domain.DiagramInfo, error) {
	ctx, span := tracer.Start(ctx, "diagram.Info")
	defer span.End()

	diagram, err := s.querier.DiagramGet(ctx, diagramID.String())
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.DiagramInfo{}, domain.ErrDiagramNotFound
		}

		return domain.DiagramInfo{}, fmt.Errorf("get diagram: %w", err)
	}

	// Embed не имеет пользователя: непрочитанные не считаются, общий счётчик сохраняется.
	scs, err := s.getShConCom(ctx, diagramID, nil)
	if err != nil {
		return domain.DiagramInfo{}, fmt.Errorf("get shapes, connections and comments: %w", err)
	}

	return domain.DiagramInfo{
		ID:                diagramID,
		Title:             diagram.Title,
		Permission:        domain.DiagramCollaboratorPermissionView,
		MaxImages:         s.cfg.MaxImageShapes,
		Shapes:            scs.shapes,
		Connections:       scs.connections,
		ShapeCommentStats: scs.shapeCommentStats,
	}, nil
}

func (s *Service) InfoByUser(ctx context.Context, diagramID domain.DiagramID, userID domain.UserID) (domain.DiagramInfo, error) {
	ctx, span := tracer.Start(ctx, "diagram.InfoByUser")
	defer span.End()

	diagram, err := s.querier.DiagramGetByUser(ctx, userID.String(), diagramID.String())
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.DiagramInfo{}, domain.ErrDiagramNotFound
		}

		return domain.DiagramInfo{}, fmt.Errorf("get diagram: %w", err)
	}

	scs, err := s.getShConCom(ctx, diagramID, &userID)
	if err != nil {
		return domain.DiagramInfo{}, fmt.Errorf("get shapes, connections and comments: %w", err)
	}

	return domain.DiagramInfo{
		ID:                diagramID,
		Title:             diagram.Title,
		Permission:        diagram.Permission,
		MaxImages:         s.cfg.MaxImageShapes,
		Shapes:            scs.shapes,
		Connections:       scs.connections,
		ShapeCommentStats: scs.shapeCommentStats,
	}, nil
}

func (s *Service) ShapeUpsert(ctx context.Context, userID domain.UserID, diagramID domain.DiagramID, shape domain.DiagramShape) error {
	ctx, span := tracer.Start(ctx, "diagram.ShapeUpsert")
	defer span.End()

	incomingImages := 0
	if shape.Type == domain.DiagramShapeTypeImage {
		incomingImages = 1
	}

	if err := s.checkImagesInDiagram(ctx, diagramID, shapeImageIDs([]domain.DiagramShape{shape})); err != nil {
		return err
	}

	if err := s.checkImageLimit(ctx, diagramID, []string{shape.ID.String()}, incomingImages); err != nil {
		return err
	}

	if err := s.querier.DiagramShapeUpsert(ctx, sqlc.DiagramShapeUpsertParams{
		ID:        shape.ID.String(),
		DiagramID: diagramID.String(),
		Data:      shape,
	}); err != nil {
		return fmt.Errorf("upsert diagram shape: %w", err)
	}

	broadcast := []domain.DiagramShape{shape}
	if err := s.enrichPreviews(ctx, diagramID, broadcast); err != nil {
		s.log.WarnWithContext(ctx, "Enrich shape preview",
			zap.String("diagramID", diagramID.String()),
			zap.Error(err),
		)
	}

	s.broadcastShape(ctx, userID, diagramID, broadcast[0])

	return nil
}

func (s *Service) ShapeBatchUpsert(
	ctx context.Context,
	userID domain.UserID,
	diagramID domain.DiagramID,
	shapes []domain.DiagramShape,
) error {
	ctx, span := tracer.Start(ctx, "diagram.ShapeBatchUpsert")
	defer span.End()

	if len(shapes) == 0 {
		return nil
	}

	incomingIDs := make([]string, 0, len(shapes))
	incomingImages := 0
	for _, shape := range shapes {
		incomingIDs = append(incomingIDs, shape.ID.String())
		if shape.Type == domain.DiagramShapeTypeImage {
			incomingImages++
		}
	}

	if err := s.checkImagesInDiagram(ctx, diagramID, shapeImageIDs(shapes)); err != nil {
		return err
	}

	if err := s.checkImageLimit(ctx, diagramID, incomingIDs, incomingImages); err != nil {
		return err
	}

	if err := s.dbUseCase.DiagramShapeBatchUpsert(ctx, diagramID.String(), shapes); err != nil {
		return fmt.Errorf("batch upsert shapes: %w", err)
	}

	if err := s.enrichPreviews(ctx, diagramID, shapes); err != nil {
		s.log.WarnWithContext(ctx, "Enrich shapes previews",
			zap.String("diagramID", diagramID.String()),
			zap.Error(err),
		)
	}

	// Broadcast each shape change
	for _, shape := range shapes {
		s.broadcastShape(ctx, userID, diagramID, shape)
	}

	return nil
}

func (s *Service) ShapeDelete(ctx context.Context, userID domain.UserID, diagramID domain.DiagramID, shapeID domain.ShapeID) error {
	ctx, span := tracer.Start(ctx, "diagram.ShapeDelete")
	defer span.End()

	blobs, err := s.dbUseCase.DiagramShapeDeleteWithImage(ctx, diagramID.String(), shapeID.String())
	if err != nil {
		return fmt.Errorf("delete diagram shape: %w", err)
	}

	s.enqueueCleanup(ctx, blobs)

	msg := websocket.Message{
		Type:      domain.WebSocketMessageTypeShapeDeleted,
		DiagramID: diagramID,
		Timestamp: s.nowFunc().Unix(),
		Data:      shapeID,
	}
	if err := s.wsManager.BroadcastToDiagram(diagramID, msg, &userID); err != nil {
		s.log.WarnWithContext(ctx, "Broadcast to diagram",
			zap.String("diagramID", diagramID.String()),
			zap.String("userID", userID.String()),
			zap.Error(err),
		)
	}

	return nil
}

func (s *Service) ConnectionUpsert(ctx context.Context, userID domain.UserID, diagramID domain.DiagramID, connection domain.DiagramConnection) error {
	ctx, span := tracer.Start(ctx, "diagram.ConnectionUpsert")
	defer span.End()

	if err := s.checkShapesInDiagram(ctx, diagramID, connectionShapeIDs([]domain.DiagramConnection{connection})); err != nil {
		return err
	}

	if err := s.querier.DiagramConnectionUpsert(ctx, sqlc.DiagramConnectionUpsertParams{
		DiagramID:   diagramID.String(),
		FromShapeID: connection.FromShapeID.String(),
		ToShapeID:   connection.ToShapeID.String(),
	}); err != nil {
		return fmt.Errorf("upsert diagram connection: %w", err)
	}

	msg := websocket.Message{
		Type:      domain.WebSocketMessageTypeConnectionUpserted,
		DiagramID: diagramID,
		Timestamp: s.nowFunc().Unix(),
		Data:      connection,
	}
	if err := s.wsManager.BroadcastToDiagram(diagramID, msg, &userID); err != nil {
		s.log.WarnWithContext(ctx, "Broadcast to diagram",
			zap.String("diagramID", diagramID.String()),
			zap.String("userID", userID.String()),
			zap.Error(err),
		)
	}

	return nil
}

func (s *Service) ConnectionBatchUpsert(
	ctx context.Context,
	userID domain.UserID,
	diagramID domain.DiagramID,
	connections []domain.DiagramConnection,
) error {
	ctx, span := tracer.Start(ctx, "diagram.ConnectionBatchUpsert")
	defer span.End()

	if len(connections) == 0 {
		return nil
	}

	if err := s.checkShapesInDiagram(ctx, diagramID, connectionShapeIDs(connections)); err != nil {
		return err
	}

	if err := s.dbUseCase.DiagramConnectionBatchUpsert(ctx, diagramID.String(), connections); err != nil {
		return fmt.Errorf("batch upsert connections: %w", err)
	}

	// Broadcast each connection change
	for _, conn := range connections {
		msg := websocket.Message{
			Type:      domain.WebSocketMessageTypeConnectionUpserted,
			DiagramID: diagramID,
			Timestamp: s.nowFunc().Unix(),
			Data:      conn,
		}
		if err := s.wsManager.BroadcastToDiagram(diagramID, msg, &userID); err != nil {
			s.log.WarnWithContext(ctx, "Broadcast connection upsert",
				zap.String("diagramID", diagramID.String()),
				zap.String("userID", userID.String()),
				zap.Error(err),
			)
		}
	}

	return nil
}

func (s *Service) ConnectionDelete(ctx context.Context, userID domain.UserID, diagramID domain.DiagramID, connection domain.DiagramConnection) error {
	ctx, span := tracer.Start(ctx, "diagram.ConnectionDelete")
	defer span.End()

	if err := s.querier.DiagramConnectionDelete(ctx, sqlc.DiagramConnectionDeleteParams{
		DiagramID:   diagramID.String(),
		FromShapeID: connection.FromShapeID.String(),
		ToShapeID:   connection.ToShapeID.String(),
	}); err != nil {
		return fmt.Errorf("delete diagram connection: %w", err)
	}

	msg := websocket.Message{
		Type:      domain.WebSocketMessageTypeConnectionDeleted,
		DiagramID: diagramID,
		Timestamp: s.nowFunc().Unix(),
		Data:      connection,
	}
	if err := s.wsManager.BroadcastToDiagram(diagramID, msg, &userID); err != nil {
		s.log.WarnWithContext(ctx, "Broadcast to diagram",
			zap.String("diagramID", diagramID.String()),
			zap.String("userID", userID.String()),
			zap.Error(err),
		)
	}

	return nil
}

func (s *Service) CommentCreate(ctx context.Context, userID domain.UserID, comment domain.DiagramComment) (domain.DiagramComment, error) {
	ctx, span := tracer.Start(ctx, "diagram.CommentCreate")
	defer span.End()

	if err := s.checkShapesInDiagram(ctx, comment.DiagramID, []string{comment.DiagramShapeID.String()}); err != nil {
		return domain.DiagramComment{}, err
	}

	res, err := s.querier.DiagramCommentCreate(ctx, sqlc.DiagramCommentCreateParams{
		ID:             s.idFunc(),
		DiagramID:      comment.DiagramID.String(),
		DiagramShapeID: comment.DiagramShapeID.String(),
		UserID:         comment.UserID.String(),
		Text:           comment.Text,
	})
	if err != nil {
		return domain.DiagramComment{}, fmt.Errorf("create diagram comment: %w", err)
	}

	msg := websocket.Message{
		Type:      domain.WebSocketMessageTypeCommentAdded,
		DiagramID: comment.DiagramID,
		Timestamp: s.nowFunc().Unix(),
		Data:      comment.DiagramShapeID,
	}
	if err := s.wsManager.BroadcastToDiagram(comment.DiagramID, msg, &userID); err != nil {
		s.log.WarnWithContext(ctx, "Broadcast to diagram",
			zap.String("diagramID", comment.DiagramID.String()),
			zap.String("userID", userID.String()),
			zap.Error(err),
		)
	}

	return commentToDomain(res), nil
}

func (s *Service) CommentList(
	ctx context.Context,
	userID domain.UserID,
	diagramID domain.DiagramID,
	diagramShapeID domain.ShapeID,
) ([]domain.DiagramComment, error) {
	ctx, span := tracer.Start(ctx, "diagram.CommentList")
	defer span.End()

	res, err := s.querier.DiagramCommentList(ctx, sqlc.DiagramCommentListParams{
		DiagramID:      diagramID.String(),
		DiagramShapeID: diagramShapeID.String(),
		UserID:         userID.String(),
	})
	if err != nil {
		return nil, fmt.Errorf("get diagram comments: %w", err)
	}

	return commentListRowsToDomains(res), nil
}

// CommentMarkRead фиксирует прочтение треда по времени создания lastCommentID.
// Операция идемпотентна: чужой или устаревший комментарий не сдвигает отметку назад.
func (s *Service) CommentMarkRead(
	ctx context.Context,
	userID domain.UserID,
	diagramID domain.DiagramID,
	diagramShapeID domain.ShapeID,
	lastCommentID domain.CommentID,
) error {
	ctx, span := tracer.Start(ctx, "diagram.CommentMarkRead")
	defer span.End()

	if err := s.querier.DiagramCommentReadUpsert(ctx, sqlc.DiagramCommentReadUpsertParams{
		ID:             lastCommentID.String(),
		DiagramID:      diagramID.String(),
		DiagramShapeID: diagramShapeID.String(),
		UserID:         userID.String(),
	}); err != nil {
		return fmt.Errorf("mark diagram comment read: %w", err)
	}

	return nil
}

func (s *Service) CollaboratorUpsert(ctx context.Context, collaborator domain.DiagramCollaborator) (domain.DiagramCollaborator, error) {
	ctx, span := tracer.Start(ctx, "diagram.CollaboratorUpsert")
	defer span.End()

	res, err := s.querier.DiagramCollaboratorUpsert(ctx, sqlc.DiagramCollaboratorUpsertParams{
		ID:         s.idFunc(),
		DiagramID:  collaborator.DiagramID.String(),
		UserID:     collaborator.UserID.String(),
		Permission: collaborator.Permission,
	})
	if err != nil {
		return domain.DiagramCollaborator{}, fmt.Errorf("upsert diagram collaborator: %w", err)
	}

	return collaboratorToDomain(res), nil
}

func (s *Service) CollaboratorList(ctx context.Context, diagramID domain.DiagramID) ([]domain.DiagramCollaborator, error) {
	ctx, span := tracer.Start(ctx, "diagram.CollaboratorList")
	defer span.End()

	res, err := s.querier.DiagramCollaboratorList(ctx, diagramID.String())
	if err != nil {
		return nil, fmt.Errorf("get diagram collaborators: %w", err)
	}

	return collaboratorListRowsToDomains(res), nil
}

func (s *Service) CollaboratorDelete(ctx context.Context, diagramID domain.DiagramID, collaboratorID domain.CollaboratorID) error {
	ctx, span := tracer.Start(ctx, "diagram.CollaboratorDelete")
	defer span.End()

	err := s.querier.DiagramCollaboratorDelete(ctx, diagramID.String(), collaboratorID.String())
	if err != nil {
		return fmt.Errorf("delete diagram collaborator: %w", err)
	}

	return nil
}

func (s *Service) OnlineUsers(_ context.Context, diagramID domain.DiagramID) []domain.WebSocketUser {
	return s.wsManager.GetDiagramUsers(diagramID)
}

func (s *Service) Clone(ctx context.Context, diagramID domain.DiagramID, userID domain.UserID) (domain.Diagram, error) {
	ctx, span := tracer.Start(ctx, "diagram.Clone")
	defer span.End()

	src, err := s.InfoByUser(ctx, diagramID, userID)
	if err != nil {
		return domain.Diagram{}, fmt.Errorf("get source diagram info: %w", err)
	}

	dbComments, err := s.querier.DiagramCommentFlatList(ctx, diagramID.String())
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return domain.Diagram{}, fmt.Errorf("get diagram comments: %w", err)
	}

	dbCollaborators, err := s.querier.DiagramCollaboratorFlatList(ctx, diagramID.String())
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return domain.Diagram{}, fmt.Errorf("get diagram collaborators: %w", err)
	}

	dbImages, err := s.querier.ImageListByDiagram(ctx, diagramID.String())
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return domain.Diagram{}, fmt.Errorf("get diagram images: %w", err)
	}

	shapeIDMap := make(map[domain.ShapeID]string, len(src.Shapes))
	newShapes := make([]db.DiagramShapeClone, 0, len(src.Shapes))
	for _, shape := range src.Shapes {
		newID := s.idFunc()
		shapeIDMap[shape.ID] = newID
		newShapes = append(newShapes, db.DiagramShapeClone{
			ID: newID,
			Data: domain.DiagramShape{
				ID:        domain.ShapeID(newID),
				Type:      shape.Type,
				Left:      shape.Left,
				Top:       shape.Top,
				Width:     shape.Width,
				Height:    shape.Height,
				ScaleX:    shape.ScaleX,
				ScaleY:    shape.ScaleY,
				Fill:      shape.Fill,
				Stroke:    shape.Stroke,
				Text:      shape.Text,
				TextAlign: shape.TextAlign,
				Order:     shape.Order,
				Img:       shape.Img,
			},
		})
	}

	newConnections := make([]db.DiagramConnectionClone, 0, len(src.Connections))
	for _, conn := range src.Connections {
		newConnections = append(newConnections, db.DiagramConnectionClone{
			FromShapeID: shapeIDMap[conn.FromShapeID],
			ToShapeID:   shapeIDMap[conn.ToShapeID],
		})
	}

	newComments := make([]db.DiagramCommentClone, 0, len(dbComments))
	for _, c := range dbComments {
		newComments = append(newComments, db.DiagramCommentClone{
			ID:             s.idFunc(),
			DiagramShapeID: shapeIDMap[domain.ShapeID(c.DiagramShapeID)],
			UserID:         c.UserID,
			Text:           c.Text,
		})
	}

	newCollaborators := s.cloneCollaborators(dbCollaborators, userID)

	newDiagramID := s.idFunc()
	newTitle := src.Title + " (copy)"

	result, err := s.dbUseCase.DiagramClone(ctx, db.DiagramCloneParams{
		NewDiagramID:  newDiagramID,
		NewTitle:      newTitle,
		OwnerUserID:   userID.String(),
		Shapes:        newShapes,
		Connections:   newConnections,
		Comments:      newComments,
		Collaborators: newCollaborators,
		Images:        cloneImageParams(dbImages),
	})
	if err != nil {
		return domain.Diagram{}, fmt.Errorf("clone diagram: %w", err)
	}

	return diagramToDomain(result), nil
}

func (s *Service) Import(ctx context.Context, userID domain.UserID, diagramInfo domain.DiagramInfo) (domain.Diagram, error) {
	ctx, span := tracer.Start(ctx, "diagram.Import")
	defer span.End()

	shapeIDMap := make(map[domain.ShapeID]string, len(diagramInfo.Shapes))
	newShapes := make([]db.DiagramShapeClone, 0, len(diagramInfo.Shapes))
	for _, shape := range diagramInfo.Shapes {
		// Изображения при JSON-импорте не переносятся: их файлы и строки images
		// остаются в исходной диаграмме, поэтому Image-шейпы отбрасываются.
		if shape.Type == domain.DiagramShapeTypeImage {
			continue
		}

		newID := s.idFunc()
		shapeIDMap[shape.ID] = newID
		newShapes = append(newShapes, db.DiagramShapeClone{
			ID: newID,
			Data: domain.DiagramShape{
				ID:        domain.ShapeID(newID),
				Type:      shape.Type,
				Left:      shape.Left,
				Top:       shape.Top,
				Width:     shape.Width,
				Height:    shape.Height,
				ScaleX:    shape.ScaleX,
				ScaleY:    shape.ScaleY,
				Fill:      shape.Fill,
				Stroke:    shape.Stroke,
				Text:      shape.Text,
				TextAlign: shape.TextAlign,
				Order:     shape.Order,
			},
		})
	}

	newConnections := make([]db.DiagramConnectionClone, 0, len(diagramInfo.Connections))
	for _, conn := range diagramInfo.Connections {
		fromID, ok := shapeIDMap[conn.FromShapeID]
		if !ok {
			continue
		}

		toID, ok := shapeIDMap[conn.ToShapeID]
		if !ok {
			continue
		}

		newConnections = append(newConnections, db.DiagramConnectionClone{
			FromShapeID: fromID,
			ToShapeID:   toID,
		})
	}

	newDiagramID := s.idFunc()
	newTitle := fmt.Sprintf("%s (imported %s)",
		diagramInfo.Title,
		s.nowFunc().Format("2006-01-02 15:04"),
	)

	result, err := s.dbUseCase.DiagramClone(ctx, db.DiagramCloneParams{
		NewDiagramID: newDiagramID,
		NewTitle:     newTitle,
		OwnerUserID:  userID.String(),
		Shapes:       newShapes,
		Connections:  newConnections,
	})
	if err != nil {
		return domain.Diagram{}, fmt.Errorf("clone diagram: %w", err)
	}

	return diagramToDomain(result), nil
}

// ApplyChanges атомарно применяет пакетные изменения шейпов и связей.
// WebSocket-события рассылаются только после успешного коммита.
//
//nolint:gocognit,gocyclo,cyclop // линейный сценарий валидации и применения пакетных изменений
func (s *Service) ApplyChanges(
	ctx context.Context,
	userID domain.UserID,
	diagramID domain.DiagramID,
	changes BatchChanges,
) (BatchResult, error) {
	ctx, span := tracer.Start(ctx, "diagram.ApplyChanges")
	defer span.End()

	if len(changes.UpsertShapes) == 0 &&
		len(changes.DeleteShapeIDs) == 0 &&
		len(changes.UpsertConnections) == 0 &&
		len(changes.DeleteConnections) == 0 {
		return BatchResult{ShapeIDs: map[string]domain.ShapeID{}}, nil
	}

	resolvedShapes, shapeIDsByKey, err := s.resolveBatchShapes(changes.UpsertShapes)
	if err != nil {
		return BatchResult{}, err
	}

	deleteShapeSet := make(map[domain.ShapeID]struct{}, len(changes.DeleteShapeIDs))
	for _, shapeID := range changes.DeleteShapeIDs {
		deleteShapeSet[shapeID] = struct{}{}
	}
	for _, shape := range resolvedShapes {
		if _, ok := deleteShapeSet[shape.ID]; ok {
			return BatchResult{}, fmt.Errorf("%w: shape %s is both upserted and deleted",
				domain.ErrInvalidShape, shape.ID)
		}
	}

	resolvedConnections, err := s.resolveBatchConnections(
		ctx,
		diagramID,
		changes.UpsertConnections,
		resolvedShapes,
		shapeIDsByKey,
		deleteShapeSet,
	)
	if err != nil {
		return BatchResult{}, err
	}

	incomingIDs := make([]string, 0, len(resolvedShapes)+len(changes.DeleteShapeIDs))
	incomingImages := 0
	for _, shape := range resolvedShapes {
		incomingIDs = append(incomingIDs, shape.ID.String())
		if shape.Type == domain.DiagramShapeTypeImage {
			incomingImages++
		}
	}
	for _, shapeID := range changes.DeleteShapeIDs {
		incomingIDs = append(incomingIDs, shapeID.String())
	}

	if err := s.checkImagesInDiagram(ctx, diagramID, shapeImageIDs(resolvedShapes)); err != nil {
		return BatchResult{}, err
	}

	if err := s.checkImageLimit(ctx, diagramID, uniqueStrings(incomingIDs...), incomingImages); err != nil {
		return BatchResult{}, err
	}

	deleteShapeIDs := make([]string, 0, len(changes.DeleteShapeIDs))
	for _, shapeID := range changes.DeleteShapeIDs {
		deleteShapeIDs = append(deleteShapeIDs, shapeID.String())
	}

	dbResult, err := s.dbUseCase.DiagramBatchApply(ctx, db.DiagramBatchApplyParams{
		DiagramID:         diagramID.String(),
		UpsertShapes:      resolvedShapes,
		DeleteShapeIDs:    deleteShapeIDs,
		UpsertConnections: resolvedConnections,
		DeleteConnections: changes.DeleteConnections,
	})
	if err != nil {
		return BatchResult{}, fmt.Errorf("apply diagram changes: %w", err)
	}

	s.enqueueCleanup(ctx, dbResult.ImageBlobs)

	if err := s.enrichPreviews(ctx, diagramID, resolvedShapes); err != nil {
		s.log.WarnWithContext(ctx, "Enrich shapes previews",
			zap.String("diagramID", diagramID.String()),
			zap.Error(err),
		)
	}

	for _, shape := range resolvedShapes {
		s.broadcastShape(ctx, userID, diagramID, shape)
	}
	for _, shapeID := range changes.DeleteShapeIDs {
		s.broadcastShapeDeleted(ctx, userID, diagramID, shapeID)
	}
	for _, conn := range dbResult.DeletedConnections {
		s.broadcastConnection(ctx, userID, diagramID, domain.WebSocketMessageTypeConnectionDeleted, conn)
	}
	for _, conn := range resolvedConnections {
		s.broadcastConnection(ctx, userID, diagramID, domain.WebSocketMessageTypeConnectionUpserted, conn)
	}

	return BatchResult{ShapeIDs: shapeIDsByKey}, nil
}

// ShapeDeleteWithConnections удаляет шейп вместе с инцидентными связями.
// WebSocket-события рассылаются только после успешного коммита.
func (s *Service) ShapeDeleteWithConnections(
	ctx context.Context,
	userID domain.UserID,
	diagramID domain.DiagramID,
	shapeID domain.ShapeID,
) error {
	ctx, span := tracer.Start(ctx, "diagram.ShapeDeleteWithConnections")
	defer span.End()

	result, err := s.dbUseCase.DiagramBatchApply(ctx, db.DiagramBatchApplyParams{
		DiagramID:      diagramID.String(),
		DeleteShapeIDs: []string{shapeID.String()},
	})
	if err != nil {
		return fmt.Errorf("delete diagram shape: %w", err)
	}

	s.enqueueCleanup(ctx, result.ImageBlobs)

	s.broadcastShapeDeleted(ctx, userID, diagramID, shapeID)
	for _, conn := range result.DeletedConnections {
		s.broadcastConnection(ctx, userID, diagramID, domain.WebSocketMessageTypeConnectionDeleted, conn)
	}

	return nil
}

// broadcastShape рассылает элемент подписчикам диаграммы (кроме автора).
// Данные уходят в wire-формате DiagramShape из openapi.
func (s *Service) broadcastShape(
	ctx context.Context,
	userID domain.UserID,
	diagramID domain.DiagramID,
	shape domain.DiagramShape,
) {
	wire, err := shape.Wire()
	if err != nil {
		s.log.WarnWithContext(ctx, "Convert shape to wire format",
			zap.String("diagramID", diagramID.String()),
			zap.String("shapeID", shape.ID.String()),
			zap.Error(err),
		)
		return
	}

	msg := websocket.Message{
		Type:      domain.WebSocketMessageTypeShapeUpserted,
		DiagramID: diagramID,
		Timestamp: s.nowFunc().Unix(),
		Data:      wire,
	}
	if err := s.wsManager.BroadcastToDiagram(diagramID, msg, &userID); err != nil {
		s.log.WarnWithContext(ctx, "Broadcast shape upsert",
			zap.String("diagramID", diagramID.String()),
			zap.String("userID", userID.String()),
			zap.Error(err),
		)
	}
}

func (s *Service) broadcastShapeDeleted(
	ctx context.Context,
	userID domain.UserID,
	diagramID domain.DiagramID,
	shapeID domain.ShapeID,
) {
	msg := websocket.Message{
		Type:      domain.WebSocketMessageTypeShapeDeleted,
		DiagramID: diagramID,
		Timestamp: s.nowFunc().Unix(),
		Data:      shapeID,
	}
	if err := s.wsManager.BroadcastToDiagram(diagramID, msg, &userID); err != nil {
		s.log.WarnWithContext(ctx, "Broadcast to diagram",
			zap.String("diagramID", diagramID.String()),
			zap.String("userID", userID.String()),
			zap.Error(err),
		)
	}
}

func (s *Service) broadcastConnection(
	ctx context.Context,
	userID domain.UserID,
	diagramID domain.DiagramID,
	msgType domain.WebSocketMessageType,
	connection domain.DiagramConnection,
) {
	msg := websocket.Message{
		Type:      msgType,
		DiagramID: diagramID,
		Timestamp: s.nowFunc().Unix(),
		Data:      connection,
	}
	if err := s.wsManager.BroadcastToDiagram(diagramID, msg, &userID); err != nil {
		s.log.WarnWithContext(ctx, "Broadcast to diagram",
			zap.String("diagramID", diagramID.String()),
			zap.String("userID", userID.String()),
			zap.Error(err),
		)
	}
}

// enqueueCleanup ставит в очиститель файлы, освободившиеся после коммита транзакции.
func (s *Service) enqueueCleanup(ctx context.Context, blobs []db.ImageBlob) {
	if len(blobs) == 0 {
		return
	}

	cleanup := make([]image.Blob, 0, len(blobs))
	for _, blob := range blobs {
		cleanup = append(cleanup, image.Blob{Hash: blob.Hash, Mime: blob.Mime})
	}

	s.blobCleaner.EnqueueCleanup(ctx, cleanup)
}

// checkImageLimit проверяет, что после применения апсертов количество Image-шейпов
// в диаграмме не превысит лимит: считаем существующие Image-шейпы, исключая
// заменяемые incoming-шейпы, и прибавляем число входящих Image-шейпов.
func (s *Service) checkImageLimit(ctx context.Context, diagramID domain.DiagramID, incomingIDs []string, incomingImages int) error {
	if incomingImages == 0 {
		return nil
	}

	existing, err := s.querier.DiagramShapeImageCountExcluding(ctx, diagramID.String(), incomingIDs)
	if err != nil {
		return fmt.Errorf("count image shapes: %w", err)
	}

	if int(existing)+incomingImages > s.cfg.MaxImageShapes {
		return ErrImageLimitExceeded
	}

	return nil
}

// cloneCollaborators копирует участников исходной диаграммы, кроме владельца и самого клонирующего.
func (s *Service) cloneCollaborators(
	rows []sqlc.DiagramCollaborator,
	userID domain.UserID,
) []db.DiagramCollaboratorClone {
	collaborators := make([]db.DiagramCollaboratorClone, 0, len(rows))
	for _, row := range rows {
		if row.Permission == domain.DiagramCollaboratorPermissionOwner {
			continue
		}
		if row.UserID == userID.String() {
			continue
		}

		collaborators = append(collaborators, db.DiagramCollaboratorClone{
			ID:         s.idFunc(),
			UserID:     row.UserID,
			Permission: row.Permission,
		})
	}

	return collaborators
}

// enrichPreviews подставляет pv из preview этой же диаграммы в шейпы, ссылающиеся на её images.
func (s *Service) enrichPreviews(ctx context.Context, diagramID domain.DiagramID, shapes []domain.DiagramShape) error {
	hasImage := false
	for _, shape := range shapes {
		if shape.Img != "" {
			hasImage = true

			break
		}
	}

	if !hasImage {
		return nil
	}

	rows, err := s.querier.ImagePreviewListByDiagram(ctx, diagramID.String())
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("get diagram image previews: %w", err)
	}

	previews := make(map[string]string, len(rows))
	for _, row := range rows {
		previews[row.ID] = previewDataURLPrefix + base64.StdEncoding.EncodeToString(row.Preview)
	}

	for i, shape := range shapes {
		if pv, ok := previews[shape.Img]; ok {
			shapes[i].Pv = pv
		}
	}

	return nil
}

func (s *Service) getShConCom(ctx context.Context, diagramID domain.DiagramID, userID *domain.UserID) (shConCom, error) {
	dbShapes, err := s.querier.DiagramShapeList(ctx, diagramID.String())
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return shConCom{}, fmt.Errorf("get diagram shapes: %w", err)
	}
	shapes := make([]domain.DiagramShape, 0, len(dbShapes))
	for _, dbShape := range dbShapes {
		shapes = append(shapes, dbShape.Data)
	}

	if err := s.enrichPreviews(ctx, diagramID, shapes); err != nil {
		return shConCom{}, err
	}

	dbConnections, err := s.querier.DiagramConnectionList(ctx, diagramID.String())
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return shConCom{}, fmt.Errorf("get diagram connections: %w", err)
	}
	connections := make([]domain.DiagramConnection, 0, len(dbConnections))
	for _, dbConnection := range dbConnections {
		connections = append(connections, domain.DiagramConnection{
			FromShapeID: domain.ShapeID(dbConnection.FromShapeID),
			ToShapeID:   domain.ShapeID(dbConnection.ToShapeID),
		})
	}

	var commentUserID *string
	if userID != nil {
		id := userID.String()
		commentUserID = &id
	}

	shapeCommentStats, err := s.querier.DiagramCommentStats(ctx, diagramID.String(), commentUserID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return shConCom{}, fmt.Errorf("get diagram comment shapes: %w", err)
	}

	return shConCom{
		shapes:            shapes,
		connections:       connections,
		shapeCommentStats: commentStatRowsToDomains(shapeCommentStats),
	}, nil
}

// checkImagesInDiagram проверяет, что все указанные изображения принадлежат диаграмме.
func (s *Service) checkImagesInDiagram(ctx context.Context, diagramID domain.DiagramID, imageIDs []string) error {
	if len(imageIDs) == 0 {
		return nil
	}

	count, err := s.querier.ImageCountInDiagram(ctx, diagramID.String(), imageIDs)
	if err != nil {
		return fmt.Errorf("count images in diagram: %w", err)
	}

	if int(count) < len(imageIDs) {
		return ErrImageNotInDiagram
	}

	return nil
}

// checkShapesInDiagram проверяет, что все указанные шейпы принадлежат диаграмме.
func (s *Service) checkShapesInDiagram(ctx context.Context, diagramID domain.DiagramID, shapeIDs []string) error {
	if len(shapeIDs) == 0 {
		return nil
	}

	count, err := s.querier.DiagramShapeCountInDiagram(ctx, diagramID.String(), shapeIDs)
	if err != nil {
		return fmt.Errorf("count shapes in diagram: %w", err)
	}

	if int(count) < len(shapeIDs) {
		return ErrShapeNotInDiagram
	}

	return nil
}

func (s *Service) resolveBatchShapes(items []BatchShapeChange) ([]domain.DiagramShape, map[string]domain.ShapeID, error) {
	shapes := make([]domain.DiagramShape, 0, len(items))
	shapeIDsByKey := make(map[string]domain.ShapeID, len(items))
	seenShapeIDs := make(map[domain.ShapeID]struct{}, len(items))

	for _, item := range items {
		if item.Key != "" {
			if _, ok := shapeIDsByKey[item.Key]; ok {
				return nil, nil, fmt.Errorf("%w: duplicate shape key %q", domain.ErrInvalidShape, item.Key)
			}
		}

		shape := item.Shape
		if shape.ID == "" {
			shape.ID = domain.ShapeID(s.idFunc())
		} else if _, ok := seenShapeIDs[shape.ID]; ok {
			return nil, nil, fmt.Errorf("%w: duplicate shape id %q", domain.ErrInvalidShape, shape.ID)
		}

		seenShapeIDs[shape.ID] = struct{}{}

		if err := shape.Validate(); err != nil {
			return nil, nil, fmt.Errorf("validate shape %s: %w", shape.ID, err)
		}

		if item.Key != "" {
			shapeIDsByKey[item.Key] = shape.ID
		}

		shapes = append(shapes, shape)
	}

	return shapes, shapeIDsByKey, nil
}

func (s *Service) resolveBatchConnections(
	ctx context.Context,
	diagramID domain.DiagramID,
	items []BatchConnectionChange,
	resolvedShapes []domain.DiagramShape,
	shapeIDsByKey map[string]domain.ShapeID,
	deleteShapeSet map[domain.ShapeID]struct{},
) ([]domain.DiagramConnection, error) {
	shapesByID := make(map[domain.ShapeID]struct{}, len(resolvedShapes))
	for _, shape := range resolvedShapes {
		shapesByID[shape.ID] = struct{}{}
	}

	const refsPerConnection = 2

	connections := make([]domain.DiagramConnection, 0, len(items))
	refsToCheck := make([]string, 0, len(items)*refsPerConnection)

	for _, item := range items {
		from := resolveBatchShapeRef(item.From, shapeIDsByKey)
		to := resolveBatchShapeRef(item.To, shapeIDsByKey)

		if _, deleted := deleteShapeSet[from]; deleted {
			return nil, fmt.Errorf("%w: shape %s is deleted in the same batch", ErrShapeNotInDiagram, from)
		}
		if _, deleted := deleteShapeSet[to]; deleted {
			return nil, fmt.Errorf("%w: shape %s is deleted in the same batch", ErrShapeNotInDiagram, to)
		}

		if _, ok := shapesByID[from]; !ok {
			refsToCheck = append(refsToCheck, from.String())
		}
		if _, ok := shapesByID[to]; !ok {
			refsToCheck = append(refsToCheck, to.String())
		}

		connections = append(connections, domain.DiagramConnection{
			FromShapeID: from,
			ToShapeID:   to,
		})
	}

	if err := s.checkShapesInDiagram(ctx, diagramID, uniqueStrings(refsToCheck...)); err != nil {
		return nil, err
	}

	return connections, nil
}

// cloneImageParams описывает строки images, которые клон копирует с новыми id.
func cloneImageParams(rows []sqlc.Image) []db.ImageClone {
	images := make([]db.ImageClone, 0, len(rows))
	for _, row := range rows {
		images = append(images, db.ImageClone{
			ID:           row.ID,
			BlobHash:     row.BlobHash,
			Preview:      row.Preview,
			OriginalName: row.OriginalName,
			Mime:         row.Mime,
		})
	}

	return images
}

// shapeImageIDs собирает уникальные IMG входящих Image-шейпов.
func shapeImageIDs(shapes []domain.DiagramShape) []string {
	ids := make([]string, 0, len(shapes))
	for _, shape := range shapes {
		if shape.Type == domain.DiagramShapeTypeImage && shape.Img != "" {
			ids = append(ids, shape.Img)
		}
	}

	return uniqueStrings(ids...)
}

// connectionShapeIDs собирает уникальные ID шейпов, на которые ссылаются связи.
func connectionShapeIDs(connections []domain.DiagramConnection) []string {
	ids := make([]string, 0, len(connections))
	for _, connection := range connections {
		ids = append(ids, connection.FromShapeID.String(), connection.ToShapeID.String())
	}

	return uniqueStrings(ids...)
}

func uniqueStrings(values ...string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))

	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}

		seen[value] = struct{}{}
		out = append(out, value)
	}

	return out
}

func resolveBatchShapeRef(ref string, shapeIDsByKey map[string]domain.ShapeID) domain.ShapeID {
	if id, ok := shapeIDsByKey[ref]; ok {
		return id
	}

	return domain.ShapeID(ref)
}
