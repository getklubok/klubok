package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"klubok/internal/domain"
	"klubok/internal/restapi/handler/mocks"
	"klubok/internal/restapi/oas"
)

// contextWithIP builds a request context carrying the client IP via chi's
// ClientIPFromHeader middleware — the same path production middleware uses.
func contextWithIP(ip domain.IP) context.Context {
	var req *http.Request
	handler := chimiddleware.ClientIPFromHeader("X-Real-IP")(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) { req = r },
	))
	httpReq := httptest.NewRequestWithContext(context.Background(), "GET", "/", nil)
	httpReq.Header.Set("X-Real-IP", ip.String())
	handler.ServeHTTP(httptest.NewRecorder(), httpReq)

	return req.Context()
}

func TestUser_UserRegister(t *testing.T) {
	tests := []struct {
		name    string
		req     *oas.UserRegisterRequest
		ctx     func() context.Context
		handler func(t *testing.T) *User
		want    oas.UserRegisterRes
	}{
		{
			name: "Denied username returns BadRequest",
			req:  &oas.UserRegisterRequest{Email: "admin@example.com", Username: "admin"},
			ctx:  context.Background,
			handler: func(t *testing.T) *User {
				t.Helper()

				return &User{cfg: UserConfig{AuthEmailEnabled: true}, log: zap.NewNop()}
			},
			want: &oas.UserRegisterBadRequest{
				Message: oas.NewOptString(domain.ErrUsernameNotAllowed.Error()),
			},
		},
		{
			name: "Allowed email domain passes with flag enabled",
			req:  &oas.UserRegisterRequest{Email: "john@example.com", Username: "john"},
			ctx:  func() context.Context { return contextWithIP("0.0.0.0") },
			handler: func(t *testing.T) *User {
				t.Helper()

				userSvc := mocks.NewUserServiceMock(t)
				userSvc.EXPECT().
					Register(mock.Anything, domain.User{Email: "john@example.com", Username: "john"}, domain.IP("0.0.0.0")).
					Return(domain.User{
						ID:       "user-1",
						Email:    "john@example.com",
						Username: "john",
					}, nil)

				return &User{
					userService:    userSvc,
					captchaService: mocks.NewCaptchaServiceMock(t),
					cfg: UserConfig{
						AuthEmailEnabled:            true,
						AllowedEmailDomainsEnabled:  true,
						AllowedEmailDomainsSuffixes: []string{"example.com"},
					},
					log: zap.NewNop(),
				}
			},
			want: &oas.UserRegisterResponse{
				ID:       oas.Ulid("user-1"),
				Email:    oas.Email("john@example.com"),
				Username: oas.Username("john"),
			},
		},
		{
			name: "Not allowed email domain returns BadRequest with flag enabled",
			req:  &oas.UserRegisterRequest{Email: "john@badexample.com", Username: "john"},
			ctx:  context.Background,
			handler: func(t *testing.T) *User {
				t.Helper()

				return &User{
					captchaService: mocks.NewCaptchaServiceMock(t),
					cfg: UserConfig{
						AuthEmailEnabled:            true,
						AllowedEmailDomainsEnabled:  true,
						AllowedEmailDomainsSuffixes: []string{"example.com"},
					},
					log: zap.NewNop(),
				}
			},
			want: &oas.UserRegisterBadRequest{
				Message: oas.NewOptString(domain.ErrEmailDomainNotAllowed.Error()),
			},
		},
		{
			name: "Rejected captcha returns BadRequest without user creation",
			req:  &oas.UserRegisterRequest{Email: "john@example.com", Username: "john"},
			ctx:  func() context.Context { return contextWithIP("0.0.0.0") },
			handler: func(t *testing.T) *User {
				t.Helper()

				captchaSvc := mocks.NewCaptchaServiceMock(t)
				captchaSvc.EXPECT().
					Check(mock.Anything, "", domain.IP("0.0.0.0")).
					Return(false)

				return &User{
					userService:    mocks.NewUserServiceMock(t),
					captchaService: captchaSvc,
					cfg:            UserConfig{CaptchaEnabled: true, AuthEmailEnabled: true},
					log:            zap.NewNop(),
				}
			},
			want: &oas.UserRegisterBadRequest{
				Message: oas.NewOptString("invalid captcha"),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := tt.handler(t)
			got, err := h.UserRegister(tt.ctx(), tt.req)
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUser_UserLogin(t *testing.T) {
	tests := []struct {
		name    string
		req     *oas.UserLoginRequest
		ctx     func() context.Context
		handler func(t *testing.T) *User
		want    oas.UserLoginRes
	}{
		{
			name: "Rejected captcha returns BadRequest without login",
			req:  &oas.UserLoginRequest{Email: "john@example.com"},
			ctx:  context.Background,
			handler: func(t *testing.T) *User {
				t.Helper()

				captchaSvc := mocks.NewCaptchaServiceMock(t)
				captchaSvc.EXPECT().
					Check(mock.Anything, "", domain.IP("")).
					Return(false)

				return &User{
					userService:    mocks.NewUserServiceMock(t),
					captchaService: captchaSvc,
					cfg:            UserConfig{CaptchaEnabled: true, AuthEmailEnabled: true},
					log:            zap.NewNop(),
				}
			},
			want: &oas.UserLoginBadRequest{
				Message: oas.NewOptString("invalid captcha"),
			},
		},
		{
			name: "Failed precondition",
			req:  &oas.UserLoginRequest{Email: "john@example.com"},
			ctx:  context.Background,
			handler: func(t *testing.T) *User {
				t.Helper()

				captchaSvc := mocks.NewCaptchaServiceMock(t)
				captchaSvc.EXPECT().
					Check(mock.Anything, "", domain.IP("")).
					Return(true)

				userSvc := mocks.NewUserServiceMock(t)
				userSvc.EXPECT().
					Login(mock.Anything, "john@example.com").
					Return(domain.NewFailedPreconditionError("user not activated"))

				return &User{
					userService:    userSvc,
					captchaService: captchaSvc,
					cfg:            UserConfig{CaptchaEnabled: true, AuthEmailEnabled: true},
					log:            zap.NewNop(),
				}
			},
			want: &oas.UserLoginBadRequest{
				Message: oas.NewOptString("user not activated"),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := tt.handler(t)
			got, err := h.UserLogin(tt.ctx(), tt.req)
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUser_UserFake_Disabled(t *testing.T) {
	h := &User{cfg: UserConfig{FakeAutoAccountsEnabled: false}, log: zap.NewNop()}

	got, err := h.UserFake(contextWithIP("0.0.0.0"))

	assert.NoError(t, err)
	assert.Equal(t, &oas.UserFakeNotFound{Message: oas.NewOptString("fake auto accounts disabled")}, got)
}

func TestUser_UserDevLogin(t *testing.T) {
	tests := []struct {
		name    string
		req     *oas.UserDevLoginRequest
		handler func(t *testing.T) *User
		want    oas.UserDevLoginRes
	}{
		{
			name: "Disabled flag returns NotFound",
			req:  &oas.UserDevLoginRequest{Email: "user1@dimns.ru"},
			handler: func(t *testing.T) *User {
				t.Helper()

				return &User{cfg: UserConfig{DevLoginEnabled: false}, log: zap.NewNop()}
			},
			want: &oas.UserDevLoginNotFound{Message: oas.NewOptString("dev login disabled")},
		},
		{
			name: "Email not in allow list returns NotFound",
			req:  &oas.UserDevLoginRequest{Email: "stranger@dimns.ru"},
			handler: func(t *testing.T) *User {
				t.Helper()

				return &User{
					cfg: UserConfig{
						DevLoginEnabled: true,
						DevLoginEmails:  []string{"user1@dimns.ru", "user2@dimns.ru"},
					},
					log: zap.NewNop(),
				}
			},
			want: &oas.UserDevLoginNotFound{Message: oas.NewOptString("dev login disabled")},
		},
		{
			name: "Email from allow list in different case logs in and sets cookie",
			req:  &oas.UserDevLoginRequest{Email: "User1@DIMNS.ru"},
			handler: func(t *testing.T) *User {
				t.Helper()

				userSvc := mocks.NewUserServiceMock(t)
				userSvc.EXPECT().
					DevLogin(mock.Anything, "User1@DIMNS.ru").
					Return(domain.User{
						ID:       "user-1",
						Email:    "user1@dimns.ru",
						Username: "alice",
					}, domain.CookieID("cookie-1"), nil)

				cookieSvc := mocks.NewCookieServiceMock(t)
				cookieSvc.EXPECT().
					Create(domain.CookieID("cookie-1")).
					Return(http.Cookie{Name: "session", Value: "cookie-1", MaxAge: 31536000})

				return &User{
					cfg: UserConfig{
						DevLoginEnabled: true,
						DevLoginEmails:  []string{" user1@dimns.ru ", "user2@dimns.ru"},
					},
					userService:   userSvc,
					cookieService: cookieSvc,
					log:           zap.NewNop(),
				}
			},
			want: &oas.UserMeResponseHeaders{
				SetCookie: oas.NewOptString("session=cookie-1; Max-Age=31536000"),
				Response: oas.UserMeResponse{
					ID:       oas.Ulid("user-1"),
					Email:    oas.Email("user1@dimns.ru"),
					Username: oas.Username("alice"),
					IsFake:   false,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := tt.handler(t)
			got, err := h.UserDevLogin(context.Background(), tt.req)
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUser_UserMe(t *testing.T) {
	tests := []struct {
		name    string
		handler func(t *testing.T) *User
		want    oas.UserMeRes
	}{
		{
			name: "Success with fake user and TTL extension",
			handler: func(t *testing.T) *User {
				t.Helper()

				userSvc := mocks.NewUserServiceMock(t)
				userSvc.EXPECT().
					FindByID(mock.Anything, domain.UserID("user-1")).
					Return(&domain.User{
						ID:       "user-1",
						Email:    "fake@localhost.tld",
						Username: "apple1234",
						IsFake:   true,
					}, nil)

				updater := mocks.NewSessionUpdaterMock(t)
				updater.EXPECT().
					UpdateTime(domain.SessionID("sess-1"))

				return &User{
					userService:    userSvc,
					sessionUpdater: updater,
					log:            zap.NewNop(),
				}
			},
			want: &oas.UserMeResponse{
				ID:       oas.Ulid("user-1"),
				Email:    oas.Email("fake@localhost.tld"),
				Username: oas.Username("apple1234"),
				IsFake:   true,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.handler(t).UserMe(userCtx("user-1"))
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUser_AuthEmailDisabled(t *testing.T) {
	forbidden := oas.NewOptString(domain.ErrOperationNotAllowed.Error())

	t.Run("Register", func(t *testing.T) {
		h := &User{
			userService:    mocks.NewUserServiceMock(t),
			captchaService: mocks.NewCaptchaServiceMock(t),
			log:            zap.NewNop(),
		}
		got, err := h.UserRegister(contextWithIP("0.0.0.0"), &oas.UserRegisterRequest{
			Email:    oas.Email("john@example.com"),
			Username: oas.Username("john"),
		})
		assert.NoError(t, err)
		assert.Equal(t, &oas.UserRegisterForbidden{Message: forbidden}, got)
	})

	t.Run("Activate", func(t *testing.T) {
		h := &User{userService: mocks.NewUserServiceMock(t), log: zap.NewNop()}
		got, err := h.UserActivate(context.Background(), &oas.UserActivateRequest{
			UserId: oas.Ulid("user-1"),
			Code:   "123456",
		})
		assert.NoError(t, err)
		assert.Equal(t, &oas.UserActivateForbidden{Message: forbidden}, got)
	})

	t.Run("Login", func(t *testing.T) {
		h := &User{
			userService:    mocks.NewUserServiceMock(t),
			captchaService: mocks.NewCaptchaServiceMock(t),
			log:            zap.NewNop(),
		}
		got, err := h.UserLogin(context.Background(), &oas.UserLoginRequest{Email: oas.Email("john@example.com")})
		assert.NoError(t, err)
		assert.Equal(t, &oas.UserLoginForbidden{Message: forbidden}, got)
	})

	t.Run("LoginVerify", func(t *testing.T) {
		h := &User{userService: mocks.NewUserServiceMock(t), log: zap.NewNop()}
		got, err := h.UserLoginVerify(context.Background(), &oas.UserLoginVerifyRequest{
			Email: oas.Email("john@example.com"),
			Code:  "123456",
		})
		assert.NoError(t, err)
		assert.Equal(t, &oas.UserLoginVerifyForbidden{Message: forbidden}, got)
	})
}

func TestUser_FakeAutoAccounts(t *testing.T) {
	forbidden := oas.NewOptString(domain.ErrOperationNotAllowed.Error())

	tests := []struct {
		name string
		call func(h *User) (any, error)
		want any
	}{
		{
			name: "Register",
			call: func(h *User) (any, error) {
				return h.UserRegister(context.Background(), &oas.UserRegisterRequest{
					Email:    oas.Email("john@example.com"),
					Username: oas.Username("john"),
				})
			},
			want: &oas.UserRegisterForbidden{Message: forbidden},
		},
		{
			name: "Activate",
			call: func(h *User) (any, error) {
				return h.UserActivate(context.Background(), &oas.UserActivateRequest{
					UserId: oas.Ulid("user-1"),
					Code:   "123456",
				})
			},
			want: &oas.UserActivateForbidden{Message: forbidden},
		},
		{
			name: "Login",
			call: func(h *User) (any, error) {
				return h.UserLogin(context.Background(), &oas.UserLoginRequest{Email: oas.Email("john@example.com")})
			},
			want: &oas.UserLoginForbidden{Message: forbidden},
		},
		{
			name: "LoginVerify",
			call: func(h *User) (any, error) {
				return h.UserLoginVerify(context.Background(), &oas.UserLoginVerifyRequest{
					Email: oas.Email("john@example.com"),
					Code:  "123456",
				})
			},
			want: &oas.UserLoginVerifyForbidden{Message: forbidden},
		},
		{
			name: "Logout",
			call: func(h *User) (any, error) {
				return h.UserLogout(context.Background())
			},
			want: &oas.UserLogoutForbidden{Message: forbidden},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &User{
				cfg: UserConfig{
					FakeAutoAccountsEnabled: true,
					AuthEmailEnabled:        true,
					CaptchaEnabled:          true,
				},
				log: zap.NewNop(),
			}

			got, err := tt.call(h)
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUser_UserAvatarSet_EmptyFile(t *testing.T) {
	h := &User{log: zap.NewNop()}

	got, err := h.UserAvatarSet(claimsContext(), &oas.UserAvatarSetReq{})

	assert.NoError(t, err)
	assert.Equal(t, &oas.UserAvatarSetBadRequest{}, got)
}
