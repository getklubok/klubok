// Package mcp реализует MCP-endpoint поверх stateless Streamable HTTP.
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/zap"

	"klubok/internal/application/zapctx"
	"klubok/internal/domain"
)

const (
	serverName     = "klubok"
	serverVersion  = "1.0.0"
	requestTimeout = 60 * time.Second

	mediaTypeJSON = "application/json"

	errMsgParseError     = "parse error"
	errMsgInvalidRequest = "invalid request"
	errMsgMissingParams  = `invalid request: missing required "params"`
)

// AuthenticateFunc проверяет сессионную cookie и возвращает Claims пользователя.
type AuthenticateFunc func(ctx context.Context, rawCookie string) (domain.Claims, error)

// Config настраивает MCP-обработчик.
type Config struct {
	// CookieName — имя сессионной cookie (COOKIE_NAME).
	CookieName string

	// MaxBodyBytes — максимальный размер тела запроса; <= 0 означает лимит SDK по умолчанию.
	MaxBodyBytes int64

	// Logger — логгер обработчика. nil заменяется на no-op логгер.
	Logger *zap.Logger

	// ConfigureServer позволяет зарегистрировать инструменты и middleware SDK до начала обработки запросов.
	ConfigureServer func(*sdkmcp.Server)
}

// Handler — stateless Streamable HTTP MCP-обработчик с аутентификацией по cookie.
type Handler struct {
	auth AuthenticateFunc

	cookieName   string
	maxBodyBytes int64
	log          *zap.Logger

	methods    map[string]methodSpec
	streamable http.Handler
}

// NewHandler создаёт stateless MCP-обработчик с аутентификацией по cookie.
func NewHandler(auth AuthenticateFunc, cfg Config) *Handler {
	logger := cfg.Logger
	if logger == nil {
		logger = zap.NewNop()
	}

	server := sdkmcp.NewServer(
		&sdkmcp.Implementation{
			Name:    serverName,
			Version: serverVersion,
		},
		&sdkmcp.ServerOptions{
			Capabilities: &sdkmcp.ServerCapabilities{
				Tools: &sdkmcp.ToolCapabilities{},
			},
		},
	)

	if cfg.ConfigureServer != nil {
		cfg.ConfigureServer(server)
	}

	streamableOpts := &sdkmcp.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
		// Приложение работает за reverse proxy, который проксирует запрос на
		// 127.0.0.1, сохраняя публичный Host. Проверка localhost-заголовка
		// SDK в такой схеме отклоняла бы все запросы.
		DisableLocalhostProtection: true,
	}
	if cfg.MaxBodyBytes > 0 {
		streamableOpts.MaxRequestBodyBytes = cfg.MaxBodyBytes
	}

	streamable := sdkmcp.NewStreamableHTTPHandler(
		func(*http.Request) *sdkmcp.Server { return server },
		streamableOpts,
	)

	return &Handler{
		auth:         auth,
		cookieName:   cfg.CookieName,
		maxBodyBytes: cfg.MaxBodyBytes,
		log:          logger.Named("mcp_handler"),
		methods:      newMethodSpecs(),
		streamable:   streamable,
	}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.authenticate(w, r)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(claims.Context(r.Context()), requestTimeout)
	defer cancel()

	// Продлеваем write deadline: HTTP-сервер приложения ограничивает запись
	// WriteTimeout (~30s), а batch/import через MCP может выполняться дольше.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(requestTimeout))

	r = r.WithContext(ctx)

	if h.interceptProtocolErrors(w, r) {
		return
	}

	h.streamable.ServeHTTP(w, r)
}

func (h *Handler) authenticate(w http.ResponseWriter, r *http.Request) (domain.Claims, bool) {
	cookie, err := r.Cookie(h.cookieName)
	if err != nil {
		zapctx.Grasp(r.Context(), h.log).Warn("MCP session cookie missing")
		http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)

		return domain.Claims{}, false
	}

	claims, err := h.auth(r.Context(), cookie.Value)
	if err != nil {
		if errors.Is(err, domain.ErrSessionNotFound) {
			zapctx.Grasp(r.Context(), h.log).Warn("MCP session not found")
			http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)

			return domain.Claims{}, false
		}

		zapctx.Grasp(r.Context(), h.log).Error("MCP authenticate session", zap.Error(err))
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)

		return domain.Claims{}, false
	}

	return claims, true
}

// interceptProtocolErrors валидирует JSON-RPC сообщение до передачи в SDK,
// чтобы некорректный JSON, невалидный запрос и неизвестный метод отвечались
// JSON-RPC ошибкой протокола, а не plain-text ошибкой HTTP-транспорта SDK.
func (h *Handler) interceptProtocolErrors(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}

	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || !strings.EqualFold(mediaType, mediaTypeJSON) {
		return false
	}

	data, intercepted := h.readAndRestoreBody(w, r)
	if intercepted {
		return true
	}

	return h.writeProtocolError(w, data)
}

