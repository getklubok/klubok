package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/domain"
)

func marshalKlubokJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}

	return string(raw)
}

func klubokTestFile(overrides map[string]any) map[string]any {
	file := map[string]any{
		"source":      klubokFileSource,
		"type":        klubokFileType,
		"version":     1,
		"title":       "Diagram",
		"shapes":      []any{},
		"connections": []any{},
	}
	maps.Copy(file, overrides)

	return file
}

func TestParseKlubok(t *testing.T) {
	stripBold := sanitizerFunc(func(s string) string {
		return strings.NewReplacer("<b>", "", "</b>", "").Replace(s)
	})

	tests := []struct {
		name        string
		content     string
		sanitizer   domain.TextSanitizer
		wantCode    string
		wantText    string
		checkResult func(t *testing.T, info domain.DiagramInfo)
	}{
		{
			name: "valid file imports regular shapes and drops image and dangling connections",
			content: marshalKlubokJSON(klubokTestFile(map[string]any{
				"title": "<b>  My Diagram  </b>",
				"shapes": []any{
					map[string]any{
						"id": 1, "type": "square", "left": 1.5, "top": 2.5,
						"width": 10.0, "height": 20.0, "fill": "#111", "stroke": "#222",
						"text": "square", "textAlign": "left", "order": "order-1",
					},
					map[string]any{
						"id": 2, "type": "ellipse", "left": -1.0, "top": 3.0,
						"width": 30.0, "height": 40.0, "fill": "#333", "stroke": "#444",
						"text": "ellipse", "textAlign": "center", "order": "order-2",
					},
					map[string]any{
						"id": 3, "type": "diamond", "text": "diamond",
					},
					map[string]any{
						"id": 4, "type": "box", "text": "<b>box</b>", "textAlign": "right",
					},
					map[string]any{
						"id": 5, "type": "text", "text": "text",
					},
					map[string]any{
						"id": 6, "type": "image", "text": "",
					},
				},
				"connections": []any{
					[]int{1, 2},
					[]int{2, 6},
					[]int{6, 1},
					[]int{1, 42},
				},
			})),
			sanitizer: stripBold,
			checkResult: func(t *testing.T, info domain.DiagramInfo) {
				t.Helper()
				assert.Equal(t, "  My Diagram  ", info.Title)
				require.Len(t, info.Shapes, 5)

				wantTypes := []domain.DiagramShapeType{
					domain.DiagramShapeTypeSquare,
					domain.DiagramShapeTypeEllipse,
					domain.DiagramShapeTypeDiamond,
					domain.DiagramShapeTypeBox,
					domain.DiagramShapeTypeText,
				}
				for i, wantType := range wantTypes {
					assert.Equal(t, wantType, info.Shapes[i].Type)
					assert.True(t, domain.IsID(info.Shapes[i].ID.String()))
					assert.InDelta(t, defaultScale, info.Shapes[i].ScaleX, 1e-9)
					assert.InDelta(t, defaultScale, info.Shapes[i].ScaleY, 1e-9)
				}

				first := info.Shapes[0]
				assert.InDelta(t, 1.5, first.Left, 1e-9)
				assert.InDelta(t, 2.5, first.Top, 1e-9)
				assert.InDelta(t, 10.0, first.Width, 1e-9)
				assert.InDelta(t, 20.0, first.Height, 1e-9)
				assert.Equal(t, "#111", first.Fill)
				assert.Equal(t, "#222", first.Stroke)
				assert.Equal(t, "square", first.Text)
				assert.Equal(t, domain.DiagramShapeTextAlignLeft, first.TextAlign)
				assert.Equal(t, "order-1", first.Order)

				assert.Equal(t, "box", info.Shapes[3].Text)
				assert.Equal(t, domain.DiagramShapeTextAlignRight, info.Shapes[3].TextAlign)
				assert.Equal(t, domain.DiagramShapeTextAlignCenter, info.Shapes[4].TextAlign)

				require.Len(t, info.Connections, 1)
				assert.Equal(t, info.Shapes[0].ID, info.Connections[0].FromShapeID)
				assert.Equal(t, info.Shapes[1].ID, info.Connections[0].ToShapeID)
			},
		},
		{
			name: "empty file with only source and type succeeds without shapes",
			content: marshalKlubokJSON(klubokTestFile(map[string]any{
				"title": "Empty",
			})),
			checkResult: func(t *testing.T, info domain.DiagramInfo) {
				t.Helper()
				assert.Equal(t, "Empty", info.Title)
				assert.NotNil(t, info.Shapes)
				assert.Empty(t, info.Shapes)
				assert.NotNil(t, info.Connections)
				assert.Empty(t, info.Connections)
			},
		},
		{
			name:     "damaged JSON",
			content:  `{"source":`,
			wantCode: errorCodeValidation,
			wantText: "JSON",
		},
		{
			name:     "non-object JSON",
			content:  `[]`,
			wantCode: errorCodeValidation,
			wantText: "JSON",
		},
		{
			name: "wrong source",
			content: marshalKlubokJSON(klubokTestFile(map[string]any{
				"source": "https://example.com",
			})),
			wantCode: errorCodeValidation,
			wantText: "формат",
		},
		{
			name: "wrong type",
			content: marshalKlubokJSON(klubokTestFile(map[string]any{
				"type": "other",
			})),
			wantCode: errorCodeValidation,
			wantText: "формат",
		},
		{
			name: "empty title",
			content: marshalKlubokJSON(klubokTestFile(map[string]any{
				"title": "   ",
			})),
			wantCode: errorCodeValidation,
			wantText: "заголовок",
		},
		{
			name: "empty title after sanitization",
			content: marshalKlubokJSON(klubokTestFile(map[string]any{
				"title": "<b></b>",
			})),
			sanitizer: stripBold,
			wantCode:  errorCodeValidation,
			wantText:  "заголовок",
		},
		{
			name: "unsupported shape type",
			content: marshalKlubokJSON(klubokTestFile(map[string]any{
				"shapes": []any{map[string]any{"id": 1, "type": "star", "text": "x"}},
			})),
			wantCode: errorCodeValidation,
			wantText: "неподдерживаемый тип",
		},
		{
			name: "duplicate shape id",
			content: marshalKlubokJSON(klubokTestFile(map[string]any{
				"shapes": []any{
					map[string]any{"id": 1, "type": "box", "text": "one"},
					map[string]any{"id": 1, "type": "text", "text": "two"},
				},
			})),
			wantCode: errorCodeValidation,
			wantText: "повторяющийся идентификатор",
		},
		{
			name: "duplicate image and regular shape id",
			content: marshalKlubokJSON(klubokTestFile(map[string]any{
				"shapes": []any{
					map[string]any{"id": 1, "type": "image", "text": ""},
					map[string]any{"id": 1, "type": "box", "text": "one"},
				},
			})),
			wantCode: errorCodeValidation,
			wantText: "повторяющийся идентификатор",
		},
		{
			name: "empty shape text",
			content: marshalKlubokJSON(klubokTestFile(map[string]any{
				"shapes": []any{map[string]any{"id": 1, "type": "box", "text": "   "}},
			})),
			wantCode: errorCodeValidation,
			wantText: "текст",
		},
		{
			name: "shape text empty after sanitization",
			content: marshalKlubokJSON(klubokTestFile(map[string]any{
				"shapes": []any{map[string]any{"id": 1, "type": "box", "text": "<b>  </b>"}},
			})),
			sanitizer: stripBold,
			wantCode:  errorCodeValidation,
			wantText:  "текст",
		},
		{
			name: "unsupported textAlign",
			content: marshalKlubokJSON(klubokTestFile(map[string]any{
				"shapes": []any{
					map[string]any{"id": 1, "type": "box", "text": "box", "textAlign": "justify"},
				},
			})),
			wantCode: errorCodeValidation,
			wantText: "textAlign",
		},
		{
			name: "connection with wrong length",
			content: marshalKlubokJSON(klubokTestFile(map[string]any{
				"connections": []any{[]int{1}},
			})),
			wantCode: errorCodeValidation,
			wantText: "связь 0",
		},
		{
			name: "connection with non-integer ids",
			content: marshalKlubokJSON(klubokTestFile(map[string]any{
				"connections": []any{[]any{"a", "b"}},
			})),
			wantCode: errorCodeValidation,
			wantText: "JSON",
		},
		{
			name: "shapes field has wrong type",
			content: marshalKlubokJSON(klubokTestFile(map[string]any{
				"shapes": "not an array",
			})),
			wantCode: errorCodeValidation,
			wantText: "JSON",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sanitizer := tt.sanitizer
			if sanitizer == nil {
				sanitizer = identitySanitizer{}
			}

			got, err := parseKlubok(tt.content, sanitizer)
			if tt.wantCode != "" {
				require.Error(t, err)
				assert.Equal(t, tt.wantCode, classifyToolError(err).code)
				assert.Contains(t, err.Error(), tt.wantText)
				return
			}

			require.NoError(t, err)
			require.NotNil(t, tt.checkResult)
			tt.checkResult(t, got)
		})
	}
}

