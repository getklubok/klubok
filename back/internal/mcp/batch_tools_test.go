package mcp

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/application/service/diagram"
	"klubok/internal/domain"
)

func TestTools_ApplyDiagramChanges(t *testing.T) {
	userID := domain.UserID("user-1")
	diagramID := domain.DiagramID("diagram-1")
	shapeID := domain.ShapeID("shape-1")
	textShapeID := domain.ShapeID("shape-2")
	imageShapeID := domain.ShapeID("shape-image")

	existingBox := domain.DiagramShape{
		ID:        shapeID,
		Type:      domain.DiagramShapeTypeBox,
		Left:      1,
		Top:       2,
		Width:     30,
		Height:    40,
		ScaleX:    1,
		ScaleY:    1,
		Fill:      "#ffffff",
		Stroke:    "#000000",
		Text:      "old",
		TextAlign: domain.DiagramShapeTextAlignCenter,
		Order:     "order-1",
	}
	info := domain.DiagramInfo{
		ID: diagramID,
		Shapes: []domain.DiagramShape{
			existingBox,
			{
				ID:     textShapeID,
				Type:   domain.DiagramShapeTypeText,
				Text:   "text",
				ScaleX: 1,
				ScaleY: 1,
			},
			{
				ID:     imageShapeID,
				Type:   domain.DiagramShapeTypeImage,
				Text:   "i",
				Img:    "image-1",
				ScaleX: 1,
				ScaleY: 1,
			},
		},
	}

	input := applyChangesInput{
		DiagramID: string(diagramID),
		UpsertShapes: []batchShapeInput{
			{ID: string(shapeID), Text: new("new")},
			{
				Key:  "new-shape",
				Type: new("box"),
				X:    new(5.0),
				Y:    new(6.0),
				Text: new("created"),
			},
		},
		DeleteShapeIDs: []string{string(textShapeID)},
		UpsertConnections: []batchConnectionInput{
			{FromShapeID: "new-shape", ToShapeID: string(shapeID)},
		},
		DeleteConnections: []batchConnectionInput{
			{FromShapeID: string(shapeID), ToShapeID: string(textShapeID)},
		},
	}

	var (
		infoCalls    int
		applyCalls   int
		gotChanges   diagram.BatchChanges
		gotUser      domain.UserID
		gotDiagramID domain.DiagramID
	)
	svc := &fakeDiagramService{
		infoByUserFn: func(
			_ context.Context,
			id domain.DiagramID,
			user domain.UserID,
		) (domain.DiagramInfo, error) {
			infoCalls++
			gotUser = user
			gotDiagramID = id
			return info, nil
		},
		applyChangesFn: func(
			_ context.Context,
			user domain.UserID,
			id domain.DiagramID,
			changes diagram.BatchChanges,
		) (diagram.BatchResult, error) {
			applyCalls++
			gotUser = user
			gotDiagramID = id
			gotChanges = changes
			return diagram.BatchResult{
				ShapeIDs: map[string]domain.ShapeID{"new-shape": "shape-new"},
			}, nil
		},
	}
	perms := &fakePermissionService{
		editFn: func(_ context.Context, id domain.DiagramID, user domain.UserID) error {
			assert.Equal(t, diagramID, id)
			assert.Equal(t, userID, user)
			return nil
		},
	}
	tools := newTestTools(svc, perms, nil)

	res, out, err := tools.applyDiagramChanges(ctxWithUser(userID), nil, input)

	require.NoError(t, err)
	assert.Nil(t, res)
	assert.Equal(t, 1, infoCalls)
	assert.Equal(t, 1, applyCalls)
	assert.Equal(t, userID, gotUser)
	assert.Equal(t, diagramID, gotDiagramID)
	assert.Equal(t, applyChangesOut{
		ShapeIDs: map[string]string{"new-shape": "shape-new"},
	}, out)

	require.Len(t, gotChanges.UpsertShapes, 2)

	updated := gotChanges.UpsertShapes[0]
	wantUpdated := existingBox
	wantUpdated.Text = "new"
	assert.Empty(t, updated.Key)
	assert.Equal(t, wantUpdated, updated.Shape)

	created := gotChanges.UpsertShapes[1]
	assert.Equal(t, "new-shape", created.Key)
	assert.Empty(t, created.Shape.ID)
	assert.Equal(t, domain.DiagramShapeTypeBox, created.Shape.Type)
	assert.InDelta(t, 5.0, created.Shape.Left, 1e-9)
	assert.InDelta(t, 6.0, created.Shape.Top, 1e-9)
	assert.InDelta(t, float64(domain.DefaultShapeSize), created.Shape.Width, 1e-9)
	assert.InDelta(t, float64(domain.DefaultShapeSize), created.Shape.Height, 1e-9)
	assert.Equal(t, "created", created.Shape.Text)
	assert.Equal(t, defaultShapeFill, created.Shape.Fill)
	assert.Equal(t, defaultShapeStroke, created.Shape.Stroke)
	assert.Equal(t, domain.DiagramShapeTextAlignCenter, created.Shape.TextAlign)
	assert.InDelta(t, defaultScale, created.Shape.ScaleX, 1e-9)
	assert.InDelta(t, defaultScale, created.Shape.ScaleY, 1e-9)

	assert.Equal(t, []domain.ShapeID{textShapeID}, gotChanges.DeleteShapeIDs)
	assert.Equal(t, []diagram.BatchConnectionChange{
		{From: "new-shape", To: string(shapeID)},
	}, gotChanges.UpsertConnections)
	assert.Equal(t, []domain.DiagramConnection{
		{FromShapeID: shapeID, ToShapeID: textShapeID},
	}, gotChanges.DeleteConnections)
}

