package handler

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"go.uber.org/zap"

	"klubok/internal/application/service/image"
	"klubok/internal/application/zapctx"
	"klubok/internal/domain"
	"klubok/internal/restapi/oas"
)

// UserConfig конфигурация фич, влияющих на обработчик пользователей.
type UserConfig struct {
	FakeAutoAccountsEnabled     bool
	AuthEmailEnabled            bool
	CaptchaEnabled              bool
	DevLoginEnabled             bool
	DevLoginEmails              []string
	AllowedEmailDomainsEnabled  bool
	AllowedEmailDomainsSuffixes []string
}

type User struct {
	cfg UserConfig

	userService        UserService
	avatarService      AvatarService
	cookieService      CookieService
	sessionService     SessionService
	captchaService     CaptchaService
	sessionUpdater     SessionUpdater
	sessionInvalidator SessionInvalidator

	log *zap.Logger
}

func NewUser(
	cfg UserConfig,
	userService UserService,
	avatarService AvatarService,
	cookieService CookieService,
	sessionService SessionService,
	captchaService CaptchaService,
	sessionUpdater SessionUpdater,
	sessionInvalidator SessionInvalidator,
	log *zap.Logger,
) *User {
	return &User{
		cfg: cfg,

		userService:        userService,
		avatarService:      avatarService,
		cookieService:      cookieService,
		sessionService:     sessionService,
		captchaService:     captchaService,
		sessionUpdater:     sessionUpdater,
		sessionInvalidator: sessionInvalidator,

		log: log.Named("user_handler"),
	}
}

// Register user.
//
// POST /users/register.
func (h *User) UserRegister(ctx context.Context, req *oas.UserRegisterRequest) (oas.UserRegisterRes, error) { //nolint:unparam // It's ok
	if h.cfg.FakeAutoAccountsEnabled {
		h.log.Info("Fake auto accounts enabled")
		return &oas.UserRegisterForbidden{
			Message: oas.NewOptString(domain.ErrOperationNotAllowed.Error()),
		}, nil
	}

	if !h.cfg.AuthEmailEnabled {
		h.log.Info("Email login disabled")
		return &oas.UserRegisterForbidden{
			Message: oas.NewOptString(domain.ErrOperationNotAllowed.Error()),
		}, nil
	}

	if h.cfg.AllowedEmailDomainsEnabled && !domain.EmailDomainAllowed(string(req.GetEmail()), h.cfg.AllowedEmailDomainsSuffixes) {
		return &oas.UserRegisterBadRequest{
			Message: oas.NewOptString(domain.ErrEmailDomainNotAllowed.Error()),
		}, nil
	}

	if domain.IsUsernameDenied(string(req.GetUsername())) {
		return &oas.UserRegisterBadRequest{
			Message: oas.NewOptString(domain.ErrUsernameNotAllowed.Error()),
		}, nil
	}

	ip := domain.IPFromContext(ctx)

	if h.cfg.CaptchaEnabled && !h.captchaService.Check(ctx, req.CaptchaToken, ip) {
		return &oas.UserRegisterBadRequest{
			Message: oas.NewOptString("invalid captcha"),
		}, nil
	}

	input := userRegisterParamsToDomain(req)

	log := zapctx.Grasp(ctx, h.log).With(
		zap.Any("input", input),
	)

	user, err := h.userService.Register(ctx, input, ip)
	if err != nil {
		if errors.Is(err, domain.ErrUserAlreadyExists) {
			log.Warn("User already exists")
			return &oas.UserRegisterConflict{
				Message: oas.NewOptString(domain.ErrUserAlreadyExists.Error()),
			}, nil
		}

		log.Error("Create user",
			zap.Error(err),
		)
		return &oas.UserRegisterInternalServerError{}, nil
	}

	return registerResponseFromDomain(user), nil
}

// Activate user.
//
// POST /users/activate.
func (h *User) UserActivate(ctx context.Context, req *oas.UserActivateRequest) (oas.UserActivateRes, error) { //nolint:unparam // It's ok
	if h.cfg.FakeAutoAccountsEnabled {
		h.log.Info("Fake auto accounts enabled")
		return &oas.UserActivateForbidden{
			Message: oas.NewOptString(domain.ErrOperationNotAllowed.Error()),
		}, nil
	}

	if !h.cfg.AuthEmailEnabled {
		h.log.Info("Email login disabled")
		return &oas.UserActivateForbidden{
			Message: oas.NewOptString(domain.ErrOperationNotAllowed.Error()),
		}, nil
	}

	userID := domain.UserID(req.UserId)
	code := req.Code

	log := zapctx.Grasp(ctx, h.log).With(
		zap.String("user_id", userID.String()),
	)

	cookieID, err := h.userService.Activate(ctx, userID, code)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			log.Warn("User not found")
			return &oas.UserActivateNotFound{
				Message: oas.NewOptString(domain.ErrUserNotFound.Error()),
			}, nil
		}

		log.Error("Activate user",
			zap.Error(err),
		)
		return &oas.UserActivateInternalServerError{}, nil
	}

	cookie := h.cookieService.Create(cookieID)

	return &oas.UserActivateNoContent{
		SetCookie: oas.NewOptString(cookie.String()),
	}, nil
}

