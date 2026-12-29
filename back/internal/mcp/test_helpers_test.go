package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/application/service/diagram"
	"klubok/internal/domain"
)

type sanitizerFunc func(string) string

func (f sanitizerFunc) Sanitize(s string) string {
	return f(s)
}

type identitySanitizer struct{}

func (identitySanitizer) Sanitize(s string) string {
	return s
}

type fakeDiagramService struct {
	createFn                     func(context.Context, string, domain.UserID) (domain.Diagram, error)
	listFn                       func(context.Context, domain.UserID) ([]domain.Diagram, error)
	setTitleFn                   func(context.Context, domain.DiagramID, string) error
	infoByUserFn                 func(context.Context, domain.DiagramID, domain.UserID) (domain.DiagramInfo, error)
	importFn                     func(context.Context, domain.UserID, domain.DiagramInfo) (domain.Diagram, error)
	shapeUpsertFn                func(context.Context, domain.UserID, domain.DiagramID, domain.DiagramShape) error
	shapeDeleteWithConnectionsFn func(context.Context, domain.UserID, domain.DiagramID, domain.ShapeID) error
	connectionUpsertFn           func(context.Context, domain.UserID, domain.DiagramID, domain.DiagramConnection) error
	connectionDeleteFn           func(context.Context, domain.UserID, domain.DiagramID, domain.DiagramConnection) error
	commentCreateFn              func(context.Context, domain.UserID, domain.DiagramComment) (domain.DiagramComment, error)
	commentListFn                func(context.Context, domain.UserID, domain.DiagramID, domain.ShapeID) ([]domain.DiagramComment, error)
	applyChangesFn               func(context.Context, domain.UserID, domain.DiagramID, diagram.BatchChanges) (diagram.BatchResult, error)
}

func (f *fakeDiagramService) Create(
	ctx context.Context,
	title string,
	userID domain.UserID,
) (domain.Diagram, error) {
	if f.createFn == nil {
		panic("unexpected Create call")
	}
	return f.createFn(ctx, title, userID)
}

func (f *fakeDiagramService) List(
	ctx context.Context,
	userID domain.UserID,
) ([]domain.Diagram, error) {
	if f.listFn == nil {
		panic("unexpected List call")
	}
	return f.listFn(ctx, userID)
}

func (f *fakeDiagramService) SetTitle(
	ctx context.Context,
	id domain.DiagramID,
	title string,
) error {
	if f.setTitleFn == nil {
		panic("unexpected SetTitle call")
	}
	return f.setTitleFn(ctx, id, title)
}

func (f *fakeDiagramService) InfoByUser(
	ctx context.Context,
	diagramID domain.DiagramID,
	userID domain.UserID,
) (domain.DiagramInfo, error) {
	if f.infoByUserFn == nil {
		panic("unexpected InfoByUser call")
	}
	return f.infoByUserFn(ctx, diagramID, userID)
}

func (f *fakeDiagramService) Import(
	ctx context.Context,
	userID domain.UserID,
	diagramInfo domain.DiagramInfo,
) (domain.Diagram, error) {
	if f.importFn == nil {
		panic("unexpected Import call")
	}
	return f.importFn(ctx, userID, diagramInfo)
}

func (f *fakeDiagramService) ShapeUpsert(
	ctx context.Context,
	userID domain.UserID,
	diagramID domain.DiagramID,
	shape domain.DiagramShape,
) error {
	if f.shapeUpsertFn == nil {
		panic("unexpected ShapeUpsert call")
	}
	return f.shapeUpsertFn(ctx, userID, diagramID, shape)
}

func (f *fakeDiagramService) ShapeDeleteWithConnections(
	ctx context.Context,
	userID domain.UserID,
	diagramID domain.DiagramID,
	shapeID domain.ShapeID,
) error {
	if f.shapeDeleteWithConnectionsFn == nil {
		panic("unexpected ShapeDeleteWithConnections call")
	}
	return f.shapeDeleteWithConnectionsFn(ctx, userID, diagramID, shapeID)
}