func TestTools_ApplyDiagramChanges_EmptyChanges(t *testing.T) {
	userID := domain.UserID("user-1")
	diagramID := domain.DiagramID("diagram-1")

	var editCalls int
	perms := &fakePermissionService{
		editFn: func(_ context.Context, id domain.DiagramID, user domain.UserID) error {
			editCalls++
			assert.Equal(t, diagramID, id)
			assert.Equal(t, userID, user)
			return nil
		},
	}
	svc := &fakeDiagramService{}
	tools := newTestTools(svc, perms, nil)

	res, out, err := tools.applyDiagramChanges(
		ctxWithUser(userID),
		nil,
		applyChangesInput{DiagramID: string(diagramID)},
	)

	require.NoError(t, err)
	assert.Nil(t, res)
	assert.Equal(t, 1, editCalls)
	assert.Equal(t, applyChangesOut{ShapeIDs: map[string]string{}}, out)
}

func TestTools_ApplyDiagramChanges_GeneratedKeyForShapeWithoutKey(t *testing.T) {
	userID := domain.UserID("user-1")
	diagramID := domain.DiagramID("diagram-1")
	input := applyChangesInput{
		DiagramID: string(diagramID),
		UpsertShapes: []batchShapeInput{{
			Type: new("text"),
			X:    new(1.0),
			Y:    new(2.0),
			Text: new("text"),
		}},
	}

	var (
		gotChanges diagram.BatchChanges
		gotID      string
	)
	svc := &fakeDiagramService{
		infoByUserFn: func(
			_ context.Context,
			id domain.DiagramID,
			user domain.UserID,
		) (domain.DiagramInfo, error) {
			assert.Equal(t, diagramID, id)
			assert.Equal(t, userID, user)
			return domain.DiagramInfo{ID: diagramID}, nil
		},
		applyChangesFn: func(
			_ context.Context,
			_ domain.UserID,
			_ domain.DiagramID,
			changes diagram.BatchChanges,
		) (diagram.BatchResult, error) {
			gotChanges = changes
			require.Len(t, changes.UpsertShapes, 1)
			item := changes.UpsertShapes[0]
			assert.True(t, domain.IsID(item.Key))
			assert.Equal(t, domain.ShapeID(item.Key), item.Shape.ID)
			gotID = item.Key
			return diagram.BatchResult{
				ShapeIDs: map[string]domain.ShapeID{item.Key: item.Shape.ID},
			}, nil
		},
	}
	tools := newTestTools(svc, nil, nil)

	res, out, err := tools.applyDiagramChanges(ctxWithUser(userID), nil, input)

	require.NoError(t, err)
	assert.Nil(t, res)
	require.Len(t, gotChanges.UpsertShapes, 1)
	assert.True(t, domain.IsID(gotID))
	assert.Equal(t, applyChangesOut{ShapeIDs: map[string]string{gotID: gotID}}, out)
}