func TestTools_ImportDiagram_Success(t *testing.T) {
	userID := domain.UserID("user-1")
	stripBold := sanitizerFunc(func(s string) string {
		return strings.NewReplacer("<b>", "", "</b>", "").Replace(s)
	})
	content := marshalKlubokJSON(klubokTestFile(map[string]any{
		"title": "<b>Imported</b>",
		"shapes": []any{
			map[string]any{
				"id": 1, "type": "box", "left": 1.0, "top": 2.0,
				"width": 3.0, "height": 4.0, "text": "<b>one</b>",
			},
			map[string]any{
				"id": 2, "type": "image", "text": "",
			},
			map[string]any{
				"id": 3, "type": "text", "text": "two",
			},
		},
		"connections": []any{[]int{1, 3}, []int{1, 2}},
	}))

	var (
		gotUser domain.UserID
		gotInfo domain.DiagramInfo
	)
	svc := &fakeDiagramService{
		importFn: func(
			_ context.Context,
			user domain.UserID,
			info domain.DiagramInfo,
		) (domain.Diagram, error) {
			gotUser = user
			gotInfo = info
			return domain.Diagram{
				ID:         "diagram-new",
				Title:      info.Title + " (imported 2026-02-01 12:30)",
				Permission: domain.DiagramCollaboratorPermissionOwner,
			}, nil
		},
	}
	tools := newTestTools(svc, nil, stripBold)

	res, out, err := tools.importDiagram(
		ctxWithUser(userID),
		nil,
		importDiagramInput{Content: content},
	)

	require.NoError(t, err)
	assert.Nil(t, res)
	assert.Equal(t, userID, gotUser)
	assert.Equal(t, "Imported", gotInfo.Title)
	assert.Equal(t, domain.DiagramCollaboratorPermissionOwner, gotInfo.Permission)
	require.Len(t, gotInfo.Shapes, 2)
	for _, shape := range gotInfo.Shapes {
		assert.True(t, domain.IsID(shape.ID.String()))
		assert.NotEqual(t, domain.DiagramShapeTypeImage, shape.Type)
	}
	assert.Equal(t, "one", gotInfo.Shapes[0].Text)
	assert.Equal(t, domain.DiagramShapeTypeBox, gotInfo.Shapes[0].Type)
	assert.Equal(t, "two", gotInfo.Shapes[1].Text)
	assert.Equal(t, domain.DiagramShapeTypeText, gotInfo.Shapes[1].Type)
	require.Len(t, gotInfo.Connections, 1)
	assert.Equal(t, gotInfo.Shapes[0].ID, gotInfo.Connections[0].FromShapeID)
	assert.Equal(t, gotInfo.Shapes[1].ID, gotInfo.Connections[0].ToShapeID)

	assert.Equal(t, diagramCreatedOut{
		ID:         "diagram-new",
		Title:      "Imported (imported 2026-02-01 12:30)",
		Permission: "OWNER",
	}, out)
}

