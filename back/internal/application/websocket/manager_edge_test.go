package websocket

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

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

func TestManager_Stop_NilHeartbeatTicker(t *testing.T) {
	wm := &Manager{log: zap.NewNop()}

	assert.NotPanics(t, wm.Stop)
}

func TestManager_registerConnection_UserConnectionsCounter(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		userID    = domain.UserID("user-1")
	)

	tests := []struct {
		name     string
		existing int
		want     int
	}{
		{
			name:     "First connection increments from zero",
			existing: 0,
			want:     1,
		},
		{
			name:     "Additional connection increments existing count",
			existing: 1,
			want:     2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wm := newTestManager()
			wm.remote = &RemoteFuncs{
				Broadcast: func(domain.DiagramID, Message, *domain.UserID) error { return nil },
			}
			wm.setupUpgrader()
			wm.setupHandlers()

			if tt.existing > 0 {
				wm.userConnections[userID] = tt.existing
			}

			conn, _, _ := pipeWS(t, wm.upgrader, "127.0.0.1:5678")

			require.NoError(t, wm.registerConnection(conn, diagramID, userID, "alice", "1.2.3.4"))
			assert.Equal(t, tt.want, wm.userConnections[userID])
		})
	}
}

func TestManager_unregisterConnection_LogsBroadcastError(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		userID    = domain.UserID("user-1")
	)

	errBroadcast := errors.New("broadcast failed")

	tests := []struct {
		name         string
		broadcastErr error
		wantWarn     int
	}{
		{
			name:         "Successful broadcast does not warn",
			broadcastErr: nil,
			wantWarn:     0,
		},
		{
			name:         "Broadcast error warns",
			broadcastErr: errBroadcast,
			wantWarn:     1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conn := new(ws.Conn)

			core, logs := observer.New(zapcore.DebugLevel)
			wm := &Manager{
				log: zap.New(core),
				connections: map[domain.DiagramID][]*ws.Conn{
					diagramID: {conn},
				},
				connInfo: map[*ws.Conn]ConnInfo{
					conn: {DiagramID: diagramID, UserID: userID, Username: "alice"},
				},
				userConnections: map[domain.UserID]int{userID: 1},
				cursorPositions: map[domain.DiagramID]map[domain.UserID]domain.WebSocketCursorPosition{
					diagramID: {userID: {UserID: userID, Username: "alice"}},
				},
				remote: &RemoteFuncs{
					Broadcast: func(domain.DiagramID, Message, *domain.UserID) error {
						return tt.broadcastErr
					},
				},
			}

			wm.unregisterConnection(conn)

			assert.Len(t, logs.FilterMessage("Broadcast to diagram").All(), tt.wantWarn)
		})
	}
}

func TestManager_onWebsocket_LogsCookieErrors(t *testing.T) {
	const diagramID = domain.DiagramID("diagram-1")

	tests := []struct {
		name         string
		cookieErr    error
		wantErrorLog int
	}{
		{
			name:         "No cookie is not logged as error",
			cookieErr:    http.ErrNoCookie,
			wantErrorLog: 0,
		},
		{
			name:         "Unexpected cookie error is logged",
			cookieErr:    errors.New("cookie read failed"),
			wantErrorLog: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			core, logs := observer.New(zapcore.DebugLevel)

			cookieManager := mocks.NewCookieManagerMock(t)
			cookieManager.EXPECT().Get(mock.Anything).Return(domain.CookieID(""), tt.cookieErr)

			wm := newTestManager()
			wm.log = zap.New(core)
			wm.cookieManager = cookieManager

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
				"/ws?diagramID="+diagramID.String(), nil)
			wm.onWebsocket(httptest.NewRecorder(), req)

			assert.Len(t, logs.FilterMessage("Get session id from cookie").All(), tt.wantErrorLog)
		})
	}
}

func TestManager_onWebsocket_LogsSessionErrors(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		cookieID  = domain.CookieID("cid-1")
	)

	tests := []struct {
		name         string
		sessionErr   error
		wantErrorLog int
	}{
		{
			name:         "Session not found is not logged as error",
			sessionErr:   domain.ErrSessionNotFound,
			wantErrorLog: 0,
		},
		{
			name:         "Unexpected session error is logged",
			sessionErr:   errors.New("session lookup failed"),
			wantErrorLog: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			core, logs := observer.New(zapcore.DebugLevel)

			cookieManager := mocks.NewCookieManagerMock(t)
			cookieManager.EXPECT().Get(mock.Anything).Return(cookieID, nil)

			sessionCache := mocks.NewSessionCacheMock(t)
			sessionCache.EXPECT().Get(cookieID).Return(nil, false)

			sessionService := mocks.NewSessionServiceMock(t)
			sessionService.EXPECT().
				FindByCID(mock.Anything, cookieID).
				Return(domain.Session{}, tt.sessionErr)

			wm := newTestManager()
			wm.log = zap.New(core)
			wm.cookieManager = cookieManager
			wm.sessionCache = sessionCache
			wm.sessionService = sessionService

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
				"/ws?diagramID="+diagramID.String(), nil)
			wm.onWebsocket(httptest.NewRecorder(), req)

			assert.Len(t, logs.FilterMessage("Get session").All(), tt.wantErrorLog)
		})
	}
}

