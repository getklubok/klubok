//go:build integration && postgres

package application

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/domain"
)

type mcpRPCError struct {
	Code    int64  `json:"code"`
	Message string `json:"message"`
}

type mcpRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *mcpRPCError    `json:"error"`
}

type mcpToolResult struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent"`
	IsError           bool            `json:"isError"`
}

type mcpShapeOut struct {
	ID        string  `json:"id"`
	Type      string  `json:"type"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	Width     float64 `json:"width"`
	Height    float64 `json:"height"`
	Text      string  `json:"text"`
	Fill      string  `json:"fill"`
	Stroke    string  `json:"stroke"`
	TextAlign string  `json:"textAlign"`
	Order     string  `json:"order"`
	ImageID   string  `json:"imageId"`
}

type mcpConnectionOut struct {
	FromShapeID string `json:"fromShapeId"`
	ToShapeID   string `json:"toShapeId"`
}

type mcpDiagramOut struct {
	ID           string              `json:"id"`
	Title        string              `json:"title"`
	Permission   string              `json:"permission"`
	Shapes       []mcpShapeOut       `json:"shapes"`
	Connections  []mcpConnectionOut  `json:"connections"`
	CommentStats []mcpCommentStatOut `json:"commentStats"`
}

type mcpCommentStatOut struct {
	ShapeID      string `json:"shapeId"`
	CommentCount int32  `json:"commentCount"`
	UnreadCount  int32  `json:"unreadCount"`
}

type mcpCommentOut struct {
	ID        string `json:"id"`
	UserID    string `json:"userId"`
	UserName  string `json:"userName"`
	Text      string `json:"text"`
	CreatedAt string `json:"createdAt"`
	IsUnread  bool   `json:"isUnread"`
}

type mcpListCommentsOut struct {
	Comments []mcpCommentOut `json:"comments"`
}

func (c *e2eClient) mcpCall(t *testing.T, method string, params any) mcpRPCResponse {
	t.Helper()

	payload := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  method,
	}
	if params != nil {
		payload["params"] = params
	}

	raw, err := json.Marshal(payload)
	require.NoError(t, err)

	req, err := http.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		c.baseURL+"/api/mcp",
		bytes.NewReader(raw),
	)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")

	resp, data := c.do(req)
	require.Equal(t, http.StatusOK, resp.StatusCode, "MCP %s: %s", method, data)
	assert.Equal(t, "application/json", resp.Header.Get("Content-Type"))
	assert.Empty(t, resp.Header.Get("Mcp-Session-Id"))

	var rpc mcpRPCResponse
	require.NoError(t, json.Unmarshal(data, &rpc), "decode MCP response: %s", data)
	assert.Equal(t, "2.0", rpc.JSONRPC)
	require.Nil(t, rpc.Error, "MCP %s returned protocol error: %+v", method, rpc.Error)

	return rpc
}

func (c *e2eClient) mcpToolRaw(t *testing.T, name string, args any) mcpToolResult {
	t.Helper()

	rpc := c.mcpCall(t, "tools/call", map[string]any{
		"name":      name,
		"arguments": args,
	})

	var result mcpToolResult
	require.NoError(t, json.Unmarshal(rpc.Result, &result), "decode tool %s result: %s", name, rpc.Result)

	return result
}

func (c *e2eClient) mcpToolOK(t *testing.T, name string, args any, into any) {
	t.Helper()

	result := c.mcpToolRaw(t, name, args)
	require.False(t, result.IsError, "tool %s failed: %s", name, mcpToolText(result))

	if into == nil {
		return
	}

	raw := result.StructuredContent
	if len(raw) == 0 || string(raw) == "null" {
		require.NotEmpty(t, result.Content, "tool %s returned empty output", name)
		raw = []byte(result.Content[0].Text)
	}

	require.NoError(t, json.Unmarshal(raw, into), "tool %s output: %s", name, raw)
}

func (c *e2eClient) mcpToolError(t *testing.T, name string, args any, wantCode string) string {
	t.Helper()

	result := c.mcpToolRaw(t, name, args)
	require.True(t, result.IsError, "tool %s must fail", name)
	require.NotEmpty(t, result.Content, "tool %s error content", name)

	text := mcpToolText(result)
	assert.True(t, strings.HasPrefix(text, wantCode+": "), "unexpected tool error: %q", text)

	return text
}

func mcpToolText(result mcpToolResult) string {
	if len(result.Content) == 0 {
		return ""
	}

	return result.Content[0].Text
}

func initMCP(t *testing.T, c *e2eClient) {
	t.Helper()

	rpc := c.mcpCall(t, "initialize", map[string]any{
		"protocolVersion": "2025-06-18",
		"capabilities":    map[string]any{},
		"clientInfo": map[string]any{
			"name":    "klubok-e2e",
			"version": "1.0",
		},
	})

	var got struct {
		ProtocolVersion string `json:"protocolVersion"`
		ServerInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"serverInfo"`
	}
	require.NoError(t, json.Unmarshal(rpc.Result, &got))
	assert.Equal(t, "klubok", got.ServerInfo.Name)
	assert.NotEmpty(t, got.ServerInfo.Version)
	assert.NotEmpty(t, got.ProtocolVersion)
}