func TestTools_ImportDiagram_Errors(t *testing.T) {
	userID := domain.UserID("user-1")
	validContent := marshalKlubokJSON(klubokTestFile(map[string]any{
		"title": "Imported",
		"shapes": []any{
			map[string]any{"id": 1, "type": "box", "text": "one"},
		},
	}))

	tests := []struct {
		name         string
		noClaims     bool
		content      string
		sanitizer    domain.TextSanitizer
		expectImport bool
		importErr    error
		wantCode     string
		wantText     string
	}{
		{
			name:     "invalid JSON does not import",
			content:  `{"broken":`,
			wantCode: errorCodeValidation,
			wantText: "JSON",
		},
		{
			name:     "wrong format does not import",
			content:  marshalKlubokJSON(map[string]any{"source": "wrong", "type": "klubok", "title": "x"}),
			wantCode: errorCodeValidation,
			wantText: "формат",
		},
		{
			name:     "empty title does not import",
			content:  marshalKlubokJSON(klubokTestFile(map[string]any{"title": "  "})),
			wantCode: errorCodeValidation,
			wantText: "заголовок",
		},
		{
			name:      "title empty after sanitize does not import",
			content:   marshalKlubokJSON(klubokTestFile(map[string]any{"title": "<b>x</b>"})),
			sanitizer: sanitizerFunc(func(string) string { return "  " }),
			wantCode:  errorCodeValidation,
			wantText:  "заголовок",
		},
		{
			name:     "invalid shape does not import",
			content:  marshalKlubokJSON(klubokTestFile(map[string]any{"shapes": []any{map[string]any{"id": 1, "type": "star", "text": "x"}}})),
			wantCode: errorCodeValidation,
			wantText: "неподдерживаемый тип",
		},
		{
			name:         "service error",
			content:      validContent,
			expectImport: true,
			importErr:    errors.New("db failed"),
			wantCode:     errorCodeInternal,
			wantText:     msgInternal,
		},
		{
			name:     "missing claims",
			noClaims: true,
			content:  validContent,
			wantCode: errorCodeInternal,
			wantText: msgInternal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			importCalls := 0
			svc := &fakeDiagramService{
				importFn: func(
					_ context.Context,
					user domain.UserID,
					_ domain.DiagramInfo,
				) (domain.Diagram, error) {
					importCalls++
					assert.Equal(t, userID, user)
					return domain.Diagram{}, tt.importErr
				},
			}
			sanitizer := tt.sanitizer
			if sanitizer == nil {
				sanitizer = identitySanitizer{}
			}
			tools := newTestTools(svc, nil, sanitizer)

			res, out, err := tools.importDiagram(
				testContext(tt.noClaims, userID),
				nil,
				importDiagramInput{Content: tt.content},
			)

			require.NoError(t, err)
			assertToolErrorCode(t, res, tt.wantCode, tt.wantText)
			assert.Equal(t, diagramCreatedOut{}, out)
			if tt.expectImport {
				assert.Equal(t, 1, importCalls)
			} else {
				assert.Zero(t, importCalls)
			}
		})
	}
}

