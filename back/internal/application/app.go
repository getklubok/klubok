package application

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/microcosm-cc/bluemonday"
	"github.com/ogen-go/ogen/middleware"
	"github.com/ogen-go/ogen/ogenerrors"
	"github.com/redis/go-redis/v9"
	"github.com/wneessen/go-mail"
	"go.uber.org/zap"

	"klubok/internal/application/fanout"
	"klubok/internal/application/metrics"
	"klubok/internal/application/service/cookie"
	"klubok/internal/application/service/diagram"
	"klubok/internal/application/service/embed"
	"klubok/internal/application/service/image"
	"klubok/internal/application/service/mailer"
	"klubok/internal/application/service/permission"
	"klubok/internal/application/service/session"
	"klubok/internal/application/service/user"
	"klubok/internal/application/tracer"
	"klubok/internal/application/websocket"
	"klubok/internal/application/zapctx"
	"klubok/internal/db"
	"klubok/internal/db/sqlc"
	"klubok/internal/domain"
	mcpapi "klubok/internal/mcp"
	"klubok/internal/provider/sso"
	"klubok/internal/provider/storage"
	"klubok/internal/provider/yandex"
	"klubok/internal/restapi/handler"
	"klubok/internal/restapi/oas"
)

func Run() error {
	ctx := context.Background()

	cfg, err := LoadConfiguration()
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}

	env := domain.EnvironmentFromString(cfg.Environment)
	log, err := NewLogger(cfg.Log.Level, env)
	if err != nil {
		return fmt.Errorf("new logger: %w", err)
	}

	dbpool, err := NewDB(ctx, ConfigDB{
		Host:     cfg.Postgres.DSN.Host,
		Port:     cfg.Postgres.DSN.Port,
		User:     cfg.Postgres.DSN.User,
		Password: cfg.Postgres.DSN.Password,
		Database: cfg.Postgres.DSN.Database,

		MaxOpenConns:    cfg.Postgres.PoolConfig.MaxOpenConns,
		MaxIdleConns:    cfg.Postgres.PoolConfig.MaxIdleConns,
		ConnMaxLifetime: cfg.Postgres.PoolConfig.ConnMaxLifetime,
	})
	if err != nil {
		return fmt.Errorf("new db: %w", err)
	}
	defer dbpool.Close()

	stack, err := buildApp(ctx, cfg, log, dbpool)
	if err != nil {
		return err
	}
	defer stack.stop()

	go startWebSocket(stack)

	addr := fmt.Sprintf(":%d", cfg.HTTP.Port)

	s := &http.Server{
		Addr:              addr,
		Handler:           stack.mux,
		ReadTimeout:       cfg.HTTP.ReadTimeout,
		ReadHeaderTimeout: cfg.HTTP.ReadHeaderTimeout,
		WriteTimeout:      cfg.HTTP.WriteTimeout,
		IdleTimeout:       cfg.HTTP.IdleTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("HTTP server listen", zap.String("addr", addr))
		if err := s.ListenAndServe(); isListenError(err) {
			errCh <- fmt.Errorf("listen: %w", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		return err
	case <-quit:
		log.Info("Shutting down HTTP server...")
	}

	shutdownHTTPServer(s, cfg.HTTP.WriteTimeout, log)

	log.Info("HTTP server stopped")

	return nil
}

func startWebSocket(stack *appStack) {
	if err := stack.wsStart(); err != nil {
		panic(fmt.Errorf("start websocket: %w", err))
	}
}

func isListenError(err error) bool {
	return err != nil && !errors.Is(err, http.ErrServerClosed)
}

func shutdownHTTPServer(s *http.Server, timeout time.Duration, log *zap.Logger) {
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), timeout)
	defer shutdownCancel()

	if err := s.Shutdown(shutdownCtx); err != nil {
		log.Error("HTTP server shutdown failed", zap.Error(err))
	}
}

// appStack — собранный стек приложения: HTTP-mux, запуск WS-сервера и функция
// остановки фоновых сервисов. Собирается buildApp; используется Run() и
// интеграционными E2E-тестами.
type appStack struct {
	mux http.Handler

	// wsStart запускает отдельный WebSocket-сервер: в Run — в горутине,
	// в E2E-тестах — синхронно из TestMain (порт берётся из WEBSOCKET_PORT).
	wsStart func() error

	// stop гасит фоновые сервисы в порядке, обратном их созданию.
	stop func()
}

