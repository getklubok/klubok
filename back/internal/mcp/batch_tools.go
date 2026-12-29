package mcp

import (
	"context"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"klubok/internal/application/service/diagram"
	"klubok/internal/domain"
)

func (t *Tools) applyDiagramChanges(
	ctx context.Context,
	_ *sdkmcp.CallToolRequest,
	in applyChangesInput,
) (*sdkmcp.CallToolResult, applyChangesOut, error) {
	userID, err := claimsUserID(ctx)
	if err != nil {
		return t.errorResult(ctx, toolApplyChanges, "", in.DiagramID, err), applyChangesOut{ShapeIDs: map[string]string{}}, nil
	}
	if err := validateDiagramID(in.DiagramID); err != nil {
		return t.errorResult(ctx, toolApplyChanges, userID.String(), in.DiagramID, err),
			applyChangesOut{ShapeIDs: map[string]string{}}, nil
	}

	diagramID := domain.DiagramID(in.DiagramID)
	if err := t.permissions.RequireEdit(ctx, diagramID, userID); err != nil {
		return t.errorResult(ctx, toolApplyChanges, userID.String(), in.DiagramID, err),
			applyChangesOut{ShapeIDs: map[string]string{}}, nil
	}

	if len(in.UpsertShapes) == 0 &&
		len(in.DeleteShapeIDs) == 0 &&
		len(in.UpsertConnections) == 0 &&
		len(in.DeleteConnections) == 0 {
		return nil, applyChangesOut{ShapeIDs: map[string]string{}}, nil
	}

	info, err := t.diagrams.InfoByUser(ctx, diagramID, userID)
	if err != nil {
		return t.errorResult(ctx, toolApplyChanges, userID.String(), in.DiagramID, err),
			applyChangesOut{ShapeIDs: map[string]string{}}, nil
	}

	changes, err := t.buildBatchChanges(in, info)
	if err != nil {
		return t.errorResult(ctx, toolApplyChanges, userID.String(), in.DiagramID, err),
			applyChangesOut{ShapeIDs: map[string]string{}}, nil
	}

	result, err := t.diagrams.ApplyChanges(ctx, userID, diagramID, changes)
	if err != nil {
		return t.errorResult(ctx, toolApplyChanges, userID.String(), in.DiagramID, err),
			applyChangesOut{ShapeIDs: map[string]string{}}, nil
	}

	shapeIDs := make(map[string]string, len(result.ShapeIDs))
	for key, id := range result.ShapeIDs {
		shapeIDs[key] = id.String()
	}

	return nil, applyChangesOut{ShapeIDs: shapeIDs}, nil
}

func (t *Tools) buildBatchChanges(
	in applyChangesInput,
	info domain.DiagramInfo,
) (diagram.BatchChanges, error) {
	upsertShapes, err := t.buildBatchUpsertShapes(in.UpsertShapes, info)
	if err != nil {
		return diagram.BatchChanges{}, err
	}
	deleteShapeIDs, err := buildBatchDeleteShapeIDs(in.DeleteShapeIDs, info)
	if err != nil {
		return diagram.BatchChanges{}, err
	}
	upsertConnections, err := buildBatchUpsertConnections(in.UpsertConnections)
	if err != nil {
		return diagram.BatchChanges{}, err
	}
	deleteConnections, err := buildBatchDeleteConnections(in.DeleteConnections, info)
	if err != nil {
		return diagram.BatchChanges{}, err
	}

	return diagram.BatchChanges{
		UpsertShapes:      upsertShapes,
		DeleteShapeIDs:    deleteShapeIDs,
		UpsertConnections: upsertConnections,
		DeleteConnections: deleteConnections,
	}, nil
}

func (t *Tools) buildBatchUpsertShapes(
	items []batchShapeInput,
	info domain.DiagramInfo,
) ([]diagram.BatchShapeChange, error) {
	changes := make([]diagram.BatchShapeChange, 0, len(items))
	for _, item := range items {
		change, err := t.buildBatchUpsertShape(item, info)
		if err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}

	return changes, nil
}

