package fanout

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
