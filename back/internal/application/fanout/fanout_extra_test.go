package fanout

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"klubok/internal/application/websocket"
	"klubok/internal/domain"
)

func newObservedFanout(t *testing.T, local Local, publish func(context.Context, []byte) error) (*Fanout, *observer.ObservedLogs) {
	t.Helper()

	core, logs := observer.New(zapcore.DebugLevel)

	f, err := New(Config{
		Instance:  selfInstance,
		Local:     local,
		Publish:   publish,
		Subscribe: func(context.Context) (<-chan string, func()) { return make(chan string), func() {} },
		Log:       zap.New(core),
	})
	require.NoError(t, err)

	return f, logs
}

func TestNew_RequiredFields(t *testing.T) {
	local := newFakeLocal()
	publish := func(context.Context, []byte) error { return nil }
	subscribe := func(context.Context) (<-chan string, func()) { return make(chan string), func() {} }

	tests := []struct {
		name    string
		cfg     Config
		wantErr string
	}{
		{
			name: "All required fields present",
			cfg:  Config{Instance: selfInstance, Local: local, Publish: publish, Subscribe: subscribe},
		},
		{
			name:    "Missing local manager",
			cfg:     Config{Publish: publish, Subscribe: subscribe},
			wantErr: "fanout: local WS manager is required",
		},
		{
			name:    "Missing publish",
			cfg:     Config{Local: local, Subscribe: subscribe},
			wantErr: "fanout: publish and subscribe are required",
		},
		{
			name:    "Missing subscribe",
			cfg:     Config{Local: local, Publish: publish},
			wantErr: "fanout: publish and subscribe are required",
		},
		{
			name:    "Missing both publish and subscribe",
			cfg:     Config{Local: local},
			wantErr: "fanout: publish and subscribe are required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := New(tt.cfg)
			if tt.wantErr != "" {
				require.EqualError(t, err, tt.wantErr)
				assert.Nil(t, f)

				return
			}

			require.NoError(t, err)
			require.NotNil(t, f)
			f.Stop()
		})
	}
}

func TestFanout_HandleBroadcast_LogsLocalError(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	errLocal := errors.New("local failed")

	tests := []struct {
		name     string
		localErr error
		wantWarn int
	}{
		{
			name:     "No local error does not warn",
			localErr: nil,
			wantWarn: 0,
		},
		{
			name:     "Local error warns",
			localErr: errLocal,
			wantWarn: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			local := newFakeLocal()
			local.broadcastErr = tt.localErr

			f, logs := newObservedFanout(t, local, func(context.Context, []byte) error { return nil })

			f.handleBroadcast(Envelope{
				Instance: "peer-1",
				Kind:     kindBroadcast,
				Msg: websocket.Message{
					Type:      domain.WebSocketMessageTypeShapeUpserted,
					DiagramID: diagramID,
				},
			})

			assert.Len(t, logs.FilterMessage("Broadcast remote message").All(), tt.wantWarn)
		})
	}
}

func TestFanout_PublishPresence_LogsPublishError(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	errPublish := errors.New("publish failed")

	tests := []struct {
		name       string
		publishErr error
		wantWarn   int
	}{
		{
			name:       "Successful publish does not warn",
			publishErr: nil,
			wantWarn:   0,
		},
		{
			name:       "Publish error warns",
			publishErr: errPublish,
			wantWarn:   1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			local := newFakeLocal()
			local.mu.Lock()
			local.ids = []domain.DiagramID{diagramID}
			local.users[diagramID] = []domain.WebSocketUser{{ID: "user-1", Username: "alice"}}
			local.mu.Unlock()

			f, logs := newObservedFanout(t, local, func(context.Context, []byte) error {
				return tt.publishErr
			})

			f.publishPresence(context.Background())

			assert.Len(t, logs.FilterMessage("Publish presence snapshot").All(), tt.wantWarn)
		})
	}
}

func TestFanout_PublishEvent_LogsPublishError(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	errPublish := errors.New("publish failed")

	tests := []struct {
		name       string
		publishErr error
		wantWarn   int
	}{
		{
			name:       "Successful publish does not warn",
			publishErr: nil,
			wantWarn:   0,
		},
		{
			name:       "Publish error warns",
			publishErr: errPublish,
			wantWarn:   1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, logs := newObservedFanout(t, newFakeLocal(), func(context.Context, []byte) error {
				return tt.publishErr
			})

			f.publishEvent(context.Background(), Envelope{
				Instance: selfInstance,
				Kind:     kindBroadcast,
				Msg: websocket.Message{
					Type:      domain.WebSocketMessageTypeShapeUpserted,
					DiagramID: diagramID,
				},
			})

			assert.Len(t, logs.FilterMessage("Publish fanout envelope").All(), tt.wantWarn)
		})
	}
}