func (t *Tools) buildBatchUpsertShape(
	item batchShapeInput,
	info domain.DiagramInfo,
) (diagram.BatchShapeChange, error) {
	if item.ID != "" {
		existing, ok := findDiagramShape(info, domain.ShapeID(item.ID))
		if !ok {
			return diagram.BatchShapeChange{}, diagram.ErrShapeNotInDiagram
		}
		updated, err := batchUpdateShapeFromInput(item, existing, t.sanitizer)
		if err != nil {
			return diagram.BatchShapeChange{}, err
		}

		return diagram.BatchShapeChange{Key: item.Key, Shape: updated}, nil
	}

	key := item.Key
	shapeID := domain.ShapeID("")
	if key == "" {
		shapeID = domain.ShapeID(domain.NewID())
		key = shapeID.String()
	}
	shape, err := batchShapeFromInput(item, shapeID, t.sanitizer)
	if err != nil {
		return diagram.BatchShapeChange{}, err
	}

	return diagram.BatchShapeChange{Key: key, Shape: shape}, nil
}

func buildBatchDeleteShapeIDs(
	rawIDs []string,
	info domain.DiagramInfo,
) ([]domain.ShapeID, error) {
	deletedShapeIDs := make(map[domain.ShapeID]struct{}, len(rawIDs))
	changes := make([]domain.ShapeID, 0, len(rawIDs))
	for _, rawID := range rawIDs {
		if err := validateShapeID(rawID); err != nil {
			return nil, err
		}
		shapeID := domain.ShapeID(rawID)
		if _, duplicate := deletedShapeIDs[shapeID]; duplicate {
			return nil, validationErrorf(
				"шейп %s указан в deleteShapeIds несколько раз", rawID,
			)
		}
		shape, ok := findDiagramShape(info, shapeID)
		if !ok {
			return nil, diagram.ErrShapeNotInDiagram
		}
		if shape.Type == domain.DiagramShapeTypeImage {
			return nil, validationErrorf("Image-шейпы доступны только для чтения")
		}
		deletedShapeIDs[shapeID] = struct{}{}
		changes = append(changes, shapeID)
	}

	return changes, nil
}

func buildBatchUpsertConnections(
	items []batchConnectionInput,
) ([]diagram.BatchConnectionChange, error) {
	changes := make([]diagram.BatchConnectionChange, 0, len(items))
	for _, item := range items {
		if err := validateNonEmpty("fromShapeId", item.FromShapeID); err != nil {
			return nil, err
		}
		if err := validateNonEmpty("toShapeId", item.ToShapeID); err != nil {
			return nil, err
		}
		changes = append(changes, diagram.BatchConnectionChange{
			From: item.FromShapeID,
			To:   item.ToShapeID,
		})
	}

	return changes, nil
}

func buildBatchDeleteConnections(
	items []batchConnectionInput,
	info domain.DiagramInfo,
) ([]domain.DiagramConnection, error) {
	changes := make([]domain.DiagramConnection, 0, len(items))
	for _, item := range items {
		if err := validateNonEmpty("fromShapeId", item.FromShapeID); err != nil {
			return nil, err
		}
		if err := validateNonEmpty("toShapeId", item.ToShapeID); err != nil {
			return nil, err
		}
		fromID := domain.ShapeID(item.FromShapeID)
		if _, ok := findDiagramShape(info, fromID); !ok {
			return nil, diagram.ErrShapeNotInDiagram
		}
		toID := domain.ShapeID(item.ToShapeID)
		if _, ok := findDiagramShape(info, toID); !ok {
			return nil, diagram.ErrShapeNotInDiagram
		}
		changes = append(changes, domain.DiagramConnection{
			FromShapeID: fromID,
			ToShapeID:   toID,
		})
	}

	return changes, nil
}
