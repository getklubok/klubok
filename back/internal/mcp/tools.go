package mcp

import (
	"context"
	"fmt"

	"github.com/microcosm-cc/bluemonday"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/zap"

	"klubok/internal/application/service/diagram"
	"klubok/internal/application/service/permission"
	"klubok/internal/domain"
)

// DiagramService — операции сервиса диаграмм, используемые MCP-инструментами.
type DiagramService interface {
	Create(ctx context.Context, title string, userID domain.UserID) (domain.Diagram, error)
	List(ctx context.Context, userID domain.UserID) ([]domain.Diagram, error)
	SetTitle(ctx context.Context, id domain.DiagramID, title string) error
	InfoByUser(ctx context.Context, diagramID domain.DiagramID, userID domain.UserID) (domain.DiagramInfo, error)
	Import(ctx context.Context, userID domain.UserID, diagramInfo domain.DiagramInfo) (domain.Diagram, error)

	ShapeUpsert(ctx context.Context, userID domain.UserID, diagramID domain.DiagramID, shape domain.DiagramShape) error
	ShapeDeleteWithConnections(
		ctx context.Context,
		userID domain.UserID,
		diagramID domain.DiagramID,
		shapeID domain.ShapeID,
	) error

	ConnectionUpsert(
		ctx context.Context,
		userID domain.UserID,
		diagramID domain.DiagramID,
		connection domain.DiagramConnection,
	) error
	ConnectionDelete(
		ctx context.Context,
		userID domain.UserID,
		diagramID domain.DiagramID,
		connection domain.DiagramConnection,
	) error

	CommentCreate(
		ctx context.Context,
		userID domain.UserID,
		comment domain.DiagramComment,
	) (domain.DiagramComment, error)
	CommentList(
		ctx context.Context,
		userID domain.UserID,
		diagramID domain.DiagramID,
		diagramShapeID domain.ShapeID,
	) ([]domain.DiagramComment, error)

	ApplyChanges(
		ctx context.Context,
		userID domain.UserID,
		diagramID domain.DiagramID,
		changes diagram.BatchChanges,
	) (diagram.BatchResult, error)
}

var _ DiagramService = (*diagram.Service)(nil)

// PermissionService — проверки прав пользователя на диаграмму.
type PermissionService interface {
	RequireView(ctx context.Context, diagramID domain.DiagramID, userID domain.UserID) error
	RequireEdit(ctx context.Context, diagramID domain.DiagramID, userID domain.UserID) error
}

var _ PermissionService = (*permission.Service)(nil)

// Deps — зависимости набора MCP-инструментов.
type Deps struct {
	Diagrams    DiagramService
	Permissions PermissionService
	Sanitizer   domain.TextSanitizer
	Logger      *zap.Logger
}

// Tools регистрирует инструменты диаграмм в MCP-сервере.
type Tools struct {
	diagrams    DiagramService
	permissions PermissionService
	sanitizer   domain.TextSanitizer
	log         *zap.Logger
}

// NewTools создаёт набор MCP-инструментов.
func NewTools(deps Deps) *Tools {
	logger := deps.Logger
	if logger == nil {
		logger = zap.NewNop()
	}

	sanitizer := deps.Sanitizer
	if sanitizer == nil {
		sanitizer = bluemonday.UGCPolicy()
	}

	return &Tools{
		diagrams:    deps.Diagrams,
		permissions: deps.Permissions,
		sanitizer:   sanitizer,
		log:         logger,
	}
}

// Register добавляет все инструменты диаграмм в server.
func (t *Tools) Register(server *sdkmcp.Server) {
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        toolCreateDiagram,
		Description: "Создать новую диаграмму с указанным заголовком",
	}, t.createDiagram)
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        toolListDiagrams,
		Description: "Получить список доступных пользователю диаграмм",
	}, t.listDiagrams)
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        toolGetDiagram,
		Description: "Получить диаграмму: шейпы, связи и статистику комментариев",
	}, t.getDiagram)
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        toolUpdateDiagramTitle,
		Description: "Изменить заголовок диаграммы",
	}, t.updateDiagramTitle)
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        toolCreateShape,
		Description: "Создать шейп на диаграмме",
	}, t.createShape)
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        toolUpdateShape,
		Description: "Частично изменить шейп на диаграмме по идентификатору",
	}, t.updateShape)
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        toolDeleteShape,
		Description: "Удалить шейп и все его связи",
	}, t.deleteShape)
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        toolCreateConnection,
		Description: "Создать направленную связь между шейпами диаграммы",
	}, t.createConnection)
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        toolDeleteConnection,
		Description: "Удалить направленную связь между шейпами диаграммы",
	}, t.deleteConnection)
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        toolApplyChanges,
		Description: "Атомарно применить пакет изменений шейпов и связей диаграммы",
	}, t.applyDiagramChanges)
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        toolImportDiagram,
		Description: "Импортировать диаграмму из JSON файла .klubok",
	}, t.importDiagram)
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        toolListComments,
		Description: "Получить комментарии треда шейпа",
	}, t.listComments)
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        toolAddComment,
		Description: "Добавить комментарий к шейпу диаграммы",
	}, t.addComment)
}

func claimsUserID(ctx context.Context) (domain.UserID, error) {
	claims, err := domain.ClaimsFromContext(ctx)
	if err != nil {
		return "", fmt.Errorf("получить claims из контекста: %w", err)
	}

	return claims.UserID, nil
}
