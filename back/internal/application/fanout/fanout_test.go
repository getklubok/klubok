package fanout

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"klubok/internal/application/websocket"
	"klubok/internal/domain"
)

const selfInstance = "self"

type broadcastCall struct {
	diagramID domain.DiagramID
	msg       websocket.Message
	notFor    *domain.UserID
}

// fakeLocal — подмена WS-менеджера для тестов фанаута.
type fakeLocal struct {
	mu           sync.Mutex
	ids          []domain.DiagramID
	users        map[domain.DiagramID][]domain.WebSocketUser
	stats        map[domain.DiagramID]domain.WebSocketStatDiagram
	broadcasts   []broadcastCall
	broadcastErr error
}

func newFakeLocal() *fakeLocal {
	return &fakeLocal{
		users: make(map[domain.DiagramID][]domain.WebSocketUser),
		stats: make(map[domain.DiagramID]domain.WebSocketStatDiagram),
	}
}

func (f *fakeLocal) DiagramIDs() []domain.DiagramID {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]domain.DiagramID(nil), f.ids...)
}

func (f *fakeLocal) LocalDiagramUsers(diagramID domain.DiagramID) []domain.WebSocketUser {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]domain.WebSocketUser(nil), f.users[diagramID]...)
}

func (f *fakeLocal) LocalDiagramStats(diagramID domain.DiagramID) domain.WebSocketStatDiagram {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.stats[diagramID]
}

func (f *fakeLocal) BroadcastToDiagram(diagramID domain.DiagramID, msg websocket.Message, notForUserID *domain.UserID) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.broadcasts = append(f.broadcasts, broadcastCall{diagramID: diagramID, msg: msg, notFor: notForUserID})

	return f.broadcastErr
}

func (f *fakeLocal) broadcastCalls() []broadcastCall {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]broadcastCall(nil), f.broadcasts...)
}

type publishedPayload struct {
	mu       sync.Mutex
	payloads [][]byte
	err      error
}

func (p *publishedPayload) publish(_ context.Context, payload []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.payloads = append(p.payloads, payload)

	return p.err
}

func (p *publishedPayload) data() []byte {
	p.mu.Lock()
	defer p.mu.Unlock()

	if len(p.payloads) == 0 {
		return nil
	}

	return p.payloads[len(p.payloads)-1]
}

func (p *publishedPayload) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()

	return len(p.payloads)
}

// newTestFanout создаёт фанаут без горутин (Start не вызывается).
func newTestFanout(t *testing.T, local Local) (*Fanout, *publishedPayload) {
	t.Helper()

	payload := &publishedPayload{}
	f, err := New(Config{
		Instance:  selfInstance,
		Local:     local,
		Publish:   payload.publish,
		Subscribe: func(context.Context) (<-chan string, func()) { return make(chan string), func() {} },
		Log:       zap.NewNop(),
	})
	require.NoError(t, err)

	return f, payload
}

func TestFanout_BroadcastToDiagram(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	errLocal := errors.New("local failed")

	tests := []struct {
		name      string
		localErr  error
		wantErrIs []error
	}{
		{
			name: "Local delivery succeeds",
		},
		{
			name:      "Local error is returned",
			localErr:  errLocal,
			wantErrIs: []error{errLocal},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			local := newFakeLocal()
			local.broadcastErr = tt.localErr

			f, payload := newTestFanout(t, local)
			defer f.Stop()

			f.Start(context.Background())

			msg := websocket.Message{Type: domain.WebSocketMessageTypeShapeUpserted, DiagramID: diagramID}
			notFor := domain.UserID("user-1")
			err := f.BroadcastToDiagram(diagramID, msg, &notFor)

			if len(tt.wantErrIs) == 0 {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
				for _, want := range tt.wantErrIs {
					assert.ErrorIs(t, err, want)
				}
			}

			calls := local.broadcastCalls()
			require.Len(t, calls, 1)
			assert.Equal(t, diagramID, calls[0].diagramID)
			assert.Equal(t, msg.Type, calls[0].msg.Type)
			require.NotNil(t, calls[0].notFor)
			assert.Equal(t, notFor, *calls[0].notFor)

			// Публикация асинхронная — ждём её в worker-горутине.
			require.Eventually(t, func() bool {
				return payload.count() == 1
			}, 2*time.Second, 10*time.Millisecond, "ожидали публикацию события")

			var env Envelope
			require.NoError(t, json.Unmarshal(payload.data(), &env))
			assert.Equal(t, selfInstance, env.Instance)
			assert.Equal(t, kindBroadcast, env.Kind)
			assert.Equal(t, msg.Type, env.Msg.Type)
			require.NotNil(t, env.NotFor)
			assert.Equal(t, notFor, *env.NotFor)
		})
	}
}

