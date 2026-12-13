package fanout

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"go.uber.org/zap"

	"klubok/internal/application/websocket"
	"klubok/internal/domain"
)

const (
	// WSChannel — Redis-канал pub/sub для рассылки WS-сообщений между репликами.
	WSChannel = "ws:fanout"

	// SessionInvalidateChannel — Redis-канал инвалидации кэша сессий.
	SessionInvalidateChannel = "session:invalidate"

	defaultHeartbeatEvery = 30 * time.Second
	defaultJanitorEvery   = 15 * time.Second
	defaultReconnectDelay = time.Second
	defaultPublishTimeout = 3 * time.Second
	defaultChannelBuffer  = 256
	defaultPublishQueue   = 1024
)

// Local — то, что нужно от WS-менеджера этой реплики.
// Все методы работают только с локальными соединениями.
type Local interface {
	DiagramIDs() []domain.DiagramID
	LocalDiagramUsers(diagramID domain.DiagramID) []domain.WebSocketUser
	LocalDiagramStats(diagramID domain.DiagramID) domain.WebSocketStatDiagram
	BroadcastToDiagram(diagramID domain.DiagramID, msg websocket.Message, notForUserID *domain.UserID) error
}

var _ Local = (*websocket.Manager)(nil)

// Config — параметры.
type Config struct {
	// Instance — идентификатор этой реплики: получатели пропускают его события.
	Instance string

	// Local — WS-менеджер этой реплики.
	Local Local

	// Publish — публикация payload в канал (адаптер над Redis).
	Publish func(ctx context.Context, payload []byte) error

	// Subscribe — подписка на канал: возвращает поток payload и функцию закрытия подписки.
	Subscribe func(ctx context.Context) (<-chan string, func())

	Log *zap.Logger
}

