package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/domain"
)

func TestShapeTypeMappings(t *testing.T) {
	tests := []struct {
		name          string
		mcpType       string
		wantDomain    domain.DiagramShapeType
		wantEditable  bool
		domainType    domain.DiagramShapeType
		wantMCPType   string
		wantMCPTypeOK bool
	}{
		{
			name:          "square",
			mcpType:       "square",
			wantDomain:    domain.DiagramShapeTypeSquare,
			wantEditable:  true,
			domainType:    domain.DiagramShapeTypeSquare,
			wantMCPType:   "square",
			wantMCPTypeOK: true,
		},
		{
			name:          "ellipse",
			mcpType:       "ellipse",
			wantDomain:    domain.DiagramShapeTypeEllipse,
			wantEditable:  true,
			domainType:    domain.DiagramShapeTypeEllipse,
			wantMCPType:   "ellipse",
			wantMCPTypeOK: true,
		},
		{
			name:          "diamond",
			mcpType:       "diamond",
			wantDomain:    domain.DiagramShapeTypeDiamond,
			wantEditable:  true,
			domainType:    domain.DiagramShapeTypeDiamond,
			wantMCPType:   "diamond",
			wantMCPTypeOK: true,
		},
		{
			name:          "box",
			mcpType:       "box",
			wantDomain:    domain.DiagramShapeTypeBox,
			wantEditable:  true,
			domainType:    domain.DiagramShapeTypeBox,
			wantMCPType:   "box",
			wantMCPTypeOK: true,
		},
		{
			name:          "text",
			mcpType:       "text",
			wantDomain:    domain.DiagramShapeTypeText,
			wantEditable:  true,
			domainType:    domain.DiagramShapeTypeText,
			wantMCPType:   "text",
			wantMCPTypeOK: true,
		},
		{
			name:          "image is read-only",
			mcpType:       "image",
			wantDomain:    domain.DiagramShapeTypeImage,
			wantEditable:  false,
			domainType:    domain.DiagramShapeTypeImage,
			wantMCPType:   "image",
			wantMCPTypeOK: true,
		},
		{name: "legacy circle", mcpType: "", wantDomain: "", wantEditable: false, domainType: "CIRCLE", wantMCPType: "ellipse", wantMCPTypeOK: true},
		{name: "unknown", mcpType: "star", wantDomain: "", wantEditable: false, domainType: "UNKNOWN", wantMCPType: "", wantMCPTypeOK: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.mcpType != "" {
				gotDomain, ok := domainShapeTypeFromMCP(tt.mcpType)
				assert.Equal(t, tt.wantDomain, gotDomain)
				assert.Equal(t, tt.wantDomain != "", ok)

				editableType, err := editableShapeTypeFromMCP(tt.mcpType)
				if tt.wantEditable {
					require.NoError(t, err)
					assert.Equal(t, tt.wantDomain, editableType)
				} else {
					require.Error(t, err)
					assert.Equal(t, errorCodeValidation, classifyToolError(err).code)
				}
			}

			if tt.domainType != "" {
				gotMCP, ok := mcpShapeTypeFromDomain(tt.domainType)
				assert.Equal(t, tt.wantMCPType, gotMCP)
				assert.Equal(t, tt.wantMCPTypeOK, ok)
			}
		})
	}
}

func TestTextAlignMappings(t *testing.T) {
	tests := []struct {
		name       string
		mcpValue   string
		wantDomain domain.DiagramShapeTextAlign
		wantOK     bool
		domainVal  domain.DiagramShapeTextAlign
		wantMCP    string
	}{
		{
			name:       "empty defaults to center",
			mcpValue:   "",
			wantDomain: domain.DiagramShapeTextAlignCenter,
			wantOK:     true,
			domainVal:  "",
			wantMCP:    "center",
		},
		{
			name:       "center",
			mcpValue:   "center",
			wantDomain: domain.DiagramShapeTextAlignCenter,
			wantOK:     true,
			domainVal:  domain.DiagramShapeTextAlignCenter,
			wantMCP:    "center",
		},
		{
			name:       "left",
			mcpValue:   "left",
			wantDomain: domain.DiagramShapeTextAlignLeft,
			wantOK:     true,
			domainVal:  domain.DiagramShapeTextAlignLeft,
			wantMCP:    "left",
		},
		{
			name:       "right",
			mcpValue:   "right",
			wantDomain: domain.DiagramShapeTextAlignRight,
			wantOK:     true,
			domainVal:  domain.DiagramShapeTextAlignRight,
			wantMCP:    "right",
		},
		{name: "unknown", mcpValue: "justify", wantOK: false, domainVal: "unknown", wantMCP: "center"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := domainTextAlignFromMCP(tt.mcpValue)
			assert.Equal(t, tt.wantDomain, got)
			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.wantMCP, mcpTextAlignFromDomain(tt.domainVal))
		})
	}
}

