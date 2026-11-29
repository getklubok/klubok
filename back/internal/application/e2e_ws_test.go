//go:build integration && postgres

package application

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	nbhttp "github.com/lesismal/nbio/nbhttp"
	ws "github.com/lesismal/nbio/nbhttp/websocket"

	"klubok/internal/domain"
)

// wsMessage — сообщение WS-протокола: формат websocket.Message бэкенда.
type wsMessage struct {
	Type      string          `json:"type"`
	DiagramID string          `json:"diagramId"`
	Timestamp int64           `json:"timestamp"`
	Data      json.RawMessage `json:"data"`
}

// wsClient — WS-подключение тестового клиента с очередью входящих сообщений.
type wsClient struct {
	conn *ws.Conn
	msgs chan wsMessage
}

// sessionCookie достаёт session cookie из jar клиента: WS-handshake идёт с ней.
func (c *e2eClient) sessionCookie() string {
	c.t.Helper()

	u, err := url.Parse(testSrv.URL)
	require.NoError(c.t, err)

	for _, cookie := range c.client.Jar.Cookies(u) {
		if cookie.Name == "KLUBOK_SID" {
			return cookie.Value
		}
	}

	c.t.Fatal("session cookie not found")

	return ""
}

// dialWS подключается к WS-серверу тестового стенда и регистрирует чтение
// сообщений в канал. Подключение и клиентский nbio-engine закрываются в cleanup.
func (c *e2eClient) dialWS(t *testing.T, diagramID string) *wsClient {
	t.Helper()

	engine := nbhttp.NewEngine(nbhttp.Config{})
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Stop)

	cl := &wsClient{msgs: make(chan wsMessage, 64)}

	upgrader := ws.NewUpgrader()
	upgrader.OnMessage(func(_ *ws.Conn, _ ws.MessageType, data []byte) {
		var msg wsMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			t.Errorf("unmarshal ws message: %v", err)
			return
		}

		select {
		case cl.msgs <- msg:
		default:
			t.Errorf("ws message queue overflow: %q", msg.Type)
		}
	})

	dialer := &ws.Dialer{
		Engine:      engine,
		Upgrader:    upgrader,
		DialTimeout: 5 * time.Second,
	}

	conn, _, err := dialer.Dial(
		fmt.Sprintf("ws://127.0.0.1:%d/ws?diagramID=%s", testWSPort, diagramID),
		http.Header{"Cookie": []string{"KLUBOK_SID=" + c.sessionCookie()}},
	)
	require.NoError(t, err, "ws dial")

	cl.conn = conn
	t.Cleanup(func() { _ = conn.Close() })

	return cl
}

// waitWSMessage ждёт сообщение заданного типа, попутные типы пропускает.
func waitWSMessage(t *testing.T, cl *wsClient, msgType string) wsMessage {
	t.Helper()

	deadline := time.After(3 * time.Second)
	for {
		select {
		case msg := <-cl.msgs:
			if msg.Type == msgType {
				return msg
			}
		case <-deadline:
			t.Fatalf("timeout waiting for ws message %q", msgType)
			return wsMessage{}
		}
	}
}

// assertNoWSMessage проверяет, что сообщение заданного типа не приходит за окно.
func assertNoWSMessage(t *testing.T, cl *wsClient, msgType string, window time.Duration) {
	t.Helper()

	deadline := time.After(window)
	for {
		select {
		case msg := <-cl.msgs:
			if msg.Type == msgType {
				t.Fatalf("unexpected ws message %q", msgType)
			}
		case <-deadline:
			return
		}
	}
}

// sendCursor отправляет в WS движение курсора, как это делает фронт.
func (cl *wsClient) sendCursor(t *testing.T, diagramID string, x, y float64) {
	t.Helper()

	raw, err := json.Marshal(map[string]any{
		"type":      domain.WebSocketMessageTypeCursorMove.String(),
		"diagramId": diagramID,
		"timestamp": time.Now().Unix(),
		"data":      map[string]any{"x": x, "y": y},
	})
	require.NoError(t, err)
	require.NoError(t, cl.conn.WriteMessage(ws.TextMessage, raw))
}

