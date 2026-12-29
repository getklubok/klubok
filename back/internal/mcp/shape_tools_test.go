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

func TestTools_CreateShape(t *testing.T) {
	userID := domain.UserID("user-1")
	diagramID := domain.DiagramID("diagram-1")

	tests := []struct {
		name         string
		noClaims     bool
		sanitizer    domain.TextSanitizer
		input        createShapeInput
		editErr      error
		expectUpsert bool
		upsertErr    error
		wantShape    domain.DiagramShape
		wantCode     string
		wantText     string
	}{
		{
			name:         "success with defaults",
			input:        createShapeInput{DiagramID: string(diagramID), Type: "box", X: new(10.0), Y: new(20.0), Text: "Box"},
			expectUpsert: true,
			wantShape: domain.DiagramShape{
				Type:      domain.DiagramShapeTypeBox,
				Left:      10,
				Top:       20,
				Width:     100,
				Height:    100,
				ScaleX:    1,
				ScaleY:    1,
				Fill:      defaultShapeFill,
				Stroke:    defaultShapeStroke,
				Text:      "Box",
				TextAlign: domain.DiagramShapeTextAlignCenter,
			},
		},
		{
			name:      "success with explicit fields and sanitized text",
			sanitizer: sanitizerFunc(func(string) string { return "Clean" }),
			input: createShapeInput{
				DiagramID: string(diagramID),
				Type:      "ellipse",
				X:         new(1.5),
				Y:         new(2.5),
				Width:     new(30.0),
				Height:    new(40.0),
				Text:      "<b>text</b>",
				Fill:      "#fff",
				Stroke:    "#000",
				TextAlign: "left",
				Order:     "order-1",
			},
			expectUpsert: true,
			wantShape: domain.DiagramShape{
				Type:      domain.DiagramShapeTypeEllipse,
				Left:      1.5,
				Top:       2.5,
				Width:     30,
				Height:    40,
				ScaleX:    1,
				ScaleY:    1,
				Fill:      "#fff",
				Stroke:    "#000",
				Text:      "Clean",
				TextAlign: domain.DiagramShapeTextAlignLeft,
				Order:     "order-1",
			},
		},
		{
			name:     "invalid type",
			input:    createShapeInput{DiagramID: string(diagramID), Type: "star", X: new(0.0), Y: new(0.0), Text: "x"},
			wantCode: errorCodeValidation,
			wantText: "неподдерживаемый тип",
		},
		{
			name:     "image rejected",
			input:    createShapeInput{DiagramID: string(diagramID), Type: "image", X: new(0.0), Y: new(0.0), Text: "x"},
			wantCode: errorCodeValidation,
			wantText: "только для чтения",
		},
		{
			name:     "empty text",
			input:    createShapeInput{DiagramID: string(diagramID), Type: "box", X: new(0.0), Y: new(0.0), Text: "   "},
			wantCode: errorCodeValidation,
			wantText: "текст шейпа",
		},
		{
			name:     "bad textAlign",
			input:    createShapeInput{DiagramID: string(diagramID), Type: "box", X: new(0.0), Y: new(0.0), Text: "x", TextAlign: "justify"},
			wantCode: errorCodeValidation,
			wantText: "textAlign",
		},
		{
			name:     "missing coordinates",
			input:    createShapeInput{DiagramID: string(diagramID), Type: "box", Text: "x"},
			wantCode: errorCodeValidation,
			wantText: "координаты",
		},
		{
			name:     "view forbidden",
			input:    createShapeInput{DiagramID: string(diagramID), Type: "box", X: new(0.0), Y: new(0.0), Text: "x"},
			editErr:  domain.ErrDiagramForbidden,
			wantCode: errorCodeForbidden,
			wantText: msgForbidden,
		},
		{
			name:     "diagram not found",
			input:    createShapeInput{DiagramID: string(diagramID), Type: "box", X: new(0.0), Y: new(0.0), Text: "x"},
			editErr:  domain.ErrDiagramNotFound,
			wantCode: errorCodeNotFound,
			wantText: msgDiagramNotFound,
		},
		{
			name:     "missing diagramId",
			input:    createShapeInput{Type: "box", X: new(0.0), Y: new(0.0), Text: "x"},
			wantCode: errorCodeValidation,
			wantText: "diagramId",
		},
		{
			name:         "upsert validation error",
			input:        createShapeInput{DiagramID: string(diagramID), Type: "box", X: new(0.0), Y: new(0.0), Text: "x"},
			expectUpsert: true,
			upsertErr:    domain.ErrInvalidShape,
			wantCode:     errorCodeValidation,
			wantText:     msgInvalidShape,
		},
		{
			name:         "upsert internal error",
			input:        createShapeInput{DiagramID: string(diagramID), Type: "box", X: new(0.0), Y: new(0.0), Text: "x"},
			expectUpsert: true,
			upsertErr:    errors.New("db failed"),
			wantCode:     errorCodeInternal,
			wantText:     msgInternal,
		},
		{
			name:     "missing claims",
			noClaims: true,
			input:    createShapeInput{DiagramID: string(diagramID), Type: "box", X: new(0.0), Y: new(0.0), Text: "x"},
			wantCode: errorCodeInternal,
			wantText: msgInternal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var (
				gotShape    domain.DiagramShape
				upsertCalls int
			)
			svc := &fakeDiagramService{}
			if tt.expectUpsert {
				svc.shapeUpsertFn = func(
					_ context.Context,
					user domain.UserID,
					id domain.DiagramID,
					shape domain.DiagramShape,
				) error {
					upsertCalls++
					assert.Equal(t, userID, user)
					assert.Equal(t, diagramID, id)
					gotShape = shape
					return tt.upsertErr
				}
			}

			perms := &fakePermissionService{
				editFn: func(_ context.Context, id domain.DiagramID, user domain.UserID) error {
					assert.Equal(t, diagramID, id)
					assert.Equal(t, userID, user)
					return tt.editErr
				},
			}

			tools := newTestTools(svc, perms, tt.sanitizer)
			res, out, err := tools.createShape(testContext(tt.noClaims, userID), nil, tt.input)

			require.NoError(t, err)
			if tt.wantCode != "" {
				assertToolErrorCode(t, res, tt.wantCode, tt.wantText)
				if !tt.expectUpsert {
					assert.Zero(t, upsertCalls)
				}
				return
			}

			assert.Nil(t, res)
			assert.Equal(t, 1, upsertCalls)
			gotID := gotShape.ID
			assert.True(t, domain.IsID(gotID.String()))
			gotShape.ID = ""
			assert.Equal(t, tt.wantShape, gotShape)

			wantOut, convErr := shapeToMCP(tt.wantShape)
			require.NoError(t, convErr)
			wantOut.ID = gotID.String()
			assert.Equal(t, wantOut, out)
		})
	}
}

