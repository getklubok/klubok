package domain

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDiagramShapeWire(t *testing.T) {
	tests := []struct {
		name    string
		tp      DiagramShapeType
		want    string
		wantErr bool
	}{
		{name: "square", tp: DiagramShapeTypeSquare, want: "S"},
		{name: "ellipse", tp: DiagramShapeTypeEllipse, want: "E"},
		{name: "diamond", tp: DiagramShapeTypeDiamond, want: "D"},
		{name: "box", tp: DiagramShapeTypeBox, want: "B"},
		{name: "text", tp: DiagramShapeTypeText, want: "T"},
		{name: "image", tp: DiagramShapeTypeImage, want: "I"},
		{name: "legacy circle from old rows", tp: "CIRCLE", want: "E"},
		{name: "unknown type", tp: "TRIANGLE", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shape := DiagramShape{ID: ShapeID("01ARZ3NDEKTSV4RRFFQ69G5FAV"), Type: tt.tp}

			wire, err := shape.Wire()
			if tt.wantErr {
				require.Error(t, err)
				assert.Empty(t, wire)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, wire.Type)
		})
	}
}

func TestDiagramShapeValidate(t *testing.T) {
	const imageID = "01KM5CJP5ZHAGX8MJ0CN6988AF"

	tests := []struct {
		name    string
		shape   DiagramShape
		wantErr bool
	}{
		{
			name:  "square without img",
			shape: DiagramShape{Type: DiagramShapeTypeSquare},
		},
		{
			name:  "ellipse without img",
			shape: DiagramShape{Type: DiagramShapeTypeEllipse},
		},
		{
			name:  "diamond without img",
			shape: DiagramShape{Type: DiagramShapeTypeDiamond},
		},
		{
			name:  "box without img",
			shape: DiagramShape{Type: DiagramShapeTypeBox},
		},
		{
			name:  "text without img",
			shape: DiagramShape{Type: DiagramShapeTypeText},
		},
		{
			name:    "square with img",
			shape:   DiagramShape{Type: DiagramShapeTypeSquare, Img: imageID},
			wantErr: true,
		},
		{
			name:    "text with img",
			shape:   DiagramShape{Type: DiagramShapeTypeText, Img: imageID},
			wantErr: true,
		},
		{
			name:  "image with valid img",
			shape: DiagramShape{Type: DiagramShapeTypeImage, Img: imageID},
		},
		{
			name:    "image without img",
			shape:   DiagramShape{Type: DiagramShapeTypeImage},
			wantErr: true,
		},
		{
			name:    "image with invalid img",
			shape:   DiagramShape{Type: DiagramShapeTypeImage, Img: "not-an-ulid"},
			wantErr: true,
		},
		{
			name:    "unknown type without img",
			shape:   DiagramShape{Type: DiagramShapeType("TRIANGLE")},
			wantErr: true,
		},
		{
			name:    "empty type",
			shape:   DiagramShape{},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.shape.Validate()
			if tt.wantErr {
				require.ErrorIs(t, err, ErrInvalidShape)

				return
			}

			require.NoError(t, err)
		})
	}
}

// Wire-формат совпадает со схемой DiagramShape из openapi: компактный tp,
// img и pv отсутствуют, когда пусты.
func TestDiagramShapeWireJSON(t *testing.T) {
	shape := DiagramShape{
		ID:     ShapeID("01ARZ3NDEKTSV4RRFFQ69G5FAV"),
		Type:   DiagramShapeTypeBox,
		Left:   10.5,
		Top:    20.5,
		Width:  100,
		Height: 50,
		ScaleX: 1,
		ScaleY: 1,
		Fill:   "#FF0000",
		Stroke: "#000000",
		Text:   "box",
		Order:  "1",
	}

	wire, err := shape.Wire()
	require.NoError(t, err)

	raw, err := json.Marshal(wire)
	require.NoError(t, err)

	assert.JSONEq(t, `{
		"id": "01ARZ3NDEKTSV4RRFFQ69G5FAV",
		"tp": "B",
		"l": 10.5,
		"t": 20.5,
		"w": 100,
		"h": 50,
		"sx": 1,
		"sy": 1,
		"fc": "#FF0000",
		"sc": "#000000",
		"txt": "box",
		"o": "1"
	}`, string(raw))

	// Image-шейп с preview: img и pv попадают в payload.
	image := DiagramShape{
		ID:   ShapeID("01ARZ3NDEKTSV4RRFFQ69G5FAV"),
		Type: DiagramShapeTypeImage,
		Img:  "01ARZ3NDEKTSV4RRFFQ69G5FAV",
		Pv:   "data:image/jpeg;base64,abc",
	}

	wire, err = image.Wire()
	require.NoError(t, err)

	raw, err = json.Marshal(wire)
	require.NoError(t, err)

	assert.JSONEq(t, `{
		"id": "01ARZ3NDEKTSV4RRFFQ69G5FAV",
		"tp": "I",
		"l": 0,
		"t": 0,
		"w": 0,
		"h": 0,
		"sx": 0,
		"sy": 0,
		"fc": "",
		"sc": "",
		"txt": "",
		"o": "",
		"img": "01ARZ3NDEKTSV4RRFFQ69G5FAV",
		"pv": "data:image/jpeg;base64,abc"
	}`, string(raw))
}
