package handler

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hashicorp/golang-lru/v2/expirable"
	"go.uber.org/zap"

	"klubok/internal/application/zapctx"
	"klubok/internal/domain"
	"klubok/internal/restapi/oas"
)

const (
	defaultSessionCacheSize = 1000
	defaultSessionCacheTTL  = 10 * time.Minute
)

var (
	errAuthUnauthorized = errors.New("unauthorized")
	errAuthInternal     = errors.New("internal server error")
)

type Security struct {
	sessionService SessionService
	sessionUpdater SessionUpdater

	log *zap.Logger

	sessionCache SessionCache

	// publishInvalidation публикует cid инвалидируемой сессии для остальных
	// реплик; nil без Redis (одна реплика).
	publishInvalidation func(ctx context.Context, payload []byte) error
}

func NewSecurity(
	sessionService SessionService,
	sessionUpdater SessionUpdater,
	log *zap.Logger,
) *Security {
	return &Security{
		sessionService: sessionService,
		sessionUpdater: sessionUpdater,

		log: log.Named("security_handler"),

		sessionCache: expirable.NewLRU[domain.CookieID, domain.Session](defaultSessionCacheSize, nil, defaultSessionCacheTTL),
	}
}

var _ SessionInvalidator = (*Security)(nil)

func (s *Security) HandleSessionCookie(ctx context.Context, _ oas.OperationName, t oas.SessionCookie) (context.Context, error) {
	claims, err := s.AuthenticateCookie(ctx, t.GetAPIKey())
	if err != nil {
		if errors.Is(err, domain.ErrSessionNotFound) {
			zapctx.Grasp(ctx, s.log).Warn("Session not found")
			return ctx, errAuthUnauthorized
		}

		zapctx.Grasp(ctx, s.log).Error("Find session", zap.Error(err))
		return ctx, errAuthInternal
	}

	return claims.Context(ctx), nil
}

// AuthenticateCookie находит сессию по значению cookie (с тем же LRU-кэшем)
// и возвращает Claims. Для отсутствующей, неизвестной или истёкшей cookie
// возвращается ошибка, обёрнутая domain.ErrSessionNotFound.
func (s *Security) AuthenticateCookie(ctx context.Context, rawCookie string) (domain.Claims, error) {
	if rawCookie == "" {
		return domain.Claims{}, domain.ErrSessionNotFound
	}

	session, err := s.getSession(ctx, domain.CookieID(rawCookie))
	if err != nil {
		return domain.Claims{}, err
	}

	return domain.Claims{
		SessionID: session.ID,
		UserID:    session.UserID,
	}, nil
}

// SetInvalidationPublisher включает публикацию инвалидаций в другие реплики.
func (s *Security) SetInvalidationPublisher(publish func(ctx context.Context, payload []byte) error) {
	s.publishInvalidation = publish
}

// Invalidate удаляет сессию из кэша. Ошибка публикации не должна ломать logout:
// удалённая сессия в этой реплике всё равно перестаёт проходить аутентификацию.
func (s *Security) Invalidate(ctx context.Context, cid domain.CookieID) {
	s.sessionCache.Remove(cid)

	if s.publishInvalidation == nil {
		return
	}

	if err := s.publishInvalidation(ctx, []byte(cid)); err != nil {
		zapctx.Grasp(ctx, s.log).Warn("Publish session invalidation",
			zap.String("cid", cid.String()),
			zap.Error(err),
		)
	}
}

// ListenInvalidations удаляет из локального кэша сессии, инвалидируемые
// другими репликами. Работает до закрытия messages.
func (s *Security) ListenInvalidations(messages <-chan string) {
	for cid := range messages {
		s.sessionCache.Remove(domain.CookieID(cid))
	}
}

func (s *Security) getSession(ctx context.Context, cid domain.CookieID) (*domain.Session, error) {
	sess, ok := s.sessionCache.Get(cid)
	if !ok {
		var err error

		sess, err = s.sessionService.FindByCID(ctx, cid)
		if err != nil {
			return nil, fmt.Errorf("find session by cid: %w", err)
		}

		s.sessionCache.Add(cid, sess)
	}

	return &sess, nil
}