// Fanout рассылает WS-события между репликами через Redis pub/sub:
// доставляет событие локальным соединениям и публикует его в канал,
// а входящие из канала события чужих реплик доставляет своим соединениям.
type Fanout struct {
	instance string
	local    Local
	log      *zap.Logger

	publish   func(ctx context.Context, payload []byte) error
	subscribe func(ctx context.Context) (<-chan string, func())

	// publishQueue — буфер публикаций: event-loop'ы WS-соединений только кладут
	// события в очередь, а Redis-публикация выполняется в отдельной горутине.
	publishQueue chan Envelope

	presence *presenceTracker

	heartbeatEvery time.Duration
	janitorEvery   time.Duration
	reconnectDelay time.Duration
	sleep          func(context.Context, time.Duration)
	nowFunc        func() time.Time

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// New создаёт Fanout.
func New(cfg Config) (*Fanout, error) {
	if cfg.Local == nil {
		return nil, errors.New("fanout: local WS manager is required")
	}

	if cfg.Publish == nil || cfg.Subscribe == nil {
		return nil, errors.New("fanout: publish and subscribe are required")
	}

	log := cfg.Log
	if log == nil {
		log = zap.NewNop()
	}

	instance := cfg.Instance
	if instance == "" {
		instance = domain.NewID()
	}

	return &Fanout{
		instance: instance,
		local:    cfg.Local,
		log:      log,

		publish:   cfg.Publish,
		subscribe: cfg.Subscribe,

		publishQueue: make(chan Envelope, defaultPublishQueue),

		presence: newPresenceTracker(time.Now),

		heartbeatEvery: defaultHeartbeatEvery,
		janitorEvery:   defaultJanitorEvery,
		reconnectDelay: defaultReconnectDelay,
		sleep:          sleepContext,
		nowFunc:        time.Now,
	}, nil
}

// Start запускает подписку, публикацию, heartbeat и janitor.
func (f *Fanout) Start(ctx context.Context) {
	ctx, f.cancel = context.WithCancel(ctx)

	f.wg.Go(func() { f.subscribeLoop(ctx) })
	f.wg.Go(func() { f.publishLoop(ctx) })
	f.wg.Go(func() { f.heartbeatLoop(ctx) })
	f.wg.Go(func() { f.janitorLoop(ctx) })
}

// Stop останавливает горутины и ждёт их завершения.
func (f *Fanout) Stop() {
	if f.cancel == nil {
		return
	}

	f.cancel()
	f.wg.Wait()
}

// RemoteFuncs возвращает набор функций для подключения фанаута к WS-менеджеру.
func (f *Fanout) RemoteFuncs() *websocket.RemoteFuncs {
	return &websocket.RemoteFuncs{
		Broadcast:       f.BroadcastToDiagram,
		Users:           f.DiagramUsers,
		Connections:     f.Connections,
		CursorPositions: f.CursorPositions,
	}
}

// BroadcastToDiagram доставляет сообщение локальным соединениям и ставит его
// в очередь публикации для других реплик — сама публикация в Redis асинхронная
// (см. publishLoop), чтобы не блокировать event-loop'ы WS-соединений.
// Реализует websocket.Remote и интерфейс диаграмного сервиса.
func (f *Fanout) BroadcastToDiagram(diagramID domain.DiagramID, msg websocket.Message, notForUserID *domain.UserID) error {
	var errs []error

	if err := f.local.BroadcastToDiagram(diagramID, msg, notForUserID); err != nil {
		errs = append(errs, fmt.Errorf("broadcast local: %w", err))
	}

	if err := f.enqueueBroadcast(Envelope{
		Instance: f.instance,
		Kind:     kindBroadcast,
		Msg:      msg,
		NotFor:   notForUserID,
	}); err != nil {
		errs = append(errs, err)
	}

	return errors.Join(errs...)
}

// DiagramUsers возвращает пользователей диаграммы на других репликах.
func (f *Fanout) DiagramUsers(diagramID domain.DiagramID) []domain.WebSocketUser {
	return f.presence.diagramUsers(diagramID)
}

// GetDiagramUsers возвращает пользователей диаграммы: локальных и с других реплик.
// Реализует интерфейс диаграмного сервиса (REST-список «кто онлайн»).
func (f *Fanout) GetDiagramUsers(diagramID domain.DiagramID) []domain.WebSocketUser {
	users := f.local.LocalDiagramUsers(diagramID)

	seen := make(map[domain.UserID]struct{}, len(users))
	for _, u := range users {
		seen[u.ID] = struct{}{}
	}

	for _, u := range f.presence.diagramUsers(diagramID) {
		if _, ok := seen[u.ID]; ok {
			continue
		}

		seen[u.ID] = struct{}{}
		users = append(users, u)
	}

	return users
}

// Connections возвращает число соединений диаграммы на других репликах.
func (f *Fanout) Connections(diagramID domain.DiagramID) int {
	return f.presence.connections(diagramID)
}

// CursorPositions возвращает позиции курсоров пользователей других реплик.
func (f *Fanout) CursorPositions(diagramID domain.DiagramID) []domain.WebSocketCursorPosition {
	return f.presence.cursorPositions(diagramID)
}

// subscribeLoop держит подписку на канал; при закрытии потока переподписывается.
func (f *Fanout) subscribeLoop(ctx context.Context) {
	for ctx.Err() == nil {
		ch, closeSub := f.subscribe(ctx)

		f.drain(ctx, ch)

		closeSub()

		if ctx.Err() != nil {
			return
		}

		f.log.Warn("Fanout subscription channel closed, reconnecting")
		f.sleep(ctx, f.reconnectDelay)
	}
}

// drain читает payload из потока подписки до его закрытия или отмены контекста.
func (f *Fanout) drain(ctx context.Context, ch <-chan string) {
	for {
		select {
		case <-ctx.Done():
			return
		case payload, ok := <-ch:
			if !ok {
				return
			}

			f.handlePayload(payload)
		}
	}
}

// handlePayload разбирает событие чужой реплики и доставляет его локально.
func (f *Fanout) handlePayload(payload string) {
	env, err := decodeEnvelope([]byte(payload))
	if err != nil {
		f.log.Warn("Decode fanout payload", zap.Error(err))
		return
	}

	// Свои события приходят и локальной доставкой — пропускаем.
	if env.Instance == f.instance {
		return
	}

	switch env.Kind {
	case kindBroadcast:
		f.handleBroadcast(env)
	case kindPresence:
		if env.Snap != nil {
			f.presence.apply(env.Instance, *env.Snap)
		}
	default:
		f.log.Warn("Unknown fanout envelope kind", zap.String("kind", string(env.Kind)))
	}
}

// handleBroadcast обновляет presence-трекер и доставляет событие локальным соединениям.
func (f *Fanout) handleBroadcast(env Envelope) {
	switch env.Msg.Type {
	case domain.WebSocketMessageTypeCursorMove:
		if cursor, ok := cursorFromMessage(env.Msg); ok {
			f.presence.setCursor(env.Instance, env.Msg.DiagramID, cursor)
		}

	case domain.WebSocketMessageTypeUserDisconnected:
		if user, ok := userFromMessage(env.Msg); ok {
			f.presence.removeCursor(env.Instance, env.Msg.DiagramID, user.ID)
		}

	default:
		// Остальные типы сообщений presence-трекеру не нужны.
	}

	if err := f.local.BroadcastToDiagram(env.Msg.DiagramID, env.Msg, env.NotFor); err != nil {
		f.log.Warn("Broadcast remote message",
			zap.String("diagramID", env.Msg.DiagramID.String()),
			zap.Error(err),
		)
	}
}

// heartbeatLoop периодически публикует presence-снапшот этой реплики.
func (f *Fanout) heartbeatLoop(ctx context.Context) {
	ticker := time.NewTicker(f.heartbeatEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			f.publishPresence(ctx)
		}
	}
}

