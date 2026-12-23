//go:build integration && postgres

package application

import (
	"context"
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

	u, err := url.Parse(c.baseURL)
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

	cl, err := c.dialWSRaw(t, diagramID, c.sessionCookie())
	require.NoError(t, err, "ws dial")

	return cl
}

// dialWSRaw — dialWS с явной cookie: пустая строка проверяет отказ анонимному
// клиенту. Подключение и клиентский nbio-engine закрываются в cleanup.
func (c *e2eClient) dialWSRaw(t *testing.T, diagramID, cookie string) (*wsClient, error) {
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

	header := http.Header{}
	if cookie != "" {
		header.Set("Cookie", "KLUBOK_SID="+cookie)
	}

	conn, _, err := dialer.Dial(
		fmt.Sprintf("ws://127.0.0.1:%d/ws?diagramID=%s", c.wsPort, diagramID),
		header,
	)
	if err != nil {
		return nil, err
	}

	cl.conn = conn
	t.Cleanup(func() { _ = conn.Close() })

	return cl, nil
}

// waitWSMessage ждёт сообщение заданного типа, попутные типы пропускает.
func waitWSMessage(t *testing.T, cl *wsClient, msgType string) wsMessage {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	for {
		select {
		case msg := <-cl.msgs:
			if msg.Type == msgType {
				return msg
			}
		case <-ctx.Done():
			t.Fatalf("waiting for ws message %q: %v", msgType, ctx.Err())
			return wsMessage{}
		}
	}
}

// waitWSMessageUnless ждёт sentinel и падает, если раньше пришёл forbidden.
// Используется как барьер в проверках «автору не приходит его же событие»:
// более поздний broadcast (комментарий) доказывает, что ранний уже был бы доставлен.
func waitWSMessageUnless(t *testing.T, cl *wsClient, sentinel, forbidden string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	for {
		select {
		case msg := <-cl.msgs:
			if msg.Type == forbidden {
				t.Fatalf("unexpected ws message %q before %q", forbidden, sentinel)
			}

			if msg.Type == sentinel {
				return
			}
		case <-ctx.Done():
			t.Fatalf("waiting for ws message %q: %v", sentinel, ctx.Err())
		}
	}
}

// sendJSON отправляет в WS произвольное сообщение.
func (cl *wsClient) sendJSON(t *testing.T, payload map[string]any) {
	t.Helper()

	raw, err := json.Marshal(payload)
	require.NoError(t, err)
	require.NoError(t, cl.conn.WriteMessage(ws.TextMessage, raw))
}