func TestManager_onWebsocket_LogsUserErrors(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		userID    = domain.UserID("user-1")
	)

	tests := []struct {
		name         string
		userErr      error
		wantErrorLog int
	}{
		{
			name:         "User not found is not logged as error",
			userErr:      domain.ErrUserNotFound,
			wantErrorLog: 0,
		},
		{
			name:         "Unexpected user error is logged",
			userErr:      errors.New("user lookup failed"),
			wantErrorLog: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			core, logs := observer.New(zapcore.DebugLevel)
			wm := newOnWebsocketTestManager(t, zap.New(core), userID, tt.userErr)

			invokeOnWebsocket(t, wm, diagramID)

			assert.Len(t, logs.FilterMessage("Get user").All(), tt.wantErrorLog)
		})
	}
}

func TestManager_onWebsocket_LogsRegisterErrors(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		userID    = domain.UserID("user-1")
	)

	tests := []struct {
		name         string
		prefillLimit bool
		wantWarn     int
	}{
		{
			name:         "Successful registration does not warn",
			prefillLimit: false,
			wantWarn:     0,
		},
		{
			name:         "Registration error warns",
			prefillLimit: true,
			wantWarn:     1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			core, logs := observer.New(zapcore.DebugLevel)
			wm := newOnWebsocketTestManager(t, zap.New(core), userID, nil)

			if tt.prefillLimit {
				for range defaultMaxConnPerUser {
					wm.connInfo[new(ws.Conn)] = ConnInfo{DiagramID: diagramID, UserID: userID}
				}
			}

			invokeOnWebsocket(t, wm, diagramID)

			assert.Len(t, logs.FilterMessage("Failed to register connection").All(), tt.wantWarn)
			assert.Empty(t, logs.FilterMessage("Close connection failed").All())
		})
	}
}

func newOnWebsocketTestManager(
	t *testing.T,
	log *zap.Logger,
	userID domain.UserID,
	userErr error,
) *Manager {
	t.Helper()

	const (
		diagramID = domain.DiagramID("diagram-1")
		cookieID  = domain.CookieID("cid-1")
	)

	cookieManager := mocks.NewCookieManagerMock(t)
	cookieManager.EXPECT().Get(mock.Anything).Return(cookieID, nil)

	sessionCache := mocks.NewSessionCacheMock(t)
	sessionCache.EXPECT().Get(cookieID).Return(nil, false)
	sessionCache.EXPECT().Add(cookieID, mock.Anything).Return(false)

	sessionService := mocks.NewSessionServiceMock(t)
	sessionService.EXPECT().
		FindByCID(mock.Anything, cookieID).
		Return(domain.Session{UserID: userID}, nil)

	permissionService := mocks.NewPermissionServiceMock(t)
	permissionService.EXPECT().
		HasDiagramPermission(mock.Anything, diagramID, userID, []domain.DiagramCollaboratorPermission{
			domain.DiagramCollaboratorPermissionOwner,
			domain.DiagramCollaboratorPermissionView,
			domain.DiagramCollaboratorPermissionEdit,
		}).
		Return(true, nil)

	userCache := mocks.NewUserCacheMock(t)
	userCache.EXPECT().Get(userID).Return(nil, false)

	userService := mocks.NewUserServiceMock(t)
	if userErr != nil {
		userService.EXPECT().FindByID(mock.Anything, userID).Return(nil, userErr)
	} else {
		userService.EXPECT().FindByID(mock.Anything, userID).Return(&domain.User{
			ID:       userID,
			Username: "alice",
		}, nil)
		userCache.EXPECT().Add(userID, mock.Anything).Return(false)
	}

	wm := newTestManager()
	wm.log = log
	wm.cookieManager = cookieManager
	wm.sessionCache = sessionCache
	wm.sessionService = sessionService
	wm.permissionService = permissionService
	wm.userCache = userCache
	wm.userService = userService
	wm.setupUpgrader()
	wm.setupHandlers()

	return wm
}

func invokeOnWebsocket(t *testing.T, wm *Manager, diagramID domain.DiagramID) {
	t.Helper()

	server, client := net.Pipe()
	rec := &frameRecorder{}
	go rec.drain(client)
	t.Cleanup(func() { _ = client.Close() })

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
}
