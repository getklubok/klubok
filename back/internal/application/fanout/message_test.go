package fanout

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/application/websocket"
	"klubok/internal/domain"
)

func TestCursorFromMessage(t *testing.T) {
	tests := []struct {
		name   string
		data   any
		want   domain.WebSocketCursorPosition
		wantOK bool
	}{
		{
			name: "valid cursor",
			data: map[string]any{"userId": "user-1", "username": "alice", "x": 1.5, "y": -2.5},
			want: domain.WebSocketCursorPosition{
				UserID: "user-1", Username: "alice", X: 1.5, Y: -2.5,
			},
			wantOK: true,
		},
		{
			name:   "non-map data is rejected",
			data:   "not-a-map",
			wantOK: false,
		},
		{
			name:   "nil data is rejected",
			data:   nil,
			wantOK: false,
		},
		{
			name:   "missing user id is rejected",
			data:   map[string]any{"username": "alice", "x": 1.5},
			wantOK: false,
		},
		{
			name:   "empty user id is rejected",
			data:   map[string]any{"userId": "", "username": "alice"},
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := cursorFromMessage(websocket.Message{Data: tt.data})
			assert.Equal(t, tt.wantOK, ok)
			if tt.wantOK {
				assert.Equal(t, tt.want, got)
			} else {
				assert.Equal(t, domain.WebSocketCursorPosition{}, got)
			}
		})
	}
}

func TestUserFromMessage(t *testing.T) {
	tests := []struct {
		name   string
		data   any
		want   domain.WebSocketUser
		wantOK bool
	}{
		{
			name:   "valid user",
			data:   map[string]any{"id": "user-1", "username": "alice"},
			want:   domain.WebSocketUser{ID: "user-1", Username: "alice"},
			wantOK: true,
		},
		{
			name:   "non-map data is rejected",
			data:   []any{"user-1"},
			wantOK: false,
		},
		{
			name:   "nil data is rejected",
			data:   nil,
			wantOK: false,
		},
		{
			name:   "missing id is rejected",
			data:   map[string]any{"username": "alice"},
			wantOK: false,
		},
		{
			name:   "empty id is rejected",
			data:   map[string]any{"id": "", "username": "alice"},
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := userFromMessage(websocket.Message{Data: tt.data})
			assert.Equal(t, tt.wantOK, ok)
			if tt.wantOK {
				assert.Equal(t, tt.want, got)
			} else {
				assert.Equal(t, domain.WebSocketUser{}, got)
			}
		})
	}
}

// FuzzHandlePayload: произвольный payload из Redis-канала не должен ронять
// реплику — декодирование конверта и восстановление курсора/пользователя
// толерантны к форме данных. Оракул проверяет наблюдаемый эффект: битый JSON
// и события своей реплики игнорируются, чужой broadcast доставляется локально
// ровно один раз, presence не делает локальных рассылок.
func FuzzHandlePayload(f *testing.F) {
	f.Add(`{"instance":"peer-1","kind":"broadcast",` +
		`"msg":{"type":"cursor:move","diagramId":"d1",` +
		`"data":{"userId":"user-1","username":"alice","x":1.5,"y":2.5}}}`)
	f.Add(`{"instance":"peer-1","kind":"broadcast","msg":{"type":"user:disconnected","diagramId":"d1","data":{"id":"user-1","username":"alice"}}}`)
	f.Add(`{"instance":"peer-1","kind":"presence","snap":{"diagrams":[` +
		`{"diagramId":"d1","users":[{"id":"user-1"}],"connections":2,` +
		`"cursors":[{"userId":"user-1","x":1}]}]}}`)
	f.Add(`{"instance":"self","kind":"broadcast","msg":{}}`)
	f.Add(`{"instance":"peer-1","kind":"unknown"}`)
	f.Add(`{"instance":"peer-1","kind":"presence"}`)
	f.Add(`null`)
	f.Add(``)

	f.Fuzz(func(t *testing.T, payload string) {
		local := newFakeLocal()
		fo, err := New(Config{
			Instance:  selfInstance,
			Local:     local,
			Publish:   func(context.Context, []byte) error { return nil },
			Subscribe: func(context.Context) (<-chan string, func()) { return make(chan string), func() {} },
		})
		require.NoError(t, err)

		fo.handlePayload(payload)

		env, err := decodeEnvelope([]byte(payload))
		if err != nil || env.Instance == selfInstance {
			assert.Empty(t, local.broadcastCalls())

			return
		}

		switch env.Kind {
		case kindBroadcast:
			calls := local.broadcastCalls()
			require.Len(t, calls, 1)
			assert.Equal(t, env.Msg.DiagramID, calls[0].diagramID)
			assert.Equal(t, env.Msg, calls[0].msg)
			assert.Equal(t, env.NotFor, calls[0].notFor)
		case kindPresence:
			assert.Empty(t, local.broadcastCalls())
		}
	})
}