func TestTools_UpdateShape(t *testing.T) {
	userID := domain.UserID("user-1")
	diagramID := domain.DiagramID("diagram-1")
	shapeID := domain.ShapeID("shape-1")

	existing := domain.DiagramShape{
		ID:        shapeID,
		Type:      domain.DiagramShapeTypeBox,
		Left:      10,
		Top:       20,
		Width:     30,
		Height:    40,
		ScaleX:    1,
		ScaleY:    1,
		Fill:      "#fff",
		Stroke:    "#000",
		Text:      "old",
		TextAlign: domain.DiagramShapeTextAlignLeft,
		Order:     "order-1",
	}
	infoWithExisting := domain.DiagramInfo{
		ID:     diagramID,
		Shapes: []domain.DiagramShape{existing},
	}

	tests := []struct {
		name         string
		noClaims     bool
		sanitizer    domain.TextSanitizer
		input        updateShapeInput
		editErr      error
		expectInfo   bool
		infoRes      domain.DiagramInfo
		infoErr      error
		expectUpsert bool
		upsertErr    error
		wantShape    domain.DiagramShape
		wantCode     string
		wantText     string
	}{
		{
			name:         "partial update changes only text",
			input:        updateShapeInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: new("new")},
			expectInfo:   true,
			infoRes:      infoWithExisting,
			expectUpsert: true,
			wantShape: func() domain.DiagramShape {
				out := existing
				out.Text = "new"
				return out
			}(),
		},
		{
			name:      "update applies sanitized text and all fields",
			sanitizer: sanitizerFunc(func(string) string { return "Updated" }),
			input: updateShapeInput{
				DiagramID: string(diagramID),
				ShapeID:   string(shapeID),
				Type:      new("ellipse"),
				X:         new(1.0),
				Y:         new(2.0),
				Width:     new(3.0),
				Height:    new(4.0),
				Text:      new("<b>new</b>"),
				Fill:      new("#111"),
				Stroke:    new("#222"),
				TextAlign: new("right"),
				Order:     new("order-2"),
			},
			expectInfo:   true,
			infoRes:      infoWithExisting,
			expectUpsert: true,
			wantShape: domain.DiagramShape{
				ID:        shapeID,
				Type:      domain.DiagramShapeTypeEllipse,
				Left:      1,
				Top:       2,
				Width:     3,
				Height:    4,
				ScaleX:    1,
				ScaleY:    1,
				Fill:      "#111",
				Stroke:    "#222",
				Text:      "Updated",
				TextAlign: domain.DiagramShapeTextAlignRight,
				Order:     "order-2",
			},
		},
		{
			name:     "view forbidden",
			input:    updateShapeInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: new("new")},
			editErr:  domain.ErrDiagramForbidden,
			wantCode: errorCodeForbidden,
			wantText: msgForbidden,
		},
		{
			name:     "diagram not found",
			input:    updateShapeInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: new("new")},
			editErr:  domain.ErrDiagramNotFound,
			wantCode: errorCodeNotFound,
			wantText: msgDiagramNotFound,
		},
		{
			name:     "missing diagramId",
			input:    updateShapeInput{ShapeID: string(shapeID), Text: new("new")},
			wantCode: errorCodeValidation,
			wantText: "diagramId",
		},
		{
			name:     "missing shapeId",
			input:    updateShapeInput{DiagramID: string(diagramID), Text: new("new")},
			wantCode: errorCodeValidation,
			wantText: "shapeId",
		},
		{
			name:       "shape not found in diagram",
			input:      updateShapeInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: new("new")},
			expectInfo: true,
			infoRes:    domain.DiagramInfo{ID: diagramID},
			wantCode:   errorCodeNotFound,
			wantText:   msgShapeNotFound,
		},
		{
			name:       "image shape is read-only",
			input:      updateShapeInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: new("new")},
			expectInfo: true,
			infoRes: domain.DiagramInfo{
				ID: diagramID,
				Shapes: []domain.DiagramShape{{
					ID:   shapeID,
					Type: domain.DiagramShapeTypeImage,
					Text: "i",
					Img:  "image-1",
				}},
			},
			wantCode: errorCodeValidation,
			wantText: "только для чтения",
		},
		{
			name:       "invalid patch rejected",
			input:      updateShapeInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: new("   ")},
			expectInfo: true,
			infoRes:    infoWithExisting,
			wantCode:   errorCodeValidation,
			wantText:   "текст шейпа",
		},
		{
			name:       "info not found",
			input:      updateShapeInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: new("new")},
			expectInfo: true,
			infoErr:    domain.ErrDiagramNotFound,
			wantCode:   errorCodeNotFound,
			wantText:   msgDiagramNotFound,
		},
		{
			name:       "info internal error",
			input:      updateShapeInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: new("new")},
			expectInfo: true,
			infoErr:    errors.New("db failed"),
			wantCode:   errorCodeInternal,
			wantText:   msgInternal,
		},
		{
			name:         "upsert internal error",
			input:        updateShapeInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: new("new")},
			expectInfo:   true,
			infoRes:      infoWithExisting,
			expectUpsert: true,
			upsertErr:    errors.New("db failed"),
			wantCode:     errorCodeInternal,
			wantText:     msgInternal,
		},
		{
			name:     "missing claims",
			noClaims: true,
			input:    updateShapeInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: new("new")},
			wantCode: errorCodeInternal,
			wantText: msgInternal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var (
				gotShape    domain.DiagramShape
				infoCalls   int
				upsertCalls int
			)
			svc := &fakeDiagramService{}
			if tt.expectInfo {
				svc.infoByUserFn = func(
					_ context.Context,
					id domain.DiagramID,
					user domain.UserID,
				) (domain.DiagramInfo, error) {
					infoCalls++
					assert.Equal(t, userID, user)
					assert.Equal(t, diagramID, id)
					return tt.infoRes, tt.infoErr
				}
			}
			if tt.expectUpsert {
				svc.shapeUpsertFn = func(
					_ context.Context,
					user domain.UserID,
					id domain.DiagramID,
					shape domain.DiagramShape,
				) error {
					upsertCalls++
					assert.Equal(t, userID, user)
					assert.Equal(t, diagramID, id)
					gotShape = shape
					return tt.upsertErr
				}
			}

			perms := &fakePermissionService{
				editFn: func(_ context.Context, id domain.DiagramID, user domain.UserID) error {
					assert.Equal(t, diagramID, id)
					assert.Equal(t, userID, user)
					return tt.editErr
				},
			}

			tools := newTestTools(svc, perms, tt.sanitizer)
			res, out, err := tools.updateShape(testContext(tt.noClaims, userID), nil, tt.input)

			require.NoError(t, err)
			if tt.wantCode != "" {
				assertToolErrorCode(t, res, tt.wantCode, tt.wantText)
				if !tt.expectUpsert {
					assert.Zero(t, upsertCalls)
				}
				return
			}

			assert.Nil(t, res)
			assert.Equal(t, 1, infoCalls)
			assert.Equal(t, 1, upsertCalls)
			assert.Equal(t, tt.wantShape, gotShape)
			wantOut, convErr := shapeToMCP(tt.wantShape)
			require.NoError(t, convErr)
			assert.Equal(t, wantOut, out)
		})
	}
}