// Login user.
//
// POST /users/login.
func (h *User) UserLogin(ctx context.Context, req *oas.UserLoginRequest) (oas.UserLoginRes, error) { //nolint:unparam // It's ok
	if h.cfg.FakeAutoAccountsEnabled {
		h.log.Info("Fake auto accounts enabled")
		return &oas.UserLoginForbidden{
			Message: oas.NewOptString(domain.ErrOperationNotAllowed.Error()),
		}, nil
	}

	if !h.cfg.AuthEmailEnabled {
		h.log.Info("Email login disabled")
		return &oas.UserLoginForbidden{
			Message: oas.NewOptString(domain.ErrOperationNotAllowed.Error()),
		}, nil
	}

	ip := domain.IPFromContext(ctx)
	if h.cfg.CaptchaEnabled && !h.captchaService.Check(ctx, req.CaptchaToken, ip) {
		return &oas.UserLoginBadRequest{
			Message: oas.NewOptString("invalid captcha"),
		}, nil
	}

	email := string(req.Email)

	log := zapctx.Grasp(ctx, h.log).With(
		zap.String("email", email),
	)

	if err := h.userService.Login(ctx, email); err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			log.Warn("User not found")
			return &oas.UserLoginNotFound{
				Message: oas.NewOptString(domain.ErrUserNotFound.Error()),
			}, nil
		}
		if domain.IsTooManyRequestsError(err) {
			log.Warn("Too many requests",
				zap.Error(err),
			)
			return &oas.UserLoginTooManyRequests{
				Message: oas.NewOptString(err.Error()),
			}, nil
		}
		if domain.IsFailedPreconditionError(err) {
			log.Warn("Failed precondition",
				zap.Error(err),
			)
			return &oas.UserLoginBadRequest{
				Message: oas.NewOptString(err.Error()),
			}, nil
		}

		log.Error("Login user",
			zap.Error(err),
		)
		return &oas.UserLoginInternalServerError{}, nil
	}

	return &oas.UserLoginNoContent{}, nil
}

// Login verify user.
//
// POST /users/login/verify.
func (h *User) UserLoginVerify(ctx context.Context, req *oas.UserLoginVerifyRequest) (oas.UserLoginVerifyRes, error) { //nolint:unparam // It's ok
	if h.cfg.FakeAutoAccountsEnabled {
		h.log.Info("Fake auto accounts enabled")
		return &oas.UserLoginVerifyForbidden{
			Message: oas.NewOptString(domain.ErrOperationNotAllowed.Error()),
		}, nil
	}

	if !h.cfg.AuthEmailEnabled {
		h.log.Info("Email login disabled")
		return &oas.UserLoginVerifyForbidden{
			Message: oas.NewOptString(domain.ErrOperationNotAllowed.Error()),
		}, nil
	}

	email := string(req.Email)
	code := req.Code

	log := zapctx.Grasp(ctx, h.log).With(
		zap.String("email", email),
	)

	cookieID, err := h.userService.LoginVerify(ctx, email, code)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			log.Warn("User not found")
			return &oas.UserLoginVerifyNotFound{
				Message: oas.NewOptString(domain.ErrUserNotFound.Error()),
			}, nil
		}

		if errors.Is(err, domain.ErrAuthCodeNotFound) {
			log.Warn("Auth code not found")
			return &oas.UserLoginVerifyBadRequest{
				Message: oas.NewOptString(domain.ErrAuthCodeNotFound.Error()),
			}, nil
		}

		log.Error("Login verify user",
			zap.Error(err),
		)
		return &oas.UserLoginVerifyInternalServerError{}, nil
	}

	cookie := h.cookieService.Create(cookieID)

	return &oas.UserLoginVerifyNoContent{
		SetCookie: oas.NewOptString(cookie.String()),
	}, nil
}

