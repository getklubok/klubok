package fanout

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/domain"
)

func TestPresenceTracker_MergeAcrossPeers(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	tk := newPresenceTracker(time.Now)

	tk.apply("peer-1", PresenceSnapshot{Diagrams: []DiagramPresence{{
		DiagramID: diagramID,
		Users: []domain.WebSocketUser{
			{ID: "user-1", Username: "alice"},
			{ID: "user-2", Username: "bob"},
		},
		Connections: 3,
	}}})

	tk.apply("peer-2", PresenceSnapshot{Diagrams: []DiagramPresence{{
		DiagramID: diagramID,
		Users: []domain.WebSocketUser{
			{ID: "user-2", Username: "bob-duplicate"},
			{ID: "user-3", Username: "carol"},
		},
		Connections: 1,
		Cursors: []domain.WebSocketCursorPosition{
			{UserID: "user-2", Username: "bob", X: 1, Y: 2},
			{UserID: "user-3", Username: "carol", X: 3, Y: 4},
		},
	}}})

	users := tk.diagramUsers(diagramID)
	usernames := map[domain.UserID]string{}
	for _, u := range users {
		usernames[u.ID] = u.Username
	}

	// Дедуп по userID; username дубля не проверяем — порядок обхода реплик недетерминирован.
	assert.Len(t, users, 3)
	assert.Equal(t, "alice", usernames["user-1"])
	assert.Equal(t, "carol", usernames["user-3"])
	assert.Contains(t, []string{"bob", "bob-duplicate"}, usernames["user-2"])

	assert.Equal(t, 4, tk.connections(diagramID))

	cursors := tk.cursorPositions(diagramID)
	assert.Len(t, cursors, 2)

	// Другая диаграмма — пусто.
	assert.Empty(t, tk.diagramUsers("other"))
	assert.Equal(t, 0, tk.connections("other"))
	assert.Empty(t, tk.cursorPositions("other"))
}

func TestPresenceTracker_SetCursor(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	tk := newPresenceTracker(time.Now)

	cursor := domain.WebSocketCursorPosition{UserID: "user-1", Username: "alice", X: 1, Y: 2}
	tk.setCursor("peer-1", diagramID, cursor)

	// Новое состояние создано лениво и доступно для чтения.
	assert.Len(t, tk.cursorPositions(diagramID), 1)

	moved := cursor
	moved.X, moved.Y = 10, 20
	tk.setCursor("peer-1", diagramID, moved)

	cursors := tk.cursorPositions(diagramID)
	assert.Len(t, cursors, 1)
	assert.InDelta(t, 10, cursors[0].X, 0.001)
}

func TestPresenceTracker_CursorPositionsDedup(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	tk := newPresenceTracker(time.Now)

	// Один и тот же пользователь на двух репликах — курсор один.
	tk.setCursor("peer-1", diagramID, domain.WebSocketCursorPosition{UserID: "user-1", Username: "alice", X: 1, Y: 1})
	tk.setCursor("peer-2", diagramID, domain.WebSocketCursorPosition{UserID: "user-1", Username: "alice", X: 2, Y: 2})

	cursors := tk.cursorPositions(diagramID)
	require.Len(t, cursors, 1)
	assert.Equal(t, domain.UserID("user-1"), cursors[0].UserID)
}

func TestPresenceTracker_RemoveCursor(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	tk := newPresenceTracker(time.Now)
	tk.setCursor("peer-1", diagramID, domain.WebSocketCursorPosition{UserID: "user-1", X: 1, Y: 1})
	tk.setCursor("peer-1", diagramID, domain.WebSocketCursorPosition{UserID: "user-2", X: 2, Y: 2})

	tk.removeCursor("peer-1", diagramID, "user-1")

	cursors := tk.cursorPositions(diagramID)
	assert.Len(t, cursors, 1)
	assert.Equal(t, domain.UserID("user-2"), cursors[0].UserID)

	// Чужой реплики нет — ничего не паникует.
	assert.NotPanics(t, func() {
		tk.removeCursor("unknown", diagramID, "user-1")
	})
}

func TestPresenceTracker_Cleanup(t *testing.T) {
	const diagramID = domain.DiagramID("d1")

	now := time.Unix(1000, 0)
	tk := newPresenceTracker(func() time.Time { return now })

	tk.apply("fresh", PresenceSnapshot{Diagrams: []DiagramPresence{{
		DiagramID: diagramID,
		Users:     []domain.WebSocketUser{{ID: "user-1", Username: "alice"}},
	}}})

	tk.apply("stale", PresenceSnapshot{Diagrams: []DiagramPresence{{
		DiagramID: diagramID,
		Users:     []domain.WebSocketUser{{ID: "user-2", Username: "bob"}},
	}}})

	// stale обновлялся раньше fresh.
	tk.mu.Lock()
	tk.peers["stale"].lastSeen = now.Add(-2 * peerTTL)
	tk.peers["fresh"].lastSeen = now
	tk.mu.Unlock()

	tk.cleanup()

	assert.Len(t, tk.diagramUsers(diagramID), 1)
	assert.Equal(t, "alice", tk.diagramUsers(diagramID)[0].Username)

	// Ленивое состояние от курсора живо и переживает cleanup, пока свежее.
	tk.setCursor("cursor-only", diagramID, domain.WebSocketCursorPosition{UserID: "user-3", X: 1, Y: 1})
	tk.cleanup()
	assert.Len(t, tk.cursorPositions(diagramID), 1)

	tk.mu.Lock()
	tk.peers["cursor-only"].lastSeen = now.Add(-peerTTL - time.Second)
	tk.mu.Unlock()

	tk.cleanup()
	assert.Empty(t, tk.cursorPositions(diagramID))
}
