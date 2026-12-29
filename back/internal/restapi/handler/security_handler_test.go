package handler

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"klubok/internal/domain"
	"klubok/internal/restapi/handler/mocks"
	"klubok/internal/restapi/oas"
)

func sessionCookie(cid domain.CookieID) oas.SessionCookie {
	cookie := oas.SessionCookie{}
	cookie.APIKey = string(cid)

	return cookie
}

func TestHandleSessionCookie(t *testing.T) {
	session := domain.Session{
		ID:        "session01",
		CookieID:  "cookie123",
		UserID:    "user01",
		CheckedAt: time.Now(),
		IsCurrent: true,
	}

	tests := []struct {
		name          string
		srv           func() *Security
		sessionCookie oas.SessionCookie
		want          *domain.Claims
		err           error
	}{
		{
			name: "returns session from cache",
			srv: func() *Security {
				sessionService := mocks.NewSessionServiceMock(t)
				sessionCache := mocks.NewSessionCacheMock(t)
				sessionCache.EXPECT().Get(domain.CookieID("cookie123")).Return(session, true)

				return &Security{
					sessionService: sessionService,
					sessionCache:   sessionCache,
					log:            zap.NewNop(),
				}
			},
			sessionCookie: func() oas.SessionCookie {
				sc := oas.SessionCookie{}
				sc.APIKey = "cookie123"
				return sc
			}(),
			want: &domain.Claims{
				SessionID: session.ID,
				UserID:    session.UserID,
			},
			err: nil,
		},
		{
			name: "returns unauthorized when session not found",
			srv: func() *Security {
				sessionService := mocks.NewSessionServiceMock(t)
				sessionCache := mocks.NewSessionCacheMock(t)
				sessionCache.EXPECT().Get(domain.CookieID("invalid")).Return(domain.Session{}, false)
				sessionService.EXPECT().FindByCID(mock.Anything, domain.CookieID("invalid")).Return(domain.Session{}, domain.ErrSessionNotFound)

				return &Security{
					sessionService: sessionService,
					sessionCache:   sessionCache,
					log:            zap.NewNop(),
				}
			},
			sessionCookie: func() oas.SessionCookie {
				sc := oas.SessionCookie{}
				sc.APIKey = "invalid"
				return sc
			}(),
			want: nil,
			err:  errAuthUnauthorized,
		},
		{
			name: "fetches session from service and caches it",
			srv: func() *Security {
				sessionService := mocks.NewSessionServiceMock(t)
				sessionCache := mocks.NewSessionCacheMock(t)
				sessionCache.EXPECT().Get(domain.CookieID("new-cookie")).Return(domain.Session{}, false)
				sessionService.EXPECT().FindByCID(mock.Anything, domain.CookieID("new-cookie")).Return(session, nil)
				sessionCache.EXPECT().Add(domain.CookieID("new-cookie"), session).Return(false)

				return &Security{
					sessionService: sessionService,
					sessionCache:   sessionCache,
					log:            zap.NewNop(),
				}
			},
			sessionCookie: func() oas.SessionCookie {
				sc := oas.SessionCookie{}
				sc.APIKey = "new-cookie"
				return sc
			}(),
			want: &domain.Claims{
				SessionID: session.ID,
				UserID:    session.UserID,
			},
			err: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := tt.srv()
			resultCtx, err := h.HandleSessionCookie(context.Background(), oas.OperationName("test"), tt.sessionCookie)
			if tt.err == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tt.err)
			}

			if tt.want != nil {
				claims, err := domain.ClaimsFromContext(resultCtx)
				require.NoError(t, err)
				assert.Equal(t, *tt.want, claims)
			}
		})
	}
}

