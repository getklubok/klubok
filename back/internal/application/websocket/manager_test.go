package websocket

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	ws "github.com/lesismal/nbio/nbhttp/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"klubok/internal/application/websocket/mocks"
	"klubok/internal/domain"
)

func TestManager_getSession(t *testing.T) {
	tests := []struct {
		name    string
		cid     domain.CookieID
		mgr     func(t *testing.T) *Manager
		want    *domain.Session
		wantErr error
	}{
		{
			name: "Cache hit",
			cid:  domain.CookieID("cid-123"),
			mgr: func(t *testing.T) *Manager {
				t.Helper()
				cache := mocks.NewSessionCacheMock(t)

				expected := &domain.Session{
					ID:       domain.SessionID("session-1"),
					CookieID: domain.CookieID("cid-123"),
					UserID:   domain.UserID("user-1"),
				}
				cache.EXPECT().Get(domain.CookieID("cid-123")).Return(expected, true)

				return &Manager{
					sessionCache: cache,
					log:          zap.NewNop(),
				}
			},
			want: &domain.Session{
				ID:       domain.SessionID("session-1"),
				CookieID: domain.CookieID("cid-123"),
				UserID:   domain.UserID("user-1"),
			},
		},
		{
			name: "Cache miss - found in service",
			cid:  domain.CookieID("cid-123"),
			mgr: func(t *testing.T) *Manager {
				t.Helper()
				cache := mocks.NewSessionCacheMock(t)
				sess := mocks.NewSessionServiceMock(t)

				cache.EXPECT().Get(domain.CookieID("cid-123")).Return(nil, false)
				sess.EXPECT().
					FindByCID(mock.Anything, domain.CookieID("cid-123")).
					Return(domain.Session{
						ID:       domain.SessionID("session-1"),
						CookieID: domain.CookieID("cid-123"),
						UserID:   domain.UserID("user-1"),
					}, nil)
				cache.EXPECT().Add(domain.CookieID("cid-123"), mock.Anything).Return(false)

				return &Manager{
					sessionCache:   cache,
					sessionService: sess,
					log:            zap.NewNop(),
				}
			},
			want: &domain.Session{
				ID:       domain.SessionID("session-1"),
				CookieID: domain.CookieID("cid-123"),
				UserID:   domain.UserID("user-1"),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wm := tt.mgr(t)
			got, err := wm.getSession(context.Background(), tt.cid)
			if tt.wantErr != nil {
				assert.EqualError(t, err, tt.wantErr.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestManager_getUser(t *testing.T) {
	tests := []struct {
		name    string
		id      domain.UserID
		mgr     func(t *testing.T) *Manager
		want    *domain.User
		wantErr error
	}{
		{
			name: "Cache hit",
			id:   domain.UserID("user-1"),
			mgr: func(t *testing.T) *Manager {
				t.Helper()
				cache := mocks.NewUserCacheMock(t)

				expected := &domain.User{
					ID:       domain.UserID("user-1"),
					Email:    "test@example.com",
					Username: "testuser",
				}
				cache.EXPECT().Get(domain.UserID("user-1")).Return(expected, true)

				return &Manager{
					userCache: cache,
					log:       zap.NewNop(),
				}
			},
			want: &domain.User{
				ID:       domain.UserID("user-1"),
				Email:    "test@example.com",
				Username: "testuser",
			},
		},
		{
			name: "Cache miss - found in service",
			id:   domain.UserID("user-1"),
			mgr: func(t *testing.T) *Manager {
				t.Helper()
				cache := mocks.NewUserCacheMock(t)
				user := mocks.NewUserServiceMock(t)

				cache.EXPECT().Get(domain.UserID("user-1")).Return(nil, false)
				user.EXPECT().
					FindByID(mock.Anything, domain.UserID("user-1")).
					Return(&domain.User{
						ID:       domain.UserID("user-1"),
						Email:    "test@example.com",
						Username: "testuser",
					}, nil)
				cache.EXPECT().Add(domain.UserID("user-1"), mock.Anything).Return(false)

				return &Manager{
					userCache:   cache,
					userService: user,
					log:         zap.NewNop(),
				}
			},
			want: &domain.User{
				ID:       domain.UserID("user-1"),
				Email:    "test@example.com",
				Username: "testuser",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wm := tt.mgr(t)
			got, err := wm.getUser(context.Background(), tt.id)
			if tt.wantErr != nil {
				assert.EqualError(t, err, tt.wantErr.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestManager_GetDiagramUsers(t *testing.T) {
	tests := []struct {
		name      string
		diagramID domain.DiagramID
		mgr       func(t *testing.T) *Manager
		want      []domain.WebSocketUser
	}{
		{
			name:      "Success",
			diagramID: domain.DiagramID("diagram-1"),
			mgr: func(t *testing.T) *Manager {
				t.Helper()

				conn := &ws.Conn{}

				return &Manager{
					connections: map[domain.DiagramID][]*ws.Conn{
						domain.DiagramID("diagram-1"): {conn},
					},
					connInfo: map[*ws.Conn]ConnInfo{
						conn: {
							UserID:    domain.UserID("user-1"),
							Username:  "username",
							DiagramID: domain.DiagramID("diagram-1"),
						},
					},
				}
			},
			want: []domain.WebSocketUser{
				{
					ID:       domain.UserID("user-1"),
					Username: "username",
				},
			},
		},
		{
			name:      "No connections",
			diagramID: domain.DiagramID("diagram-1"),
			mgr: func(t *testing.T) *Manager {
				t.Helper()
				return &Manager{
					connections: make(map[domain.DiagramID][]*ws.Conn),
					connInfo:    make(map[*ws.Conn]ConnInfo),
				}
			},
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wm := tt.mgr(t)
			got := wm.GetDiagramUsers(tt.diagramID)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestManager_GetDiagramStats(t *testing.T) {
	tests := []struct {
		name      string
		diagramID domain.DiagramID
		mgr       func(t *testing.T) *Manager
		want      domain.WebSocketStatDiagram
	}{
		{
			name:      "Empty diagram",
			diagramID: domain.DiagramID("diagram-1"),
			mgr: func(t *testing.T) *Manager {
				t.Helper()
				return &Manager{
					connections:     make(map[domain.DiagramID][]*ws.Conn),
					cursorPositions: make(map[domain.DiagramID]map[domain.UserID]domain.WebSocketCursorPosition),
				}
			},
			want: domain.WebSocketStatDiagram{
				DiagramID:   domain.DiagramID("diagram-1"),
				Connections: 0,
			},
		},
		{
			name:      "With connections",
			diagramID: domain.DiagramID("diagram-1"),
			mgr: func(t *testing.T) *Manager {
				t.Helper()
				wm := &Manager{
					connections:     make(map[domain.DiagramID][]*ws.Conn),
					cursorPositions: make(map[domain.DiagramID]map[domain.UserID]domain.WebSocketCursorPosition),
				}
				wm.connections[domain.DiagramID("diagram-1")] = []*ws.Conn{nil, nil}
				wm.cursorPositions[domain.DiagramID("diagram-1")] = map[domain.UserID]domain.WebSocketCursorPosition{
					domain.UserID("user-1"): {
						UserID:   domain.UserID("user-1"),
						Username: "testuser",
						X:        10.5,
						Y:        20.3,
					},
				}
				return wm
			},
			want: domain.WebSocketStatDiagram{
				DiagramID:   domain.DiagramID("diagram-1"),
				Connections: 2,
				CursorPositions: []domain.WebSocketCursorPosition{
					{
						UserID:   domain.UserID("user-1"),
						Username: "testuser",
						X:        10.5,
						Y:        20.3,
					},
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wm := tt.mgr(t)
			got := wm.GetDiagramStats(tt.diagramID)
			assert.Equal(t, tt.want.DiagramID, got.DiagramID)
			assert.Equal(t, tt.want.Connections, got.Connections)
			if tt.want.CursorPositions == nil {
				assert.Nil(t, got.CursorPositions)
			} else {
				assert.ElementsMatch(t, tt.want.CursorPositions, got.CursorPositions)
			}
		})
	}
}

func TestClientIP(t *testing.T) {
	tests := []struct {
		name   string
		header string
		remote string
		want   string
	}{
		{
			name:   "X-Real-IP has priority",
			header: "203.0.113.7",
			remote: "127.0.0.1:5678",
			want:   "203.0.113.7",
		},
		{
			name:   "fallback to RemoteAddr",
			remote: "127.0.0.1:5678",
			want:   "127.0.0.1:5678",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/ws", nil)
			r.RemoteAddr = tt.remote
			if tt.header != "" {
				r.Header.Set("X-Real-IP", tt.header)
			}

			assert.Equal(t, tt.want, clientIP(r))
		})
	}
}

func TestManager_MaskRemoteAddrInLogs(t *testing.T) {
	tests := []struct {
		name       string
		masker     domain.IPMasker
		remote     string
		clientIP   string
		registered bool
		wantAddr   string
	}{
		{
			name:       "Masker disabled - full client ip in logs",
			masker:     domain.IPMasker{Enabled: false, V4Octets: 3, V6Octets: 7},
			remote:     "127.0.0.1:5678",
			clientIP:   "1.2.3.4",
			registered: true,
			wantAddr:   "1.2.3.4",
		},
		{
			name:       "Masker enabled - truncated ipv4 client ip in logs",
			masker:     domain.IPMasker{Enabled: true, V4Octets: 3, V6Octets: 7},
			remote:     "127.0.0.1:5678",
			clientIP:   "1.2.3.4",
			registered: true,
			wantAddr:   "1.2.3.x",
		},
		{
			name:       "Masker enabled - truncated ipv6 client ip in logs",
			masker:     domain.IPMasker{Enabled: true, V4Octets: 3, V6Octets: 7},
			remote:     "[::1]:5678",
			clientIP:   "2001:db8:85a3:0:0:8a2e:370:7334",
			registered: true,
			wantAddr:   "2001:db8:85a3:0:0:8a2e:370:x",
		},
		{
			name:       "Unregistered connection - falls back to remote addr",
			masker:     domain.IPMasker{Enabled: true, V4Octets: 3, V6Octets: 7},
			remote:     "127.0.0.1:5678",
			registered: false,
			wantAddr:   "127.0.0.x",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// net.Pipe синхронный: handshake-запись сервера блокируется,
			// пока клиент не читает. Сливаем клиентский конец.
			server, client := net.Pipe()
			go func() {
				_, _ = io.Copy(io.Discard, client)
				_ = client.Close()
			}()

			core, logs := observer.New(zapcore.InfoLevel)
			wm := &Manager{
				ipMasker:        tt.masker,
				log:             zap.New(core),
				connInfo:        make(map[*ws.Conn]ConnInfo),
				userConnections: make(map[domain.UserID]int),
			}
			wm.setupUpgrader()
			wm.setupHandlers()

			wsc := upgradeConn(t, wm.upgrader, tt.remote, server)
			if tt.registered {
				wm.connInfo[wsc] = ConnInfo{ClientIP: tt.clientIP}
			}

			// OnClose вызывается из CloseAndClean и логирует remote_addr.
			wsc.CloseAndClean(nil)

			_ = client.Close()

			entries := logs.FilterMessage("OnClose:").All()
			assert.Len(t, entries, 1)
			if len(entries) == 1 {
				assert.Equal(t, tt.wantAddr, entries[0].ContextMap()["remote_addr"])
			}
		})
	}
}

func TestManager_unregisterConnection_UniqueUsers(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		userID    = domain.UserID("user-1")
		otherID   = domain.UserID("user-2")
	)

	tests := []struct {
		name       string
		userConns  map[domain.UserID]int
		wantUsers  int
		wantCount  int
		wantExists bool
	}{
		{
			name:       "Second connection remains",
			userConns:  map[domain.UserID]int{userID: 2},
			wantUsers:  1,
			wantCount:  1,
			wantExists: true,
		},
		{
			name:       "Last connection removed",
			userConns:  map[domain.UserID]int{userID: 1},
			wantUsers:  0,
			wantCount:  0,
			wantExists: false,
		},
		{
			name:       "Other users remain",
			userConns:  map[domain.UserID]int{userID: 1, otherID: 1},
			wantUsers:  1,
			wantCount:  0,
			wantExists: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conn := new(ws.Conn)
			var sent []Message

			wm := &Manager{
				log: zap.NewNop(),
				connections: map[domain.DiagramID][]*ws.Conn{
					diagramID: {conn},
				},
				connInfo: map[*ws.Conn]ConnInfo{
					conn: {DiagramID: diagramID, UserID: userID, Username: "alice"},
				},
				userConnections: tt.userConns,
				cursorPositions: map[domain.DiagramID]map[domain.UserID]domain.WebSocketCursorPosition{
					diagramID: {userID: {UserID: userID, Username: "alice", X: 1, Y: 2}},
				},
				remote: &RemoteFuncs{
					Broadcast: func(_ domain.DiagramID, msg Message, _ *domain.UserID) error {
						sent = append(sent, msg)

						return nil
					},
				},
			}

			wm.unregisterConnection(conn)

			assert.Equal(t, tt.wantUsers, wm.UniqueUsersCount())
			assert.Equal(t, tt.wantCount, tt.userConns[userID])
			_, exists := tt.userConns[userID]
			assert.Equal(t, tt.wantExists, exists)
			assert.Empty(t, wm.connInfo)
			assert.NotContains(t, wm.connections, diagramID)
			assert.NotContains(t, wm.cursorPositions, diagramID)

			require.Len(t, sent, 1)
			assert.Equal(t, domain.WebSocketMessageTypeUserDisconnected, sent[0].Type)
			assert.Equal(t, domain.WebSocketUser{ID: userID, Username: "alice"}, sent[0].Data)
		})
	}
}

func TestExtractCoordinates(t *testing.T) {
	tests := []struct {
		name      string
		data      any
		fieldName string
		want      float64
	}{
		{
			name:      "Valid x coordinate",
			data:      map[string]any{"x": 10.5, "y": 20.3},
			fieldName: "x",
			want:      10.5,
		},
		{
			name:      "Valid y coordinate",
			data:      map[string]any{"x": 10.5, "y": 20.3},
			fieldName: "y",
			want:      20.3,
		},
		{
			name:      "Field not found",
			data:      map[string]any{"x": 10.5},
			fieldName: "y",
			want:      0,
		},
		{
			name:      "Not a map",
			data:      "not a map",
			fieldName: "x",
			want:      0,
		},
		{
			name:      "Wrong type for field",
			data:      map[string]any{"x": "not a number"},
			fieldName: "x",
			want:      0,
		},
		{
			name:      "Nil data",
			data:      nil,
			fieldName: "x",
			want:      0,
		},
		{
			name:      "Zero coordinate",
			data:      map[string]any{"x": 0.0, "y": 0.0},
			fieldName: "x",
			want:      0.0,
		},
		{
			name:      "Negative coordinate",
			data:      map[string]any{"x": -15.7},
			fieldName: "x",
			want:      -15.7,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractCoordinates(tt.data, tt.fieldName)
			assert.InDelta(t, tt.want, got, 0.001)
		})
	}
}

func TestManager_handleCursorMove_DiagramIsolation(t *testing.T) {
	const (
		registered = domain.DiagramID("diagram-1")
		foreign    = domain.DiagramID("diagram-2")
		userID     = domain.UserID("user-1")
	)

	tests := []struct {
		name               string
		msgDiagram         domain.DiagramID
		wantDiagram        domain.DiagramID
		wantBroadcasts     []domain.DiagramID
		wantSavedPositions bool
	}{
		{
			name:               "Move to own diagram is saved and broadcast",
			msgDiagram:         registered,
			wantDiagram:        registered,
			wantBroadcasts:     []domain.DiagramID{registered},
			wantSavedPositions: true,
		},
		{
			name:               "Move to foreign diagram is ignored",
			msgDiagram:         foreign,
			wantBroadcasts:     nil,
			wantSavedPositions: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conn := new(ws.Conn)
			var (
				broadcasts []domain.DiagramID
				gotNotFor  *domain.UserID
			)

			wm := &Manager{
				log: zap.NewNop(),
				connInfo: map[*ws.Conn]ConnInfo{
					conn: {DiagramID: registered, UserID: userID, Username: "alice"},
				},
				connections: map[domain.DiagramID][]*ws.Conn{
					registered: {conn},
				},
				cursorPositions: make(map[domain.DiagramID]map[domain.UserID]domain.WebSocketCursorPosition),
				remote: &RemoteFuncs{
					Broadcast: func(diagramID domain.DiagramID, _ Message, notFor *domain.UserID) error {
						broadcasts = append(broadcasts, diagramID)
						gotNotFor = notFor

						return nil
					},
				},
			}
			core, logs := observer.New(zapcore.DebugLevel)
			wm.log = zap.New(core)

			wm.handleCursorMove(conn, Message{
				Type:      domain.WebSocketMessageTypeCursorMove,
				DiagramID: tt.msgDiagram,
				Data:      map[string]any{"x": 10.0, "y": 20.0},
			})

			assert.Empty(t, logs.FilterMessage("Broadcast cursor move failed").All())

			assert.Equal(t, tt.wantBroadcasts, broadcasts)
			if tt.wantBroadcasts == nil {
				assert.Nil(t, gotNotFor)
			} else {
				require.NotNil(t, gotNotFor)
				assert.Equal(t, userID, *gotNotFor)
			}

			if !tt.wantSavedPositions {
				assert.Empty(t, wm.cursorPositions)

				return
			}

			position, ok := wm.cursorPositions[tt.wantDiagram][userID]
			assert.True(t, ok)
			assert.InDelta(t, 10.0, position.X, 0)
			assert.InDelta(t, 20.0, position.Y, 0)
		})
	}
}

// newTestManager создаёт Manager с пустыми картами соединений.
func newTestManager() *Manager {
	return &Manager{
		log:             zap.NewNop(),
		connections:     make(map[domain.DiagramID][]*ws.Conn),
		connInfo:        make(map[*ws.Conn]ConnInfo),
		userConnections: make(map[domain.UserID]int),
		cursorPositions: make(map[domain.DiagramID]map[domain.UserID]domain.WebSocketCursorPosition),
	}
}

// frameRecorder собирает сырые websocket-кадры с клиентского конца net.Pipe.
// Сервер не маскирует payload, поэтому JSON видно в байтах кадра.
type frameRecorder struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (r *frameRecorder) drain(conn net.Conn) {
	buf := make([]byte, 4096)

	for {
		n, err := conn.Read(buf)
		if n > 0 {
			r.mu.Lock()
			r.buf.Write(buf[:n])
			r.mu.Unlock()
		}

		if err != nil {
			return
		}
	}
}

func (r *frameRecorder) contains(sub string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	return bytes.Contains(r.buf.Bytes(), []byte(sub))
}

// pipeWS поднимает websocket поверх net.Pipe с серверным чтением: закрытие
// клиентского конца снимает соединение через OnClose.
func pipeWS(t *testing.T, upgrader *ws.Upgrader, remote string) (*ws.Conn, net.Conn, *frameRecorder) {
	t.Helper()

	server, client := net.Pipe()
	rec := &frameRecorder{}
	go rec.drain(client)
	t.Cleanup(func() { _ = client.Close() })

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/ws", nil)
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	req.RemoteAddr = remote

	w := &hijackRecorder{
		ResponseRecorder: httptest.NewRecorder(),
		conn:             &fakeAddrConn{Conn: server, addr: fakeAddr{addr: remote}},
	}

	conn, err := upgrader.Upgrade(w, req, nil)
	require.NoError(t, err)

	return conn, client, rec
}

// writeClientFrame отправляет клиентский (маскированный) текстовый кадр.
func writeClientFrame(t *testing.T, conn net.Conn, payload string) {
	t.Helper()

	require.Less(t, len(payload), 126, "кадр должен помещаться в короткий заголовок")

	mask := [4]byte{1, 2, 3, 4}
	frame := make([]byte, 0, 2+len(mask)+len(payload))
	frame = append(frame, 0x81, byte(0x80|len(payload))) //nolint:gosec // len(payload) < 126 проверено выше
	frame = append(frame, mask[:]...)

	for i := 0; i < len(payload); i++ {
		frame = append(frame, payload[i]^mask[i%len(mask)])
	}

	_, err := conn.Write(frame)
	require.NoError(t, err)
}

func TestManager_registerConnection(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		userID    = domain.UserID("user-1")
	)

	t.Run("Sends welcome frame and announces user", func(t *testing.T) {
		var sent []Message

		wm := newTestManager()
		wm.remote = &RemoteFuncs{
			Broadcast: func(_ domain.DiagramID, msg Message, _ *domain.UserID) error {
				sent = append(sent, msg)

				return nil
			},
		}
		wm.setupUpgrader()
		wm.setupHandlers()

		conn, _, rec := pipeWS(t, wm.upgrader, "127.0.0.1:5678")

		require.NoError(t, wm.registerConnection(conn, diagramID, userID, "alice", "1.2.3.4"))

		require.Eventually(t, func() bool { return rec.contains(`"ws:connected"`) },
			2*time.Second, 10*time.Millisecond, "приветственный кадр не отправлен")
		require.Len(t, sent, 1)
		assert.Equal(t, domain.WebSocketMessageTypeUserConnected, sent[0].Type)
		assert.Equal(t, diagramID, sent[0].DiagramID)
		assert.Equal(t, domain.WebSocketUser{ID: userID, Username: "alice"}, sent[0].Data)
		assert.Equal(t, 1, wm.ConnectionCount())
	})

	t.Run("Rejects connection over per-user limit", func(t *testing.T) {
		wm := newTestManager()
		for range defaultMaxConnPerUser {
			wm.connInfo[new(ws.Conn)] = ConnInfo{DiagramID: diagramID, UserID: userID}
		}
		wm.userConnections[userID] = defaultMaxConnPerUser

		conn := new(ws.Conn)

		err := wm.registerConnection(conn, diagramID, userID, "alice", "1.2.3.4")

		require.ErrorContains(t, err, "max connections per user reached: 10")
		_, ok := wm.connInfo[conn]
		assert.False(t, ok, "сверхлимитное соединение не должно регистрироваться")
		assert.Len(t, wm.connInfo, defaultMaxConnPerUser)
		assert.NotContains(t, wm.connections, diagramID)
	})

	t.Run("Write error unregisters connection", func(t *testing.T) {
		var sent []Message

		wm := newTestManager()
		wm.remote = &RemoteFuncs{
			Broadcast: func(_ domain.DiagramID, msg Message, _ *domain.UserID) error {
				sent = append(sent, msg)

				return nil
			},
		}
		wm.setupUpgrader()
		wm.setupHandlers()

		conn, _, _ := pipeWS(t, wm.upgrader, "127.0.0.1:5678")
		// Закрытое соединение: WriteMessage сразу вернёт net.ErrClosed.
		conn.CloseAndClean(nil)

		require.NoError(t, wm.registerConnection(conn, diagramID, userID, "alice", "1.2.3.4"))

		_, ok := wm.connInfo[conn]
		assert.False(t, ok)
		assert.Empty(t, wm.connections)
		require.Len(t, sent, 2)
		assert.Equal(t, domain.WebSocketMessageTypeUserDisconnected, sent[0].Type)
		assert.Equal(t, domain.WebSocketMessageTypeUserConnected, sent[1].Type)
	})
}

func TestManager_Heartbeat(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		userID    = domain.UserID("user-1")
	)

	synctest.Test(t, func(t *testing.T) {
		wm := newTestManager()
		wm.setupUpgrader()
		wm.setupHandlers()

		live, _, liveRec := pipeWS(t, wm.upgrader, "127.0.0.1:5678")
		dead, deadClient, _ := pipeWS(t, wm.upgrader, "127.0.0.1:5679")

		require.NoError(t, wm.registerConnection(live, diagramID, userID, "alice", "1.2.3.4"))
		require.NoError(t, wm.registerConnection(dead, diagramID, userID, "alice", "1.2.3.5"))
		synctest.Wait()

		wm.startHeartbeat()
		synctest.Wait()

		time.Sleep(defaultHeartbeatInterval) // виртуальные часы двигают тикер
		synctest.Wait()

		require.True(t, liveRec.contains(`"ws:ping"`), "живое соединение не получило ping")
		require.Equal(t, 2, wm.ConnectionCount())

		// Клиент мёртвого соединения отвалился — соединение снимается.
		require.NoError(t, deadClient.Close())
		synctest.Wait()

		assert.Equal(t, 1, wm.ConnectionCount())
		assert.NotContains(t, wm.connInfo, dead)

		wm.Stop()
		synctest.Wait()
	})
}

func TestManager_mergeCursorPositions_LocalSpareCapacity(t *testing.T) {
	local := make([]domain.WebSocketCursorPosition, 1, 4)
	local[0] = domain.WebSocketCursorPosition{UserID: "user-1", Username: "alice", X: 1, Y: 2}

	got := mergeCursorPositions(local, []domain.WebSocketCursorPosition{
		{UserID: "user-2", Username: "bob", X: 3, Y: 4},
	})

	assert.Equal(t, []domain.WebSocketCursorPosition{
		{UserID: "user-1", Username: "alice", X: 1, Y: 2},
		{UserID: "user-2", Username: "bob", X: 3, Y: 4},
	}, got)
	assert.Len(t, local, 1)
	assert.Equal(t, domain.UserID("user-1"), local[0].UserID)
}

func TestManager_onWebsocket_CursorFrameDiagramIsolation(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		foreign   = domain.DiagramID("diagram-2")
		userID    = domain.UserID("user-1")
	)

	tests := []struct {
		name           string
		msgDiagram     domain.DiagramID
		wantBroadcasts int
	}{
		{
			name:           "Frame for own diagram is broadcast",
			msgDiagram:     diagramID,
			wantBroadcasts: 1,
		},
		{
			name:           "Frame for foreign diagram is ignored",
			msgDiagram:     foreign,
			wantBroadcasts: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var (
				mu         sync.Mutex
				broadcasts []Message
			)

			cookieManager := mocks.NewCookieManagerMock(t)
			cookieManager.EXPECT().Get(mock.Anything).Return(domain.CookieID("cid-1"), nil)
			sessionService := mocks.NewSessionServiceMock(t)
			sessionService.EXPECT().
				FindByCID(mock.Anything, domain.CookieID("cid-1")).
				Return(domain.Session{UserID: userID}, nil)
			sessionCache := mocks.NewSessionCacheMock(t)
			sessionCache.EXPECT().Get(domain.CookieID("cid-1")).Return(nil, false)
			sessionCache.EXPECT().Add(domain.CookieID("cid-1"), mock.Anything).Return(false)

			permissionService := mocks.NewPermissionServiceMock(t)
			permissionService.EXPECT().
				HasDiagramPermission(mock.Anything, diagramID, userID, []domain.DiagramCollaboratorPermission{
					domain.DiagramCollaboratorPermissionOwner,
					domain.DiagramCollaboratorPermissionView,
					domain.DiagramCollaboratorPermissionEdit,
				}).
				Return(true, nil)
			userService := mocks.NewUserServiceMock(t)
			userService.EXPECT().
				FindByID(mock.Anything, userID).
				Return(&domain.User{ID: userID, Username: "alice"}, nil)
			userCache := mocks.NewUserCacheMock(t)
			userCache.EXPECT().Get(userID).Return(nil, false)
			userCache.EXPECT().Add(userID, mock.Anything).Return(false)

			wm := newTestManager()
			wm.cookieManager = cookieManager
			wm.sessionService = sessionService
			wm.sessionCache = sessionCache
			wm.userService = userService
			wm.userCache = userCache
			wm.permissionService = permissionService
			wm.SetRemote(&RemoteFuncs{
				Broadcast: func(_ domain.DiagramID, msg Message, _ *domain.UserID) error {
					mu.Lock()
					broadcasts = append(broadcasts, msg)
					mu.Unlock()

					return nil
				},
			})
			wm.setupUpgrader()
			wm.setupHandlers()

			server, client := net.Pipe()
			t.Cleanup(func() { _ = client.Close() })

			rec := &frameRecorder{}
			go rec.drain(client)

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
				"/ws?diagramID="+diagramID.String(), nil)
			req.Header.Set("Upgrade", "websocket")
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Sec-WebSocket-Version", "13")
			req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
			req.RemoteAddr = "127.0.0.1:5678"

			w := &hijackRecorder{
				ResponseRecorder: httptest.NewRecorder(),
				conn:             &fakeAddrConn{Conn: server, addr: fakeAddr{addr: "127.0.0.1:5678"}},
			}

			wm.onWebsocket(w, req)

			require.Equal(t, 1, wm.ConnectionCount())

			mu.Lock()
			registered := len(broadcasts)
			mu.Unlock()
			require.Equal(t, 1, registered, "ожидалось только user:connected")

			frame, err := json.Marshal(Message{
				Type:      domain.WebSocketMessageTypeCursorMove,
				DiagramID: tt.msgDiagram,
				Data:      map[string]any{"x": 1.5, "y": 2.5},
			})
			require.NoError(t, err)
			writeClientFrame(t, client, string(frame))

			// Барьер: следом уходит ping, ответ ws:pong доказывает, что кадр
			// с курсором уже обработан (кадры обрабатываются по порядку).
			ping, err := json.Marshal(Message{
				Type:      domain.WebSocketMessageTypePing,
				DiagramID: diagramID,
			})
			require.NoError(t, err)
			writeClientFrame(t, client, string(ping))

			require.Eventually(t, func() bool { return rec.contains(`"ws:pong"`) },
				2*time.Second, 10*time.Millisecond, "pong не получен")

			mu.Lock()
			defer mu.Unlock()

			got := broadcasts[registered:]
			require.Len(t, got, tt.wantBroadcasts)
			if tt.wantBroadcasts > 0 {
				assert.Equal(t, domain.WebSocketMessageTypeCursorMove, got[0].Type)
				assert.Equal(t, diagramID, got[0].DiagramID)
			}
		})
	}
}

// fakeAddr подменяет RemoteAddr у соединения: в проде r.RemoteAddr и
// conn.RemoteAddr() берутся из реального TCP-соединения, в тесте задаём
// адрес явно.
type fakeAddr struct {
	addr string
}

func (a fakeAddr) Network() string { return "tcp" }
func (a fakeAddr) String() string  { return a.addr }

// fakeAddrConn — обёртка над net.Conn с управляемым RemoteAddr.
type fakeAddrConn struct {
	net.Conn

	addr fakeAddr
}

func (c *fakeAddrConn) RemoteAddr() net.Addr { return c.addr }

// hijackRecorder позволяет Upgrader.Upgrade перехватить net.Conn
// с подменённым RemoteAddr и выполняет запись handshake в буфер.
type hijackRecorder struct {
	*httptest.ResponseRecorder

	conn net.Conn
}

func (h *hijackRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	rw := bufio.NewReadWriter(bufio.NewReader(h.conn), bufio.NewWriter(h.conn))

	return h.conn, rw, nil
}

// upgradeConn выполняет websocket-handshake с заданным RemoteAddr
// и возвращает полученный *ws.Conn. Аргументы (false, false) отключают
// передачу conn в poller и чтение из соединения в горутине.
func upgradeConn(t *testing.T, upgrader *ws.Upgrader, remote string, conn net.Conn) *ws.Conn {
	t.Helper()

	ctx := context.Background()
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/ws", nil)
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	req.RemoteAddr = remote

	w := &hijackRecorder{
		ResponseRecorder: httptest.NewRecorder(),
		conn:             &fakeAddrConn{Conn: conn, addr: fakeAddr{addr: remote}},
	}

	wsc, err := upgrader.Upgrade(w, req, nil, false, false)
	require.NoError(t, err)

	return wsc
}