func TestPresenceTracker_SetCursor_InitializesDiagramPresence(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	existing := PresenceSnapshot{Diagrams: []DiagramPresence{{
		DiagramID:   diagramID,
		Users:       []domain.WebSocketUser{{ID: "user-1", Username: "alice"}},
		Connections: 4,
	}}}

	tests := []struct {
		name            string
		initial         *PresenceSnapshot
		wantUsers       int
		wantConnections int
	}{
		{
			name:      "Fresh diagram initializes diagram metadata",
			initial:   nil,
			wantUsers: 0,
		},
		{
			name:            "Existing diagram preserves fields",
			initial:         &existing,
			wantUsers:       1,
			wantConnections: 4,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tk := newPresenceTracker(time.Now)
			if tt.initial != nil {
				tk.apply("peer-1", *tt.initial)
			}

			tk.setCursor("peer-1", diagramID, domain.WebSocketCursorPosition{
				UserID: "user-2", Username: "bob", X: 1, Y: 2,
			})

			peer := tk.peers["peer-1"]
			require.NotNil(t, peer)

			d, ok := peer.diagrams[diagramID]
			require.True(t, ok)
			assert.Equal(t, diagramID, d.DiagramID)
			assert.Len(t, d.Users, tt.wantUsers)
			assert.Equal(t, tt.wantConnections, d.Connections)
			require.Len(t, d.Cursors, 1)
			assert.Equal(t, domain.UserID("user-2"), d.Cursors[0].UserID)
		})
	}
}

func TestPresenceTracker_SetCursor_Upsert(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	user1 := domain.WebSocketCursorPosition{UserID: "user-1", Username: "alice", X: 1, Y: 2}
	user2 := domain.WebSocketCursorPosition{UserID: "user-2", Username: "bob", X: 3, Y: 4}
	user1Moved := domain.WebSocketCursorPosition{UserID: "user-1", Username: "alice", X: 10, Y: 20}

	tests := []struct {
		name    string
		initial []domain.WebSocketCursorPosition
		update  domain.WebSocketCursorPosition
		want    []domain.WebSocketCursorPosition
	}{
		{
			name:   "Adds new cursor",
			update: user1,
			want:   []domain.WebSocketCursorPosition{user1},
		},
		{
			name:    "Replaces existing cursor in place",
			initial: []domain.WebSocketCursorPosition{user1, user2},
			update:  user1Moved,
			want:    []domain.WebSocketCursorPosition{user1Moved, user2},
		},
		{
			name:    "Appends cursor of another user",
			initial: []domain.WebSocketCursorPosition{user1},
			update:  user2,
			want:    []domain.WebSocketCursorPosition{user1, user2},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tk := newPresenceTracker(time.Now)
			for _, c := range tt.initial {
				tk.setCursor("peer-1", diagramID, c)
			}

			tk.setCursor("peer-1", diagramID, tt.update)

			d := tk.peers["peer-1"].diagrams[diagramID]
			assert.Equal(t, tt.want, d.Cursors)
		})
	}
}

func TestPresenceTracker_Cleanup_TTLBoundary(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	now := time.Unix(1000, 0)

	tests := []struct {
		name     string
		age      time.Duration
		wantPeer bool
	}{
		{
			name:     "Younger than TTL survives",
			age:      peerTTL - time.Nanosecond,
			wantPeer: true,
		},
		{
			name:     "Exactly TTL survives",
			age:      peerTTL,
			wantPeer: true,
		},
		{
			name:     "Older than TTL is removed",
			age:      peerTTL + time.Nanosecond,
			wantPeer: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tk := newPresenceTracker(func() time.Time { return now })
			tk.apply("peer-1", PresenceSnapshot{Diagrams: []DiagramPresence{{
				DiagramID: diagramID,
				Users:     []domain.WebSocketUser{{ID: "user-1", Username: "alice"}},
			}}})

			tk.mu.Lock()
			tk.peers["peer-1"].lastSeen = now.Add(-tt.age)
			tk.mu.Unlock()

			tk.cleanup()

			_, exists := tk.peers["peer-1"]
			assert.Equal(t, tt.wantPeer, exists)
		})
	}
}
