package mcp

import (
	"context"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"klubok/internal/application/service/diagram"
	"klubok/internal/domain"
)

func (t *Tools) createShape(
	ctx context.Context,
	_ *sdkmcp.CallToolRequest,
	in createShapeInput,
) (*sdkmcp.CallToolResult, shapeOut, error) {
	userID, err := claimsUserID(ctx)
	if err != nil {
		return t.errorResult(ctx, toolCreateShape, "", in.DiagramID, err), shapeOut{}, nil
	}
	if err := validateDiagramID(in.DiagramID); err != nil {
		return t.errorResult(ctx, toolCreateShape, userID.String(), in.DiagramID, err), shapeOut{}, nil
	}

	diagramID := domain.DiagramID(in.DiagramID)
	if err := t.permissions.RequireEdit(ctx, diagramID, userID); err != nil {
		return t.errorResult(ctx, toolCreateShape, userID.String(), in.DiagramID, err), shapeOut{}, nil
	}

	shape, err := shapeFromInput(in, domain.ShapeID(domain.NewID()), t.sanitizer)
	if err != nil {
		return t.errorResult(ctx, toolCreateShape, userID.String(), in.DiagramID, err), shapeOut{}, nil
	}

	if err := t.diagrams.ShapeUpsert(ctx, userID, diagramID, shape); err != nil {
		return t.errorResult(ctx, toolCreateShape, userID.String(), in.DiagramID, err), shapeOut{}, nil
	}

	out, err := shapeToMCP(shape)
	if err != nil {
		return t.errorResult(ctx, toolCreateShape, userID.String(), in.DiagramID, err), shapeOut{}, nil
	}

	return nil, out, nil
}

func (t *Tools) updateShape(
	ctx context.Context,
	_ *sdkmcp.CallToolRequest,
	in updateShapeInput,
) (*sdkmcp.CallToolResult, shapeOut, error) {
	userID, err := claimsUserID(ctx)
	if err != nil {
		return t.errorResult(ctx, toolUpdateShape, "", in.DiagramID, err), shapeOut{}, nil
	}
	if err := validateDiagramID(in.DiagramID); err != nil {
		return t.errorResult(ctx, toolUpdateShape, userID.String(), in.DiagramID, err), shapeOut{}, nil
	}
	if err := validateShapeID(in.ShapeID); err != nil {
		return t.errorResult(ctx, toolUpdateShape, userID.String(), in.DiagramID, err), shapeOut{}, nil
	}

	diagramID := domain.DiagramID(in.DiagramID)
	if err := t.permissions.RequireEdit(ctx, diagramID, userID); err != nil {
		return t.errorResult(ctx, toolUpdateShape, userID.String(), in.DiagramID, err), shapeOut{}, nil
	}

	info, err := t.diagrams.InfoByUser(ctx, diagramID, userID)
	if err != nil {
		return t.errorResult(ctx, toolUpdateShape, userID.String(), in.DiagramID, err), shapeOut{}, nil
	}

	shapeID := domain.ShapeID(in.ShapeID)
	existing, ok := findDiagramShape(info, shapeID)
	if !ok {
		return t.errorResult(
			ctx,
			toolUpdateShape,
			userID.String(),
			in.DiagramID,
			diagram.ErrShapeNotInDiagram,
		), shapeOut{}, nil
	}

	updated, err := updateShapeFromInput(in, existing, t.sanitizer)
	if err != nil {
		return t.errorResult(ctx, toolUpdateShape, userID.String(), in.DiagramID, err), shapeOut{}, nil
	}

	if err := t.diagrams.ShapeUpsert(ctx, userID, diagramID, updated); err != nil {
		return t.errorResult(ctx, toolUpdateShape, userID.String(), in.DiagramID, err), shapeOut{}, nil
	}

	out, err := shapeToMCP(updated)
	if err != nil {
		return t.errorResult(ctx, toolUpdateShape, userID.String(), in.DiagramID, err), shapeOut{}, nil
	}

	return nil, out, nil
}

func (t *Tools) deleteShape(
	ctx context.Context,
	_ *sdkmcp.CallToolRequest,
	in deleteShapeInput,
) (*sdkmcp.CallToolResult, deleteShapeOut, error) {
	userID, err := claimsUserID(ctx)
	if err != nil {
		return t.errorResult(ctx, toolDeleteShape, "", in.DiagramID, err), deleteShapeOut{}, nil
	}
	if err := validateDiagramID(in.DiagramID); err != nil {
		return t.errorResult(ctx, toolDeleteShape, userID.String(), in.DiagramID, err),
			deleteShapeOut{}, nil
	}
	if err := validateShapeID(in.ShapeID); err != nil {
		return t.errorResult(ctx, toolDeleteShape, userID.String(), in.DiagramID, err),
			deleteShapeOut{}, nil
	}

	diagramID := domain.DiagramID(in.DiagramID)
	if err := t.permissions.RequireEdit(ctx, diagramID, userID); err != nil {
		return t.errorResult(ctx, toolDeleteShape, userID.String(), in.DiagramID, err),
			deleteShapeOut{}, nil
	}

	info, err := t.diagrams.InfoByUser(ctx, diagramID, userID)
	if err != nil {
		return t.errorResult(ctx, toolDeleteShape, userID.String(), in.DiagramID, err),
			deleteShapeOut{}, nil
	}

	shapeID := domain.ShapeID(in.ShapeID)
	shape, ok := findDiagramShape(info, shapeID)
	if !ok {
		return t.errorResult(
			ctx,
			toolDeleteShape,
			userID.String(),
			in.DiagramID,
			diagram.ErrShapeNotInDiagram,
		), deleteShapeOut{}, nil
	}
	if shape.Type == domain.DiagramShapeTypeImage {
		return t.errorResult(
			ctx,
			toolDeleteShape,
			userID.String(),
			in.DiagramID,
			validationErrorf("Image-шейпы доступны только для чтения"),
		), deleteShapeOut{}, nil
	}

	if err := t.diagrams.ShapeDeleteWithConnections(ctx, userID, diagramID, shapeID); err != nil {
		return t.errorResult(ctx, toolDeleteShape, userID.String(), in.DiagramID, err),
			deleteShapeOut{}, nil
	}

	return nil, deleteShapeOut{ShapeID: in.ShapeID}, nil
}

