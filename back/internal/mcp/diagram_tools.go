package mcp

import (
	"context"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/zap"

	"klubok/internal/application/zapctx"
	"klubok/internal/domain"
)

func (t *Tools) createDiagram(
	ctx context.Context,
	_ *sdkmcp.CallToolRequest,
	in createDiagramInput,
) (*sdkmcp.CallToolResult, diagramCreatedOut, error) {
	userID, err := claimsUserID(ctx)
	if err != nil {
		return t.errorResult(ctx, toolCreateDiagram, "", "", err), diagramCreatedOut{}, nil
	}

	title, ok := domain.SanitizeNonEmpty(t.sanitizer, in.Title)
	if !ok {
		return t.errorResult(
			ctx,
			toolCreateDiagram,
			userID.String(),
			"",
			validationErrorf("заголовок не должен быть пустым"),
		), diagramCreatedOut{}, nil
	}

	d, err := t.diagrams.Create(ctx, title, userID)
	if err != nil {
		return t.errorResult(ctx, toolCreateDiagram, userID.String(), "", err), diagramCreatedOut{}, nil
	}

	return nil, diagramToMCP(d), nil
}

func (t *Tools) listDiagrams(
	ctx context.Context,
	_ *sdkmcp.CallToolRequest,
	_ listDiagramsInput,
) (*sdkmcp.CallToolResult, listDiagramsOut, error) {
	userID, err := claimsUserID(ctx)
	if err != nil {
		return t.errorResult(ctx, toolListDiagrams, "", "", err), listDiagramsOut{}, nil
	}

	diagrams, err := t.diagrams.List(ctx, userID)
	if err != nil {
		return t.errorResult(ctx, toolListDiagrams, userID.String(), "", err), listDiagramsOut{}, nil
	}

	return nil, diagramListToMCP(diagrams), nil
}

func (t *Tools) getDiagram(
	ctx context.Context,
	_ *sdkmcp.CallToolRequest,
	in diagramIDInput,
) (*sdkmcp.CallToolResult, diagramOut, error) {
	userID, err := claimsUserID(ctx)
	if err != nil {
		return t.errorResult(ctx, toolGetDiagram, "", in.DiagramID, err), diagramOut{}, nil
	}
	if err := validateDiagramID(in.DiagramID); err != nil {
		return t.errorResult(ctx, toolGetDiagram, userID.String(), in.DiagramID, err), diagramOut{}, nil
	}

	diagramID := domain.DiagramID(in.DiagramID)
	if err := t.permissions.RequireView(ctx, diagramID, userID); err != nil {
		return t.errorResult(ctx, toolGetDiagram, userID.String(), in.DiagramID, err), diagramOut{}, nil
	}

	info, err := t.diagrams.InfoByUser(ctx, diagramID, userID)
	if err != nil {
		return t.errorResult(ctx, toolGetDiagram, userID.String(), in.DiagramID, err), diagramOut{}, nil
	}

	out, err := diagramInfoToMCP(info)
	if err != nil {
		return t.errorResult(ctx, toolGetDiagram, userID.String(), in.DiagramID, err), diagramOut{}, nil
	}

	return nil, out, nil
}

func (t *Tools) updateDiagramTitle(
	ctx context.Context,
	_ *sdkmcp.CallToolRequest,
	in updateDiagramTitleInput,
) (*sdkmcp.CallToolResult, updateTitleOut, error) {
	userID, err := claimsUserID(ctx)
	if err != nil {
		return t.errorResult(ctx, toolUpdateDiagramTitle, "", in.DiagramID, err), updateTitleOut{}, nil
	}
	if err := validateDiagramID(in.DiagramID); err != nil {
		return t.errorResult(ctx, toolUpdateDiagramTitle, userID.String(), in.DiagramID, err),
			updateTitleOut{}, nil
	}

	diagramID := domain.DiagramID(in.DiagramID)
	if err := t.permissions.RequireEdit(ctx, diagramID, userID); err != nil {
		return t.errorResult(ctx, toolUpdateDiagramTitle, userID.String(), in.DiagramID, err),
			updateTitleOut{}, nil
	}

	title, ok := domain.SanitizeNonEmpty(t.sanitizer, in.Title)
	if !ok {
		return t.errorResult(
			ctx,
			toolUpdateDiagramTitle,
			userID.String(),
			in.DiagramID,
			validationErrorf("заголовок не должен быть пустым"),
		), updateTitleOut{}, nil
	}

	if err := t.diagrams.SetTitle(ctx, diagramID, title); err != nil {
		return t.errorResult(ctx, toolUpdateDiagramTitle, userID.String(), in.DiagramID, err),
			updateTitleOut{}, nil
	}

	return nil, updateTitleOut{ID: in.DiagramID, Title: title}, nil
}

