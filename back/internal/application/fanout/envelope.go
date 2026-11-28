package fanout

import (
	"encoding/json"
	"fmt"

	"klubok/internal/application/websocket"
	"klubok/internal/domain"
)

// envelopeKind — тип события внутри конверта.
type envelopeKind string

const (
	kindBroadcast envelopeKind = "broadcast"
	kindPresence  envelopeKind = "presence"
)

// Envelope — сообщение, публикуемое в Redis-канал и получаемое из него.
type Envelope struct {
	// Instance — идентификатор реплики-источника: получатель пропускает свои события.
	Instance string            `json:"instance"`
	Kind     envelopeKind      `json:"kind"`
	Msg      websocket.Message `json:"msg"`
	NotFor   *domain.UserID    `json:"notFor,omitempty"`
	Snap     *PresenceSnapshot `json:"snap,omitempty"`
}

// encodeEnvelope сериализует конверт для публикации.
func encodeEnvelope(env Envelope) ([]byte, error) {
	payload, err := json.Marshal(env)
	if err != nil {
		return nil, fmt.Errorf("marshal envelope: %w", err)
	}

	return payload, nil
}

// decodeEnvelope разбирает payload из канала; вход — недоверенный JSON.
func decodeEnvelope(payload []byte) (Envelope, error) {
	var env Envelope
	if err := json.Unmarshal(payload, &env); err != nil {
		return Envelope{}, fmt.Errorf("unmarshal envelope: %w", err)
	}

	switch env.Kind {
	case kindBroadcast, kindPresence:
	default:
		return Envelope{}, fmt.Errorf("unknown envelope kind %q", env.Kind)
	}

	return env, nil
}