func TestFanout_BroadcastToDiagram_PublishErrorKeepsWorkerAlive(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	local := newFakeLocal()

	payload := &publishedPayload{err: errors.New("publish failed")}
	f, err := New(Config{
		Instance:  selfInstance,
		Local:     local,
		Publish:   payload.publish,
		Subscribe: func(context.Context) (<-chan string, func()) { return make(chan string), func() {} },
		Log:       zap.NewNop(),
	})
	require.NoError(t, err)
	defer f.Stop()

	f.Start(context.Background())

	// Ошибка публикации не влияет на вызывающего: событие уже в очереди.
	first := websocket.Message{Type: domain.WebSocketMessageTypeShapeUpserted, DiagramID: diagramID}
	require.NoError(t, f.BroadcastToDiagram(diagramID, first, nil))

	// Воркер переживает неудачу и обрабатывает следующее событие.
	second := websocket.Message{Type: domain.WebSocketMessageTypeCommentAdded, DiagramID: diagramID}
	require.NoError(t, f.BroadcastToDiagram(diagramID, second, nil))

	require.Eventually(t, func() bool {
		return payload.count() >= 2
	}, 2*time.Second, 10*time.Millisecond, "ожидали две попытки публикации (обе неудачные)")

	var env Envelope
	require.NoError(t, json.Unmarshal(payload.data(), &env))
	assert.Equal(t, second.Type, env.Msg.Type)
}

func TestFanout_BroadcastToDiagram_QueueFull(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	local := newFakeLocal()
	f, payload := newTestFanout(t, local)

	// Воркер не запущен — очередь не разбирается, заполняем её до предела.
	msg := websocket.Message{Type: domain.WebSocketMessageTypeShapeUpserted, DiagramID: diagramID}
	for range defaultPublishQueue {
		require.NoError(t, f.BroadcastToDiagram(diagramID, msg, nil))
	}

	err := f.BroadcastToDiagram(diagramID, msg, nil)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "queue full")

	// Локальная доставка выполняется и при переполнении очереди.
	calls := local.broadcastCalls()
	require.Len(t, calls, defaultPublishQueue+1)

	// Переполненное событие в Redis не попало.
	assert.Nil(t, payload.data())
}