func (t *Tools) createConnection(
	ctx context.Context,
	_ *sdkmcp.CallToolRequest,
	in connectionInput,
) (*sdkmcp.CallToolResult, connectionOut, error) {
	userID, err := claimsUserID(ctx)
	if err != nil {
		return t.errorResult(ctx, toolCreateConnection, "", in.DiagramID, err), connectionOut{}, nil
	}
	if err := validateDiagramID(in.DiagramID); err != nil {
		return t.errorResult(ctx, toolCreateConnection, userID.String(), in.DiagramID, err),
			connectionOut{}, nil
	}
	if err := validateNonEmpty("fromShapeId", in.FromShapeID); err != nil {
		return t.errorResult(ctx, toolCreateConnection, userID.String(), in.DiagramID, err),
			connectionOut{}, nil
	}
	if err := validateNonEmpty("toShapeId", in.ToShapeID); err != nil {
		return t.errorResult(ctx, toolCreateConnection, userID.String(), in.DiagramID, err),
			connectionOut{}, nil
	}

	diagramID := domain.DiagramID(in.DiagramID)
	if err := t.permissions.RequireEdit(ctx, diagramID, userID); err != nil {
		return t.errorResult(ctx, toolCreateConnection, userID.String(), in.DiagramID, err),
			connectionOut{}, nil
	}

	connection := domain.DiagramConnection{
		FromShapeID: domain.ShapeID(in.FromShapeID),
		ToShapeID:   domain.ShapeID(in.ToShapeID),
	}
	if err := t.diagrams.ConnectionUpsert(ctx, userID, diagramID, connection); err != nil {
		return t.errorResult(ctx, toolCreateConnection, userID.String(), in.DiagramID, err),
			connectionOut{}, nil
	}

	return nil, connectionOut{FromShapeID: in.FromShapeID, ToShapeID: in.ToShapeID}, nil
}

func (t *Tools) deleteConnection(
	ctx context.Context,
	_ *sdkmcp.CallToolRequest,
	in connectionInput,
) (*sdkmcp.CallToolResult, connectionOut, error) {
	userID, err := claimsUserID(ctx)
	if err != nil {
		return t.errorResult(ctx, toolDeleteConnection, "", in.DiagramID, err), connectionOut{}, nil
	}
	if err := validateDiagramID(in.DiagramID); err != nil {
		return t.errorResult(ctx, toolDeleteConnection, userID.String(), in.DiagramID, err),
			connectionOut{}, nil
	}
	if err := validateNonEmpty("fromShapeId", in.FromShapeID); err != nil {
		return t.errorResult(ctx, toolDeleteConnection, userID.String(), in.DiagramID, err),
			connectionOut{}, nil
	}
	if err := validateNonEmpty("toShapeId", in.ToShapeID); err != nil {
		return t.errorResult(ctx, toolDeleteConnection, userID.String(), in.DiagramID, err),
			connectionOut{}, nil
	}

	diagramID := domain.DiagramID(in.DiagramID)
	if err := t.permissions.RequireEdit(ctx, diagramID, userID); err != nil {
		return t.errorResult(ctx, toolDeleteConnection, userID.String(), in.DiagramID, err),
			connectionOut{}, nil
	}

	info, err := t.diagrams.InfoByUser(ctx, diagramID, userID)
	if err != nil {
		return t.errorResult(ctx, toolDeleteConnection, userID.String(), in.DiagramID, err),
			connectionOut{}, nil
	}
	fromID := domain.ShapeID(in.FromShapeID)
	toID := domain.ShapeID(in.ToShapeID)
	if _, ok := findDiagramShape(info, fromID); !ok {
		return t.errorResult(
			ctx,
			toolDeleteConnection,
			userID.String(),
			in.DiagramID,
			diagram.ErrShapeNotInDiagram,
		), connectionOut{}, nil
	}
	if _, ok := findDiagramShape(info, toID); !ok {
		return t.errorResult(
			ctx,
			toolDeleteConnection,
			userID.String(),
			in.DiagramID,
			diagram.ErrShapeNotInDiagram,
		), connectionOut{}, nil
	}

	connection := domain.DiagramConnection{FromShapeID: fromID, ToShapeID: toID}
	if err := t.diagrams.ConnectionDelete(ctx, userID, diagramID, connection); err != nil {
		return t.errorResult(ctx, toolDeleteConnection, userID.String(), in.DiagramID, err),
			connectionOut{}, nil
	}

	return nil, connectionOut{FromShapeID: in.FromShapeID, ToShapeID: in.ToShapeID}, nil
}