func TestTools_DeleteShape(t *testing.T) {
	userID := domain.UserID("user-1")
	diagramID := domain.DiagramID("diagram-1")
	shapeID := domain.ShapeID("shape-1")
	infoWithShape := domain.DiagramInfo{
		ID: diagramID,
		Shapes: []domain.DiagramShape{{
			ID:   shapeID,
			Type: domain.DiagramShapeTypeBox,
			Text: "box",
		}},
	}

	tests := []struct {
		name         string
		noClaims     bool
		input        deleteShapeInput
		editErr      error
		expectInfo   bool
		infoRes      domain.DiagramInfo
		infoErr      error
		expectDelete bool
		deleteErr    error
		wantOut      deleteShapeOut
		wantCode     string
		wantText     string
	}{
		{
			name:         "success",
			input:        deleteShapeInput{DiagramID: string(diagramID), ShapeID: string(shapeID)},
			expectInfo:   true,
			infoRes:      infoWithShape,
			expectDelete: true,
			wantOut:      deleteShapeOut{ShapeID: string(shapeID)},
		},
		{
			name:       "image is read-only",
			input:      deleteShapeInput{DiagramID: string(diagramID), ShapeID: string(shapeID)},
			expectInfo: true,
			infoRes: domain.DiagramInfo{
				ID: diagramID,
				Shapes: []domain.DiagramShape{{
					ID:   shapeID,
					Type: domain.DiagramShapeTypeImage,
					Img:  "image-1",
				}},
			},
			wantCode: errorCodeValidation,
			wantText: "только для чтения",
		},
		{
			name:       "shape not found",
			input:      deleteShapeInput{DiagramID: string(diagramID), ShapeID: string(shapeID)},
			expectInfo: true,
			infoRes:    domain.DiagramInfo{ID: diagramID},
			wantCode:   errorCodeNotFound,
			wantText:   msgShapeNotFound,
		},
		{
			name:     "view forbidden",
			input:    deleteShapeInput{DiagramID: string(diagramID), ShapeID: string(shapeID)},
			editErr:  domain.ErrDiagramForbidden,
			wantCode: errorCodeForbidden,
			wantText: msgForbidden,
		},
		{
			name:     "diagram not found",
			input:    deleteShapeInput{DiagramID: string(diagramID), ShapeID: string(shapeID)},
			editErr:  domain.ErrDiagramNotFound,
			wantCode: errorCodeNotFound,
			wantText: msgDiagramNotFound,
		},
		{
			name:     "missing diagramId",
			input:    deleteShapeInput{ShapeID: string(shapeID)},
			wantCode: errorCodeValidation,
			wantText: "diagramId",
		},
		{
			name:     "missing shapeId",
			input:    deleteShapeInput{DiagramID: string(diagramID)},
			wantCode: errorCodeValidation,
			wantText: "shapeId",
		},
		{
			name:       "info internal error",
			input:      deleteShapeInput{DiagramID: string(diagramID), ShapeID: string(shapeID)},
			expectInfo: true,
			infoErr:    errors.New("db failed"),
			wantCode:   errorCodeInternal,
			wantText:   msgInternal,
		},
		{
			name:         "delete internal error",
			input:        deleteShapeInput{DiagramID: string(diagramID), ShapeID: string(shapeID)},
			expectInfo:   true,
			infoRes:      infoWithShape,
			expectDelete: true,
			deleteErr:    errors.New("db failed"),
			wantCode:     errorCodeInternal,
			wantText:     msgInternal,
		},
		{
			name:     "missing claims",
			noClaims: true,
			input:    deleteShapeInput{DiagramID: string(diagramID), ShapeID: string(shapeID)},
			wantCode: errorCodeInternal,
			wantText: msgInternal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var deleteCalls int
			svc := &fakeDiagramService{}
			if tt.expectInfo {
				svc.infoByUserFn = func(
					_ context.Context,
					id domain.DiagramID,
					user domain.UserID,
				) (domain.DiagramInfo, error) {
					assert.Equal(t, userID, user)
					assert.Equal(t, diagramID, id)
					return tt.infoRes, tt.infoErr
				}
			}
			if tt.expectDelete {
				svc.shapeDeleteWithConnectionsFn = func(
					_ context.Context,
					user domain.UserID,
					id domain.DiagramID,
					gotShapeID domain.ShapeID,
				) error {
					deleteCalls++
					assert.Equal(t, userID, user)
					assert.Equal(t, diagramID, id)
					assert.Equal(t, shapeID, gotShapeID)
					return tt.deleteErr
				}
			}

			perms := &fakePermissionService{
				editFn: func(_ context.Context, id domain.DiagramID, user domain.UserID) error {
					assert.Equal(t, diagramID, id)
					assert.Equal(t, userID, user)
					return tt.editErr
				},
			}

			tools := newTestTools(svc, perms, nil)
			res, out, err := tools.deleteShape(testContext(tt.noClaims, userID), nil, tt.input)

			require.NoError(t, err)
			if tt.wantCode != "" {
				assertToolErrorCode(t, res, tt.wantCode, tt.wantText)
				if !tt.expectDelete {
					assert.Zero(t, deleteCalls)
				}
				return
			}

			assert.Nil(t, res)
			assert.Equal(t, 1, deleteCalls)
			assert.Equal(t, tt.wantOut, out)
		})
	}
}