func TestFanout_HandlePayload(t *testing.T) {
	const (
		diagramID = domain.DiagramID("d1")
		peer      = "peer-1"
	)

	cursorMsg := websocket.Message{
		Type:      domain.WebSocketMessageTypeCursorMove,
		DiagramID: diagramID,
		Data:      map[string]any{"userId": "user-1", "username": "alice", "x": 10.5, "y": 20.5},
	}

	disconnectMsg := websocket.Message{
		Type:      domain.WebSocketMessageTypeUserDisconnected,
		DiagramID: diagramID,
		Data:      map[string]any{"id": "user-1", "username": "alice"},
	}

	foreignNotFor := domain.UserID("user-1")

	presenceSnap := PresenceSnapshot{Diagrams: []DiagramPresence{{
		DiagramID:   diagramID,
		Users:       []domain.WebSocketUser{{ID: "user-1", Username: "alice"}},
		Connections: 3,
	}}}

	makePayload := func(env Envelope) string {
		data, err := encodeEnvelope(env)
		require.NoError(t, err)

		return string(data)
	}

	tests := []struct {
		name           string
		pre            []string // payload'ы, обрабатываемые до основного
		payload        string
		wantLocalCalls int
		wantLocalMsg   websocket.Message
		wantNotFor     *domain.UserID
		checkPresence  func(t *testing.T, f *Fanout)
	}{
		{
			name: "Foreign broadcast is delivered locally",
			payload: makePayload(Envelope{
				Instance: peer,
				Kind:     kindBroadcast,
				Msg:      cursorMsg,
				NotFor:   &foreignNotFor,
			}),
			wantLocalCalls: 1,
			wantLocalMsg:   cursorMsg,
			wantNotFor:     &foreignNotFor,
			checkPresence: func(t *testing.T, f *Fanout) {
				t.Helper()
				cursors := f.CursorPositions(diagramID)
				require.Len(t, cursors, 1)
				assert.Equal(t, domain.UserID("user-1"), cursors[0].UserID)
				assert.InDelta(t, 10.5, cursors[0].X, 0.001)
			},
		},
		{
			name: "Own instance broadcast is skipped",
			payload: makePayload(Envelope{
				Instance: selfInstance,
				Kind:     kindBroadcast,
				Msg:      cursorMsg,
			}),
			wantLocalCalls: 0,
		},
		{
			name: "User disconnected removes cursor",
			pre: []string{
				// Сначала курсор того же пользователя от той же реплики.
				makePayload(Envelope{
					Instance: peer,
					Kind:     kindBroadcast,
					Msg:      cursorMsg,
				}),
			},
			payload: makePayload(Envelope{
				Instance: peer,
				Kind:     kindBroadcast,
				Msg:      disconnectMsg,
			}),
			wantLocalCalls: 2, // pre-курсор доставляется локально, затем disconnect
			wantLocalMsg:   disconnectMsg,
			checkPresence: func(t *testing.T, f *Fanout) {
				t.Helper()
				assert.Empty(t, f.CursorPositions(diagramID))
			},
		},
		{
			name: "Presence snapshot is applied",
			payload: makePayload(Envelope{
				Instance: peer,
				Kind:     kindPresence,
				Snap:     &presenceSnap,
			}),
			wantLocalCalls: 0,
			checkPresence: func(t *testing.T, f *Fanout) {
				t.Helper()
				users := f.DiagramUsers(diagramID)
				require.Len(t, users, 1)
				assert.Equal(t, "alice", users[0].Username)
				assert.Equal(t, 3, f.Connections(diagramID))
			},
		},
		{
			name:           "Invalid JSON is ignored",
			payload:        "{not-json",
			wantLocalCalls: 0,
		},
		{
			name: "Presence without snapshot is ignored",
			payload: makePayload(Envelope{
				Instance: peer,
				Kind:     kindPresence,
			}),
			wantLocalCalls: 0,
			checkPresence: func(t *testing.T, f *Fanout) {
				t.Helper()
				assert.Empty(t, f.DiagramUsers(diagramID))
				assert.Empty(t, f.CursorPositions(diagramID))
				assert.Equal(t, 0, f.Connections(diagramID))
			},
		},
		{
			name: "Unknown kind is ignored",
			payload: func() string {
				data, err := json.Marshal(map[string]any{"instance": peer, "kind": "weird"})
				require.NoError(t, err)

				return string(data)
			}(),
			wantLocalCalls: 0,
		},
		{
			name: "Cursor without user id is not tracked",
			payload: makePayload(Envelope{
				Instance: peer,
				Kind:     kindBroadcast,
				Msg: websocket.Message{
					Type:      domain.WebSocketMessageTypeCursorMove,
					DiagramID: diagramID,
					Data:      map[string]any{"username": "alice", "x": 1.0},
				},
			}),
			wantLocalCalls: 1,
			wantLocalMsg: websocket.Message{
				Type:      domain.WebSocketMessageTypeCursorMove,
				DiagramID: diagramID,
				Data:      map[string]any{"username": "alice", "x": float64(1)},
			},
			checkPresence: func(t *testing.T, f *Fanout) {
				t.Helper()
				assert.Empty(t, f.CursorPositions(diagramID))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			local := newFakeLocal()
			f, _ := newTestFanout(t, local)

			for _, p := range tt.pre {
				f.handlePayload(p)
			}
			f.handlePayload(tt.payload)

			calls := local.broadcastCalls()
			assert.Len(t, calls, tt.wantLocalCalls)
			if tt.wantLocalCalls > 0 {
				// Сравниваем последний вызов — он соответствует основному payload'у.
				last := calls[tt.wantLocalCalls-1]
				assert.Equal(t, tt.wantLocalMsg, last.msg)
				assert.Equal(t, diagramID, last.diagramID)

				if tt.wantNotFor == nil {
					assert.Nil(t, last.notFor)
				} else {
					require.NotNil(t, last.notFor)
					assert.Equal(t, *tt.wantNotFor, *last.notFor)
				}
			}

			if tt.checkPresence != nil {
				tt.checkPresence(t, f)
			}
		})
	}
}