func TestShapeFromInput(t *testing.T) {
	stripBold := sanitizerFunc(func(s string) string {
		return strings.NewReplacer("<b>", "", "</b>", "").Replace(s)
	})

	tests := []struct {
		name      string
		input     createShapeInput
		sanitizer domain.TextSanitizer
		want      domain.DiagramShape
		wantErr   string
	}{
		{
			name: "defaults",
			input: createShapeInput{
				Type: "box",
				X:    new(10.0),
				Y:    new(20.0),
				Text: "hello",
			},
			want: domain.DiagramShape{
				ID:        "shape-1",
				Type:      domain.DiagramShapeTypeBox,
				Left:      10,
				Top:       20,
				Width:     100,
				Height:    100,
				ScaleX:    1,
				ScaleY:    1,
				Fill:      defaultShapeFill,
				Stroke:    defaultShapeStroke,
				Text:      "hello",
				TextAlign: domain.DiagramShapeTextAlignCenter,
			},
		},
		{
			name: "explicit fields and sanitized text",
			input: createShapeInput{
				Type:      "text",
				X:         new(-5.5),
				Y:         new(15.5),
				Width:     new(50.0),
				Height:    new(60.0),
				Text:      "<b> hi </b>",
				Fill:      "#f00",
				Stroke:    "#0f0",
				TextAlign: "right",
				Order:     "order-2",
			},
			sanitizer: stripBold,
			want: domain.DiagramShape{
				ID:        "shape-1",
				Type:      domain.DiagramShapeTypeText,
				Left:      -5.5,
				Top:       15.5,
				Width:     50,
				Height:    60,
				ScaleX:    1,
				ScaleY:    1,
				Fill:      "#f00",
				Stroke:    "#0f0",
				Text:      " hi ",
				TextAlign: domain.DiagramShapeTextAlignRight,
				Order:     "order-2",
			},
		},
		{
			name:    "unsupported type",
			input:   createShapeInput{Type: "star", X: new(0.0), Y: new(0.0), Text: "x"},
			wantErr: "неподдерживаемый тип",
		},
		{
			name:    "image is read-only",
			input:   createShapeInput{Type: "image", X: new(0.0), Y: new(0.0), Text: "x"},
			wantErr: "только для чтения",
		},
		{
			name:    "missing x",
			input:   createShapeInput{Type: "box", Y: new(0.0), Text: "x"},
			wantErr: "координаты x и y",
		},
		{
			name:    "missing y",
			input:   createShapeInput{Type: "box", X: new(0.0), Text: "x"},
			wantErr: "координаты x и y",
		},
		{
			name:    "empty text",
			input:   createShapeInput{Type: "box", X: new(0.0), Y: new(0.0), Text: ""},
			wantErr: "текст шейпа",
		},
		{
			name:    "whitespace only text",
			input:   createShapeInput{Type: "box", X: new(0.0), Y: new(0.0), Text: "   \n\t"},
			wantErr: "текст шейпа",
		},
		{
			name:      "text empty after sanitize",
			input:     createShapeInput{Type: "box", X: new(0.0), Y: new(0.0), Text: "<b>  </b>"},
			sanitizer: stripBold,
			wantErr:   "текст шейпа",
		},
		{
			name:    "bad textAlign",
			input:   createShapeInput{Type: "box", X: new(0.0), Y: new(0.0), Text: "x", TextAlign: "justify"},
			wantErr: "textAlign",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sanitizer := tt.sanitizer
			if sanitizer == nil {
				sanitizer = identitySanitizer{}
			}

			got, err := shapeFromInput(tt.input, "shape-1", sanitizer)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Equal(t, errorCodeValidation, classifyToolError(err).code)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUpdateShapeFromInput(t *testing.T) {
	existing := domain.DiagramShape{
		ID:        "shape-1",
		Type:      domain.DiagramShapeTypeBox,
		Left:      10,
		Top:       20,
		Width:     30,
		Height:    40,
		ScaleX:    1,
		ScaleY:    2,
		Fill:      "#fff",
		Stroke:    "#000",
		Text:      "old",
		TextAlign: domain.DiagramShapeTextAlignLeft,
		Order:     "order-1",
	}

	tests := []struct {
		name     string
		existing domain.DiagramShape
		input    updateShapeInput
		want     domain.DiagramShape
		wantErr  string
	}{
		{
			name:     "only text changes",
			existing: existing,
			input: updateShapeInput{
				ShapeID: "shape-1",
				Text:    new("new"),
			},
			want: func() domain.DiagramShape {
				out := existing
				out.Text = "new"
				return out
			}(),
		},
		{
			name:     "all fields change",
			existing: existing,
			input: updateShapeInput{
				ShapeID:   "shape-1",
				Type:      new("ellipse"),
				X:         new(1.0),
				Y:         new(2.0),
				Width:     new(3.0),
				Height:    new(4.0),
				Text:      new("updated"),
				Fill:      new("#123"),
				Stroke:    new("#456"),
				TextAlign: new("center"),
				Order:     new("order-2"),
			},
			want: domain.DiagramShape{
				ID:        "shape-1",
				Type:      domain.DiagramShapeTypeEllipse,
				Left:      1,
				Top:       2,
				Width:     3,
				Height:    4,
				ScaleX:    1,
				ScaleY:    2,
				Fill:      "#123",
				Stroke:    "#456",
				Text:      "updated",
				TextAlign: domain.DiagramShapeTextAlignCenter,
				Order:     "order-2",
			},
		},
		{
			name: "legacy circle is normalized",
			existing: domain.DiagramShape{
				ID:   "shape-1",
				Type: "CIRCLE",
				Text: "circle",
			},
			input: updateShapeInput{ShapeID: "shape-1"},
			want: domain.DiagramShape{
				ID:   "shape-1",
				Type: domain.DiagramShapeTypeEllipse,
				Text: "circle",
			},
		},
		{
			name: "image cannot be updated",
			existing: domain.DiagramShape{
				ID:   "shape-img",
				Type: domain.DiagramShapeTypeImage,
				Text: "i",
				Img:  "image-1",
			},
			input:   updateShapeInput{ShapeID: "shape-img", Text: new("new")},
			wantErr: "только для чтения",
		},
		{
			name:     "changing type to image rejected",
			existing: existing,
			input: updateShapeInput{
				ShapeID: "shape-1",
				Type:    new("image"),
			},
			wantErr: "только для чтения",
		},
		{
			name:     "empty text rejected",
			existing: existing,
			input: updateShapeInput{
				ShapeID: "shape-1",
				Text:    new("  "),
			},
			wantErr: "текст шейпа",
		},
		{
			name:     "unsupported type rejected",
			existing: existing,
			input: updateShapeInput{
				ShapeID: "shape-1",
				Type:    new("star"),
			},
			wantErr: "неподдерживаемый тип",
		},
		{
			name:     "bad textAlign rejected",
			existing: existing,
			input: updateShapeInput{
				ShapeID:   "shape-1",
				TextAlign: new("justify"),
			},
			wantErr: "textAlign",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := updateShapeFromInput(tt.input, tt.existing, identitySanitizer{})
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Equal(t, errorCodeValidation, classifyToolError(err).code)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestBatchShapeConverters(t *testing.T) {
	tests := []struct {
		name     string
		input    batchShapeInput
		id       domain.ShapeID
		existing domain.DiagramShape
		update   bool
		want     domain.DiagramShape
		wantErr  string
	}{
		{
			name: "create with defaults",
			input: batchShapeInput{
				Type: new("diamond"),
				X:    new(1.0),
				Y:    new(2.0),
				Text: new("new"),
			},
			id: "new-id",
			want: domain.DiagramShape{
				ID:        "new-id",
				Type:      domain.DiagramShapeTypeDiamond,
				Left:      1,
				Top:       2,
				Width:     100,
				Height:    100,
				ScaleX:    1,
				ScaleY:    1,
				Fill:      defaultShapeFill,
				Stroke:    defaultShapeStroke,
				Text:      "new",
				TextAlign: domain.DiagramShapeTextAlignCenter,
			},
		},
		{
			name: "create with explicit fields",
			input: batchShapeInput{
				Type:      new("square"),
				X:         new(3.0),
				Y:         new(4.0),
				Width:     new(5.0),
				Height:    new(6.0),
				Text:      new("square"),
				Fill:      new("#fff"),
				Stroke:    new("#000"),
				TextAlign: new("left"),
				Order:     new("order-1"),
			},
			id: "new-id",
			want: domain.DiagramShape{
				ID:        "new-id",
				Type:      domain.DiagramShapeTypeSquare,
				Left:      3,
				Top:       4,
				Width:     5,
				Height:    6,
				ScaleX:    1,
				ScaleY:    1,
				Fill:      "#fff",
				Stroke:    "#000",
				Text:      "square",
				TextAlign: domain.DiagramShapeTextAlignLeft,
				Order:     "order-1",
			},
		},
		{
			name:    "create missing type",
			input:   batchShapeInput{X: new(0.0), Y: new(0.0), Text: new("x")},
			wantErr: "type",
		},
		{
			name:    "create missing coordinates",
			input:   batchShapeInput{Type: new("box"), Text: new("x")},
			wantErr: "координаты",
		},
		{
			name:    "create missing text",
			input:   batchShapeInput{Type: new("box"), X: new(0.0), Y: new(0.0)},
			wantErr: "текст шейпа",
		},
		{
			name: "create image rejected",
			input: batchShapeInput{
				Type: new("image"),
				X:    new(0.0),
				Y:    new(0.0),
				Text: new("x"),
			},
			wantErr: "только для чтения",
		},
		{
			name: "update only text",
			input: batchShapeInput{
				ID:   "shape-1",
				Text: new("updated"),
			},
			existing: domain.DiagramShape{
				ID:    "shape-1",
				Type:  domain.DiagramShapeTypeBox,
				Left:  10,
				Top:   20,
				Text:  "old",
				Order: "order-1",
			},
			update: true,
			want: domain.DiagramShape{
				ID:    "shape-1",
				Type:  domain.DiagramShapeTypeBox,
				Left:  10,
				Top:   20,
				Text:  "updated",
				Order: "order-1",
			},
		},
		{
			name: "update image rejected",
			input: batchShapeInput{
				ID:   "shape-img",
				Text: new("updated"),
			},
			existing: domain.DiagramShape{
				ID:   "shape-img",
				Type: domain.DiagramShapeTypeImage,
				Img:  "image-1",
			},
			update:  true,
			wantErr: "только для чтения",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var (
				got domain.DiagramShape
				err error
			)
			if tt.update {
				got, err = batchUpdateShapeFromInput(tt.input, tt.existing, identitySanitizer{})
			} else {
				got, err = batchShapeFromInput(tt.input, tt.id, identitySanitizer{})
			}

			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Equal(t, errorCodeValidation, classifyToolError(err).code)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestShapeToMCP(t *testing.T) {
	tests := []struct {
		name         string
		input        domain.DiagramShape
		want         shapeOut
		wantErr      bool
		wantNoSecret bool
	}{
		{
			name: "regular shape with default dimensions",
			input: domain.DiagramShape{
				ID:        "shape-1",
				Type:      domain.DiagramShapeTypeBox,
				Left:      1,
				Top:       2,
				Text:      "box",
				Fill:      "#fff",
				Stroke:    "#000",
				TextAlign: domain.DiagramShapeTextAlignRight,
				Order:     "order-1",
			},
			want: shapeOut{
				ID:        "shape-1",
				Type:      "box",
				X:         1,
				Y:         2,
				Width:     100,
				Height:    100,
				Text:      "box",
				Fill:      "#fff",
				Stroke:    "#000",
				TextAlign: "right",
				Order:     "order-1",
			},
		},
		{
			name: "legacy circle maps to ellipse",
			input: domain.DiagramShape{
				ID:     "shape-1",
				Type:   "CIRCLE",
				Width:  30,
				Height: 40,
				Text:   "circle",
			},
			want: shapeOut{
				ID:        "shape-1",
				Type:      "ellipse",
				Width:     30,
				Height:    40,
				Text:      "circle",
				TextAlign: "center",
			},
		},
		{
			name: "image shape exposes imageId without preview",
			input: domain.DiagramShape{
				ID:     "shape-img",
				Type:   domain.DiagramShapeTypeImage,
				Width:  10,
				Height: 20,
				Text:   "i",
				Img:    "image-1",
				Pv:     "data:image/jpeg;base64,secret",
			},
			want: shapeOut{
				ID:        "shape-img",
				Type:      "image",
				Width:     10,
				Height:    20,
				Text:      "i",
				TextAlign: "center",
				ImageID:   "image-1",
			},
			wantNoSecret: true,
		},
		{
			name: "unknown type",
			input: domain.DiagramShape{
				ID:   "shape-1",
				Type: "UNKNOWN",
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := shapeToMCP(tt.input)
			if tt.wantErr {
				require.Error(t, err)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)

			if tt.wantNoSecret {
				raw, marshalErr := json.Marshal(got)
				require.NoError(t, marshalErr)
				assert.NotContains(t, string(raw), "secret")
				assert.NotContains(t, string(raw), `"preview"`)
				assert.NotContains(t, string(raw), `"pv"`)
				assert.Contains(t, string(raw), `"imageId":"image-1"`)
			}
		})
	}
}

func TestDiagramInfoToMCP(t *testing.T) {
	info := domain.DiagramInfo{
		ID:         "diagram-1",
		Title:      "Diagram",
		Permission: domain.DiagramCollaboratorPermissionView,
		Shapes: []domain.DiagramShape{
			{
				ID:     "shape-1",
				Type:   domain.DiagramShapeTypeBox,
				Left:   1,
				Top:    2,
				Width:  3,
				Height: 4,
				Text:   "box",
			},
			{
				ID:     "shape-img",
				Type:   domain.DiagramShapeTypeImage,
				Left:   5,
				Top:    6,
				Width:  7,
				Height: 8,
				Text:   "i",
				Img:    "image-1",
				Pv:     "secret",
			},
		},
		Connections: []domain.DiagramConnection{
			{FromShapeID: "shape-1", ToShapeID: "shape-img"},
		},
		ShapeCommentStats: []domain.DiagramShapeCommentStat{
			{ShapeID: "shape-1", CommentCount: 3, UnreadCount: 1},
		},
	}

	got, err := diagramInfoToMCP(info)
	require.NoError(t, err)

	assert.Equal(t, "diagram-1", got.ID)
	assert.Equal(t, "Diagram", got.Title)
	assert.Equal(t, "VIEW", got.Permission)
	require.Len(t, got.Shapes, 2)
	assert.Equal(t, "shape-1", got.Shapes[0].ID)
	assert.Equal(t, "box", got.Shapes[0].Type)
	assert.Equal(t, "image", got.Shapes[1].Type)
	assert.Equal(t, "image-1", got.Shapes[1].ImageID)
	assert.Equal(t, []connectionOut{{FromShapeID: "shape-1", ToShapeID: "shape-img"}}, got.Connections)
	assert.Equal(t, []commentStatsOut{{ShapeID: "shape-1", CommentCount: 3, UnreadCount: 1}}, got.CommentStats)

	_, err = diagramInfoToMCP(domain.DiagramInfo{
		ID:     "diagram-1",
		Shapes: []domain.DiagramShape{{ID: "shape-1", Type: "UNKNOWN"}},
	})
	require.Error(t, err)
}

func TestMiscConverters(t *testing.T) {
	comment := domain.DiagramComment{
		ID:        "comment-1",
		UserID:    "user-1",
		UserName:  "Alice",
		Text:      "hi",
		CreatedAt: testTime(),
		IsUnread:  true,
	}
	assert.Equal(t, commentOut{
		ID:        "comment-1",
		UserID:    "user-1",
		UserName:  "Alice",
		Text:      "hi",
		CreatedAt: testTime().Format("2006-01-02T15:04:05Z07:00"),
		IsUnread:  true,
	}, commentToMCP(comment))

	comments := commentsToMCP(nil)
	assert.NotNil(t, comments)
	assert.Empty(t, comments)

	diagram := domain.Diagram{
		ID:         "diagram-1",
		Title:      "Title",
		Permission: domain.DiagramCollaboratorPermissionOwner,
	}
	assert.Equal(t, diagramCreatedOut{
		ID:         "diagram-1",
		Title:      "Title",
		Permission: "OWNER",
	}, diagramToMCP(diagram))

	list := diagramListToMCP(nil)
	assert.NotNil(t, list.Diagrams)
	assert.Empty(t, list.Diagrams)

	list = diagramListToMCP([]domain.Diagram{
		{
			ID:                 "diagram-1",
			Title:              "Mine",
			Permission:         domain.DiagramCollaboratorPermissionOwner,
			UnreadCommentCount: 2,
		},
	})
	assert.Equal(t, listDiagramsOut{Diagrams: []diagramListItemOut{
		{ID: "diagram-1", Title: "Mine", Permission: "OWNER", UnreadCommentCount: 2},
	}}, list)

	_, err := shapeToMCP(domain.DiagramShape{Type: "UNKNOWN"})
	require.Error(t, err)
}