func (f *fakeDiagramService) ConnectionUpsert(
	ctx context.Context,
	userID domain.UserID,
	diagramID domain.DiagramID,
	connection domain.DiagramConnection,
) error {
	if f.connectionUpsertFn == nil {
		panic("unexpected ConnectionUpsert call")
	}
	return f.connectionUpsertFn(ctx, userID, diagramID, connection)
}

func (f *fakeDiagramService) ConnectionDelete(
	ctx context.Context,
	userID domain.UserID,
	diagramID domain.DiagramID,
	connection domain.DiagramConnection,
) error {
	if f.connectionDeleteFn == nil {
		panic("unexpected ConnectionDelete call")
	}
	return f.connectionDeleteFn(ctx, userID, diagramID, connection)
}

func (f *fakeDiagramService) CommentCreate(
	ctx context.Context,
	userID domain.UserID,
	comment domain.DiagramComment,
) (domain.DiagramComment, error) {
	if f.commentCreateFn == nil {
		panic("unexpected CommentCreate call")
	}
	return f.commentCreateFn(ctx, userID, comment)
}

func (f *fakeDiagramService) CommentList(
	ctx context.Context,
	userID domain.UserID,
	diagramID domain.DiagramID,
	diagramShapeID domain.ShapeID,
) ([]domain.DiagramComment, error) {
	if f.commentListFn == nil {
		panic("unexpected CommentList call")
	}
	return f.commentListFn(ctx, userID, diagramID, diagramShapeID)
}

func (f *fakeDiagramService) ApplyChanges(
	ctx context.Context,
	userID domain.UserID,
	diagramID domain.DiagramID,
	changes diagram.BatchChanges,
) (diagram.BatchResult, error) {
	if f.applyChangesFn == nil {
		panic("unexpected ApplyChanges call")
	}
	return f.applyChangesFn(ctx, userID, diagramID, changes)
}

var _ DiagramService = (*fakeDiagramService)(nil)

type fakePermissionService struct {
	viewFn func(context.Context, domain.DiagramID, domain.UserID) error
	editFn func(context.Context, domain.DiagramID, domain.UserID) error
}

func (f *fakePermissionService) RequireView(
	ctx context.Context,
	diagramID domain.DiagramID,
	userID domain.UserID,
) error {
	if f.viewFn == nil {
		return nil
	}
	return f.viewFn(ctx, diagramID, userID)
}

func (f *fakePermissionService) RequireEdit(
	ctx context.Context,
	diagramID domain.DiagramID,
	userID domain.UserID,
) error {
	if f.editFn == nil {
		return nil
	}
	return f.editFn(ctx, diagramID, userID)
}

var _ PermissionService = (*fakePermissionService)(nil)

func ctxWithUser(userID domain.UserID) context.Context {
	return domain.Claims{
		SessionID: domain.SessionID("session-1"),
		UserID:    userID,
	}.Context(context.Background())
}

func newTestTools(
	diagrams DiagramService,
	permissions PermissionService,
	sanitizer domain.TextSanitizer,
) *Tools {
	if permissions == nil {
		permissions = &fakePermissionService{}
	}
	if sanitizer == nil {
		sanitizer = identitySanitizer{}
	}

	return NewTools(Deps{
		Diagrams:    diagrams,
		Permissions: permissions,
		Sanitizer:   sanitizer,
	})
}

func testContext(noClaims bool, userID domain.UserID) context.Context {
	if noClaims {
		return context.Background()
	}

	return ctxWithUser(userID)
}

func assertToolErrorCode(
	t *testing.T,
	res *sdkmcp.CallToolResult,
	code string,
	contains string,
) {
	t.Helper()
	require.NotNil(t, res)
	assert.True(t, res.IsError)
	require.NotEmpty(t, res.Content)

	content, ok := res.Content[0].(*sdkmcp.TextContent)
	require.True(t, ok)
	assert.True(t, strings.HasPrefix(content.Text, code+": "), "unexpected error text: %q", content.Text)
	if contains != "" {
		assert.Contains(t, content.Text, contains)
	}
}

func testTime() time.Time {
	return time.Date(2026, time.February, 1, 12, 30, 0, 0, time.UTC)
}