func TestFanout_PublishPresence(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	tests := []struct {
		name          string
		diagrams      []domain.DiagramID
		wantPublished bool
	}{
		{
			name:          "Snapshot is published when diagrams exist",
			diagrams:      []domain.DiagramID{diagramID},
			wantPublished: true,
		},
		{
			name:          "Empty local state is not published",
			diagrams:      nil,
			wantPublished: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			local := newFakeLocal()
			for _, id := range tt.diagrams {
				local.mu.Lock()
				local.ids = append(local.ids, id)
				local.users[id] = []domain.WebSocketUser{{ID: "user-1", Username: "alice"}}
				local.stats[id] = domain.WebSocketStatDiagram{
					DiagramID:   id,
					Connections: 2,
					CursorPositions: []domain.WebSocketCursorPosition{{
						UserID:   "user-1",
						Username: "alice",
						X:        5,
						Y:        6,
					}},
				}
				local.mu.Unlock()
			}

			f, payload := newTestFanout(t, local)

			f.publishPresence(context.Background())

			if !tt.wantPublished {
				assert.Nil(t, payload.data())
				return
			}

			require.NotNil(t, payload.data())

			var env Envelope
			require.NoError(t, json.Unmarshal(payload.data(), &env))
			assert.Equal(t, selfInstance, env.Instance)
			assert.Equal(t, kindPresence, env.Kind)
			require.NotNil(t, env.Snap)
			require.Len(t, env.Snap.Diagrams, 1)
			assert.Equal(t, diagramID, env.Snap.Diagrams[0].DiagramID)
			assert.Equal(t, 2, env.Snap.Diagrams[0].Connections)
			assert.Equal(t, []domain.WebSocketUser{{ID: "user-1", Username: "alice"}}, env.Snap.Diagrams[0].Users)
			assert.Equal(t, []domain.WebSocketCursorPosition{{UserID: "user-1", Username: "alice", X: 5, Y: 6}}, env.Snap.Diagrams[0].Cursors)
		})
	}
}

func TestFanout_GetDiagramUsers(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	tests := []struct {
		name   string
		local  []domain.WebSocketUser
		remote map[string][]domain.WebSocketUser
		want   []domain.WebSocketUser
	}{
		{
			name: "empty result",
			want: []domain.WebSocketUser{},
		},
		{
			name:  "local only",
			local: []domain.WebSocketUser{{ID: "user-1", Username: "alice"}},
			want:  []domain.WebSocketUser{{ID: "user-1", Username: "alice"}},
		},
		{
			name:  "local and remote users are merged and deduplicated",
			local: []domain.WebSocketUser{{ID: "user-1", Username: "alice"}},
			remote: map[string][]domain.WebSocketUser{
				"peer-1": {
					{ID: "user-1", Username: "alice-duplicate"},
					{ID: "user-2", Username: "bob"},
				},
			},
			want: []domain.WebSocketUser{
				{ID: "user-1", Username: "alice"},
				{ID: "user-2", Username: "bob"},
			},
		},
		{
			name: "users from multiple replicas are merged",
			remote: map[string][]domain.WebSocketUser{
				"peer-1": {{ID: "user-1", Username: "alice"}},
				"peer-2": {
					{ID: "user-1", Username: "alice"},
					{ID: "user-2", Username: "bob"},
				},
			},
			want: []domain.WebSocketUser{
				{ID: "user-1", Username: "alice"},
				{ID: "user-2", Username: "bob"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			local := newFakeLocal()
			local.mu.Lock()
			local.users[diagramID] = tt.local
			local.mu.Unlock()

			f, _ := newTestFanout(t, local)

			for instance, users := range tt.remote {
				f.presence.apply(instance, PresenceSnapshot{Diagrams: []DiagramPresence{{
					DiagramID: diagramID,
					Users:     users,
				}}})
			}

			assert.ElementsMatch(t, tt.want, f.GetDiagramUsers(diagramID))
		})
	}
}

func TestFanout_RemoteFuncs(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	local := newFakeLocal()
	f, _ := newTestFanout(t, local)

	f.presence.apply("peer-1", PresenceSnapshot{Diagrams: []DiagramPresence{{
		DiagramID:   diagramID,
		Users:       []domain.WebSocketUser{{ID: "user-2", Username: "bob"}},
		Connections: 3,
		Cursors: []domain.WebSocketCursorPosition{{
			UserID: "user-2", Username: "bob", X: 1, Y: 2,
		}},
	}}})

	rf := f.RemoteFuncs()
	require.NotNil(t, rf)

	msg := websocket.Message{Type: domain.WebSocketMessageTypeShapeUpserted, DiagramID: diagramID}
	require.NoError(t, rf.Broadcast(diagramID, msg, nil))
	calls := local.broadcastCalls()
	require.Len(t, calls, 1)
	assert.Equal(t, msg, calls[0].msg)

	assert.Equal(t, []domain.WebSocketUser{{ID: "user-2", Username: "bob"}}, rf.Users(diagramID))
	assert.Equal(t, 3, rf.Connections(diagramID))
	assert.Equal(t, []domain.WebSocketCursorPosition{{
		UserID: "user-2", Username: "bob", X: 1, Y: 2,
	}}, rf.CursorPositions(diagramID))
}

func TestFanout_SubscribeLoop(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	local := newFakeLocal()

	subscribeCalls := 0
	var mu sync.Mutex

	first := make(chan string, 2)
	first <- makeBroadcastPayload(t, "peer-1", diagramID)
	first <- makeBroadcastPayload(t, "peer-2", diagramID)
	close(first)

	second := make(chan string)

	f, _ := newTestFanout(t, local)
	f.subscribe = func(ctx context.Context) (<-chan string, func()) {
		mu.Lock()
		defer mu.Unlock()

		subscribeCalls++
		if subscribeCalls == 1 {
			return first, func() {}
		}

		return second, func() {}
	}

	sleepCalls := 0
	f.sleep = func(ctx context.Context, d time.Duration) {
		mu.Lock()
		sleepCalls++
		mu.Unlock()
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.Start(ctx)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()

		return len(local.broadcastCalls()) == 2 && sleepCalls == 1 && subscribeCalls == 2
	}, 2*time.Second, 10*time.Millisecond, "ожидались доставка двух событий, reconnect и новая подписка")

	cancel()
	f.Stop()

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, 2, subscribeCalls)
	assert.Equal(t, 1, sleepCalls)
}

