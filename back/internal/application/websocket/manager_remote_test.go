package websocket

import (
	"bytes"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	ws "github.com/lesismal/nbio/nbhttp/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"klubok/internal/domain"
)

// testDeliveryTimeout — максимум ожидания асинхронной доставки в тестах.
const testDeliveryTimeout = 5 * time.Second

func TestManager_mergeCursorPositions(t *testing.T) {
	local := []domain.WebSocketCursorPosition{
		{UserID: "user-1", Username: "alice", X: 1, Y: 2},
	}
	remote := []domain.WebSocketCursorPosition{
		{UserID: "user-1", Username: "alice-duplicate", X: 99, Y: 99},
		{UserID: "user-2", Username: "bob", X: 3, Y: 4},
	}

	tests := []struct {
		name   string
		local  []domain.WebSocketCursorPosition
		remote []domain.WebSocketCursorPosition
		want   []domain.WebSocketCursorPosition
	}{
		{
			name:  "No remote returns local as is",
			local: local,
			want:  local,
		},
		{
			name:   "Empty local takes remote",
			remote: remote,
			want:   remote,
		},
		{
			name:   "Duplicates deduped by user id, local wins",
			local:  local,
			remote: remote,
			want: []domain.WebSocketCursorPosition{
				{UserID: "user-1", Username: "alice", X: 1, Y: 2},
				{UserID: "user-2", Username: "bob", X: 3, Y: 4},
			},
		},
		{
			name: "Both empty",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := mergeCursorPositions(tt.local, tt.remote)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestManager_DiagramIDs(t *testing.T) {
	tests := []struct {
		name        string
		connections map[domain.DiagramID][]*ws.Conn
		want        []domain.DiagramID
	}{
		{
			name:        "No connections",
			connections: make(map[domain.DiagramID][]*ws.Conn),
			want:        []domain.DiagramID{},
		},
		{
			name: "Diagram ids collected",
			connections: map[domain.DiagramID][]*ws.Conn{
				"diagram-1": nil,
				"diagram-2": nil,
			},
			want: []domain.DiagramID{"diagram-1", "diagram-2"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wm := &Manager{connections: tt.connections}

			got := wm.DiagramIDs()

			assert.Len(t, got, len(tt.want))
			assert.ElementsMatch(t, tt.want, got)
		})
	}
}

// remoteStub собирает RemoteFuncs с фиксированными presence-данными других реплик.
func remoteStub(users []domain.WebSocketUser, connections int, cursors []domain.WebSocketCursorPosition) *RemoteFuncs {
	return &RemoteFuncs{
		Users:           func(domain.DiagramID) []domain.WebSocketUser { return users },
		Connections:     func(domain.DiagramID) int { return connections },
		CursorPositions: func(domain.DiagramID) []domain.WebSocketCursorPosition { return cursors },
	}
}

func TestManager_GetDiagramUsers_WithRemote(t *testing.T) {
	const diagramID = domain.DiagramID("diagram-1")

	localAlice := []domain.WebSocketUser{{ID: "user-1", Username: "alice"}}

	tests := []struct {
		name   string
		remote *RemoteFuncs
		local  bool // есть ли локальное соединение
		want   []domain.WebSocketUser
	}{
		{
			name:   "Local users only without remote",
			remote: nil,
			local:  true,
			want:   localAlice,
		},
		{
			name:   "Remote users merged, duplicates deduped by local",
			remote: remoteStub([]domain.WebSocketUser{{ID: "user-1", Username: "alice-duplicate"}, {ID: "user-2", Username: "bob"}}, 0, nil),
			local:  true,
			want: []domain.WebSocketUser{
				{ID: "user-1", Username: "alice"},
				{ID: "user-2", Username: "bob"},
			},
		},
		{
			name:   "Remote users kept as is when no local connections",
			remote: remoteStub([]domain.WebSocketUser{{ID: "user-1", Username: "alice-duplicate"}, {ID: "user-2", Username: "bob"}}, 0, nil),
			local:  false,
			want: []domain.WebSocketUser{
				{ID: "user-1", Username: "alice-duplicate"},
				{ID: "user-2", Username: "bob"},
			},
		},
		{
			name:   "Remote only user when no local connections",
			remote: remoteStub([]domain.WebSocketUser{{ID: "user-2", Username: "bob"}}, 0, nil),
			local:  false,
			want:   []domain.WebSocketUser{{ID: "user-2", Username: "bob"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var wm *Manager
			if tt.local {
				conn := &ws.Conn{}
				wm = &Manager{
					connections: map[domain.DiagramID][]*ws.Conn{diagramID: {conn}},
					connInfo: map[*ws.Conn]ConnInfo{
						conn: {DiagramID: diagramID, UserID: "user-1", Username: "alice"},
					},
					remote: tt.remote,
					log:    zap.NewNop(),
				}
			} else {
				wm = &Manager{
					remote: tt.remote,
					log:    zap.NewNop(),
				}
			}

			got := wm.GetDiagramUsers(diagramID)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestManager_GetDiagramStats_WithRemote(t *testing.T) {
	const diagramID = domain.DiagramID("diagram-1")

	localCursor := domain.WebSocketCursorPosition{UserID: "user-1", Username: "alice", X: 1, Y: 2}

	tests := []struct {
		name            string
		remote          *RemoteFuncs
		wantConnections int
		wantCursors     []domain.WebSocketCursorPosition
	}{
		{
			name:            "Local stats only without remote",
			remote:          nil,
			wantConnections: 2,
			wantCursors:     []domain.WebSocketCursorPosition{localCursor},
		},
		{
			name: "Remote connections and cursors merged",
			remote: remoteStub(
				[]domain.WebSocketUser{{ID: "user-2", Username: "bob"}},
				3,
				[]domain.WebSocketCursorPosition{
					{UserID: "user-1", Username: "alice-duplicate", X: 99, Y: 99},
					{UserID: "user-2", Username: "bob", X: 3, Y: 4},
				},
			),
			wantConnections: 5,
			wantCursors: []domain.WebSocketCursorPosition{
				localCursor,
				{UserID: "user-2", Username: "bob", X: 3, Y: 4},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wm := &Manager{
				connections: map[domain.DiagramID][]*ws.Conn{diagramID: {&ws.Conn{}, &ws.Conn{}}},
				cursorPositions: map[domain.DiagramID]map[domain.UserID]domain.WebSocketCursorPosition{
					diagramID: {"user-1": localCursor},
				},
				remote: tt.remote,
				log:    zap.NewNop(),
			}

			got := wm.GetDiagramStats(diagramID)

			assert.Equal(t, tt.wantConnections, got.Connections)
			assert.Equal(t, tt.wantCursors, got.CursorPositions)
		})
	}
}

func TestManager_broadcast(t *testing.T) {
	const diagramID = domain.DiagramID("diagram-1")
	const userID = domain.UserID("user-9")

	errRemote := errors.New("remote failed")

	type remoteCall struct {
		diagramID domain.DiagramID
		msg       Message
		notFor    *domain.UserID
	}

	tests := []struct {
		name      string
		remote    func(calls *[]remoteCall) *RemoteFuncs
		wantErr   error
		wantCalls int
	}{
		{
			name: "Remote receives the message once",
			remote: func(calls *[]remoteCall) *RemoteFuncs {
				return &RemoteFuncs{
					Broadcast: func(d domain.DiagramID, m Message, nf *domain.UserID) error {
						*calls = append(*calls, remoteCall{diagramID: d, msg: m, notFor: nf})

						return nil
					},
				}
			},
			wantCalls: 1,
		},
		{
			name: "Remote error is wrapped",
			remote: func(calls *[]remoteCall) *RemoteFuncs {
				return &RemoteFuncs{
					Broadcast: func(d domain.DiagramID, m Message, nf *domain.UserID) error {
						*calls = append(*calls, remoteCall{diagramID: d, msg: m, notFor: nf})

						return errRemote
					},
				}
			},
			wantErr:   errors.New("broadcast remote: remote failed"),
			wantCalls: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls []remoteCall

			wm := &Manager{
				remote: tt.remote(&calls),
				log:    zap.NewNop(),
			}

			msg := Message{Type: domain.WebSocketMessageTypeCursorMove, DiagramID: diagramID}
			notFor := userID
			err := wm.broadcast(diagramID, msg, &notFor)

			if tt.wantErr != nil {
				require.EqualError(t, err, tt.wantErr.Error())
			} else {
				require.NoError(t, err)
			}

			require.Len(t, calls, tt.wantCalls)
			if tt.wantCalls > 0 {
				assert.Equal(t, diagramID, calls[0].diagramID)
				assert.Equal(t, msg.Type, calls[0].msg.Type)
				require.NotNil(t, calls[0].notFor)
				assert.Equal(t, userID, *calls[0].notFor)
			}
		})
	}
}

// TestManager_broadcast_LocalDeliveryWithoutRemote проверяет fallback: без
// фанаута broadcast доставляет сообщение локальным соединениям. Эффект виден
// по реальному websocket-кадру, записанному в net.Pipe (сервер не маскирует
// payload, поэтому JSON виден в сырых байтах кадра).
func TestManager_broadcast_LocalDeliveryWithoutRemote(t *testing.T) {
	const diagramID = domain.DiagramID("diagram-1")

	server, client := net.Pipe()
	t.Cleanup(func() { _ = client.Close() })

	// net.Pipe синхронный: handshake-запись сервера блокируется, пока клиент
	// не читает. Собираем всё прочитанное и ищем в буфере payload события.
	var (
		mu      sync.Mutex
		got     []byte
		markOne sync.Once
	)
	received := make(chan struct{})
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := client.Read(buf)
			if n > 0 {
				mu.Lock()
				got = append(got, buf[:n]...)
				found := bytes.Contains(got, []byte(`"cursor:move"`))
				mu.Unlock()

				if found {
					markOne.Do(func() { close(received) })

					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	wm := &Manager{log: zap.NewNop()}
	wm.setupUpgrader()
	wm.setupHandlers()

	wsc := upgradeConn(t, wm.upgrader, "127.0.0.1:5678", server)
	wm.connections = map[domain.DiagramID][]*ws.Conn{diagramID: {wsc}}
	wm.connInfo = map[*ws.Conn]ConnInfo{
		wsc: {DiagramID: diagramID, UserID: domain.UserID("user-2")},
	}

	// notFor указывает на другого пользователя — сообщение должно дойти до user-2.
	notFor := domain.UserID("user-1")

	errCh := make(chan error, 1)
	go func() {
		errCh <- wm.broadcast(diagramID, Message{Type: domain.WebSocketMessageTypeCursorMove, DiagramID: diagramID}, &notFor)
	}()

	select {
	case <-received:
	case <-time.After(testDeliveryTimeout):
		mu.Lock()
		defer mu.Unlock()
		t.Fatalf("локальная доставка не выполнена: кадр не получен, прочитано %d байт", len(got))
	}

	mu.Lock()
	assert.Contains(t, string(got), `"cursor:move"`)
	mu.Unlock()

	require.NoError(t, <-errCh)
}

func TestManager_broadcast_NoLocalDeliveryWhenRemoteSet(t *testing.T) {
	const diagramID = domain.DiagramID("diagram-1")

	var remoteCalls int

	wm := &Manager{
		// Соединение-заглушка: локальная доставка вызвала бы WriteMessage
		// на zero-value conn (паника) — её отсутствие и проверяем.
		connections: map[domain.DiagramID][]*ws.Conn{diagramID: {&ws.Conn{}}},
		connInfo:    make(map[*ws.Conn]ConnInfo),
		remote: &RemoteFuncs{
			Broadcast: func(domain.DiagramID, Message, *domain.UserID) error {
				remoteCalls++

				return nil
			},
		},
		log: zap.NewNop(),
	}

	err := wm.broadcast(diagramID, Message{Type: domain.WebSocketMessageTypeShapeUpserted, DiagramID: diagramID}, nil)

	// Локальную доставку делает фанаут при получении события: локальные
	// соединения получили бы сообщение дважды, если бы broadcast дублировал её.
	require.NoError(t, err)
	assert.Equal(t, 1, remoteCalls)
}
