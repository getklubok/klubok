package handler

import (
	"io"
	"net/http"
	"strings"
	"testing"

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

func TestUser_HandlersCoverage(t *testing.T) {
	t.Run("UserActivate success", func(t *testing.T) {
		userSvc := mocks.NewUserServiceMock(t)
		userSvc.EXPECT().
			Activate(mock.Anything, domain.UserID("user-1"), "123456").
			Return(domain.CookieID("cookie-1"), nil)

		cookieSvc := mocks.NewCookieServiceMock(t)
		cookieSvc.EXPECT().
			Create(domain.CookieID("cookie-1")).
			Return(http.Cookie{Name: "session", Value: "cookie-1"})

		h := &User{
			cfg:           UserConfig{AuthEmailEnabled: true},
			userService:   userSvc,
			cookieService: cookieSvc,
			log:           zap.NewNop(),
		}

		got, err := h.UserActivate(userCtx("user-1"), &oas.UserActivateRequest{
			UserId: "user-1",
			Code:   "123456",
		})
		require.NoError(t, err)
		assert.Equal(t, &oas.UserActivateNoContent{
			SetCookie: oas.NewOptString("session=cookie-1"),
		}, got)
	})

	t.Run("UserLoginVerify success", func(t *testing.T) {
		userSvc := mocks.NewUserServiceMock(t)
		userSvc.EXPECT().
			LoginVerify(mock.Anything, "john@example.com", "123456").
			Return(domain.CookieID("cookie-1"), nil)

		cookieSvc := mocks.NewCookieServiceMock(t)
		cookieSvc.EXPECT().
			Create(domain.CookieID("cookie-1")).
			Return(http.Cookie{Name: "session", Value: "cookie-1"})

		h := &User{
			cfg:           UserConfig{AuthEmailEnabled: true},
			userService:   userSvc,
			cookieService: cookieSvc,
			log:           zap.NewNop(),
		}

		got, err := h.UserLoginVerify(userCtx("user-1"), &oas.UserLoginVerifyRequest{
			Email: "john@example.com",
			Code:  "123456",
		})
		require.NoError(t, err)
		assert.Equal(t, &oas.UserLoginVerifyNoContent{
			SetCookie: oas.NewOptString("session=cookie-1"),
		}, got)
	})

	t.Run("UserFake success", func(t *testing.T) {
		userSvc := mocks.NewUserServiceMock(t)
		userSvc.EXPECT().
			CreateFake(mock.Anything, domain.IP("1.2.3.4")).
			Return(domain.User{
				ID:       "user-1",
				Email:    "fake@localhost.tld",
				Username: "bob",
				IsFake:   true,
			}, domain.CookieID("cookie-1"), nil)

		cookieSvc := mocks.NewCookieServiceMock(t)
		cookieSvc.EXPECT().
			Create(domain.CookieID("cookie-1")).
			Return(http.Cookie{Name: "session", Value: "cookie-1"})

		h := &User{
			cfg:           UserConfig{FakeAutoAccountsEnabled: true},
			userService:   userSvc,
			cookieService: cookieSvc,
			log:           zap.NewNop(),
		}

		got, err := h.UserFake(contextWithIP("1.2.3.4"))
		require.NoError(t, err)
		assert.Equal(t, &oas.UserMeResponseHeaders{
			SetCookie: oas.NewOptString("session=cookie-1"),
			Response: oas.UserMeResponse{
				ID:       oas.Ulid("user-1"),
				Email:    oas.Email("fake@localhost.tld"),
				Username: oas.Username("bob"),
				IsFake:   true,
			},
		}, got)
	})

	t.Run("UserAvatarSet success", func(t *testing.T) {
		avatarSvc := mocks.NewAvatarServiceMock(t)
		avatarSvc.EXPECT().
			Set(mock.Anything, domain.UserID("user-1"), mock.Anything).
			Return(nil)

		h := &User{avatarService: avatarSvc, log: zap.NewNop()}

		req := &oas.UserAvatarSetReq{}
		req.File.File = strings.NewReader("avatar")

		got, err := h.UserAvatarSet(userCtx("user-1"), req)
		require.NoError(t, err)
		assert.Equal(t, &oas.UserAvatarSetNoContent{}, got)
	})

	t.Run("UserAvatarDelete success", func(t *testing.T) {
		avatarSvc := mocks.NewAvatarServiceMock(t)
		avatarSvc.EXPECT().
			Delete(mock.Anything, domain.UserID("user-1")).
			Return(nil)

		h := &User{avatarService: avatarSvc, log: zap.NewNop()}

		got, err := h.UserAvatarDelete(userCtx("user-1"))
		require.NoError(t, err)
		assert.Equal(t, &oas.UserAvatarDeleteNoContent{}, got)
	})

	t.Run("UserAvatarGet success", func(t *testing.T) {
		avatarSvc := mocks.NewAvatarServiceMock(t)
		avatarSvc.EXPECT().
			Get(mock.Anything, domain.UserID("user-2")).
			Return([]byte("avatar-bytes"), nil)

		h := &User{avatarService: avatarSvc, log: zap.NewNop()}

		got, err := h.UserAvatarGet(userCtx("user-1"), oas.UserAvatarGetParams{UserId: "user-2"})
		require.NoError(t, err)
		res, ok := got.(*oas.UserAvatarGetOKHeaders)
		require.True(t, ok)
		assert.Equal(t, oas.NewOptString("private, max-age=60"), res.CacheControl)
		data, err := io.ReadAll(res.Response.Data)
		require.NoError(t, err)
		assert.Equal(t, "avatar-bytes", string(data))
	})

	t.Run("UserLogout success", func(t *testing.T) {
		sessionSvc := mocks.NewSessionServiceMock(t)
		sessionSvc.EXPECT().
			FindByID(mock.Anything, domain.SessionID("sess-1")).
			Return(domain.Session{ID: "sess-1", CookieID: "cookie-1", UserID: "user-1"}, nil)
		sessionSvc.EXPECT().
			DeleteByID(mock.Anything, domain.SessionID("sess-1")).
			Return(nil)

		invalidator := mocks.NewSessionInvalidatorMock(t)
		invalidator.EXPECT().
			Invalidate(mock.Anything, domain.CookieID("cookie-1"))

		cookieSvc := mocks.NewCookieServiceMock(t)
		cookieSvc.EXPECT().
			Clear().
			Return(http.Cookie{Name: "session", Value: "cleared"})

		h := &User{
			sessionService:     sessionSvc,
			sessionInvalidator: invalidator,
			cookieService:      cookieSvc,
			log:                zap.NewNop(),
		}

		got, err := h.UserLogout(userCtx("user-1"))
		require.NoError(t, err)
		assert.Equal(t, &oas.UserLogoutNoContent{
			SetCookie: oas.NewOptString("session=cleared"),
		}, got)
	})
}

func TestUser_UserLogoutErrorsAndLogs(t *testing.T) {
	tests := []struct {
		name             string
		findSessionErr   error
		deleteSessionErr error
		wantFindWarn     bool
		wantDeleteError  bool
		wantInvalidate   bool
	}{
		{
			name:           "success invalidates without error logs",
			wantInvalidate: true,
		},
		{
			name:           "find session error logs warning and skips invalidation",
			findSessionErr: assert.AnError,
			wantFindWarn:   true,
			wantInvalidate: false,
		},
		{
			name:             "delete session error logs error and still invalidates",
			deleteSessionErr: assert.AnError,
			wantDeleteError:  true,
			wantInvalidate:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			core, logs := observer.New(zapcore.WarnLevel)

			sessionSvc := mocks.NewSessionServiceMock(t)
			sessionSvc.EXPECT().
				FindByID(mock.Anything, domain.SessionID("sess-1")).
				Return(domain.Session{ID: "sess-1", CookieID: "cookie-1", UserID: "user-1"}, tt.findSessionErr)
			sessionSvc.EXPECT().
				DeleteByID(mock.Anything, domain.SessionID("sess-1")).
				Return(tt.deleteSessionErr)

			invalidator := mocks.NewSessionInvalidatorMock(t)
			if tt.wantInvalidate {
				invalidator.EXPECT().
					Invalidate(mock.Anything, domain.CookieID("cookie-1"))
			}

			cookieSvc := mocks.NewCookieServiceMock(t)
			cookieSvc.EXPECT().
				Clear().
				Return(http.Cookie{Name: "session", Value: "cleared"})

			h := &User{
				sessionService:     sessionSvc,
				sessionInvalidator: invalidator,
				cookieService:      cookieSvc,
				log:                zap.New(core),
			}

			got, err := h.UserLogout(userCtx("user-1"))
			require.NoError(t, err)
			assert.Equal(t, &oas.UserLogoutNoContent{
				SetCookie: oas.NewOptString("session=cleared"),
			}, got)

			findWarnLogs := logs.FilterMessage("Find session for logout")
			if tt.wantFindWarn {
				require.Equal(t, 1, findWarnLogs.Len())
			} else {
				assert.Zero(t, findWarnLogs.Len())
			}

			deleteErrorLogs := logs.FilterMessage("Logout user")
			if tt.wantDeleteError {
				require.Equal(t, 1, deleteErrorLogs.Len())
			} else {
				assert.Zero(t, deleteErrorLogs.Len())
			}
		})
	}
}