func TestTools_ApplyDiagramChanges_Errors(t *testing.T) {
	userID := domain.UserID("user-1")
	diagramID := domain.DiagramID("diagram-1")
	shapeID := domain.ShapeID("shape-1")
	textShapeID := domain.ShapeID("shape-2")
	imageShapeID := domain.ShapeID("shape-image")

	baseInfo := domain.DiagramInfo{
		ID: diagramID,
		Shapes: []domain.DiagramShape{
			{
				ID:    shapeID,
				Type:  domain.DiagramShapeTypeBox,
				Left:  1,
				Top:   2,
				Text:  "box",
				Order: "order-1",
			},
			{
				ID:   textShapeID,
				Type: domain.DiagramShapeTypeText,
				Text: "text",
			},
			{
				ID:   imageShapeID,
				Type: domain.DiagramShapeTypeImage,
				Text: "i",
				Img:  "image-1",
			},
		},
	}
	validInput := applyChangesInput{
		DiagramID: string(diagramID),
		UpsertShapes: []batchShapeInput{{
			Type: new("box"),
			X:    new(1.0),
			Y:    new(2.0),
			Text: new("new"),
		}},
	}

	tests := []struct {
		name      string
		noClaims  bool
		input     applyChangesInput
		editErr   error
		infoRes   domain.DiagramInfo
		infoErr   error
		applyErr  error
		wantCode  string
		wantText  string
		wantInfo  bool
		wantApply bool
	}{
		{
			name:     "missing claims",
			noClaims: true,
			input:    validInput,
			wantCode: errorCodeInternal,
			wantText: msgInternal,
		},
		{
			name:     "missing diagramId",
			input:    applyChangesInput{UpsertShapes: validInput.UpsertShapes},
			wantCode: errorCodeValidation,
			wantText: "diagramId",
		},
		{
			name:     "view forbidden",
			input:    validInput,
			editErr:  domain.ErrDiagramForbidden,
			wantCode: errorCodeForbidden,
			wantText: msgForbidden,
		},
		{
			name:     "diagram not found",
			input:    validInput,
			editErr:  domain.ErrDiagramNotFound,
			wantCode: errorCodeNotFound,
			wantText: msgDiagramNotFound,
		},
		{
			name:     "permission internal error",
			input:    validInput,
			editErr:  errors.New("db failed"),
			wantCode: errorCodeInternal,
			wantText: msgInternal,
		},
		{
			name:     "info not found",
			input:    validInput,
			infoErr:  domain.ErrDiagramNotFound,
			wantCode: errorCodeNotFound,
			wantText: msgDiagramNotFound,
			wantInfo: true,
		},
		{
			name:     "info internal error",
			input:    validInput,
			infoErr:  errors.New("db failed"),
			wantCode: errorCodeInternal,
			wantText: msgInternal,
			wantInfo: true,
		},
		{
			name: "update absent shape",
			input: applyChangesInput{
				DiagramID: string(diagramID),
				UpsertShapes: []batchShapeInput{{
					ID:   "shape-missing",
					Text: new("new"),
				}},
			},
			infoRes:  baseInfo,
			wantCode: errorCodeNotFound,
			wantText: msgShapeNotFound,
			wantInfo: true,
		},
		{
			name: "update image shape",
			input: applyChangesInput{
				DiagramID: string(diagramID),
				UpsertShapes: []batchShapeInput{{
					ID:   string(imageShapeID),
					Text: new("new"),
				}},
			},
			infoRes:  baseInfo,
			wantCode: errorCodeValidation,
			wantText: "только для чтения",
			wantInfo: true,
		},
		{
			name: "update with empty text",
			input: applyChangesInput{
				DiagramID: string(diagramID),
				UpsertShapes: []batchShapeInput{{
					ID:   string(shapeID),
					Text: new("   "),
				}},
			},
			infoRes:  baseInfo,
			wantCode: errorCodeValidation,
			wantText: "текст шейпа",
			wantInfo: true,
		},
		{
			name: "new shape missing type",
			input: applyChangesInput{
				DiagramID: string(diagramID),
				UpsertShapes: []batchShapeInput{{
					Key:  "n1",
					X:    new(1.0),
					Y:    new(2.0),
					Text: new("new"),
				}},
			},
			infoRes:  baseInfo,
			wantCode: errorCodeValidation,
			wantText: "type",
			wantInfo: true,
		},
		{
			name: "new shape missing coordinates",
			input: applyChangesInput{
				DiagramID: string(diagramID),
				UpsertShapes: []batchShapeInput{{
					Key:  "n1",
					Type: new("box"),
					Text: new("new"),
				}},
			},
			infoRes:  baseInfo,
			wantCode: errorCodeValidation,
			wantText: "координаты",
			wantInfo: true,
		},
		{
			name: "new shape missing text",
			input: applyChangesInput{
				DiagramID: string(diagramID),
				UpsertShapes: []batchShapeInput{{
					Key:  "n1",
					Type: new("box"),
					X:    new(1.0),
					Y:    new(2.0),
				}},
			},
			infoRes:  baseInfo,
			wantCode: errorCodeValidation,
			wantText: "текст шейпа",
			wantInfo: true,
		},
		{
			name: "new image shape rejected",
			input: applyChangesInput{
				DiagramID: string(diagramID),
				UpsertShapes: []batchShapeInput{{
					Key:  "n1",
					Type: new("image"),
					X:    new(1.0),
					Y:    new(2.0),
					Text: new("new"),
				}},
			},
			infoRes:  baseInfo,
			wantCode: errorCodeValidation,
			wantText: "только для чтения",
			wantInfo: true,
		},
		{
			name: "new shape unsupported type",
			input: applyChangesInput{
				DiagramID: string(diagramID),
				UpsertShapes: []batchShapeInput{{
					Key:  "n1",
					Type: new("star"),
					X:    new(1.0),
					Y:    new(2.0),
					Text: new("new"),
				}},
			},
			infoRes:  baseInfo,
			wantCode: errorCodeValidation,
			wantText: "неподдерживаемый тип",
			wantInfo: true,
		},
		{
			name: "delete blank id",
			input: applyChangesInput{
				DiagramID:      string(diagramID),
				DeleteShapeIDs: []string{""},
			},
			infoRes:  baseInfo,
			wantCode: errorCodeValidation,
			wantText: "shapeId",
			wantInfo: true,
		},
		{
			name: "delete duplicate id",
			input: applyChangesInput{
				DiagramID:      string(diagramID),
				DeleteShapeIDs: []string{string(textShapeID), string(textShapeID)},
			},
			infoRes:  baseInfo,
			wantCode: errorCodeValidation,
			wantText: "несколько раз",
			wantInfo: true,
		},
		{
			name: "delete absent shape",
			input: applyChangesInput{
				DiagramID:      string(diagramID),
				DeleteShapeIDs: []string{"shape-missing"},
			},
			infoRes:  baseInfo,
			wantCode: errorCodeNotFound,
			wantText: msgShapeNotFound,
			wantInfo: true,
		},
		{
			name: "delete image shape",
			input: applyChangesInput{
				DiagramID:      string(diagramID),
				DeleteShapeIDs: []string{string(imageShapeID)},
			},
			infoRes:  baseInfo,
			wantCode: errorCodeValidation,
			wantText: "только для чтения",
			wantInfo: true,
		},
		{
			name: "upsert connection missing from",
			input: applyChangesInput{
				DiagramID: string(diagramID),
				UpsertConnections: []batchConnectionInput{{
					ToShapeID: string(shapeID),
				}},
			},
			infoRes:  baseInfo,
			wantCode: errorCodeValidation,
			wantText: "fromShapeId",
			wantInfo: true,
		},
		{
			name: "upsert connection missing to",
			input: applyChangesInput{
				DiagramID: string(diagramID),
				UpsertConnections: []batchConnectionInput{{
					FromShapeID: string(shapeID),
				}},
			},
			infoRes:  baseInfo,
			wantCode: errorCodeValidation,
			wantText: "toShapeId",
			wantInfo: true,
		},
		{
			name: "delete connection missing from",
			input: applyChangesInput{
				DiagramID: string(diagramID),
				DeleteConnections: []batchConnectionInput{{
					ToShapeID: string(shapeID),
				}},
			},
			infoRes:  baseInfo,
			wantCode: errorCodeValidation,
			wantText: "fromShapeId",
			wantInfo: true,
		},
		{
			name: "delete connection missing to",
			input: applyChangesInput{
				DiagramID: string(diagramID),
				DeleteConnections: []batchConnectionInput{{
					FromShapeID: string(shapeID),
				}},
			},
			infoRes:  baseInfo,
			wantCode: errorCodeValidation,
			wantText: "toShapeId",
			wantInfo: true,
		},
		{
			name: "delete connection absent from shape",
			input: applyChangesInput{
				DiagramID: string(diagramID),
				DeleteConnections: []batchConnectionInput{{
					FromShapeID: "shape-missing",
					ToShapeID:   string(shapeID),
				}},
			},
			infoRes:  baseInfo,
			wantCode: errorCodeNotFound,
			wantText: msgShapeNotFound,
			wantInfo: true,
		},
		{
			name: "delete connection absent to shape",
			input: applyChangesInput{
				DiagramID: string(diagramID),
				DeleteConnections: []batchConnectionInput{{
					FromShapeID: string(shapeID),
					ToShapeID:   "shape-missing",
				}},
			},
			infoRes:  baseInfo,
			wantCode: errorCodeNotFound,
			wantText: msgShapeNotFound,
			wantInfo: true,
		},
		{
			name:      "service invalid shape error",
			input:     validInput,
			infoRes:   baseInfo,
			applyErr:  domain.ErrInvalidShape,
			wantCode:  errorCodeValidation,
			wantText:  msgInvalidShape,
			wantInfo:  true,
			wantApply: true,
		},
		{
			name:      "service shape not in diagram",
			input:     validInput,
			infoRes:   baseInfo,
			applyErr:  diagram.ErrShapeNotInDiagram,
			wantCode:  errorCodeNotFound,
			wantText:  msgShapeNotFound,
			wantInfo:  true,
			wantApply: true,
		},
		{
			name:      "service image not in diagram",
			input:     validInput,
			infoRes:   baseInfo,
			applyErr:  diagram.ErrImageNotInDiagram,
			wantCode:  errorCodeValidation,
			wantText:  msgImageNotInDiagram,
			wantInfo:  true,
			wantApply: true,
		},
		{
			name:      "service image limit exceeded",
			input:     validInput,
			infoRes:   baseInfo,
			applyErr:  diagram.ErrImageLimitExceeded,
			wantCode:  errorCodeValidation,
			wantText:  msgImageLimit,
			wantInfo:  true,
			wantApply: true,
		},
		{
			name:      "service internal error",
			input:     validInput,
			infoRes:   baseInfo,
			applyErr:  errors.New("db failed"),
			wantCode:  errorCodeInternal,
			wantText:  msgInternal,
			wantInfo:  true,
			wantApply: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var (
				infoCalls  int
				applyCalls int
			)
			svc := &fakeDiagramService{}
			svc.infoByUserFn = func(
				_ context.Context,
				id domain.DiagramID,
				user domain.UserID,
			) (domain.DiagramInfo, error) {
				infoCalls++
				assert.Equal(t, diagramID, id)
				assert.Equal(t, userID, user)
				return tt.infoRes, tt.infoErr
			}
			svc.applyChangesFn = func(
				_ context.Context,
				user domain.UserID,
				id domain.DiagramID,
				_ diagram.BatchChanges,
			) (diagram.BatchResult, error) {
				applyCalls++
				assert.Equal(t, userID, user)
				assert.Equal(t, diagramID, id)
				return diagram.BatchResult{}, tt.applyErr
			}

			perms := &fakePermissionService{
				editFn: func(_ context.Context, id domain.DiagramID, user domain.UserID) error {
					assert.Equal(t, diagramID, id)
					assert.Equal(t, userID, user)
					return tt.editErr
				},
			}
			tools := newTestTools(svc, perms, nil)

			res, out, err := tools.applyDiagramChanges(testContext(tt.noClaims, userID), nil, tt.input)

			require.NoError(t, err)
			assertToolErrorCode(t, res, tt.wantCode, tt.wantText)
			assert.Equal(t, applyChangesOut{ShapeIDs: map[string]string{}}, out)
			if tt.wantInfo {
				assert.Equal(t, 1, infoCalls)
			} else {
				assert.Zero(t, infoCalls)
			}
			if tt.wantApply {
				assert.Equal(t, 1, applyCalls)
			} else {
				assert.Zero(t, applyCalls)
			}
		})
	}
}