func TestFanout_StopWithoutStart(t *testing.T) {
	local := newFakeLocal()
	f, _ := newTestFanout(t, local)

	assert.NotPanics(t, f.Stop)
}

// makeBroadcastPayload собираает payload курсора от чужой реплики.
func makeBroadcastPayload(t *testing.T, instance string, diagramID domain.DiagramID) string {
	t.Helper()

	payload, err := encodeEnvelope(Envelope{
		Instance: instance,
		Kind:     kindBroadcast,
		Msg: websocket.Message{
			Type:      domain.WebSocketMessageTypeCursorMove,
			DiagramID: diagramID,
			Data:      map[string]any{"userId": "user-1", "username": "alice", "x": 1.0, "y": 2.0},
		},
	})
	require.NoError(t, err)

	return string(payload)
}

func TestSleepContext(t *testing.T) {
	tests := []struct {
		name    string
		cancel  bool
		timeout time.Duration
	}{
		{
			name:    "Cancelled context returns immediately",
			cancel:  true,
			timeout: time.Hour,
		},
		{
			name:    "Zero duration returns without cancel",
			timeout: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			if tt.cancel {
				cancel()
			} else {
				defer cancel()
			}

			done := make(chan struct{})
			go func() {
				sleepContext(ctx, tt.timeout)
				close(done)
			}()

			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("sleepContext не вернулся")
			}
		})
	}
}

func TestFanout_HeartbeatLoop(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	synctest.Test(t, func(t *testing.T) {
		local := newFakeLocal()
		local.ids = []domain.DiagramID{diagramID}
		local.stats[diagramID] = domain.WebSocketStatDiagram{DiagramID: diagramID, Connections: 1}

		f, payload := newTestFanout(t, local)
		f.heartbeatEvery = time.Second

		ctx, cancel := context.WithCancel(t.Context())
		go f.heartbeatLoop(ctx)
		synctest.Wait()

		assert.Equal(t, 0, payload.count())

		time.Sleep(time.Second) // виртуальные часы двигают тикер
		synctest.Wait()

		require.Equal(t, 1, payload.count())

		var env Envelope
		require.NoError(t, json.Unmarshal(payload.data(), &env))
		assert.Equal(t, kindPresence, env.Kind)
		require.NotNil(t, env.Snap)
		require.Len(t, env.Snap.Diagrams, 1)
		assert.Equal(t, diagramID, env.Snap.Diagrams[0].DiagramID)

		cancel()
		synctest.Wait()
	})
}

func TestFanout_JanitorLoop(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	synctest.Test(t, func(t *testing.T) {
		f, _ := newTestFanout(t, newFakeLocal())
		f.janitorEvery = time.Second

		f.presence.apply("peer-1", PresenceSnapshot{Diagrams: []DiagramPresence{{
			DiagramID: diagramID,
			Users:     []domain.WebSocketUser{{ID: "user-1", Username: "alice"}},
		}}})
		require.Len(t, f.DiagramUsers(diagramID), 1)

		ctx, cancel := context.WithCancel(t.Context())
		go f.janitorLoop(ctx)
		synctest.Wait()

		// Реплика молчит дольше TTL — janitor снимает её состояние.
		time.Sleep(peerTTL + time.Second)
		synctest.Wait()

		assert.Empty(t, f.DiagramUsers(diagramID))

		cancel()
		synctest.Wait()
	})
}

func TestFanout_DefaultPublishTimeout(t *testing.T) {
	assert.Equal(t, 3*time.Second, defaultPublishTimeout)
}