// sendCursor отправляет в WS движение курсора, как это делает фронт.
func (cl *wsClient) sendCursor(t *testing.T, diagramID string, x, y float64) {
	t.Helper()

	cl.sendJSON(t, map[string]any{
		"type":      domain.WebSocketMessageTypeCursorMove.String(),
		"diagramId": diagramID,
		"timestamp": time.Now().Unix(),
		"data":      map[string]any{"x": x, "y": y},
	})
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

	owner.addCollaborator(diagramID, editorUser.Username, "EDIT")

	// Порядок: сначала владелец, потом редактор — welcome и user:connected
	// распределяются так, что каждый получает и своё подключение, и чужое.
	ownerWS := owner.dialWS(t, diagramID)
	editorWS := editor.dialWS(t, diagramID)

	waitWSMessage(t, ownerWS, "ws:connected")
	waitWSMessage(t, editorWS, "ws:connected")
	waitWSMessage(t, ownerWS, "user:connected")  // своё подключение
	waitWSMessage(t, editorWS, "user:connected") // своё подключение
	waitWSMessage(t, ownerWS, "user:connected")  // подключение редактора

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

				// Барьер: комментарий редактора доставится владельцу. Если бы
				// автору пришёл его shape:upserted, он был бы раньше комментария.
				resp, data = editor.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/comments/"+shape.ID,
					commentCreateRequest{Text: "barrier"}, &commentCreateResponse{})
				require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)

				waitWSMessageUnless(t, ownerWS, "comment:added", "shape:upserted")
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

				resp, data = owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/comments/"+other.ID,
					commentCreateRequest{Text: "barrier"}, &commentCreateResponse{})
				require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)

				waitWSMessageUnless(t, editorWS, "comment:added", "shape:upserted")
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
			name: "stat and online users see both connections",
			run: func(t *testing.T) {
				var stat diagramStatResponse
				resp, data := owner.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/stat", nil, &stat)
				require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
				assert.Equal(t, int32(2), stat.WebsocketConnections)

				var cursor *cursorPositionJSON
				for i := range stat.CursorPositions {
					if stat.CursorPositions[i].UserID == editorUser.ID {
						cursor = &stat.CursorPositions[i]
					}
				}
				require.NotNil(t, cursor, "cursor of the editor must be in stat")
				assert.InDelta(t, 42.5, cursor.X, 0.001)
				assert.InDelta(t, 84.25, cursor.Y, 0.001)

				var online diagramOnlineUsersResponse
				resp, _ = owner.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/onlineUsers", nil, &online)
				require.Equal(t, http.StatusOK, resp.StatusCode)
				assert.Len(t, online.OnlineUsers, 2)
			},
		},
		{
			name: "ping gets pong and unknown message is ignored",
			run: func(t *testing.T) {
				editorWS.sendJSON(t, map[string]any{
					"type":      "totally:unknown",
					"diagramId": diagramID,
					"timestamp": time.Now().Unix(),
					"data":      nil,
				})

				editorWS.sendJSON(t, map[string]any{
					"type":      domain.WebSocketMessageTypePing.String(),
					"diagramId": diagramID,
					"timestamp": time.Now().Unix(),
					"data":      nil,
				})

				msg := waitWSMessage(t, editorWS, "ws:pong")
				assert.Equal(t, diagramID, msg.DiagramID)
			},
		},
		{
			name: "cursor to another diagram is not delivered",
			run: func(t *testing.T) {
				editorWS.sendCursor(t, domain.NewID(), 1, 2)

				// Барьер обработки: pong подтверждает, что сервер уже обработал
				// кадр с чужим diagramID и не стал его рассылать.
				editorWS.sendJSON(t, map[string]any{
					"type":      domain.WebSocketMessageTypePing.String(),
					"diagramId": diagramID,
					"timestamp": time.Now().Unix(),
					"data":      nil,
				})
				waitWSMessage(t, editorWS, "ws:pong")

				// Барьер доставки: комментарий редактора доставляется владельцу.
				resp, data := editor.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/comments/"+shape.ID,
					commentCreateRequest{Text: "barrier"}, &commentCreateResponse{})
				require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)

				waitWSMessageUnless(t, ownerWS, "comment:added", "cursor:move")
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
		{
			name: "editor disconnect is broadcast and shrinks stat",
			run: func(t *testing.T) {
				require.NoError(t, editorWS.conn.Close())

				msg := waitWSMessage(t, ownerWS, "user:disconnected")

				var got domain.WebSocketUser
				require.NoError(t, json.Unmarshal(msg.Data, &got))
				assert.Equal(t, editorUser.ID, got.ID.String())

				// unregister выполнен до broadcast, поэтому stat уже уменьшился.
				var stat diagramStatResponse
				resp, _ := owner.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/stat", nil, &stat)
				require.Equal(t, http.StatusOK, resp.StatusCode)
				assert.Equal(t, int32(1), stat.WebsocketConnections)

				var online diagramOnlineUsersResponse
				resp, _ = owner.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/onlineUsers", nil, &online)
				require.Equal(t, http.StatusOK, resp.StatusCode)
				assert.Len(t, online.OnlineUsers, 1)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}

// TestIntegration_WebSocketAccess — доступ к WS проверяется при рукопожатии:
// аноним и чужой без прав получают отказ, VIEW-коллаборатор подключается.
func TestIntegration_WebSocketAccess(t *testing.T) {
	truncateAllTest(t)

	owner := newClient(t)
	owner.createFakeUser()

	stranger := newClient(t)
	stranger.createFakeUser()

	viewer := newClient(t)
	viewerUser := viewer.createFakeUser()

	diagramID := owner.createDiagram("ws-access")
	owner.addCollaborator(diagramID, viewerUser.Username, "VIEW")

	tests := []struct {
		name    string
		client  *e2eClient
		cookie  string
		wantErr error
	}{
		{
			name:    "anonymous is rejected",
			client:  newClient(t),
			cookie:  "",
			wantErr: ws.ErrBadHandshake,
		},
		{
			name:    "stranger without permission is rejected",
			client:  stranger,
			cookie:  stranger.sessionCookie(),
			wantErr: ws.ErrBadHandshake,
		},
		{
			name:   "view collaborator connects",
			client: viewer,
			cookie: viewer.sessionCookie(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cl, err := tt.client.dialWSRaw(t, diagramID, tt.cookie)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)

				return
			}

			require.NoError(t, err)
			waitWSMessage(t, cl, "ws:connected")
		})
	}
}

