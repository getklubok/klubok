package fanout

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/application/websocket"
	"klubok/internal/domain"
)

func TestEnvelope_Roundtrip(t *testing.T) {
	userID := domain.UserID("user-1")

	tests := []struct {
		name string
		env  Envelope
	}{
		{
			name: "Broadcast without notFor",
			env: Envelope{
				Instance: "peer-1",
				Kind:     kindBroadcast,
				Msg:      websocket.Message{Type: domain.WebSocketMessageTypeShapeDeleted, DiagramID: "d1"},
			},
		},
		{
			name: "Broadcast with notFor",
			env: Envelope{
				Instance: "peer-1",
				Kind:     kindBroadcast,
				Msg:      websocket.Message{Type: domain.WebSocketMessageTypeShapeUpserted, DiagramID: "d1"},
				NotFor:   &userID,
			},
		},
		{
			name: "Broadcast with cursor data",
			env: Envelope{
				Instance: "peer-1",
				Kind:     kindBroadcast,
				Msg: websocket.Message{
					Type:      domain.WebSocketMessageTypeCursorMove,
					DiagramID: "d1",
					Data:      map[string]any{"userId": "user-1", "username": "alice", "x": 1.5, "y": -2.5},
				},
			},
		},
		{
			name: "Presence snapshot",
			env: Envelope{
				Instance: "peer-1",
				Kind:     kindPresence,
				Snap: &PresenceSnapshot{Diagrams: []DiagramPresence{{
					DiagramID:   "d1",
					Users:       []domain.WebSocketUser{{ID: "user-1", Username: "alice"}},
					Connections: 2,
					Cursors: []domain.WebSocketCursorPosition{{
						UserID:   "user-1",
						Username: "alice",
						X:        1,
						Y:        2,
					}},
				}}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload, err := encodeEnvelope(tt.env)
			require.NoError(t, err)

			decoded, err := decodeEnvelope(payload)
			require.NoError(t, err)

			assert.Equal(t, tt.env.Instance, decoded.Instance)
			assert.Equal(t, tt.env.Kind, decoded.Kind)
			assert.Equal(t, tt.env.Msg.Type, decoded.Msg.Type)
			assert.Equal(t, tt.env.Msg.DiagramID, decoded.Msg.DiagramID)

			if tt.env.Msg.Data == nil {
				assert.Nil(t, decoded.Msg.Data)
			} else {
				assert.Equal(t, tt.env.Msg.Data, decoded.Msg.Data, "Msg.Data must survive the JSON roundtrip")
			}

			if tt.env.NotFor == nil {
				assert.Nil(t, decoded.NotFor)
			} else {
				require.NotNil(t, decoded.NotFor)
				assert.Equal(t, *tt.env.NotFor, *decoded.NotFor)
			}

			if tt.env.Snap == nil {
				assert.Nil(t, decoded.Snap)
			} else {
				require.NotNil(t, decoded.Snap)
				assert.Equal(t, *tt.env.Snap, *decoded.Snap)
			}
		})
	}
}

func TestEnvelope_DecodeErrors(t *testing.T) {
	tests := []struct {
		name    string
		payload string
	}{
		{
			name:    "Not JSON",
			payload: "not-json",
		},
		{
			name:    "Empty payload",
			payload: "",
		},
		{
			name:    "Unknown kind",
			payload: `{"instance":"peer-1","kind":"weird"}`,
		},
		{
			name:    "Missing kind",
			payload: `{"instance":"peer-1"}`,
		},
		{
			name:    "Not an object",
			payload: "[1,2,3]",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := decodeEnvelope([]byte(tt.payload))
			assert.Error(t, err)
		})
	}
}

// FuzzDecodeEnvelope: payload из канала — недоверенный JSON,
// декодер не должен паниковать и должен допускать только известные kind.
func FuzzDecodeEnvelope(f *testing.F) {
	f.Add([]byte(`{"instance":"peer-1","kind":"broadcast","msg":{"type":"cursor:move","diagramId":"d1"}}`))
	f.Add([]byte(`{"instance":"peer-1","kind":"presence","snap":{"diagrams":[]}}`))
	f.Add([]byte(`{"instance":"peer-1","kind":"weird"}`))
	f.Add([]byte(``))
	f.Add([]byte(`{"kind":123}`))

	f.Fuzz(func(t *testing.T, data []byte) {
		env, err := decodeEnvelope(data)
		if err != nil {
			return
		}

		switch env.Kind {
		case kindBroadcast, kindPresence:
		default:
			t.Errorf("decodeEnvelope допустил неизвестный kind %q", env.Kind)
		}
	})
}
