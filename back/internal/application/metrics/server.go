package metrics

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/zap"
)

type ServerConfig struct {
	Metrics *Metrics
	DB      ServerConfigDB
	HTTP    ServerConfigHTTP
}

type ServerConfigHTTP struct {
	Port int

	// Listener — готовый слушатель; задан — Port игнорируется.
	Listener net.Listener

	ReadTimeout       time.Duration
	ReadHeaderTimeout time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
}

type ServerConfigDB struct {
	Pool *pgxpool.Pool
	Name string
}

type Server struct {
	httpServer *http.Server

	log *zap.Logger
}

func NewServer(cfg ServerConfig, log *zap.Logger) *Server {
	log = log.Named("metrics_server")

	reg := prometheus.NewRegistry()

	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		newPgxpoolStatsCollector(cfg.DB.Pool, cfg.DB.Name),
		cfg.Metrics.HTTPRequestsTotal,
		cfg.Metrics.HTTPRequestsCurrent,
		cfg.Metrics.HTTPRequestDurationSeconds,
		cfg.Metrics.EmailChannelSize,
		cfg.Metrics.WSConnectionsCurrent,
		cfg.Metrics.WSUniqueUsersCurrent,
	)

	// Локальный mux, а не http.DefaultServeMux: глобальное состояние ломает
	// второй стек в одном процессе (E2E-тесты) и паникует на повторной регистрации.
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{Registry: reg}))

	addr := fmt.Sprintf(":%d", cfg.HTTP.Port)
	serve := (*http.Server).ListenAndServe
	if l := cfg.HTTP.Listener; l != nil {
		addr = l.Addr().String()
		serve = func(s *http.Server) error { return s.Serve(l) }
	}

	httpServer := &http.Server{
		Addr: addr,

		ReadTimeout:       cfg.HTTP.ReadTimeout,
		ReadHeaderTimeout: cfg.HTTP.ReadHeaderTimeout,
		WriteTimeout:      cfg.HTTP.WriteTimeout,
		IdleTimeout:       cfg.HTTP.IdleTimeout,

		Handler: mux,
	}

	go func() {
		log.Info("Metrics started", zap.String("address", "http://"+httpServer.Addr+"/metrics"))
		if err := serve(httpServer); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("Metrics listen", zap.Error(err))
		}
	}()

	return &Server{
		httpServer: httpServer,

		log: log,
	}
}

func (s *Server) Stop() {
	if s.httpServer == nil {
		return
	}

	if err := s.httpServer.Close(); err != nil {
		s.log.Error("Metrics stop", zap.Error(err))
	}
}