// Create fake user.
//
// Коллизия email или никнейма на обеих попытках – редкий случай, подходящего ответа в oas нет.
//
// POST /users/fake.
//
//errcover:allow ErrUserAlreadyExists допустимо уходит в 500.
func (h *User) UserFake(ctx context.Context) (oas.UserFakeRes, error) { //nolint:unparam // It's ok
	log := zapctx.Grasp(ctx, h.log)

	if !h.cfg.FakeAutoAccountsEnabled {
		log.Info("Fake auto accounts disabled")
		return &oas.UserFakeNotFound{
			Message: oas.NewOptString("fake auto accounts disabled"),
		}, nil
	}

	ip := domain.IPFromContext(ctx)

	user, cookieID, err := h.userService.CreateFake(ctx, ip)
	if err != nil {
		log.Error("Create fake user",
			zap.Error(err),
		)
		return &oas.UserFakeInternalServerError{}, nil
	}

	cookie := h.cookieService.Create(cookieID)

	return &oas.UserMeResponseHeaders{
		SetCookie: oas.NewOptString(cookie.String()),
		Response:  *meResponseFromDomain(user),
	}, nil
}

// Dev login without email code.
//
// POST /users/dev-login.
func (h *User) UserDevLogin(ctx context.Context, req *oas.UserDevLoginRequest) (oas.UserDevLoginRes, error) { //nolint:unparam // It's ok
	log := zapctx.Grasp(ctx, h.log)

	if !h.cfg.DevLoginEnabled {
		log.Info("Dev login disabled")
		return &oas.UserDevLoginNotFound{
			Message: oas.NewOptString("dev login disabled"),
		}, nil
	}

	email := string(req.Email)

	if !h.isDevLoginAllowed(email) {
		log.Info("Dev login email is not allowed", zap.String("email", email))
		return &oas.UserDevLoginNotFound{
			Message: oas.NewOptString("dev login disabled"),
		}, nil
	}

	user, cookieID, err := h.userService.DevLogin(ctx, email)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			log.Warn("User not found")
			return &oas.UserDevLoginNotFound{
				Message: oas.NewOptString(domain.ErrUserNotFound.Error()),
			}, nil
		}

		if domain.IsFailedPreconditionError(err) {
			log.Warn("Failed precondition",
				zap.Error(err),
			)
			return &oas.UserDevLoginBadRequest{
				Message: oas.NewOptString(err.Error()),
			}, nil
		}

		log.Error("Dev login user",
			zap.Error(err),
		)
		return &oas.UserDevLoginInternalServerError{}, nil
	}

	cookie := h.cookieService.Create(cookieID)

	return &oas.UserMeResponseHeaders{
		SetCookie: oas.NewOptString(cookie.String()),
		Response:  *meResponseFromDomain(user),
	}, nil
}

// Get current user.
//
// GET /users/me.
func (h *User) UserMe(ctx context.Context) (oas.UserMeRes, error) { //nolint:unparam // It's ok
	claims, err := domain.ClaimsFromContext(ctx)
	if err != nil {
		zapctx.Grasp(ctx, h.log).Error("Get claims from context",
			zap.Error(err),
		)
		return &oas.UserMeUnauthorized{}, nil
	}

	log := zapctx.Grasp(ctx, h.log).With(
		zap.String("user_id", claims.UserID.String()),
	)

	user, err := h.userService.FindByID(ctx, claims.UserID)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			log.Warn("User not found")
			return &oas.UserMeUnauthorized{}, nil
		}

		log.Error("Find user by id",
			zap.Error(err),
		)
		return &oas.UserMeInternalServerError{}, nil
	}

	if user.ActivateCode != nil {
		log.Warn("User not activated")
		return &oas.UserMeForbidden{}, nil
	}

	if h.sessionUpdater != nil {
		h.sessionUpdater.UpdateTime(claims.SessionID)
	}

	return meResponseFromDomain(*user), nil
}

// Set current user avatar.
//
// POST /users/me/avatar.
func (h *User) UserAvatarSet(ctx context.Context, req *oas.UserAvatarSetReq) (oas.UserAvatarSetRes, error) { //nolint:unparam // It's ok
	claims, err := domain.ClaimsFromContext(ctx)
	if err != nil {
		zapctx.Grasp(ctx, h.log).Error("Get claims from context",
			zap.Error(err),
		)
		return &oas.UserAvatarSetUnauthorized{}, nil
	}

	log := zapctx.Grasp(ctx, h.log).With(
		zap.String("user_id", claims.UserID.String()),
	)

	if req.File.File == nil {
		log.Warn("Avatar file is empty")

		return &oas.UserAvatarSetBadRequest{}, nil
	}

	if err := h.avatarService.Set(ctx, claims.UserID, req.File.File); err != nil {
		switch {
		case errors.Is(err, image.ErrFileTooLarge):
			log.Warn("Avatar file too large", zap.Error(err))

			return &oas.UserAvatarSetRequestEntityTooLarge{}, nil
		case errors.Is(err, image.ErrInvalidImage):
			log.Warn("Invalid avatar image", zap.Error(err))

			return &oas.UserAvatarSetBadRequest{}, nil
		default:
			log.Error("Set avatar", zap.Error(err))

			return &oas.UserAvatarSetInternalServerError{}, nil
		}
	}

	return &oas.UserAvatarSetNoContent{}, nil
}