func TestSecurity_AuthenticateCookie(t *testing.T) {
	session := domain.Session{
		ID:        "session01",
		CookieID:  "cookie123",
		UserID:    "user01",
		CheckedAt: time.Now(),
		IsCurrent: true,
	}

	newSecurity := func(t *testing.T, setup func(cache *mocks.SessionCacheMock, service *mocks.SessionServiceMock)) *Security {
		t.Helper()

		sessionService := mocks.NewSessionServiceMock(t)
		sessionCache := mocks.NewSessionCacheMock(t)
		setup(sessionCache, sessionService)

		return &Security{
			sessionService: sessionService,
			sessionCache:   sessionCache,
			log:            zap.NewNop(),
		}
	}

	tests := []struct {
		name      string
		rawCookie string
		srv       func(t *testing.T) *Security
		want      domain.Claims
		wantErr   error
	}{
		{
			name:      "valid cookie from cache",
			rawCookie: "cookie123",
			srv: func(t *testing.T) *Security {
				t.Helper()

				return newSecurity(t, func(cache *mocks.SessionCacheMock, _ *mocks.SessionServiceMock) {
					cache.EXPECT().Get(domain.CookieID("cookie123")).Return(session, true)
				})
			},
			want: domain.Claims{
				SessionID: session.ID,
				UserID:    session.UserID,
			},
		},
		{
			name:      "valid cookie fetched from service and cached",
			rawCookie: "new-cookie",
			srv: func(t *testing.T) *Security {
				t.Helper()

				return newSecurity(t, func(cache *mocks.SessionCacheMock, service *mocks.SessionServiceMock) {
					cache.EXPECT().Get(domain.CookieID("new-cookie")).Return(domain.Session{}, false)
					service.EXPECT().FindByCID(mock.Anything, domain.CookieID("new-cookie")).Return(session, nil)
					cache.EXPECT().Add(domain.CookieID("new-cookie"), session).Return(false)
				})
			},
			want: domain.Claims{
				SessionID: session.ID,
				UserID:    session.UserID,
			},
		},
		{
			name:      "missing cookie",
			rawCookie: "",
			srv: func(t *testing.T) *Security {
				t.Helper()

				return newSecurity(t, func(*mocks.SessionCacheMock, *mocks.SessionServiceMock) {})
			},
			wantErr: domain.ErrSessionNotFound,
		},
		{
			name:      "unknown cookie",
			rawCookie: "unknown",
			srv: func(t *testing.T) *Security {
				t.Helper()

				return newSecurity(t, func(cache *mocks.SessionCacheMock, service *mocks.SessionServiceMock) {
					cache.EXPECT().Get(domain.CookieID("unknown")).Return(domain.Session{}, false)
					service.EXPECT().FindByCID(mock.Anything, domain.CookieID("unknown")).
						Return(domain.Session{}, domain.ErrSessionNotFound)
				})
			},
			wantErr: domain.ErrSessionNotFound,
		},
		{
			name:      "expired cookie",
			rawCookie: "expired",
			srv: func(t *testing.T) *Security {
				t.Helper()

				return newSecurity(t, func(cache *mocks.SessionCacheMock, service *mocks.SessionServiceMock) {
					cache.EXPECT().Get(domain.CookieID("expired")).Return(domain.Session{}, false)
					service.EXPECT().FindByCID(mock.Anything, domain.CookieID("expired")).
						Return(domain.Session{}, domain.ErrSessionNotFound)
				})
			},
			wantErr: domain.ErrSessionNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			claims, err := tt.srv(t).AuthenticateCookie(t.Context(), tt.rawCookie)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.Zero(t, claims)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, claims)
		})
	}
}

func TestSecurity_HandleSessionCookieCachesSession(t *testing.T) {
	session := domain.Session{
		ID:        "session01",
		CookieID:  "cid-1",
		UserID:    "user01",
		CheckedAt: time.Now(),
		IsCurrent: true,
	}

	sessionService := mocks.NewSessionServiceMock(t)
	sessionService.EXPECT().
		FindByCID(mock.Anything, domain.CookieID("cid-1")).
		Return(session, nil).
		Times(1)

	h := NewSecurity(sessionService, nil, zap.NewNop())

	for range 2 {
		_, err := h.HandleSessionCookie(t.Context(), oas.OperationName("test"), sessionCookie("cid-1"))
		require.NoError(t, err)
	}
}