func (t *Tools) listComments(
	ctx context.Context,
	_ *sdkmcp.CallToolRequest,
	in listCommentsInput,
) (*sdkmcp.CallToolResult, listCommentsOut, error) {
	userID, err := claimsUserID(ctx)
	if err != nil {
		return t.errorResult(ctx, toolListComments, "", in.DiagramID, err), listCommentsOut{}, nil
	}
	if err := validateDiagramID(in.DiagramID); err != nil {
		return t.errorResult(ctx, toolListComments, userID.String(), in.DiagramID, err),
			listCommentsOut{}, nil
	}
	if err := validateShapeID(in.ShapeID); err != nil {
		return t.errorResult(ctx, toolListComments, userID.String(), in.DiagramID, err),
			listCommentsOut{}, nil
	}

	diagramID := domain.DiagramID(in.DiagramID)
	if err := t.permissions.RequireView(ctx, diagramID, userID); err != nil {
		return t.errorResult(ctx, toolListComments, userID.String(), in.DiagramID, err),
			listCommentsOut{}, nil
	}

	comments, err := t.diagrams.CommentList(ctx, userID, diagramID, domain.ShapeID(in.ShapeID))
	if err != nil {
		return t.errorResult(ctx, toolListComments, userID.String(), in.DiagramID, err),
			listCommentsOut{}, nil
	}

	return nil, listCommentsOut{Comments: commentsToMCP(comments)}, nil
}

func (t *Tools) addComment(
	ctx context.Context,
	_ *sdkmcp.CallToolRequest,
	in addCommentInput,
) (*sdkmcp.CallToolResult, commentOut, error) {
	userID, err := claimsUserID(ctx)
	if err != nil {
		return t.errorResult(ctx, toolAddComment, "", in.DiagramID, err), commentOut{}, nil
	}
	if err := validateDiagramID(in.DiagramID); err != nil {
		return t.errorResult(ctx, toolAddComment, userID.String(), in.DiagramID, err), commentOut{}, nil
	}
	if err := validateShapeID(in.ShapeID); err != nil {
		return t.errorResult(ctx, toolAddComment, userID.String(), in.DiagramID, err), commentOut{}, nil
	}

	diagramID := domain.DiagramID(in.DiagramID)
	if err := t.permissions.RequireView(ctx, diagramID, userID); err != nil {
		return t.errorResult(ctx, toolAddComment, userID.String(), in.DiagramID, err), commentOut{}, nil
	}

	text, ok := domain.SanitizeNonEmpty(t.sanitizer, in.Text)
	if !ok {
		return t.errorResult(
			ctx,
			toolAddComment,
			userID.String(),
			in.DiagramID,
			validationErrorf("текст комментария не должен быть пустым"),
		), commentOut{}, nil
	}

	shapeID := domain.ShapeID(in.ShapeID)
	created, err := t.diagrams.CommentCreate(ctx, userID, domain.DiagramComment{
		DiagramID:      diagramID,
		DiagramShapeID: shapeID,
		UserID:         userID,
		Text:           text,
	})
	if err != nil {
		return t.errorResult(ctx, toolAddComment, userID.String(), in.DiagramID, err), commentOut{}, nil
	}

	comments, err := t.diagrams.CommentList(ctx, userID, diagramID, shapeID)
	if err != nil {
		zapctx.Grasp(ctx, t.log).Warn("MCP comment list after create",
			zap.String("tool", toolAddComment),
			zap.String("user_id", userID.String()),
			zap.String("diagram_id", in.DiagramID),
			zap.Error(err),
		)

		return nil, commentToMCP(created), nil
	}
	for _, comment := range comments {
		if comment.ID == created.ID {
			return nil, commentToMCP(comment), nil
		}
	}

	return nil, commentToMCP(created), nil
}