func TestTools_CreateConnection(t *testing.T) {
	userID := domain.UserID("user-1")
	diagramID := domain.DiagramID("diagram-1")
	fromID := domain.ShapeID("shape-1")
	toID := domain.ShapeID("shape-2")

	tests := []struct {
		name         string
		noClaims     bool
		input        connectionInput
		editErr      error
		expectUpsert bool
		upsertErr    error
		wantOut      connectionOut
		wantCode     string
		wantText     string
	}{
		{
			name:         "success",
			input:        connectionInput{DiagramID: string(diagramID), FromShapeID: string(fromID), ToShapeID: string(toID)},
			expectUpsert: true,
			wantOut:      connectionOut{FromShapeID: string(fromID), ToShapeID: string(toID)},
		},
		{
			name:     "missing diagramId",
			input:    connectionInput{FromShapeID: string(fromID), ToShapeID: string(toID)},
			wantCode: errorCodeValidation,
			wantText: "diagramId",
		},
		{
			name:     "missing fromShapeId",
			input:    connectionInput{DiagramID: string(diagramID), ToShapeID: string(toID)},
			wantCode: errorCodeValidation,
			wantText: "fromShapeId",
		},
		{
			name:     "missing toShapeId",
			input:    connectionInput{DiagramID: string(diagramID), FromShapeID: string(fromID)},
			wantCode: errorCodeValidation,
			wantText: "toShapeId",
		},
		{
			name:     "view forbidden",
			input:    connectionInput{DiagramID: string(diagramID), FromShapeID: string(fromID), ToShapeID: string(toID)},
			editErr:  domain.ErrDiagramForbidden,
			wantCode: errorCodeForbidden,
			wantText: msgForbidden,
		},
		{
			name:     "diagram not found",
			input:    connectionInput{DiagramID: string(diagramID), FromShapeID: string(fromID), ToShapeID: string(toID)},
			editErr:  domain.ErrDiagramNotFound,
			wantCode: errorCodeNotFound,
			wantText: msgDiagramNotFound,
		},
		{
			name:         "shape not in diagram",
			input:        connectionInput{DiagramID: string(diagramID), FromShapeID: string(fromID), ToShapeID: string(toID)},
			expectUpsert: true,
			upsertErr:    diagram.ErrShapeNotInDiagram,
			wantCode:     errorCodeNotFound,
			wantText:     msgShapeNotFound,
		},
		{
			name:         "upsert internal error",
			input:        connectionInput{DiagramID: string(diagramID), FromShapeID: string(fromID), ToShapeID: string(toID)},
			expectUpsert: true,
			upsertErr:    errors.New("db failed"),
			wantCode:     errorCodeInternal,
			wantText:     msgInternal,
		},
		{
			name:     "missing claims",
			noClaims: true,
			input:    connectionInput{DiagramID: string(diagramID), FromShapeID: string(fromID), ToShapeID: string(toID)},
			wantCode: errorCodeInternal,
			wantText: msgInternal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotConnection domain.DiagramConnection
			upsertCalls := 0
			svc := &fakeDiagramService{}
			if tt.expectUpsert {
				svc.connectionUpsertFn = func(
					_ context.Context,
					user domain.UserID,
					id domain.DiagramID,
					connection domain.DiagramConnection,
				) error {
					upsertCalls++
					assert.Equal(t, userID, user)
					assert.Equal(t, diagramID, id)
					gotConnection = connection
					return tt.upsertErr
				}
			}

			perms := &fakePermissionService{
				editFn: func(_ context.Context, id domain.DiagramID, user domain.UserID) error {
					assert.Equal(t, diagramID, id)
					assert.Equal(t, userID, user)
					return tt.editErr
				},
			}

			tools := newTestTools(svc, perms, nil)
			res, out, err := tools.createConnection(testContext(tt.noClaims, userID), nil, tt.input)

			require.NoError(t, err)
			if tt.wantCode != "" {
				assertToolErrorCode(t, res, tt.wantCode, tt.wantText)
				if !tt.expectUpsert {
					assert.Zero(t, upsertCalls)
				}
				return
			}

			assert.Nil(t, res)
			assert.Equal(t, 1, upsertCalls)
			assert.Equal(t, domain.DiagramConnection{FromShapeID: fromID, ToShapeID: toID}, gotConnection)
			assert.Equal(t, tt.wantOut, out)
		})
	}
}