// janitorLoop периодически удаляет presence-состояния умерших реплик.
func (f *Fanout) janitorLoop(ctx context.Context) {
	ticker := time.NewTicker(f.janitorEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			f.presence.cleanup()
		}
	}
}

// publishPresence публикует presence-снапшот напрямую, минуя очередь публикаций:
// heartbeat идёт из собственной горутины, и его нельзя морить голодом
// переполненной очередью broadcast-событий.
func (f *Fanout) publishPresence(ctx context.Context) {
	snap := f.localSnapshot()
	if len(snap.Diagrams) == 0 {
		return
	}

	pubCtx, pubCancel := context.WithTimeout(ctx, f.heartbeatEvery)
	defer pubCancel()

	if err := f.publishEnvelope(pubCtx, Envelope{
		Instance: f.instance,
		Kind:     kindPresence,
		Snap:     &snap,
	}); err != nil {
		f.log.Warn("Publish presence snapshot", zap.Error(err))
	}
}

// localSnapshot собирает состояние этой реплики по всем её диаграммам.
func (f *Fanout) localSnapshot() PresenceSnapshot {
	ids := f.local.DiagramIDs()
	snap := PresenceSnapshot{Diagrams: make([]DiagramPresence, 0, len(ids))}

	for _, id := range ids {
		stats := f.local.LocalDiagramStats(id)
		snap.Diagrams = append(snap.Diagrams, DiagramPresence{
			DiagramID:   id,
			Users:       f.local.LocalDiagramUsers(id),
			Connections: stats.Connections,
			Cursors:     stats.CursorPositions,
		})
	}

	return snap
}

// enqueueBroadcast кладёт событие в очередь публикаций без блокировки.
// Очередь ограничена: при переполнении событие теряется (pub/sub best-effort),
// а ошибка возвращается вызывающему, чтобы потеря осталась в его логах.
func (f *Fanout) enqueueBroadcast(env Envelope) error {
	select {
	case f.publishQueue <- env:
		return nil
	default:
		return fmt.Errorf("fanout publish queue full, event dropped: type=%q diagramID=%s", env.Msg.Type, env.Msg.DiagramID)
	}
}

// publishLoop — единственный воркер публикаций: сохраняет порядок событий
// и держит блокирующий Redis-publish вне event-loop'ов WS-соединений.
func (f *Fanout) publishLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case env := <-f.publishQueue:
			f.publishEvent(ctx, env)
		}
	}
}

// publishEvent публикует одно событие с ограничением по времени.
func (f *Fanout) publishEvent(ctx context.Context, env Envelope) {
	pubCtx, pubCancel := context.WithTimeout(ctx, defaultPublishTimeout)
	defer pubCancel()

	if err := f.publishEnvelope(pubCtx, env); err != nil {
		f.log.Warn("Publish fanout envelope",
			zap.String("kind", string(env.Kind)),
			zap.String("diagramID", env.Msg.DiagramID.String()),
			zap.Error(err),
		)
	}
}

func (f *Fanout) publishEnvelope(ctx context.Context, env Envelope) error {
	payload, err := encodeEnvelope(env)
	if err != nil {
		return fmt.Errorf("encode envelope: %w", err)
	}

	return f.publish(ctx, payload)
}

func sleepContext(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