func (c *e2eClient) copySessionCookieFrom(t *testing.T, src *e2eClient) {
	t.Helper()

	u, err := url.Parse(c.baseURL)
	require.NoError(t, err)
	c.client.Jar.SetCookies(u, []*http.Cookie{{
		Name:  "KLUBOK_SID",
		Value: src.sessionCookie(),
		Path:  "/",
	}})
}

// waitWSMessageUnlessAny ждёт sentinel и падает, если раньше пришло любое из forbidden.
func waitWSMessageUnlessAny(t *testing.T, cl *wsClient, sentinel string, forbidden ...string) {
	t.Helper()

	forbiddenSet := make(map[string]struct{}, len(forbidden))
	for _, msgType := range forbidden {
		forbiddenSet[msgType] = struct{}{}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	for {
		select {
		case msg := <-cl.msgs:
			if _, bad := forbiddenSet[msg.Type]; bad {
				t.Fatalf("unexpected ws message %q before %q", msg.Type, sentinel)
			}

			if msg.Type == sentinel {
				return
			}
		case <-ctx.Done():
			t.Fatalf("waiting for ws message %q: %v", sentinel, ctx.Err())
		}
	}
}

func TestIntegration_MCP(t *testing.T) {
	truncateAllTest(t)

	owner := newClient(t)
	owner.createFakeUser()

	editor := newClient(t)
	editorUser := editor.createFakeUser()

	viewer := newClient(t)
	viewerUser := viewer.createFakeUser()

	var (
		diagramID  string
		shapeID    string
		shape2ID   string
		batchShape struct {
			A string
			B string
		}
	)

	t.Run("initialize and tools/list", func(t *testing.T) {
		initMCP(t, owner)

		rpc := owner.mcpCall(t, "tools/list", map[string]any{})
		var got struct {
			Tools []struct {
				Name        string         `json:"name"`
				Description string         `json:"description"`
				InputSchema map[string]any `json:"inputSchema"`
			} `json:"tools"`
		}
		require.NoError(t, json.Unmarshal(rpc.Result, &got))

		names := make([]string, 0, len(got.Tools))
		for _, tool := range got.Tools {
			names = append(names, tool.Name)
			assert.NotEmpty(t, tool.Description, "tool %s description", tool.Name)
			assert.NotNil(t, tool.InputSchema, "tool %s input schema", tool.Name)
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
		}, names)

		anon := newClient(t)
		req, err := http.NewRequestWithContext(
			context.Background(),
			http.MethodPost,
			anon.baseURL+"/api/mcp",
			strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`),
		)
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")

		resp, _ := anon.do(req)
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	})

	t.Run("create_diagram and list_diagrams", func(t *testing.T) {
		var created struct {
			ID         string `json:"id"`
			Title      string `json:"title"`
			Permission string `json:"permission"`
		}
		owner.mcpToolOK(t, "create_diagram", map[string]any{"title": "MCP diagram"}, &created)
		require.NotEmpty(t, created.ID)
		assert.Equal(t, "MCP diagram", created.Title)
		assert.Equal(t, "OWNER", created.Permission)
		diagramID = created.ID

		owner.addCollaborator(diagramID, editorUser.Username, "EDIT")
		owner.addCollaborator(diagramID, viewerUser.Username, "VIEW")

		var list struct {
			Diagrams []struct {
				ID                 string `json:"id"`
				Title              string `json:"title"`
				Permission         string `json:"permission"`
				UnreadCommentCount int32  `json:"unreadCommentCount"`
			} `json:"diagrams"`
		}
		owner.mcpToolOK(t, "list_diagrams", map[string]any{}, &list)

		found := false
		for _, d := range list.Diagrams {
			if d.ID == diagramID {
				found = true
				assert.Equal(t, "MCP diagram", d.Title)
				assert.Equal(t, "OWNER", d.Permission)
				assert.Zero(t, d.UnreadCommentCount)
			}
		}
		assert.True(t, found, "created diagram must be in list_diagrams")
	})

	// Подключаемся по WS до изменений: события MCP должны приходить editor.
	editorWS := editor.dialWS(t, diagramID)
	waitWSMessage(t, editorWS, "ws:connected")
	waitWSMessage(t, editorWS, "user:connected")

	t.Run("create_shape, update_shape, update_diagram_title and get_diagram", func(t *testing.T) {
		var shape mcpShapeOut
		owner.mcpToolOK(t, "create_shape", map[string]any{
			"diagramId": diagramID,
			"type":      "box",
			"x":         10,
			"y":         20,
			"text":      "hello",
		}, &shape)
		require.NotEmpty(t, shape.ID)
		assert.Equal(t, "box", shape.Type)
		assert.InDelta(t, 10, shape.X, 0.001)
		assert.InDelta(t, 20, shape.Y, 0.001)
		assert.Equal(t, "hello", shape.Text)
		shapeID = shape.ID

		msg := waitWSMessage(t, editorWS, "shape:upserted")
		var wire shapeJSON
		require.NoError(t, json.Unmarshal(msg.Data, &wire))
		assert.Equal(t, shapeID, wire.ID)
		assert.Equal(t, "hello", wire.Txt)

		var shape2 mcpShapeOut
		owner.mcpToolOK(t, "create_shape", map[string]any{
			"diagramId": diagramID,
			"type":      "ellipse",
			"x":         200,
			"y":         20,
			"text":      "second",
		}, &shape2)
		shape2ID = shape2.ID
		waitWSMessage(t, editorWS, "shape:upserted")

		var updated mcpShapeOut
		owner.mcpToolOK(t, "update_shape", map[string]any{
			"diagramId": diagramID,
			"shapeId":   shapeID,
			"text":      "updated",
		}, &updated)
		assert.Equal(t, shapeID, updated.ID)
		assert.Equal(t, "box", updated.Type)
		assert.Equal(t, "updated", updated.Text)
		assert.InDelta(t, 10, updated.X, 0.001)
		assert.InDelta(t, 20, updated.Y, 0.001)
		assert.Equal(t, shape.Width, updated.Width)
		assert.Equal(t, shape.Fill, updated.Fill)
		waitWSMessage(t, editorWS, "shape:upserted")

		var titleOut struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		}
		owner.mcpToolOK(t, "update_diagram_title", map[string]any{
			"diagramId": diagramID,
			"title":     "MCP renamed",
		}, &titleOut)
		assert.Equal(t, diagramID, titleOut.ID)
		assert.Equal(t, "MCP renamed", titleOut.Title)

		var info mcpDiagramOut
		editor.mcpToolOK(t, "get_diagram", map[string]any{"diagramId": diagramID}, &info)
		assert.Equal(t, diagramID, info.ID)
		assert.Equal(t, "MCP renamed", info.Title)
		assert.Equal(t, "EDIT", info.Permission)
		require.Len(t, info.Shapes, 2)
		var gotShape *mcpShapeOut
		for i := range info.Shapes {
			if info.Shapes[i].ID == shapeID {
				gotShape = &info.Shapes[i]
			}
		}
		require.NotNil(t, gotShape)
		assert.Equal(t, "updated", gotShape.Text)

		var viewerInfo mcpDiagramOut
		viewer.mcpToolOK(t, "get_diagram", map[string]any{"diagramId": diagramID}, &viewerInfo)
		assert.Equal(t, "VIEW", viewerInfo.Permission)

		viewer.mcpToolError(t, "create_shape", map[string]any{
			"diagramId": diagramID,
			"type":      "box",
			"x":         0,
			"y":         0,
			"text":      "nope",
		}, "forbidden")

		restInfo := owner.diagramInfo(diagramID)
		assert.Equal(t, "MCP renamed", restInfo.DiagramInfo.Title)
		assert.Len(t, restInfo.DiagramInfo.Shapes, 2)
	})

	t.Run("connections and comments via MCP", func(t *testing.T) {
		var conn mcpConnectionOut
		owner.mcpToolOK(t, "create_connection", map[string]any{
			"diagramId":   diagramID,
			"fromShapeId": shapeID,
			"toShapeId":   shape2ID,
		}, &conn)
		assert.Equal(t, shapeID, conn.FromShapeID)
		assert.Equal(t, shape2ID, conn.ToShapeID)
		waitWSMessage(t, editorWS, "connection:upserted")

		// Пользователь с правом VIEW может комментировать.
		var comment mcpCommentOut
		viewer.mcpToolOK(t, "add_comment", map[string]any{
			"diagramId": diagramID,
			"shapeId":   shapeID,
			"text":      "looks good",
		}, &comment)
		assert.NotEmpty(t, comment.ID)
		assert.Equal(t, viewerUser.ID, comment.UserID)
		assert.Equal(t, "looks good", comment.Text)
		assert.NotEmpty(t, comment.CreatedAt)
		waitWSMessage(t, editorWS, "comment:added")

		var comments mcpListCommentsOut
		owner.mcpToolOK(t, "list_comments", map[string]any{
			"diagramId": diagramID,
			"shapeId":   shapeID,
		}, &comments)
		require.Len(t, comments.Comments, 1)
		assert.Equal(t, comment.ID, comments.Comments[0].ID)
		assert.Equal(t, "looks good", comments.Comments[0].Text)
		assert.Equal(t, viewerUser.ID, comments.Comments[0].UserID)
		assert.Equal(t, viewerUser.Username, comments.Comments[0].UserName)
		assert.True(t, comments.Comments[0].IsUnread)

		owner.mcpToolError(t, "add_comment", map[string]any{
			"diagramId": diagramID,
			"shapeId":   shapeID,
			"text":      "   ",
		}, "validation_error")

		owner.mcpToolOK(t, "delete_connection", map[string]any{
			"diagramId":   diagramID,
			"fromShapeId": shapeID,
			"toShapeId":   shape2ID,
		}, nil)
		waitWSMessage(t, editorWS, "connection:deleted")
	})

	t.Run("apply_diagram_changes success emits ws events and returns shape ids", func(t *testing.T) {
		var applied struct {
			ShapeIDs map[string]string `json:"shapeIds"`
		}
		owner.mcpToolOK(t, "apply_diagram_changes", map[string]any{
			"diagramId": diagramID,
			"upsertShapes": []map[string]any{
				{"key": "a", "type": "box", "x": 300, "y": 0, "text": "batch A"},
				{"key": "b", "type": "diamond", "x": 500, "y": 0, "text": "batch B"},
			},
			"upsertConnections": []map[string]any{
				{"fromShapeId": "a", "toShapeId": "b"},
			},
		}, &applied)
		require.Len(t, applied.ShapeIDs, 2)
		require.NotEmpty(t, applied.ShapeIDs["a"])
		require.NotEmpty(t, applied.ShapeIDs["b"])
		batchShape.A = applied.ShapeIDs["a"]
		batchShape.B = applied.ShapeIDs["b"]

		var gotIDs []string
		for range 2 {
			msg := waitWSMessage(t, editorWS, "shape:upserted")
			var wire shapeJSON
			require.NoError(t, json.Unmarshal(msg.Data, &wire))
			gotIDs = append(gotIDs, wire.ID)
		}
		assert.ElementsMatch(t, []string{batchShape.A, batchShape.B}, gotIDs)

		connMsg := waitWSMessage(t, editorWS, "connection:upserted")
		var conn connectionJSON
		require.NoError(t, json.Unmarshal(connMsg.Data, &conn))
		assert.Equal(t, batchShape.A, conn.FID)
		assert.Equal(t, batchShape.B, conn.TID)

		var info mcpDiagramOut
		owner.mcpToolOK(t, "get_diagram", map[string]any{"diagramId": diagramID}, &info)
		require.Len(t, info.Shapes, 4)
		require.Len(t, info.Connections, 1)
	})

	t.Run("delete_shape removes incident connections and emits ws events", func(t *testing.T) {
		owner.mcpToolOK(t, "delete_shape", map[string]any{
			"diagramId": diagramID,
			"shapeId":   batchShape.A,
		}, nil)

		msg := waitWSMessage(t, editorWS, "shape:deleted")
		var deletedID string
		require.NoError(t, json.Unmarshal(msg.Data, &deletedID))
		assert.Equal(t, batchShape.A, deletedID)

		connMsg := waitWSMessage(t, editorWS, "connection:deleted")
		var conn connectionJSON
		require.NoError(t, json.Unmarshal(connMsg.Data, &conn))
		assert.Equal(t, batchShape.A, conn.FID)
		assert.Equal(t, batchShape.B, conn.TID)

		var info mcpDiagramOut
		owner.mcpToolOK(t, "get_diagram", map[string]any{"diagramId": diagramID}, &info)
		require.Len(t, info.Shapes, 3)
		assert.Empty(t, info.Connections)
	})

	t.Run("failed batch leaves diagram unchanged and emits no ws events", func(t *testing.T) {
		before := owner.diagramInfo(diagramID)

		owner.mcpToolError(t, "apply_diagram_changes", map[string]any{
			"diagramId": diagramID,
			"upsertShapes": []map[string]any{
				{"key": "must-not-exist", "type": "box", "x": 700, "y": 0, "text": "must not exist"},
			},
			"upsertConnections": []map[string]any{
				{"fromShapeId": shapeID, "toShapeId": domain.NewID()},
			},
		}, "not_found")

		after := owner.diagramInfo(diagramID)
		assert.Equal(t, before.DiagramInfo.Title, after.DiagramInfo.Title)
		require.Len(t, after.DiagramInfo.Shapes, len(before.DiagramInfo.Shapes))
		for i := range before.DiagramInfo.Shapes {
			assert.Equal(t, before.DiagramInfo.Shapes[i].ID, after.DiagramInfo.Shapes[i].ID)
		}
		assert.Empty(t, after.DiagramInfo.Connections)

		// Барьер: комментарий через REST доставится editor. Если бы ошибочный
		// batch успел разослать события, они пришли бы раньше комментария.
		resp, data := owner.jsonDo(http.MethodPost,
			"/api/diagrams/"+diagramID+"/comments/"+shapeID,
			commentCreateRequest{Text: "barrier"}, nil)
		require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)

		waitWSMessageUnlessAny(t, editorWS, "comment:added",
			"shape:upserted", "shape:deleted",
			"connection:upserted", "connection:deleted")
	})

	t.Run("stateless tools/call on fresh client without initialize", func(t *testing.T) {
		fresh := newClient(t)
		fresh.copySessionCookieFrom(t, owner)

		var list struct {
			Diagrams []struct {
				ID string `json:"id"`
			} `json:"diagrams"`
		}
		fresh.mcpToolOK(t, "list_diagrams", map[string]any{}, &list)

		found := false
		for _, d := range list.Diagrams {
			if d.ID == diagramID {
				found = true
			}
		}
		assert.True(t, found, "fresh client must see diagram without MCP session")

		var info mcpDiagramOut
		fresh.mcpToolOK(t, "get_diagram", map[string]any{"diagramId": diagramID}, &info)
		assert.Equal(t, diagramID, info.ID)
		assert.Equal(t, "OWNER", info.Permission)
	})
}