func TestTools_DeleteConnection(t *testing.T) {
	userID := domain.UserID("user-1")
	diagramID := domain.DiagramID("diagram-1")
	fromID := domain.ShapeID("shape-1")
	toID := domain.ShapeID("shape-2")
	infoWithShapes := domain.DiagramInfo{
		ID: diagramID,
		Shapes: []domain.DiagramShape{
			{ID: fromID, Type: domain.DiagramShapeTypeBox, Text: "from"},
			{ID: toID, Type: domain.DiagramShapeTypeBox, Text: "to"},
		},
	}

	tests := []struct {
		name         string
		noClaims     bool
		input        connectionInput
		editErr      error
		expectInfo   bool
		infoRes      domain.DiagramInfo
		infoErr      error
		expectDelete bool
		deleteErr    error
		wantOut      connectionOut
		wantCode     string
		wantText     string
	}{
		{
			name:         "success",
			input:        connectionInput{DiagramID: string(diagramID), FromShapeID: string(fromID), ToShapeID: string(toID)},
			expectInfo:   true,
			infoRes:      infoWithShapes,
			expectDelete: true,
			wantOut:      connectionOut{FromShapeID: string(fromID), ToShapeID: string(toID)},
		},
		{
			name:       "missing from shape",
			input:      connectionInput{DiagramID: string(diagramID), FromShapeID: string(fromID), ToShapeID: string(toID)},
			expectInfo: true,
			infoRes: domain.DiagramInfo{
				ID:     diagramID,
				Shapes: []domain.DiagramShape{{ID: toID, Type: domain.DiagramShapeTypeBox, Text: "to"}},
			},
			wantCode: errorCodeNotFound,
			wantText: msgShapeNotFound,
		},
		{
			name:       "missing to shape",
			input:      connectionInput{DiagramID: string(diagramID), FromShapeID: string(fromID), ToShapeID: string(toID)},
			expectInfo: true,
			infoRes: domain.DiagramInfo{
				ID:     diagramID,
				Shapes: []domain.DiagramShape{{ID: fromID, Type: domain.DiagramShapeTypeBox, Text: "from"}},
			},
			wantCode: errorCodeNotFound,
			wantText: msgShapeNotFound,
		},
		{
			name:     "view forbidden",
			input:    connectionInput{DiagramID: string(diagramID), FromShapeID: string(fromID), ToShapeID: string(toID)},
			editErr:  domain.ErrDiagramForbidden,
			wantCode: errorCodeForbidden,
			wantText: msgForbidden,
		},
		{
			name:     "missing diagramId",
			input:    connectionInput{FromShapeID: string(fromID), ToShapeID: string(toID)},
			wantCode: errorCodeValidation,
			wantText: "diagramId",
		},
		{
			name:     "missing fromShapeId",
			input:    connectionInput{DiagramID: string(diagramID), ToShapeID: string(toID)},
			wantCode: errorCodeValidation,
			wantText: "fromShapeId",
		},
		{
			name:     "missing toShapeId",
			input:    connectionInput{DiagramID: string(diagramID), FromShapeID: string(fromID)},
			wantCode: errorCodeValidation,
			wantText: "toShapeId",
		},
		{
			name:       "info internal error",
			input:      connectionInput{DiagramID: string(diagramID), FromShapeID: string(fromID), ToShapeID: string(toID)},
			expectInfo: true,
			infoErr:    errors.New("db failed"),
			wantCode:   errorCodeInternal,
			wantText:   msgInternal,
		},
		{
			name:         "delete internal error",
			input:        connectionInput{DiagramID: string(diagramID), FromShapeID: string(fromID), ToShapeID: string(toID)},
			expectInfo:   true,
			infoRes:      infoWithShapes,
			expectDelete: true,
			deleteErr:    errors.New("db failed"),
			wantCode:     errorCodeInternal,
			wantText:     msgInternal,
		},
		{
			name:     "missing claims",
			noClaims: true,
			input:    connectionInput{DiagramID: string(diagramID), FromShapeID: string(fromID), ToShapeID: string(toID)},
			wantCode: errorCodeInternal,
			wantText: msgInternal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotConnection domain.DiagramConnection
			deleteCalls := 0
			svc := &fakeDiagramService{}
			if tt.expectInfo {
				svc.infoByUserFn = func(
					_ context.Context,
					id domain.DiagramID,
					user domain.UserID,
				) (domain.DiagramInfo, error) {
					assert.Equal(t, userID, user)
					assert.Equal(t, diagramID, id)
					return tt.infoRes, tt.infoErr
				}
			}
			if tt.expectDelete {
				svc.connectionDeleteFn = func(
					_ context.Context,
					user domain.UserID,
					id domain.DiagramID,
					connection domain.DiagramConnection,
				) error {
					deleteCalls++
					assert.Equal(t, userID, user)
					assert.Equal(t, diagramID, id)
					gotConnection = connection
					return tt.deleteErr
				}
			}

			perms := &fakePermissionService{
				editFn: func(_ context.Context, id domain.DiagramID, user domain.UserID) error {
					assert.Equal(t, diagramID, id)
					assert.Equal(t, userID, user)
					return tt.editErr
				},
			}

			tools := newTestTools(svc, perms, nil)
			res, out, err := tools.deleteConnection(testContext(tt.noClaims, userID), nil, tt.input)

			require.NoError(t, err)
			if tt.wantCode != "" {
				assertToolErrorCode(t, res, tt.wantCode, tt.wantText)
				if !tt.expectDelete {
					assert.Zero(t, deleteCalls)
				}
				return
			}

			assert.Nil(t, res)
			assert.Equal(t, 1, deleteCalls)
			assert.Equal(t, domain.DiagramConnection{FromShapeID: fromID, ToShapeID: toID}, gotConnection)
			assert.Equal(t, tt.wantOut, out)
		})
	}
}