func TestSecurity_Invalidate(t *testing.T) {
	session := domain.Session{
		ID:        "session01",
		CookieID:  "cid-1",
		UserID:    "user01",
		CheckedAt: time.Now(),
		IsCurrent: true,
	}

	tests := []struct {
		name       string
		withPubsub bool
	}{
		{
			name: "Without publisher clears local cache only",
		},
		{
			name:       "With publisher clears cache and publishes cid",
			withPubsub: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sessionService := mocks.NewSessionServiceMock(t)
			sessionService.EXPECT().
				FindByCID(mock.Anything, domain.CookieID("cid-1")).
				Return(session, nil).
				Once()
			sessionService.EXPECT().
				FindByCID(mock.Anything, domain.CookieID("cid-1")).
				Return(domain.Session{}, domain.ErrSessionNotFound).
				Once()

			h := NewSecurity(sessionService, nil, zap.NewNop())

			_, err := h.HandleSessionCookie(t.Context(), oas.OperationName("test"), sessionCookie("cid-1"))
			require.NoError(t, err)

			var published [][]byte
			if tt.withPubsub {
				h.SetInvalidationPublisher(func(_ context.Context, payload []byte) error {
					published = append(published, payload)

					return nil
				})
			}

			// Так же, как logout: сессия удалена из БД.
			h.Invalidate(t.Context(), "cid-1")

			_, err = h.HandleSessionCookie(t.Context(), oas.OperationName("test"), sessionCookie("cid-1"))
			require.EqualError(t, err, "unauthorized")

			if tt.withPubsub {
				require.Len(t, published, 1)
				assert.Equal(t, "cid-1", string(published[0]))
			} else {
				assert.Empty(t, published)
			}
		})
	}
}

func TestSecurity_InvalidatePublishLog(t *testing.T) {
	tests := []struct {
		name       string
		publishErr error
		wantWarn   bool
	}{
		{
			name:       "publish success does not warn",
			publishErr: nil,
			wantWarn:   false,
		},
		{
			name:       "publish error logs warning",
			publishErr: assert.AnError,
			wantWarn:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			core, logs := observer.New(zapcore.WarnLevel)
			h := NewSecurity(mocks.NewSessionServiceMock(t), nil, zap.New(core))

			var published [][]byte
			h.SetInvalidationPublisher(func(_ context.Context, payload []byte) error {
				published = append(published, append([]byte(nil), payload...))

				return tt.publishErr
			})

			h.Invalidate(t.Context(), domain.CookieID("cid-1"))

			require.Len(t, published, 1)
			assert.Equal(t, "cid-1", string(published[0]))

			warnLogs := logs.FilterMessage("Publish session invalidation")
			if tt.wantWarn {
				require.Equal(t, 1, warnLogs.Len())
			} else {
				assert.Zero(t, warnLogs.Len())
			}
		})
	}
}

func TestSecurity_ListenInvalidations(t *testing.T) {
	session := domain.Session{
		ID:        "session01",
		CookieID:  "cid-1",
		UserID:    "user01",
		CheckedAt: time.Now(),
		IsCurrent: true,
	}

	sessionService := mocks.NewSessionServiceMock(t)
	sessionService.EXPECT().
		FindByCID(mock.Anything, domain.CookieID("cid-1")).
		Return(session, nil).
		Twice()

	h := NewSecurity(sessionService, nil, zap.NewNop())

	_, err := h.HandleSessionCookie(t.Context(), oas.OperationName("test"), sessionCookie("cid-1"))
	require.NoError(t, err)

	messages := make(chan string, 1)
	messages <- "cid-1"
	close(messages)

	h.ListenInvalidations(messages)

	// Сессия удалена из локального кэша — следующий запрос снова идёт в сервис.
	_, err = h.HandleSessionCookie(t.Context(), oas.OperationName("test"), sessionCookie("cid-1"))
	require.NoError(t, err)
}

func TestSecurity_DefaultSessionCacheTTL(t *testing.T) {
	assert.Equal(t, 10*time.Minute, defaultSessionCacheTTL)
}
