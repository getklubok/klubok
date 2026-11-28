package fanout

import (
	"sync"
	"time"

	"klubok/internal/domain"
)

// peerTTL — сколько живёт presence-состояние реплики, не подававшей признаков жизни.
const peerTTL = 60 * time.Second

// DiagramPresence — состояние одной реплики по одной диаграмме.
type DiagramPresence struct {
	DiagramID   domain.DiagramID                 `json:"diagramId"`
	Users       []domain.WebSocketUser           `json:"users"`
	Connections int                              `json:"connections"`
	Cursors     []domain.WebSocketCursorPosition `json:"cursors"`
}

// PresenceSnapshot — срез состояния реплики по всем её диаграммам.
type PresenceSnapshot struct {
	Diagrams []DiagramPresence `json:"diagrams"`
}

// peerState — последнее известное состояние чужой реплики.
type peerState struct {
	diagrams map[domain.DiagramID]DiagramPresence
	lastSeen time.Time
}

// presenceTracker хранит presence-данные других реплик.
type presenceTracker struct {
	mu      sync.Mutex
	peers   map[string]*peerState // instanceID -> состояние реплики
	nowFunc func() time.Time
}

func newPresenceTracker(nowFunc func() time.Time) *presenceTracker {
	return &presenceTracker{
		peers:   make(map[string]*peerState),
		nowFunc: nowFunc,
	}
}

// apply заменяет состояние реплики снапшотом.
func (t *presenceTracker) apply(instance string, snap PresenceSnapshot) {
	t.mu.Lock()
	defer t.mu.Unlock()

	peer := t.peerLocked(instance)
	peer.diagrams = make(map[domain.DiagramID]DiagramPresence, len(snap.Diagrams))
	for _, d := range snap.Diagrams {
		peer.diagrams[d.DiagramID] = d
	}
	peer.lastSeen = t.nowFunc()
}

// setCursor обновляет позицию курсора пользователя чужой реплики (событие cursor:move).
// Событие курсора подтверждает живость реплики — обновляем lastSeen.
func (t *presenceTracker) setCursor(instance string, diagramID domain.DiagramID, cursor domain.WebSocketCursorPosition) {
	t.mu.Lock()
	defer t.mu.Unlock()

	peer := t.peerLocked(instance)
	peer.lastSeen = t.nowFunc()

	d, ok := peer.diagrams[diagramID]
	if !ok {
		d = DiagramPresence{DiagramID: diagramID}
	}

	replaced := false
	for i, c := range d.Cursors {
		if c.UserID == cursor.UserID {
			d.Cursors[i] = cursor
			replaced = true

			break
		}
	}
	if !replaced {
		d.Cursors = append(d.Cursors, cursor)
	}

	peer.diagrams[diagramID] = d
}

// removeCursor удаляет курсор пользователя, отключившегося на чужой реплике.
func (t *presenceTracker) removeCursor(instance string, diagramID domain.DiagramID, userID domain.UserID) {
	t.mu.Lock()
	defer t.mu.Unlock()

	peer, ok := t.peers[instance]
	if !ok {
		return
	}

	d, ok := peer.diagrams[diagramID]
	if !ok {
		return
	}

	cursors := d.Cursors[:0]
	for _, c := range d.Cursors {
		if c.UserID != userID {
			cursors = append(cursors, c)
		}
	}
	d.Cursors = cursors

	peer.diagrams[diagramID] = d
}

// cleanup удаляет состояния реплик, не присылавших снапшоты дольше peerTTL.
func (t *presenceTracker) cleanup() {
	now := t.nowFunc()

	t.mu.Lock()
	defer t.mu.Unlock()

	for instance, peer := range t.peers {
		if now.Sub(peer.lastSeen) > peerTTL {
			delete(t.peers, instance)
		}
	}
}

// diagramUsers возвращает уникальных пользователей диаграммы со всех чужих реплик.
func (t *presenceTracker) diagramUsers(diagramID domain.DiagramID) []domain.WebSocketUser {
	t.mu.Lock()
	defer t.mu.Unlock()

	seen := make(map[domain.UserID]struct{}, len(t.peers))
	users := make([]domain.WebSocketUser, 0, len(t.peers))

	for _, peer := range t.peers {
		d, found := peer.diagrams[diagramID]
		if !found {
			continue
		}

		for _, u := range d.Users {
			if _, ok := seen[u.ID]; ok {
				continue
			}

			seen[u.ID] = struct{}{}
			users = append(users, u)
		}
	}

	return users
}

// connections возвращает суммарное число соединений диаграммы на чужих репликах.
func (t *presenceTracker) connections(diagramID domain.DiagramID) int {
	t.mu.Lock()
	defer t.mu.Unlock()

	total := 0
	for _, peer := range t.peers {
		total += peer.diagrams[diagramID].Connections
	}

	return total
}

// cursorPositions возвращает позиции курсоров чужих реплик, дедуп по userID.
func (t *presenceTracker) cursorPositions(diagramID domain.DiagramID) []domain.WebSocketCursorPosition {
	t.mu.Lock()
	defer t.mu.Unlock()

	seen := make(map[domain.UserID]struct{}, len(t.peers))
	cursors := make([]domain.WebSocketCursorPosition, 0, len(t.peers))

	for _, peer := range t.peers {
		d, found := peer.diagrams[diagramID]
		if !found {
			continue
		}

		for _, c := range d.Cursors {
			if _, ok := seen[c.UserID]; ok {
				continue
			}

			seen[c.UserID] = struct{}{}
			cursors = append(cursors, c)
		}
	}

	return cursors
}

// peerLocked возвращает существующее состояние реплики или создаёт новое
// с актуальным lastSeen (чтобы janitor не удалил его сразу).
func (t *presenceTracker) peerLocked(instance string) *peerState {
	peer, ok := t.peers[instance]
	if !ok {
		peer = &peerState{
			diagrams: make(map[domain.DiagramID]DiagramPresence),
			lastSeen: t.nowFunc(),
		}
		t.peers[instance] = peer
	}

	return peer
}