// buildApp собирает всё, что не зависит от сетевого транспорта: хранилище,
// доменные сервисы, обработчики, ogen-сервер и mux. Порядок остановки в stop
// обратен порядку создания сервисов — как раньше делали defer в Run.
func buildApp( //nolint:gocognit,gocyclo,cyclop,maintidx // Сборка всего стека приложения
	ctx context.Context,
	cfg *Configuration,
	log *zap.Logger,
	dbpool *pgxpool.Pool,
) (*appStack, error) {
	var stack *appStack

	// Порядок совпадает с прежним порядком defer в Run: добавляем в момент
	// создания сервиса, выполняем в обратном направлении.
	var stops []func()

	defer func() {
		if stack != nil {
			return
		}

		// Ошибка сборки — гасим уже запущенные сервисы.
		for i := len(stops) - 1; i >= 0; i-- {
			stops[i]()
		}
	}()

	queries := sqlc.New(dbpool)
	dbUseCase := db.NewUseCase(dbpool, queries)

	// Контекстный логгер для доменных сервисов: достаёт request_id и другие
	// поля из ctx запроса, чтобы логи сервиса связывались с запросом.
	ctxLog := zapctx.NewLogger(log)

	imageStorage, err := storage.New(ctx, storage.Config{
		Provider: cfg.Storage.Provider,
		Local: storage.Local{
			Path: cfg.Storage.Local.Path,
		},
		S3: storage.S3{
			Endpoint:       cfg.Storage.S3.Endpoint,
			Region:         cfg.Storage.S3.Region,
			Bucket:         cfg.Storage.S3.Bucket,
			AccessKey:      cfg.Storage.S3.AccessKey,
			SecretKey:      cfg.Storage.S3.SecretKey,
			ForcePathStyle: cfg.Storage.S3.ForcePathStyle,
			Prefix:         cfg.Storage.S3.Prefix,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("new storage: %w", err)
	}

	// Advisory-лок файлов нужен только при нескольких репликах (см. WSFanout).
	var advisoryPool *pgxpool.Pool
	if cfg.Feature.WSFanout.Enabled {
		advisoryPool = dbpool
	}

	imageService := image.NewService(queries, imageStorage, advisoryPool, image.Config{
		MaxFileSizeBytes:    cfg.Images.MaxFileSizeBytes,
		MaxPixels:           cfg.Images.MaxPixels,
		PreviewMaxSidePx:    cfg.Images.PreviewMaxSidePx,
		FullscreenMaxSidePx: cfg.Images.FullscreenMaxSidePx,
	}, ctxLog)
	imageService.Start(ctx)
	stops = append(stops, imageService.Stop)

	avatarService := image.NewAvatarService(queries, image.AvatarConfig{
		MaxFileSizeBytes: cfg.Images.MaxFileSizeBytes,
		MaxPixels:        cfg.Images.MaxPixels,
	})

	var emailCh chan mailer.EmailTask
	if cfg.Feature.Auth.Email.Enabled {
		emailClient, err := mail.NewClient(
			cfg.Mailer.Host,
			mail.WithPort(cfg.Mailer.Port),
			mail.WithSSL(),
			mail.WithTLSPortPolicy(mail.TLSMandatory),
			mail.WithSMTPAuth(mail.SMTPAuthPlain),
			mail.WithUsername(cfg.Mailer.Username),
			mail.WithPassword(cfg.Mailer.Password),
		)
		if err != nil {
			return nil, fmt.Errorf("new mail client: %w", err)
		}

		emailService := mailer.New(cfg.Mailer.From, emailClient, map[string]any{
			"sysAppURL": cfg.AppBaseURL,
		})

		emailCh = make(chan mailer.EmailTask, cfg.Mailer.ChannelBufferSize)
		emailWorker := mailer.NewWorker(emailService, emailCh, cfg.Mailer.SendInterval, log)
		emailWorker.Start(ctx)
		stops = append(stops, emailWorker.Stop)
	}

	tracerMiddleware, tracerCleanup, err := initTracer(ctx, cfg, log)
	if err != nil {
		return nil, fmt.Errorf("init tracer: %w", err)
	}
	if tracerCleanup != nil {
		stops = append(stops, tracerCleanup)
	}

	cookieService := cookie.NewService(domain.CookieConfig{
		Name:        cfg.HTTP.Cookie.Name,
		ExpiresDays: cfg.HTTP.Cookie.ExpiresDays,
		Domain:      cfg.HTTP.Cookie.Domain,
		Secure:      cfg.HTTP.Cookie.Secure,
	})

	sessionService := session.NewService(queries, ctxLog)
	sessionUpdater := session.NewUpdater(ctx, sessionService, cfg.HTTP.Cookie.ExpiresDays, log)
	stops = append(stops, sessionUpdater.Stop)

	securityHandler := handler.NewSecurity(sessionService, sessionUpdater, log)

	ipMasker := domain.IPMasker{
		Enabled:  cfg.Feature.IPMasking.Enabled,
		V4Octets: cfg.Feature.IPMasking.V4Octets,
		V6Octets: cfg.Feature.IPMasking.V6Octets,
	}

	userService := user.NewService(queries, dbUseCase, sessionService, emailCh, ipMasker, ctxLog)
	userCleaner := user.NewCleaner(ctx, userService, log)
	stops = append(stops, userCleaner.Stop)
	permissionService := permission.NewService(queries)
	wsManager := websocket.NewManager(
		cfg.WebSocket.Port,
		cookieService,
		sessionService,
		userService,
		permissionService,
		ipMasker,
		log,
	)
	stops = append(stops, wsManager.Stop)

	// WSFanout: включается только при нескольких репликах.
	// Без фичи поведение одной реплики не меняется.
	var broadcastService diagram.WebSocketManager = wsManager
	if cfg.Feature.WSFanout.Enabled {
		rdb := redis.NewClient(&redis.Options{
			Addr:     cfg.Redis.Addr,
			Password: cfg.Redis.Password,
		})
		stops = append(stops, func() {
			_ = rdb.Close()
		})

		pub, sub := fanout.NewRedisTransport(rdb, fanout.WSChannel)
		fanoutService, fanoutErr := fanout.New(fanout.Config{
			Local:     wsManager,
			Publish:   pub,
			Subscribe: sub,
			Log:       log.Named("ws_fanout"),
		})
		if fanoutErr != nil {
			return nil, fmt.Errorf("new fanout: %w", fanoutErr)
		}

		fanoutService.Start(ctx)
		stops = append(stops, fanoutService.Stop)

		wsManager.SetRemote(fanoutService.RemoteFuncs())
		broadcastService = fanoutService

		// Кэш сессий локальный в каждой реплике: logout в одной реплике сбрасывает
		// сессию в кэшах остальных через pub/sub.
		publishInvalidation, subscribeInvalidations := fanout.NewRedisTransport(rdb, fanout.SessionInvalidateChannel)
		securityHandler.SetInvalidationPublisher(publishInvalidation)

		invalidations, stopInvalidationSub := subscribeInvalidations(ctx)
		stops = append(stops, stopInvalidationSub)

		go securityHandler.ListenInvalidations(invalidations)
	}

	mMetrics := metrics.New(
		log,
		func() int { return len(emailCh) },
		wsManager.ConnectionCount,
		wsManager.UniqueUsersCount,
	)
	metricsServer := metrics.NewServer(
		metrics.ServerConfig{
			Metrics: mMetrics,
			DB: metrics.ServerConfigDB{
				Pool: dbpool,
				Name: cfg.Postgres.DSN.Database,
			},
			HTTP: metrics.ServerConfigHTTP{
				Port: cfg.Metrics.Port,

				ReadTimeout:       cfg.Metrics.ReadTimeout,
				ReadHeaderTimeout: cfg.Metrics.ReadHeaderTimeout,
				WriteTimeout:      cfg.Metrics.WriteTimeout,
				IdleTimeout:       cfg.Metrics.IdleTimeout,
			},
		},
		log,
	)
	stops = append(stops, metricsServer.Stop)

	sanitizer := bluemonday.UGCPolicy()

	environment := domain.EnvironmentFromString(cfg.Environment)
	// ВАЖНО: вход без кода разрешён только в локальном окружении
	devLoginEnabled := environment == domain.EnvironmentLocal && cfg.Feature.DevLogin.Enabled

	indexHandler := handler.NewIndex()
	healthHandler := handler.NewHealth(dbpool)
	featuresHandler := handler.NewFeatures(
		cfg.Feature.Captcha.Enabled,
		cfg.Feature.Captcha.Yandex.SiteKey,
		cfg.Feature.Auth.Email.Enabled,
		cfg.Feature.Auth.SSO.Enabled,
		devLoginEnabled,
	)

	diagramService := diagram.NewService(queries, dbUseCase, broadcastService, imageService, diagram.Config{
		MaxImageShapes: cfg.Diagram.MaxImageShapes,
	}, ctxLog)
	diagramHandler := handler.NewDiagram(diagramService, permissionService, wsManager, sanitizer, log)

	embedService := embed.NewService(queries, ctxLog)
	embedHandler := handler.NewEmbed(embedService, permissionService, log)
	embedPublicHandler := handler.NewEmbedPublic(diagramService, embedService, log)
	imageHandler := handler.NewImage(imageService, permissionService, embedService, log)

	shapeHandler := handler.NewShape(diagramService, permissionService, sanitizer, log)
	connectionHandler := handler.NewConnection(diagramService, permissionService, log)
	collaboratorHandler := handler.NewCollaborator(diagramService, userService, permissionService, log)
	commentHandler := handler.NewComment(diagramService, permissionService, sanitizer, log)

	captchaService := yandex.NewCaptchaService(cfg.Feature.Captcha.Yandex.ServerKey, log)
	userHandler := handler.NewUser(
		handler.UserConfig{
			FakeAutoAccountsEnabled:     cfg.Feature.FakeAutoAccounts.Enabled,
			AuthEmailEnabled:            cfg.Feature.Auth.Email.Enabled,
			CaptchaEnabled:              cfg.Feature.Captcha.Enabled,
			DevLoginEnabled:             devLoginEnabled,
			DevLoginEmails:              cfg.Feature.DevLogin.Emails,
			AllowedEmailDomainsEnabled:  cfg.Feature.AllowedEmailDomains.Enabled,
			AllowedEmailDomainsSuffixes: cfg.Feature.AllowedEmailDomains.AllowedSuffixes,
		},
		userService,
		avatarService,
		cookieService,
		sessionService,
		captchaService,
		sessionUpdater,
		securityHandler,
		log,
	)

	var ssoProvider handler.SSOProvider
	if cfg.Feature.Auth.SSO.Enabled {
		oidcProvider, err := sso.NewOIDCProvider(ctx, sso.Config{
			IssuerURL:    cfg.Feature.Auth.SSO.IssuerURL,
			ClientID:     cfg.Feature.Auth.SSO.ClientID,
			ClientSecret: cfg.Feature.Auth.SSO.ClientSecret,
			RedirectURL:  cfg.Feature.Auth.SSO.RedirectURL,
		})
		if err != nil {
			return nil, fmt.Errorf("init sso provider: %w", err)
		}
		ssoProvider = oidcProvider
	}
	ssoHandler := handler.NewSSO(
		handler.SSOConfig{
			Enabled:              cfg.Feature.Auth.SSO.Enabled,
			Issuer:               cfg.Feature.Auth.SSO.IssuerURL,
			CookieSecure:         cfg.HTTP.Cookie.Secure,
			PostLoginRedirectURL: cfg.AppBaseURL,
		},
		ssoProvider,
		userService,
		cookieService,
		log,
	)

	apiHandler := handler.NewHandler(
		indexHandler,
		healthHandler,
		featuresHandler,
		diagramHandler,
		shapeHandler,
		connectionHandler,
		collaboratorHandler,
		commentHandler,
		userHandler,
		ssoHandler,
		embedHandler,
		embedPublicHandler,
		imageHandler,
	)

	middlewareManager := NewMiddlewareManager(cfg, metrics.Middleware(mMetrics), tracerMiddleware)
	srv, err := newOASServer(apiHandler, securityHandler, middlewareManager)
	if err != nil {
		return nil, fmt.Errorf("create server: %w", err)
	}

	var mcpHandler http.Handler
	if cfg.Feature.MCP.Enabled {
		mcpTools := mcpapi.NewTools(mcpapi.Deps{
			Diagrams:    diagramService,
			Permissions: permissionService,
			Sanitizer:   sanitizer,
			Logger:      log,
		})
		mcpHandler = mcpapi.NewHandler(securityHandler.AuthenticateCookie, mcpapi.Config{
			CookieName:      cfg.HTTP.Cookie.Name,
			MaxBodyBytes:    cfg.Feature.MCP.MaxBodyBytes,
			Logger:          log,
			ConfigureServer: mcpTools.Register,
		})
	}

	mux := newMux(srv, mcpHandler, muxMiddlewares{
		api:   middlewareManager.SetupAPIMiddlewares,
		embed: middlewareManager.SetupEmbedMiddlewares,
		mcp:   middlewareManager.SetupMCPMiddlewares,
		web:   middlewareManager.SetupWebMiddlewares,
	}, imageStaticDir, imagePrivacyPath)

	stack = &appStack{
		mux: mux,
		wsStart: func() error {
			return wsManager.Start()
		},
		stop: func() {
			for i := len(stops) - 1; i >= 0; i-- {
				stops[i]()
			}
		},
	}

	return stack, nil
}

// initTracer initializes the OpenTelemetry tracer if enabled.
// Returns nil middleware and nil cleanup if tracer is disabled.
func initTracer(ctx context.Context, cfg *Configuration, log *zap.Logger) (func(http.Handler) http.Handler, func(), error) {
	if !cfg.Tracer.Enabled {
		return nil, nil, nil
	}

	tp, err := tracer.New(ctx, tracer.Config{
		ServiceName:   "klubok",
		Endpoint:      cfg.Tracer.Endpoint,
		Insecure:      cfg.Tracer.Insecure,
		SamplerRatio:  cfg.Tracer.SamplerRatio,
		ExportTimeout: cfg.Tracer.ExportTimeout,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("init tracer: %w", err)
	}

	cleanup := func() { //nolint:contextcheck // cleanup creates its own timeout context for shutdown
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), cfg.HTTP.WriteTimeout)
		defer shutdownCancel()

		if err := tp.Shutdown(shutdownCtx); err != nil {
			log.Error("tracer shutdown failed", zap.Error(err))
		}
	}

	ipMasker := domain.IPMasker{
		Enabled:  cfg.Feature.IPMasking.Enabled,
		V4Octets: cfg.Feature.IPMasking.V4Octets,
		V6Octets: cfg.Feature.IPMasking.V6Octets,
	}

	return tracer.Middleware("klubok/http", ipMasker, healthLivePath, healthReadyPath), cleanup, nil
}

// newOASServer creates and configures the ogen HTTP server.
func newOASServer(
	apiHandler *handler.Handler,
	securityHandler *handler.Security,
	middlewareManager *MiddlewareManager,
) (*oas.Server, error) {
	notFoundHandler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message": "page not found"}`))
	}
	methodNotAllowedHandler := func(w http.ResponseWriter, r *http.Request, allowed string) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Allow", allowed)
		w.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = fmt.Fprintf(w, `{"message": "use one of the following methods: %s"}`, allowed)
	}
	errorHandler := func(ctx context.Context, w http.ResponseWriter, r *http.Request, err error) {
		code := ogenerrors.ErrorCode(err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = fmt.Fprintf(w, `{"message": "%v"}`, err)
	}

	srv, err := oas.NewServer(
		apiHandler,
		securityHandler,
		oas.WithNotFound(notFoundHandler),
		oas.WithMethodNotAllowed(methodNotAllowedHandler),
		oas.WithErrorHandler(errorHandler),
		oas.WithMiddleware(
			tracer.OgenMiddleware(),
			httpToOgenMiddleware(middlewareManager.SetupMiddlewares),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("create server: %w", err)
	}

	return srv, nil
}

// httpToOgenMiddleware adapts a standard net/http middleware (func(http.Handler) http.Handler)
// into an ogen middleware.Middleware.
func httpToOgenMiddleware(httpMiddleware func(http.Handler) http.Handler) middleware.Middleware {
	return func(req middleware.Request, next middleware.Next) (middleware.Response, error) {
		var resp middleware.Response

		inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			req.Raw = r
			var err error
			resp, err = next(req)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
		})

		wrapped := httpMiddleware(inner)
		wrapped.ServeHTTP(httptest.NewRecorder(), req.Raw)

		return resp, nil
	}
}