// Несколько WS-сессий одного пользователя: события другой сессии доходят до
// всех его подключений, onlineUsers дедуплицирует пользователя, а stat считает
// соединения; закрытие одной сессии не убирает пользователя из online.
func TestIntegration_WebSocketMultiSession(t *testing.T) {
	truncateAllTest(t)

	owner := newClient(t)
	ownerUser := owner.createFakeUser()

	editor := newClient(t)
	editorUser := editor.createFakeUser()

	diagramID := owner.createDiagram("ws-multi-session")

	owner.addCollaborator(diagramID, editorUser.Username, "EDIT")

	ownerWS1 := owner.dialWS(t, diagramID)
	ownerWS2 := owner.dialWS(t, diagramID)
	editorWS := editor.dialWS(t, diagramID)

	for _, cl := range []*wsClient{ownerWS1, ownerWS2, editorWS} {
		waitWSMessage(t, cl, "ws:connected")
	}

	shape := testShape(domain.NewID(), "S", "editor shape")

	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "online users deduplicate but stat counts both owner sessions",
			run: func(t *testing.T) {
				var stat diagramStatResponse
				resp, data := owner.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/stat", nil, &stat)
				require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
				assert.Equal(t, int32(3), stat.WebsocketConnections)

				var online diagramOnlineUsersResponse
				resp, data = owner.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/onlineUsers", nil, &online)
				require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
				require.Len(t, online.OnlineUsers, 2)

				ids := []string{online.OnlineUsers[0].ID, online.OnlineUsers[1].ID}
				assert.Contains(t, ids, ownerUser.ID)
				assert.Contains(t, ids, editorUser.ID)
			},
		},
		{
			name: "editor event reaches both sessions of another user",
			run: func(t *testing.T) {
				resp, data := editor.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
					shapeUpsertRequest{Shape: shape}, nil)
				require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

				for i, cl := range []*wsClient{ownerWS1, ownerWS2} {
					msg := waitWSMessage(t, cl, "shape:upserted")

					var got shapeJSON
					require.NoError(t, json.Unmarshal(msg.Data, &got))
					assert.Equal(t, shape.ID, got.ID, "owner session %d", i)
				}

				// Автор события (все его сессии) его не получает.
				resp, data = owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/comments/"+shape.ID,
					commentCreateRequest{Text: "barrier"}, &commentCreateResponse{})
				require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)
				waitWSMessageUnless(t, editorWS, "comment:added", "shape:upserted")
			},
		},
		{
			name: "closing one session keeps the user online",
			run: func(t *testing.T) {
				require.NoError(t, ownerWS1.conn.Close())
				waitWSMessage(t, editorWS, "user:disconnected")

				var stat diagramStatResponse
				resp, data := owner.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/stat", nil, &stat)
				require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
				assert.Equal(t, int32(2), stat.WebsocketConnections)

				var online diagramOnlineUsersResponse
				resp, data = owner.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/onlineUsers", nil, &online)
				require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
				require.Len(t, online.OnlineUsers, 2)
			},
		},
		{
			name: "closing last owner session removes the owner",
			run: func(t *testing.T) {
				require.NoError(t, ownerWS2.conn.Close())
				waitWSMessage(t, editorWS, "user:disconnected")

				var stat diagramStatResponse
				resp, data := owner.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/stat", nil, &stat)
				require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
				assert.Equal(t, int32(1), stat.WebsocketConnections)

				var online diagramOnlineUsersResponse
				resp, data = owner.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/onlineUsers", nil, &online)
				require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
				require.Len(t, online.OnlineUsers, 1)
				assert.Equal(t, editorUser.ID, online.OnlineUsers[0].ID)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}