// TestIntegration_WebSocketRealtime — realtime-сценарий двух пользователей
// на одной диаграмме: события REST-изменений (шейпы, связи, комментарии)
// и курсоры доставляются другим подключениям, автору события не возвращаются.
func TestIntegration_WebSocketRealtime(t *testing.T) {
	truncateAllTest(t)

	owner := newClient(t)
	owner.createFakeUser()

	editor := newClient(t)
	editorUser := editor.createFakeUser()

	diagramID := owner.createDiagram("ws-realtime")

	resp, data := owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/collaborators",
		collaboratorUpsertRequest{UserNameOrEmail: editorUser.Username, Permission: "EDIT"}, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)

	// Порядок: сначала владелец, потом редактор — welcome и user:connected
	// распределяются так, что каждый получает и своё подключение, и чужое.
	ownerWS := owner.dialWS(t, diagramID)
	editorWS := editor.dialWS(t, diagramID)

	waitWSMessage(t, ownerWS, "ws:connected")
	waitWSMessage(t, editorWS, "ws:connected")
	waitWSMessage(t, ownerWS, "user:connected") // своё подключение
	waitWSMessage(t, editorWS, "user:connected") // своё подключение
	waitWSMessage(t, ownerWS, "user:connected") // подключение редактора

	shape := testShape(domain.NewID(), "S", "moved by owner")
	other := testShape(domain.NewID(), "B", "added by editor")

	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "shape upsert reaches other users but not author",
			run: func(t *testing.T) {
				resp, data := owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
					shapeUpsertRequest{Shape: shape}, nil)
				require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

				msg := waitWSMessage(t, editorWS, "shape:upserted")
				assert.Equal(t, diagramID, msg.DiagramID)

				var got shapeJSON
				require.NoError(t, json.Unmarshal(msg.Data, &got))
				assert.Equal(t, shape.ID, got.ID)
				assert.Equal(t, shape.Tp, got.Tp) // wire-формат: компактный код типа
				assert.Equal(t, shape.Txt, got.Txt)

				assertNoWSMessage(t, ownerWS, "shape:upserted", 500*time.Millisecond)
			},
		},
		{
			name: "collaborator shape upsert reaches owner",
			run: func(t *testing.T) {
				resp, data := editor.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
					shapeUpsertRequest{Shape: other}, nil)
				require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

				msg := waitWSMessage(t, ownerWS, "shape:upserted")

				var got shapeJSON
				require.NoError(t, json.Unmarshal(msg.Data, &got))
				assert.Equal(t, other.ID, got.ID)
				assert.Equal(t, "B", got.Tp) // wire-формат: компактный код типа

				assertNoWSMessage(t, editorWS, "shape:upserted", 500*time.Millisecond)
			},
		},
		{
			name: "batch shape upsert reaches other users",
			run: func(t *testing.T) {
				// Автосейв фронта сохраняет изменения пачкой — именно этот путь.
				moved := shape
				moved.L = moved.L + 100

				resp, data := owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes/batch",
					shapeBatchUpsertRequest{Shapes: []shapeJSON{moved}}, nil)
				require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

				msg := waitWSMessage(t, editorWS, "shape:upserted")

				var got shapeJSON
				require.NoError(t, json.Unmarshal(msg.Data, &got))
				assert.Equal(t, moved.ID, got.ID)
				assert.InDelta(t, moved.L, got.L, 0.001)
			},
		},
		{
			name: "connection upsert reaches other users",
			run: func(t *testing.T) {
				resp, data := owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/connections",
					connectionUpsertRequest{Connection: connectionJSON{FID: shape.ID, TID: other.ID}}, nil)
				require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

				msg := waitWSMessage(t, editorWS, "connection:upserted")

				var got connectionJSON
				require.NoError(t, json.Unmarshal(msg.Data, &got))
				assert.Equal(t, shape.ID, got.FID)
				assert.Equal(t, other.ID, got.TID)
			},
		},
		{
			name: "comment add reaches other users",
			run: func(t *testing.T) {
				resp, data := editor.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/comments/"+shape.ID,
					commentCreateRequest{Text: "looks fine"}, &commentCreateResponse{})
				require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)

				msg := waitWSMessage(t, ownerWS, "comment:added")

				var shapeID string
				require.NoError(t, json.Unmarshal(msg.Data, &shapeID))
				assert.Equal(t, shape.ID, shapeID)
			},
		},
		{
			name: "cursor move reaches other users",
			run: func(t *testing.T) {
				editorWS.sendCursor(t, diagramID, 42.5, 84.25)

				msg := waitWSMessage(t, ownerWS, "cursor:move")

				var got struct {
					UserID   string  `json:"userId"`
					Username string  `json:"username"`
					X        float64 `json:"x"`
					Y        float64 `json:"y"`
				}
				require.NoError(t, json.Unmarshal(msg.Data, &got))
				assert.Equal(t, editorUser.ID, got.UserID)
				assert.InDelta(t, 42.5, got.X, 0.001)
				assert.InDelta(t, 84.25, got.Y, 0.001)
			},
		},
		{
			name: "shape delete reaches other users",
			run: func(t *testing.T) {
				resp, data := owner.jsonDo(http.MethodDelete, "/api/diagrams/"+diagramID+"/shapes/"+other.ID, nil, nil)
				require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

				msg := waitWSMessage(t, editorWS, "shape:deleted")

				var shapeID string
				require.NoError(t, json.Unmarshal(msg.Data, &shapeID))
				assert.Equal(t, other.ID, shapeID)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}

// TestIntegration_WebSocketUnauthorized — WS без сессии не поднимается.
func TestIntegration_WebSocketUnauthorized(t *testing.T) {
	truncateAllTest(t)

	owner := newClient(t)
	owner.createFakeUser()
	diagramID := owner.createDiagram("ws-anon")

	engine := nbhttp.NewEngine(nbhttp.Config{})
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Stop)

	dialer := &ws.Dialer{
		Engine:      engine,
		Upgrader:    ws.NewUpgrader(),
		DialTimeout: 5 * time.Second,
	}

	_, _, err := dialer.Dial(
		fmt.Sprintf("ws://127.0.0.1:%d/ws?diagramID=%s", testWSPort, diagramID),
		nil,
	)
	require.ErrorIs(t, err, ws.ErrBadHandshake)
}
