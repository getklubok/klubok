package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/domain"
)

type listedTool struct {
	Name         string         `json:"name"`
	Description  string         `json:"description"`
	InputSchema  map[string]any `json:"inputSchema"`
	OutputSchema map[string]any `json:"outputSchema"`
}

func TestTools_Register(t *testing.T) {
	tools := newTestTools(&fakeDiagramService{}, nil, nil)
	auth := authenticatorFunc(func(_ context.Context, rawCookie string) (domain.Claims, error) {
		if rawCookie == testCookieValue {
			return newTestClaims(), nil
		}
		return domain.Claims{}, domain.ErrSessionNotFound
	})
	handler := NewHandler(auth, Config{
		CookieName:      testCookieName,
		ConfigureServer: tools.Register,
	})

	req := newMCPPostRequest(t, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	req.AddCookie(validCookie())
	rec := serveMCP(handler, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	resp := decodeJSONRPCResponse(t, rec)
	require.Nil(t, resp.Error)

	var result struct {
		Tools []listedTool `json:"tools"`
	}
	require.NoError(t, json.Unmarshal(resp.Result, &result))

	gotNames := make([]string, 0, len(result.Tools))
	toolsByName := make(map[string]listedTool, len(result.Tools))
	for _, tool := range result.Tools {
		gotNames = append(gotNames, tool.Name)
		toolsByName[tool.Name] = tool
		assert.NotEmpty(t, tool.Description, "tool %s", tool.Name)
	}

	assert.ElementsMatch(t, []string{
		"create_diagram",
		"list_diagrams",
		"get_diagram",
		"update_diagram_title",
		"create_shape",
		"update_shape",
		"delete_shape",
		"create_connection",
		"delete_connection",
		"apply_diagram_changes",
		"import_diagram",
		"list_comments",
		"add_comment",
	}, gotNames)

	createDiagram := toolsByName["create_diagram"]
	assert.Equal(t, []any{"title"}, schemaRequired(t, createDiagram.InputSchema))
	assert.Contains(t, schemaProperties(t, createDiagram.InputSchema), "title")

	createShape := toolsByName["create_shape"]
	assert.ElementsMatch(t, []any{"diagramId", "type", "x", "y", "text"}, schemaRequired(t, createShape.InputSchema))
	shapeInputProps := schemaProperties(t, createShape.InputSchema)
	for _, prop := range []string{
		"diagramId", "type", "x", "y", "width", "height",
		"text", "fill", "stroke", "textAlign", "order",
	} {
		assert.Contains(t, shapeInputProps, prop)
	}
	typeProperty, ok := shapeInputProps["type"].(map[string]any)
	require.True(t, ok)
	assert.Contains(t, typeProperty["description"], "Тип шейпа")
	assert.Contains(t, typeProperty["description"], "square")

	updateShape := toolsByName["update_shape"]
	assert.ElementsMatch(t, []any{"diagramId", "shapeId"}, schemaRequired(t, updateShape.InputSchema))
	updateProps := schemaProperties(t, updateShape.InputSchema)
	for _, prop := range []string{
		"diagramId", "shapeId", "type", "x", "y", "width", "height",
		"text", "fill", "stroke", "textAlign", "order",
	} {
		assert.Contains(t, updateProps, prop)
	}

	applyChanges := toolsByName["apply_diagram_changes"]
	assert.Equal(t, []any{"diagramId"}, schemaRequired(t, applyChanges.InputSchema))
	applyProps := schemaProperties(t, applyChanges.InputSchema)
	for _, prop := range []string{
		"diagramId", "upsertShapes", "deleteShapeIds",
		"upsertConnections", "deleteConnections",
	} {
		assert.Contains(t, applyProps, prop)
	}
	upsertShapesSchema, ok := applyProps["upsertShapes"].(map[string]any)
	require.True(t, ok)
	batchShapeSchema, ok := upsertShapesSchema["items"].(map[string]any)
	require.True(t, ok)
	batchShapeProps := schemaProperties(t, batchShapeSchema)
	for _, prop := range []string{
		"key", "id", "type", "x", "y", "width", "height",
		"text", "fill", "stroke", "textAlign", "order",
	} {
		assert.Contains(t, batchShapeProps, prop)
	}

	getDiagram := toolsByName["get_diagram"]
	outputProps := schemaProperties(t, getDiagram.OutputSchema)
	for _, prop := range []string{"id", "title", "permission", "shapes", "connections", "commentStats"} {
		assert.Contains(t, outputProps, prop)
	}
	shapesSchema, ok := outputProps["shapes"].(map[string]any)
	require.True(t, ok)
	shapeOutSchema, ok := shapesSchema["items"].(map[string]any)
	require.True(t, ok)
	shapeOutProps := schemaProperties(t, shapeOutSchema)
	for _, prop := range []string{
		"id", "type", "x", "y", "width", "height",
		"text", "fill", "stroke", "textAlign", "order", "imageId",
	} {
		assert.Contains(t, shapeOutProps, prop)
	}
	for _, forbidden := range []string{"pv", "preview", "img"} {
		assert.NotContains(t, shapeOutProps, forbidden)
	}
}

func TestTools_CallViaHTTP_ErrorResult(t *testing.T) {
	tools := newTestTools(
		&fakeDiagramService{},
		&fakePermissionService{
			editFn: func(context.Context, domain.DiagramID, domain.UserID) error {
				return domain.ErrDiagramNotFound
			},
		},
		nil,
	)
	auth := authenticatorFunc(func(_ context.Context, rawCookie string) (domain.Claims, error) {
		if rawCookie == testCookieValue {
			return newTestClaims(), nil
		}
		return domain.Claims{}, domain.ErrSessionNotFound
	})
	handler := NewHandler(auth, Config{
		CookieName:      testCookieName,
		ConfigureServer: tools.Register,
	})

	req := newMCPPostRequest(t,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call",`+
			`"params":{"name":"apply_diagram_changes","arguments":{"diagramId":"diagram-1"}}}`)
	req.AddCookie(validCookie())
	rec := serveMCP(handler, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	resp := decodeJSONRPCResponse(t, rec)
	require.Nil(t, resp.Error, rec.Body.String())

	var result struct {
		IsError bool `json:"isError"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	require.NoError(t, json.Unmarshal(resp.Result, &result))
	assert.True(t, result.IsError)
	require.NotEmpty(t, result.Content)
	assert.Equal(t, "text", result.Content[0].Type)
	assert.Equal(t, "not_found: "+msgDiagramNotFound, result.Content[0].Text)
}

func schemaProperties(t *testing.T, schema map[string]any) map[string]any {
	t.Helper()
	props, ok := schema["properties"].(map[string]any)
	require.True(t, ok, "schema has no properties: %#v", schema)

	return props
}

func schemaRequired(t *testing.T, schema map[string]any) []any {
	t.Helper()
	raw, ok := schema["required"]
	require.True(t, ok, "schema has no required: %#v", schema)

	required, ok := raw.([]any)
	require.True(t, ok, "required is not array: %#v", raw)

	return required
}