// Delete current user avatar.
//
// DELETE /users/me/avatar.
func (h *User) UserAvatarDelete(ctx context.Context) (oas.UserAvatarDeleteRes, error) { //nolint:unparam // It's ok
	claims, err := domain.ClaimsFromContext(ctx)
	if err != nil {
		zapctx.Grasp(ctx, h.log).Error("Get claims from context",
			zap.Error(err),
		)
		return &oas.UserAvatarDeleteUnauthorized{}, nil
	}

	log := zapctx.Grasp(ctx, h.log).With(
		zap.String("user_id", claims.UserID.String()),
	)

	if err := h.avatarService.Delete(ctx, claims.UserID); err != nil {
		log.Error("Delete avatar", zap.Error(err))

		return &oas.UserAvatarDeleteInternalServerError{}, nil
	}

	return &oas.UserAvatarDeleteNoContent{}, nil
}

// Get user avatar.
//
// GET /users/{userId}/avatar.
func (h *User) UserAvatarGet(ctx context.Context, params oas.UserAvatarGetParams) (oas.UserAvatarGetRes, error) { //nolint:unparam // It's ok
	userID := domain.UserID(params.UserId)

	log := zapctx.Grasp(ctx, h.log).With(
		zap.String("user_id", userID.String()),
	)

	avatar, err := h.avatarService.Get(ctx, userID)
	if err != nil {
		if errors.Is(err, domain.ErrAvatarNotFound) {
			log.Warn("Avatar not found")

			return &oas.UserAvatarGetNotFound{}, nil
		}

		log.Error("Get avatar", zap.Error(err))

		return &oas.UserAvatarGetInternalServerError{}, nil
	}

	return &oas.UserAvatarGetOKHeaders{
		CacheControl: oas.NewOptString("private, max-age=60"),
		Response:     oas.UserAvatarGetOK{Data: bytes.NewReader(avatar)},
	}, nil
}

// Logout current user.
//
// DELETE /users/logout.
func (h *User) UserLogout(ctx context.Context) (oas.UserLogoutRes, error) { //nolint:unparam // It's ok
	if h.cfg.FakeAutoAccountsEnabled {
		h.log.Info("Fake auto accounts enabled")
		return &oas.UserLogoutForbidden{
			Message: oas.NewOptString(domain.ErrOperationNotAllowed.Error()),
		}, nil
	}

	claims, err := domain.ClaimsFromContext(ctx)
	if err != nil {
		zapctx.Grasp(ctx, h.log).Error("Get claims from context",
			zap.Error(err),
		)
		return &oas.UserLogoutUnauthorized{}, nil
	}

	log := zapctx.Grasp(ctx, h.log).With(
		zap.String("user_id", claims.UserID.String()),
	)

	// Кэш сессий ключуется по cid, а в claims есть только id сессии.
	session, err := h.sessionService.FindByID(ctx, claims.SessionID)
	if err != nil {
		log.Warn("Find session for logout",
			zap.String("session_id", claims.SessionID.String()),
			zap.Error(err),
		)
	}

	if err := h.sessionService.DeleteByID(ctx, claims.SessionID); err != nil {
		log.Error("Logout user",
			zap.String("session_id", claims.SessionID.String()),
			zap.Error(err),
		)
	}

	if err == nil {
		h.sessionInvalidator.Invalidate(ctx, session.CookieID)
	}

	cookie := h.cookieService.Clear()

	return &oas.UserLogoutNoContent{
		SetCookie: oas.NewOptString(cookie.String()),
	}, nil
}

// isDevLoginAllowed проверяет, что email разрешён для входа без кода.
func (h *User) isDevLoginAllowed(email string) bool {
	for _, allowed := range h.cfg.DevLoginEmails {
		if strings.EqualFold(strings.TrimSpace(allowed), email) {
			return true
		}
	}

	return false
}