// readAndRestoreBody читает тело в пределах лимита и возвращает его обратно
// в r.Body, чтобы SDK мог обработать валидный запрос. Второй результат true
// означает, что ответ (413/400) уже записан.
func (h *Handler) readAndRestoreBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	if r.Body == nil {
		return nil, false
	}

	reader := io.Reader(r.Body)
	if h.maxBodyBytes > 0 {
		reader = http.MaxBytesReader(w, r.Body, h.maxBodyBytes)
	}

	data, err := io.ReadAll(reader)
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			http.Error(w, fmt.Sprintf("request body exceeds %d bytes", maxBytesErr.Limit),
				http.StatusRequestEntityTooLarge)

			return nil, true
		}

		http.Error(w, "failed to read body", http.StatusBadRequest)

		return nil, true
	}

	r.Body = io.NopCloser(bytes.NewReader(data))
	r.ContentLength = int64(len(data))

	return data, false
}

func (h *Handler) writeProtocolError(w http.ResponseWriter, data []byte) bool {
	if !json.Valid(data) {
		writeJSONRPCError(w, jsonrpc.ID{}, jsonrpc.CodeParseError, errMsgParseError)

		return true
	}

	msg, err := jsonrpc.DecodeMessage(data)
	if err != nil {
		writeJSONRPCError(w, jsonrpc.ID{}, jsonrpc.CodeInvalidRequest, errMsgInvalidRequest)

		return true
	}

	req, ok := msg.(*jsonrpc.Request)
	if !ok || req.Method == "" {
		writeJSONRPCError(w, jsonrpc.ID{}, jsonrpc.CodeInvalidRequest, errMsgInvalidRequest)

		return true
	}

	spec, ok := h.methods[req.Method]
	if !ok {
		if !req.IsCall() {
			// На уведомление без id сервер не отвечает.
			w.WriteHeader(http.StatusAccepted)

			return true
		}

		writeJSONRPCError(w, req.ID, jsonrpc.CodeMethodNotFound,
			fmt.Sprintf("method not found: %q", req.Method))

		return true
	}

	if (spec.kind == methodNotification) == req.IsCall() {
		writeJSONRPCError(w, req.ID, jsonrpc.CodeInvalidRequest, errMsgInvalidRequest)

		return true
	}

	if spec.paramsRequired && len(req.Params) == 0 {
		writeJSONRPCError(w, req.ID, jsonrpc.CodeInvalidRequest, errMsgMissingParams)

		return true
	}

	return false
}

type methodKind int

const (
	methodCall methodKind = iota
	methodNotification
)

type methodSpec struct {
	kind           methodKind
	paramsRequired bool
}

// newMethodSpecs повторяет список методов серверной стороны SDK, чтобы
// неизвестный метод и нарушения формы запроса возвращались JSON-RPC ошибкой.
func newMethodSpecs() map[string]methodSpec {
	return map[string]methodSpec{
		"completion/complete":              {kind: methodCall, paramsRequired: true},
		"initialize":                       {kind: methodCall, paramsRequired: true},
		"logging/setLevel":                 {kind: methodCall, paramsRequired: true},
		"ping":                             {kind: methodCall},
		"prompts/get":                      {kind: methodCall, paramsRequired: true},
		"prompts/list":                     {kind: methodCall},
		"resources/list":                   {kind: methodCall},
		"resources/read":                   {kind: methodCall, paramsRequired: true},
		"resources/subscribe":              {kind: methodCall, paramsRequired: true},
		"resources/templates/list":         {kind: methodCall},
		"resources/unsubscribe":            {kind: methodCall, paramsRequired: true},
		"server/discover":                  {kind: methodCall},
		"subscriptions/listen":             {kind: methodCall, paramsRequired: true},
		"tools/call":                       {kind: methodCall, paramsRequired: true},
		"tools/list":                       {kind: methodCall},
		"notifications/cancelled":          {kind: methodNotification},
		"notifications/initialized":        {kind: methodNotification},
		"notifications/progress":           {kind: methodNotification, paramsRequired: true},
		"notifications/roots/list_changed": {kind: methodNotification},
	}
}

type jsonRPCErrorResponse struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      any            `json:"id"`
	Error   *jsonrpc.Error `json:"error"`
}

func writeJSONRPCError(w http.ResponseWriter, id jsonrpc.ID, code int64, message string) {
	var idValue any
	if id.IsValid() {
		idValue = id.Raw()
	}

	data, err := json.Marshal(jsonRPCErrorResponse{
		JSONRPC: "2.0",
		ID:      idValue,
		Error: &jsonrpc.Error{
			Code:    code,
			Message: message,
		},
	})
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)

		return
	}

	w.Header().Set("Content-Type", mediaTypeJSON)
	w.WriteHeader(http.StatusBadRequest)
	_, _ = w.Write(data)
}