func FuzzParseKlubok(f *testing.F) {
	valid := marshalKlubokJSON(klubokTestFile(map[string]any{
		"title": "Diagram",
		"shapes": []any{
			map[string]any{"id": 1, "type": "box", "text": "one"},
			map[string]any{"id": 2, "type": "ellipse", "text": "two"},
			map[string]any{"id": 3, "type": "image", "text": ""},
		},
		"connections": []any{[]int{1, 2}, []int{1, 3}, []int{1, 99}},
	}))

	f.Add(valid)
	f.Add(`{}`)
	f.Add(`null`)
	f.Add(`[]`)
	f.Add(``)
	f.Add(`{"source":"https://github.com/getklubok/klubok","type":"klubok","title":"x","shapes":[],"connections":[[1,2]]}`)
	f.Add(`{"source":"https://github.com/getklubok/klubok","type":"klubok","title":"x","shapes":[{"id":1,"type":"image","text":""}],"connections":[[1,1]]}`)

	f.Fuzz(func(t *testing.T, content string) {
		info, err := parseKlubok(content, identitySanitizer{})
		if err != nil {
			assert.Equal(t, errorCodeValidation, classifyToolError(err).code)
			return
		}

		assert.NotEmpty(t, strings.TrimSpace(info.Title))
		shapeIDs := make(map[domain.ShapeID]struct{}, len(info.Shapes))
		for _, shape := range info.Shapes {
			assert.True(t, domain.IsID(shape.ID.String()))
			assert.NotEqual(t, domain.DiagramShapeTypeImage, shape.Type)
			assert.NoError(t, shape.Validate())
			shapeIDs[shape.ID] = struct{}{}
		}
		for _, connection := range info.Connections {
			_, fromOK := shapeIDs[connection.FromShapeID]
			assert.True(t, fromOK)
			_, toOK := shapeIDs[connection.ToShapeID]
			assert.True(t, toOK)
		}
	})
}
