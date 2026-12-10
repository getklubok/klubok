//go:build integration && postgres

package application

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/domain"
	"klubok/internal/integrationtest"
)

// Основной стек приложения с real-зависимостями (Postgres через testcontainers,
// локальное хранилище во временном каталоге) поднимается один раз на пакет.
// Отдельные сценарии (email-аутентификация) поднимают второй стек на том же
// Postgres через startEmailStack. Изоляция тестов — TruncateAll.
var (
	testDB     *integrationtest.Postgres
	testSrv    *httptest.Server
	storageDir string

	// testWSPort — порт WS-сервера: выбирается свободным до LoadConfiguration,
	// WS-тесты подключаются к ws://127.0.0.1:testWSPort/ws.
	testWSPort int
)

func TestMain(m *testing.M) {
	os.Exit(runMain(m))
}

func runMain(m *testing.M) int {
	ctx := context.Background()

	pg, err := integrationtest.StartPostgres(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "integration setup:", err)
		return 1
	}
	testDB = pg
	defer pg.Terminate(ctx)

	storageDir, err = os.MkdirTemp("", "klubok-e2e-storage-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, "storage temp dir:", err)
		return 1
	}
	defer os.RemoveAll(storageDir)

	setTestEnv(pg)

	cfg, err := LoadConfiguration()
	if err != nil {
		fmt.Fprintln(os.Stderr, "configuration:", err)
		return 1
	}

	env := domain.EnvironmentFromString(cfg.Environment)
	log, err := NewLogger(cfg.Log.Level, env)
	if err != nil {
		fmt.Fprintln(os.Stderr, "logger:", err)
		return 1
	}

	stack, err := buildApp(ctx, cfg, log, pg.Pool())
	if err != nil {
		fmt.Fprintln(os.Stderr, "build app:", err)
		return 1
	}
	defer stack.stop()

	srv := httptest.NewServer(stack.mux)
	defer srv.Close()

	testSrv = srv

	// WS-сервер нужен WS-сценариям: он слушает свой порт в течение всего пакета.
	if err := stack.wsStart(); err != nil {
		fmt.Fprintln(os.Stderr, "websocket:", err)
		return 1
	}

	return m.Run()
}

// setTestEnv делает окружение теста герметичным: задаёт все переменные
// конфигурации, влияющие на поведение. Без этого тест наследует .envrc
// разработчика (direnv): например, FEATURE_AUTH_EMAIL_ENABLED=true при
// FEATURE_FAKE_AUTO_ACCOUNTS_ENABLED=false валит валидацию конфига и весь
// пакет — контейнер здесь ни при чём.
func setTestEnv(pg *integrationtest.Postgres) {
	// WS-сервер слушает отдельный порт: берём свободный до LoadConfiguration.
	port, err := freeTCPPort()
	if err != nil {
		fmt.Fprintln(os.Stderr, "free tcp port:", err)
		os.Exit(1)
	}
	testWSPort = port

	envs := map[string]string{
		"ENVIRONMENT":                  "local",
		"LOG_LEVEL":                    "error",
		"APP_BASE_URL":                 "http://localhost",
		"HTTP_PORT":                    "0",
		"HTTP_CORS_ENABLED":            "false",
		"HTTP_CORS_ALLOW_ORIGINS":      "http://localhost:5173",
		"HTTP_CORS_ALLOW_CREDENTIALS":  "false",
		"COOKIE_NAME":                  "KLUBOK_SID",
		"COOKIE_EXPIRES_DAYS":          "365",
		"COOKIE_SECURE":                "false",
		"COOKIE_DOMAIN":                "",
		"WEBSOCKET_PORT":               strconv.Itoa(testWSPort),
		"STORAGE_PROVIDER":             "local",
		"STORAGE_LOCAL_PATH":           storageDir,
		"IMAGE_MAX_FILE_SIZE":          "2097152",
		"IMAGE_MAX_PIXELS":             "12000000",
		"IMAGE_PREVIEW_MAX_SIDE_PX":    "250",
		"IMAGE_FULLSCREEN_MAX_SIDE_PX": "2048",
		// Низкий лимит image-шейпов: сценарий TestIntegration_DiagramImageShapeLimit
		// не должен создавать десятки шейпов ради проверки границы.
		"DIAGRAM_MAX_IMAGE_SHAPES":              "3",
		"METRICS_PORT":                          "0",
		"TRACER_ENABLED":                        "false",
		"FEATURE_FAKE_AUTO_ACCOUNTS_ENABLED":    "true",
		"FEATURE_AUTH_EMAIL_ENABLED":            "false",
		"FEATURE_AUTH_SSO_ENABLED":              "false",
		"FEATURE_CAPTCHA_ENABLED":               "false",
		"FEATURE_DEV_LOGIN_ENABLED":             "false",
		"FEATURE_IP_MASKING_ENABLED":            "false",
		"FEATURE_ALLOWED_EMAIL_DOMAINS_ENABLED": "false",
		"FEATURE_WS_FANOUT_ENABLED":             "false",
		"POSTGRES_HOST":                         pg.Host,
		"POSTGRES_PORT":                         strconv.Itoa(pg.Port),
		"POSTGRES_USER":                         pg.User,
		"POSTGRES_PASSWORD":                     pg.Password,
		"POSTGRES_DB":                           pg.Database,
	}

	for key, value := range envs {
		if err := os.Setenv(key, value); err != nil {
			fmt.Fprintln(os.Stderr, "set env", key, ":", err)
		}
	}
}

// emailStack — второй стек приложения в том же процессе: email-аутентификация
// вместо fake-аккаунтов. Postgres общий с основным стеком, storage свой.
type emailStack struct {
	baseURL    string
	wsPort     int
	storageDir string
}

// startEmailStack поднимает стек с включённым email-входом. Письма реально не
// уходят: mailer-воркер логирует ошибку отправки, а код читается из БД.
func startEmailStack(t *testing.T) emailStack {
	t.Helper()

	dir, err := os.MkdirTemp("", "klubok-e2e-email-storage-*")
	require.NoError(t, err)
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Errorf("remove email storage dir: %v", err)
		}
	})

	wsPort, err := freeTCPPort()
	require.NoError(t, err)

	envs := map[string]string{
		"FEATURE_AUTH_EMAIL_ENABLED":         "true",
		"FEATURE_FAKE_AUTO_ACCOUNTS_ENABLED": "false",
		"MAILER_HOST":                        "127.0.0.1",
		"MAILER_PORT":                        "1",
		"MAILER_USERNAME":                    "test",
		"MAILER_PASSWORD":                    "test",
		"MAILER_FROM":                        "test <test@example.com>",
		"HTTP_PORT":                          "0",
		"METRICS_PORT":                       "0",
		"WEBSOCKET_PORT":                     strconv.Itoa(wsPort),
		"STORAGE_LOCAL_PATH":                 dir,
	}

	for key, value := range envs {
		t.Setenv(key, value)
	}

	cfg, err := LoadConfiguration()
	require.NoError(t, err)

	log, err := NewLogger(cfg.Log.Level, domain.EnvironmentFromString(cfg.Environment))
	require.NoError(t, err)

	app, err := buildApp(context.Background(), cfg, log, testDB.Pool())
	require.NoError(t, err)
	t.Cleanup(app.stop)

	srv := httptest.NewServer(app.mux)
	t.Cleanup(srv.Close)

	return emailStack{baseURL: srv.URL, wsPort: wsPort, storageDir: dir}
}

// testActivateCode читает код активации из БД: письма в тестах не отправляются.
func testActivateCode(t *testing.T, userID string) string {
	t.Helper()

	var code string
	require.NoError(t, testDB.Pool().QueryRow(context.Background(),
		`SELECT activate_code FROM users WHERE id = $1`, userID).Scan(&code))

	return strings.TrimSpace(code)
}

// testAuthCode читает код входа из auth_codes.
func testAuthCode(t *testing.T, email string) string {
	t.Helper()

	var code string
	require.NoError(t, testDB.Pool().QueryRow(context.Background(),
		`SELECT code FROM auth_codes WHERE user_email = $1`, email).Scan(&code))

	return strings.TrimSpace(code)
}

// Лимиты загрузки из setTestEnv: IMAGE_MAX_FILE_SIZE и IMAGE_FULLSCREEN_MAX_SIDE_PX.
const (
	imageMaxFileSizeBytes = 2 * 1024 * 1024
	fullscreenMaxSidePx   = 2048
)

// clientSeq выдаёт уникальный IP каждому клиенту: rate limiter (100 req/min)
// ключуется по X-Real-IP, без этого лимит общий на весь пакет и сценарии с
// большим числом запросов ловят случайные 429.
var clientSeq atomic.Uint64

func nextClientIP() string {
	n := clientSeq.Add(1)

	return fmt.Sprintf("10.%d.%d.%d", (n/65536)%256, (n/256)%256, n%256)
}

// freeTCPPort возвращает свободный TCP-порт на localhost.
func freeTCPPort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("listen: %w", err)
	}

	defer l.Close()

	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("unexpected addr type %T", l.Addr())
	}

	return addr.Port, nil
}

// e2eClient — HTTP-клиент с cookie-jar: сценарии ведут себя как браузер.
type e2eClient struct {
	t       *testing.T
	client  *http.Client
	ip      string
	baseURL string
	wsPort  int
}

// newClient — клиент к основному стеку пакета.
func newClient(t *testing.T) *e2eClient {
	t.Helper()

	return newClientFor(t, testSrv.URL, testWSPort)
}

// newClientFor — клиент к произвольному стеку в том же процессе.
func newClientFor(t *testing.T, baseURL string, wsPort int) *e2eClient {
	t.Helper()

	jar, err := cookiejar.New(nil)
	require.NoError(t, err)

	return &e2eClient{
		t: t,
		client: &http.Client{
			Jar:     jar,
			Timeout: 10 * time.Second,
		},
		ip:      nextClientIP(),
		baseURL: baseURL,
		wsPort:  wsPort,
	}
}

func (c *e2eClient) do(req *http.Request) (*http.Response, []byte) {
	c.t.Helper()

	req.Header.Set("X-Real-IP", c.ip)

	resp, err := c.client.Do(req)
	require.NoError(c.t, err)

	data, err := io.ReadAll(resp.Body)
	require.NoError(c.t, err)
	require.NoError(c.t, resp.Body.Close())

	return resp, data
}

// jsonDo выполняет JSON-запрос и декодирует ответ, если into != nil.
func (c *e2eClient) jsonDo(method, path string, payload, into any) (*http.Response, []byte) {
	c.t.Helper()

	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		require.NoError(c.t, err)
		body = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(context.Background(), method, c.baseURL+path, body)
	require.NoError(c.t, err)

	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, data := c.do(req)

	if into != nil && len(data) > 0 {
		require.NoError(c.t, json.Unmarshal(data, into), "decode response %s", path)
	}

	return resp, data
}

// uploadImage отправляет PNG через multipart/form-data, как это делает фронт.
func (c *e2eClient) uploadImage(path string, pngBytes []byte) (*http.Response, imageUploadResponse) {
	c.t.Helper()

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	part, err := writer.CreateFormFile("file", "test.png")
	require.NoError(c.t, err)

	_, err = part.Write(pngBytes)
	require.NoError(c.t, err)
	require.NoError(c.t, writer.Close())

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, c.baseURL+path, body)
	require.NoError(c.t, err)
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, data := c.do(req)

	var into imageUploadResponse
	if len(data) > 0 {
		require.NoError(c.t, json.Unmarshal(data, &into), "decode upload response")
	}

	return resp, into
}

// createFakeUser создаёт обезличенный аккаунт: ручка сама ставит session cookie.
func (c *e2eClient) createFakeUser() userMeResponse {
	c.t.Helper()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, c.baseURL+"/api/users/fake", nil)
	require.NoError(c.t, err)

	resp, data := c.do(req)
	require.Equal(c.t, http.StatusOK, resp.StatusCode, "POST /api/users/fake: %s", data)

	var me userMeResponse
	require.NoError(c.t, json.Unmarshal(data, &me))

	return me
}

// createDiagram создаёт диаграмму и возвращает её ID.
func (c *e2eClient) createDiagram(title string) string {
	c.t.Helper()

	var got diagramResponse
	resp, data := c.jsonDo(http.MethodPost, "/api/diagrams", diagramCreateRequest{Title: title}, &got)
	require.Equal(c.t, http.StatusCreated, resp.StatusCode, "POST /api/diagrams: %s", data)

	return got.Diagram.ID
}

// truncateAllTest очищает БД и хранилище основного стека после теста.
func truncateAllTest(t *testing.T) {
	t.Helper()

	truncateAllTestIn(t, storageDir)
}

// truncateAllTestIn очищает БД и переданный каталог хранилища: у каждого
// стека в одном процессе свой storage.
func truncateAllTestIn(t *testing.T, dir string) {
	t.Helper()

	t.Cleanup(func() {
		if err := testDB.TruncateAll(context.Background()); err != nil {
			t.Errorf("truncate tables: %v", err)
		}

		if err := clearStorageDir(dir); err != nil {
			t.Errorf("clear storage dir: %v", err)
		}
	})
}

// clearStorageDir удаляет содержимое хранилища: truncateAllTest чистит только
// БД, а blob-файлы живут на диске и переживают тесты.
func clearStorageDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read storage dir: %w", err)
	}

	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			return fmt.Errorf("remove %s: %w", entry.Name(), err)
		}
	}

	return nil
}

// testPNG генерирует настоящее PNG-изображение: image service декодирует его.
func testPNG(t *testing.T) []byte {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for x := range 4 {
		for y := range 4 {
			img.Set(x, y, color.RGBA{R: uint8(x * 60), G: 100, B: 200, A: 255})
		}
	}

	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))

	return buf.Bytes()
}

// bigPNG генерирует PNG шире лимита fullscreen-варианта: image service обязан
// уменьшить его для /full и отдать оригинал без изменений для /download.
func bigPNG(t *testing.T) []byte {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, fullscreenMaxSidePx+1, 4))

	for x := range fullscreenMaxSidePx + 1 {
		for y := range 4 {
			img.Set(x, y, color.RGBA{R: uint8(x % 255), G: 100, B: 200, A: 255})
		}
	}

	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))

	return buf.Bytes()
}

// storageBlobCount возвращает число blob-файлов в локальном хранилище. Ошибка
// обхода возвращается явно: функция вызывается внутри require.Eventually, где
// require.Fatal запрещён.
func storageBlobCount() (int, error) {
	count := 0

	err := filepath.WalkDir(storageDir, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if !d.IsDir() {
			count++
		}

		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("walk storage dir: %w", err)
	}

	return count, nil
}

// waitStorageEmpty ждёт, пока очиститель удалит файлы из хранилища.
func waitStorageEmpty(t *testing.T) {
	t.Helper()

	require.Eventually(t, func() bool {
		count, err := storageBlobCount()

		return err == nil && count == 0
	}, 5*time.Second, 100*time.Millisecond, "storage files were not cleaned up")
}

// testShape собирает валидный JSON-шейп с обязательными полями схемы openapi.
func testShape(id, tp, txt string) shapeJSON {
	return shapeJSON{
		ID:  id,
		Tp:  tp,
		W:   domain.DefaultShapeSize,
		H:   domain.DefaultShapeSize,
		Fc:  "#FF0000",
		Sc:  "#000000",
		Txt: txt,
		O:   "1",
	}
}

// --- ответы API (минимальные срезы схем openapi) ---

type userMeResponse struct {
	ID       string `json:"id"`
	Email    string `json:"email"`
	Username string `json:"username"`
	IsFake   bool   `json:"isFake"`
}

type userRegisterRequest struct {
	Email        string `json:"email"`
	Username     string `json:"username"`
	CaptchaToken string `json:"captchaToken"`
}

type userRegisterResponse struct {
	ID       string `json:"id"`
	Email    string `json:"email"`
	Username string `json:"username"`
}

type userActivateRequest struct {
	UserID string `json:"userId"`
	Code   string `json:"code"`
}

type userLoginRequest struct {
	Email        string `json:"email"`
	CaptchaToken string `json:"captchaToken"`
}

type userLoginVerifyRequest struct {
	Email string `json:"email"`
	Code  string `json:"code"`
}

type featuresResponse struct {
	Captcha struct {
		Enabled bool `json:"enabled"`
	} `json:"captcha"`
	AuthEmail struct {
		Enabled bool `json:"enabled"`
	} `json:"authEmail"`
	AuthSSO struct {
		Enabled bool `json:"enabled"`
	} `json:"authSso"`
}

type diagramCreateRequest struct {
	Title string `json:"title"`
}

type diagramSetTitleRequest struct {
	Title string `json:"title"`
}

type diagramJSON struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Permission string `json:"permission"`
}

type diagramResponse struct {
	Diagram diagramJSON `json:"diagram"`
}

type diagramListResponse struct {
	Diagrams []diagramJSON `json:"diagrams"`
}

type shapeJSON struct {
	ID  string  `json:"id"`
	Tp  string  `json:"tp"`
	L   float64 `json:"l"`
	T   float64 `json:"t"`
	W   float64 `json:"w"`
	H   float64 `json:"h"`
	Sx  float64 `json:"sx"`
	Sy  float64 `json:"sy"`
	Fc  string  `json:"fc"`
	Sc  string  `json:"sc"`
	Txt string  `json:"txt"`
	O   string  `json:"o"`
	Img string  `json:"img"`
}

type shapeUpsertRequest struct {
	Shape shapeJSON `json:"shape"`
}

type shapeBatchUpsertRequest struct {
	Shapes []shapeJSON `json:"shapes"`
}

type connectionJSON struct {
	FID string `json:"fid"`
	TID string `json:"tid"`
}

type connectionUpsertRequest struct {
	Connection connectionJSON `json:"connection"`
}

type connectionBatchUpsertRequest struct {
	Connections []connectionJSON `json:"connections"`
}

type shapeCommentStatJSON struct {
	ShapeID      string `json:"shapeId"`
	CommentCount int32  `json:"commentCount"`
}

type diagramInfoResponse struct {
	DiagramInfo struct {
		ID                string                 `json:"id"`
		Title             string                 `json:"title"`
		Permission        string                 `json:"permission"`
		MaxImages         int32                  `json:"maxImages"`
		Shapes            []shapeJSON            `json:"shapes"`
		Connections       []connectionJSON       `json:"connections"`
		ShapeCommentStats []shapeCommentStatJSON `json:"shapeCommentStats"`
	} `json:"diagramInfo"`
}

type commentCreateRequest struct {
	Text string `json:"text"`
}

type commentJSON struct {
	ID       string `json:"id"`
	UserName string `json:"userName"`
	Text     string `json:"text"`
}

type commentCreateResponse struct {
	Comment commentJSON `json:"comment"`
}

type commentListResponse struct {
	Comments []commentJSON `json:"comments"`
}

type collaboratorUpsertRequest struct {
	UserNameOrEmail string `json:"userNameOrEmail"`
	Permission      string `json:"permission"`
}

type collaboratorJSON struct {
	ID         string `json:"id"`
	UserName   string `json:"userName"`
	Permission string `json:"permission"`
}

type collaboratorUpsertResponse struct {
	Collaborator collaboratorJSON `json:"collaborator"`
}

type collaboratorListResponse struct {
	Collaborators []collaboratorJSON `json:"collaborators"`
}

type imageUploadResponse struct {
	ID           string `json:"id"`
	OriginalName string `json:"originalName"`
	Mime         string `json:"mime"`
}

type embedResponse struct {
	Embed struct {
		ID        string `json:"id"`
		EmbedCode string `json:"embedCode"`
		IsActive  bool   `json:"isActive"`
	} `json:"embed"`
}

type diagramImportRequest struct {
	Title       string           `json:"title"`
	Shapes      []shapeJSON      `json:"shapes"`
	Connections []connectionJSON `json:"connections"`
}

type embedInfoJSON struct {
	ID         string `json:"id"`
	EmbedCode  string `json:"embedCode"`
	IsActive   bool   `json:"isActive"`
	ViewsCount int32  `json:"viewsCount"`
}

type embedListResponse struct {
	Embeds []embedInfoJSON `json:"embeds"`
}

type diagramStatResponse struct {
	WebsocketConnections int32 `json:"websocketConnections"`
}

type onlineUserJSON struct {
	ID       string `json:"id"`
	UserName string `json:"userName"`
}

type diagramOnlineUsersResponse struct {
	OnlineUsers []onlineUserJSON `json:"onlineUsers"`
}

// --- тесты ---

func TestIntegration_Health(t *testing.T) {
	c := newClient(t)

	tests := []struct {
		name string
		path string
	}{
		{name: "health live", path: "/api/health/live"},
		{name: "health ready pings real database", path: "/api/health/ready"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, _ := c.jsonDo(http.MethodGet, tt.path, nil, nil)
			assert.Equal(t, http.StatusNoContent, resp.StatusCode)
		})
	}

	t.Run("features", func(t *testing.T) {
		var got featuresResponse
		resp, _ := c.jsonDo(http.MethodGet, "/api/features", nil, &got)

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.False(t, got.Captcha.Enabled)
		assert.False(t, got.AuthEmail.Enabled)
		assert.False(t, got.AuthSSO.Enabled)
	})
}

func TestIntegration_AuthFakeUser(t *testing.T) {
	truncateAllTest(t)

	c := newClient(t)

	t.Run("protected route without session is unauthorized", func(t *testing.T) {
		// Анонимный клиент: субтест не зависит от порядка запуска.
		anon := newClient(t)

		resp, _ := anon.jsonDo(http.MethodGet, "/api/users/me", nil, nil)
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	})

	t.Run("fake account creates session", func(t *testing.T) {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, c.baseURL+"/api/users/fake", nil)
		require.NoError(t, err)

		resp, data := c.do(req)
		require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)

		var sessionCookie *http.Cookie
		for _, cookie := range resp.Cookies() {
			if cookie.Name == "KLUBOK_SID" {
				sessionCookie = cookie

				break
			}
		}

		require.NotNil(t, sessionCookie, "session cookie KLUBOK_SID is not set")
		assert.NotEmpty(t, sessionCookie.Value)
		assert.True(t, sessionCookie.HttpOnly)
		assert.Equal(t, http.SameSiteStrictMode, sessionCookie.SameSite)
		assert.Equal(t, "/", sessionCookie.Path)
		assert.False(t, sessionCookie.Expires.IsZero())
	})

	t.Run("me returns the fake user", func(t *testing.T) {
		created := c.createFakeUser()

		var me userMeResponse
		resp, _ := c.jsonDo(http.MethodGet, "/api/users/me", nil, &me)

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, created.ID, me.ID)
		assert.True(t, me.IsFake)
	})
}

// Email-аутентификация на втором стеке: регистрация, активация, logout, вход
// по коду. Проверяет сквозным путём фикс «неверный код входа → 400».
func TestIntegration_EmailAuth(t *testing.T) {
	stack := startEmailStack(t)
	truncateAllTestIn(t, stack.storageDir)

	c := newClientFor(t, stack.baseURL, stack.wsPort)

	const (
		email    = "kotik@example.com"
		username = "kotik"
	)

	var (
		userID   string
		authCode string
	)

	t.Run("register", func(t *testing.T) {
		var got userRegisterResponse
		resp, data := c.jsonDo(http.MethodPost, "/api/users/register",
			userRegisterRequest{Email: email, Username: username, CaptchaToken: "test"}, &got)
		require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)

		userID = got.ID
		assert.NotEmpty(t, userID)
		assert.Equal(t, email, got.Email)
		assert.Equal(t, username, got.Username)
	})

	t.Run("activate with wrong code is not found", func(t *testing.T) {
		resp, _ := c.jsonDo(http.MethodPost, "/api/users/activate",
			userActivateRequest{UserID: userID, Code: "not-the-code"}, nil)
		assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	})

	t.Run("activate", func(t *testing.T) {
		resp, data := c.jsonDo(http.MethodPost, "/api/users/activate",
			userActivateRequest{UserID: userID, Code: testActivateCode(t, userID)}, nil)
		require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)
		assert.NotEmpty(t, c.sessionCookie())
	})

	t.Run("me after activate", func(t *testing.T) {
		var me userMeResponse
		resp, _ := c.jsonDo(http.MethodGet, "/api/users/me", nil, &me)

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, userID, me.ID)
		assert.False(t, me.IsFake)
	})

	t.Run("logout", func(t *testing.T) {
		resp, _ := c.jsonDo(http.MethodDelete, "/api/users/logout", nil, nil)
		assert.Equal(t, http.StatusNoContent, resp.StatusCode)
	})

	t.Run("me after logout is unauthorized", func(t *testing.T) {
		resp, _ := c.jsonDo(http.MethodGet, "/api/users/me", nil, nil)
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	})

	t.Run("login", func(t *testing.T) {
		resp, data := c.jsonDo(http.MethodPost, "/api/users/login",
			userLoginRequest{Email: email, CaptchaToken: "test"}, nil)
		require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

		authCode = testAuthCode(t, email)
		assert.Len(t, authCode, 6)
	})

	t.Run("repeated login within a minute is rejected", func(t *testing.T) {
		resp, _ := c.jsonDo(http.MethodPost, "/api/users/login",
			userLoginRequest{Email: email, CaptchaToken: "test"}, nil)
		assert.Equal(t, http.StatusTooManyRequests, resp.StatusCode)
	})

	t.Run("verify with wrong code is bad request", func(t *testing.T) {
		wrong := "000000"
		if wrong == authCode {
			wrong = "111111"
		}

		resp, _ := c.jsonDo(http.MethodPost, "/api/users/login/verify",
			userLoginVerifyRequest{Email: email, Code: wrong}, nil)
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	})

	t.Run("verify", func(t *testing.T) {
		resp, data := c.jsonDo(http.MethodPost, "/api/users/login/verify",
			userLoginVerifyRequest{Email: email, Code: authCode}, nil)
		require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)
		assert.NotEmpty(t, c.sessionCookie())
	})

	t.Run("me after verify", func(t *testing.T) {
		var me userMeResponse
		resp, _ := c.jsonDo(http.MethodGet, "/api/users/me", nil, &me)

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, userID, me.ID)
		assert.Equal(t, email, me.Email)
	})

	t.Run("register with the same email conflicts", func(t *testing.T) {
		resp, _ := c.jsonDo(http.MethodPost, "/api/users/register",
			userRegisterRequest{Email: email, Username: "kotik2", CaptchaToken: "test"}, nil)
		assert.Equal(t, http.StatusConflict, resp.StatusCode)
	})
}

func TestIntegration_DiagramLifecycle(t *testing.T) {
	truncateAllTest(t)

	c := newClient(t)
	c.createFakeUser()

	var diagramID string

	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "creates diagram with owner permission",
			run: func(t *testing.T) {
				var got diagramResponse
				resp, data := c.jsonDo(http.MethodPost, "/api/diagrams", diagramCreateRequest{Title: "my diagram"}, &got)

				require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)

				diagramID = got.Diagram.ID
				assert.NotEmpty(t, diagramID)
				assert.Equal(t, "my diagram", got.Diagram.Title)
				assert.Equal(t, "OWNER", got.Diagram.Permission)
			},
		},
		{
			name: "lists created diagram",
			run: func(t *testing.T) {
				var got diagramListResponse
				resp, _ := c.jsonDo(http.MethodGet, "/api/diagrams", nil, &got)

				require.Equal(t, http.StatusOK, resp.StatusCode)
				require.Len(t, got.Diagrams, 1)
				assert.Equal(t, diagramID, got.Diagrams[0].ID)
			},
		},
		{
			name: "renames diagram",
			run: func(t *testing.T) {
				resp, _ := c.jsonDo(http.MethodPatch, "/api/diagrams/"+diagramID+"/title",
					diagramSetTitleRequest{Title: "renamed"}, nil)
				require.Equal(t, http.StatusNoContent, resp.StatusCode)

				var info diagramInfoResponse
				resp, _ = c.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID, nil, &info)

				require.Equal(t, http.StatusOK, resp.StatusCode)
				assert.Equal(t, "renamed", info.DiagramInfo.Title)
			},
		},
		{
			name: "deletes diagram",
			run: func(t *testing.T) {
				resp, _ := c.jsonDo(http.MethodDelete, "/api/diagrams/"+diagramID, nil, nil)
				require.Equal(t, http.StatusNoContent, resp.StatusCode)

				resp, _ = c.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID, nil, nil)
				// Участники удалены вместе с диаграммой каскадом: permission-проверка
				// не находит запись и отвечает как на несуществующую диаграмму.
				assert.Equal(t, http.StatusNotFound, resp.StatusCode, "deleted diagram must be inaccessible even for its owner")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}

// Матрица доступа: аноним получает 401, чужой пользователь — 404 (нельзя
// отличить «нет диаграммы» от «нет доступа»), права коллабораторов VIEW и EDIT
// разграничены, владелец управляет доступом.
func TestIntegration_DiagramSharing(t *testing.T) {
	truncateAllTest(t)

	owner := newClient(t)
	ownerUser := owner.createFakeUser()

	stranger := newClient(t)
	strangerUser := stranger.createFakeUser()

	diagramID := owner.createDiagram("shared")

	var strangerCollaboratorID string

	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "anonymous client has no access",
			run: func(t *testing.T) {
				anon := newClient(t)

				resp, _ := anon.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID, nil, nil)
				assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

				resp, _ = anon.jsonDo(http.MethodGet, "/api/diagrams", nil, nil)
				assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

				resp, _ = anon.jsonDo(http.MethodDelete, "/api/diagrams/"+diagramID, nil, nil)
				assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
			},
		},
		{
			name: "stranger sees only own diagrams",
			run: func(t *testing.T) {
				var got diagramListResponse
				resp, _ := stranger.jsonDo(http.MethodGet, "/api/diagrams", nil, &got)

				require.Equal(t, http.StatusOK, resp.StatusCode)
				assert.Empty(t, got.Diagrams)
			},
		},
		{
			name: "stranger without permission gets not found",
			run: func(t *testing.T) {
				resp, _ := stranger.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID, nil, nil)
				assert.Equal(t, http.StatusNotFound, resp.StatusCode)

				resp, _ = stranger.jsonDo(http.MethodPatch, "/api/diagrams/"+diagramID+"/title",
					diagramSetTitleRequest{Title: "hacked"}, nil)
				assert.Equal(t, http.StatusNotFound, resp.StatusCode)

				resp, _ = stranger.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
					shapeUpsertRequest{Shape: testShape(domain.NewID(), "S", "intruder")}, nil)
				assert.Equal(t, http.StatusNotFound, resp.StatusCode)

				resp, _ = stranger.jsonDo(http.MethodDelete, "/api/diagrams/"+diagramID, nil, nil)
				assert.Equal(t, http.StatusNotFound, resp.StatusCode)

				resp, _ = stranger.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/embeds", nil, nil)
				assert.Equal(t, http.StatusNotFound, resp.StatusCode)
			},
		},
		{
			name: "owner cannot add himself or grant ownership",
			run: func(t *testing.T) {
				resp, _ := owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/collaborators",
					collaboratorUpsertRequest{UserNameOrEmail: ownerUser.Username, Permission: "VIEW"}, nil)
				assert.Equal(t, http.StatusForbidden, resp.StatusCode)

				resp, _ = owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/collaborators",
					collaboratorUpsertRequest{UserNameOrEmail: strangerUser.Username, Permission: "OWNER"}, nil)
				assert.Equal(t, http.StatusForbidden, resp.StatusCode)
			},
		},
		{
			name: "view collaborator can read but not edit",
			run: func(t *testing.T) {
				var got collaboratorUpsertResponse
				resp, data := owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/collaborators",
					collaboratorUpsertRequest{UserNameOrEmail: strangerUser.Username, Permission: "VIEW"}, &got)
				require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)

				strangerCollaboratorID = got.Collaborator.ID
				assert.NotEmpty(t, strangerCollaboratorID)
				assert.Equal(t, strangerUser.Username, got.Collaborator.UserName)
				assert.Equal(t, "VIEW", got.Collaborator.Permission)

				var info diagramInfoResponse
				resp, _ = stranger.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID, nil, &info)
				require.Equal(t, http.StatusOK, resp.StatusCode)
				assert.Equal(t, "VIEW", info.DiagramInfo.Permission)

				resp, _ = stranger.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
					shapeUpsertRequest{Shape: testShape(domain.NewID(), "S", "no-edit")}, nil)
				assert.Equal(t, http.StatusForbidden, resp.StatusCode)
			},
		},
		{
			name: "edit collaborator can edit but not manage",
			run: func(t *testing.T) {
				editorShape := testShape(domain.NewID(), "B", "edited by collaborator")

				resp, _ := owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/collaborators",
					collaboratorUpsertRequest{UserNameOrEmail: strangerUser.Username, Permission: "EDIT"}, nil)
				require.Equal(t, http.StatusOK, resp.StatusCode)

				resp, _ = stranger.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
					shapeUpsertRequest{Shape: editorShape}, nil)
				require.Equal(t, http.StatusNoContent, resp.StatusCode)

				var info diagramInfoResponse
				resp, _ = stranger.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID, nil, &info)
				require.Equal(t, http.StatusOK, resp.StatusCode)
				assert.Equal(t, "EDIT", info.DiagramInfo.Permission)
				require.Len(t, info.DiagramInfo.Shapes, 1)
				assert.Equal(t, editorShape.ID, info.DiagramInfo.Shapes[0].ID)

				resp, _ = stranger.jsonDo(http.MethodDelete, "/api/diagrams/"+diagramID, nil, nil)
				assert.Equal(t, http.StatusForbidden, resp.StatusCode)

				resp, _ = stranger.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/embeds", nil, nil)
				assert.Equal(t, http.StatusForbidden, resp.StatusCode)
			},
		},
		{
			name: "owner lists collaborators and revokes access",
			run: func(t *testing.T) {
				var list collaboratorListResponse
				resp, _ := owner.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/collaborators", nil, &list)
				require.Equal(t, http.StatusOK, resp.StatusCode)
				// Список не включает владельца: фильтр permission != OWNER.
				require.Len(t, list.Collaborators, 1)
				assert.Equal(t, strangerUser.Username, list.Collaborators[0].UserName)
				assert.Equal(t, "EDIT", list.Collaborators[0].Permission)

				require.NotEmpty(t, strangerCollaboratorID)
				resp, _ = owner.jsonDo(http.MethodDelete,
					"/api/diagrams/"+diagramID+"/collaborators/"+strangerCollaboratorID, nil, nil)
				require.Equal(t, http.StatusNoContent, resp.StatusCode)

				resp, _ = stranger.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID, nil, nil)
				assert.Equal(t, http.StatusNotFound, resp.StatusCode)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}

// Редактирование диаграммы через HTTP: шейпы, связи, комментарии, клон.
func TestIntegration_DiagramEditing(t *testing.T) {
	truncateAllTest(t)

	c := newClient(t)
	c.createFakeUser()

	diagramID := c.createDiagram("editing")

	rect := testShape(domain.NewID(), "S", "rect")
	box := testShape(domain.NewID(), "B", "box")
	note := testShape(domain.NewID(), "T", "note")

	var cloneID string

	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "upserts single shape",
			run: func(t *testing.T) {
				resp, _ := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
					shapeUpsertRequest{Shape: rect}, nil)
				assert.Equal(t, http.StatusNoContent, resp.StatusCode)
			},
		},
		{
			name: "batch upserts shapes",
			run: func(t *testing.T) {
				resp, _ := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes/batch",
					shapeBatchUpsertRequest{Shapes: []shapeJSON{box, note}}, nil)
				assert.Equal(t, http.StatusNoContent, resp.StatusCode)
			},
		},
		{
			name: "connects shapes",
			run: func(t *testing.T) {
				resp, _ := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/connections",
					connectionUpsertRequest{Connection: connectionJSON{FID: rect.ID, TID: box.ID}}, nil)
				assert.Equal(t, http.StatusNoContent, resp.StatusCode)

				resp, _ = c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/connections/batch",
					connectionBatchUpsertRequest{Connections: []connectionJSON{{FID: box.ID, TID: note.ID}}}, nil)
				assert.Equal(t, http.StatusNoContent, resp.StatusCode)
			},
		},
		{
			name: "comments a shape",
			run: func(t *testing.T) {
				var got commentCreateResponse
				resp, data := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/comments/"+box.ID,
					commentCreateRequest{Text: "hello"}, &got)
				require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)

				assert.NotEmpty(t, got.Comment.ID)
				assert.Equal(t, "hello", got.Comment.Text)

				var list commentListResponse
				resp, _ = c.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/comments/"+box.ID, nil, &list)

				require.Equal(t, http.StatusOK, resp.StatusCode)
				require.Len(t, list.Comments, 1)
				assert.Equal(t, got.Comment.ID, list.Comments[0].ID)
				assert.Equal(t, "hello", list.Comments[0].Text)
				assert.NotEmpty(t, list.Comments[0].UserName)
			},
		},
		{
			name: "info returns shapes, connections and comment stats",
			run: func(t *testing.T) {
				var info diagramInfoResponse
				resp, data := c.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID, nil, &info)
				require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)

				assert.Equal(t, "editing", info.DiagramInfo.Title)
				assert.Equal(t, "OWNER", info.DiagramInfo.Permission)
				assert.NotZero(t, info.DiagramInfo.MaxImages)
				require.Len(t, info.DiagramInfo.Shapes, 3)
				require.Len(t, info.DiagramInfo.Connections, 2)
				require.Len(t, info.DiagramInfo.ShapeCommentStats, 1)
				assert.Equal(t, box.ID, info.DiagramInfo.ShapeCommentStats[0].ShapeID)
				assert.Equal(t, int32(1), info.DiagramInfo.ShapeCommentStats[0].CommentCount)
			},
		},
		{
			name: "clones diagram with contents",
			run: func(t *testing.T) {
				var got diagramResponse
				resp, data := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/clone", nil, &got)
				require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)

				cloneID = got.Diagram.ID
				assert.NotEqual(t, diagramID, cloneID)
				assert.Equal(t, "editing (copy)", got.Diagram.Title)
				assert.Equal(t, "OWNER", got.Diagram.Permission)

				// Исходная диаграмма не изменилась.
				var src diagramInfoResponse
				resp, _ = c.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID, nil, &src)
				require.Equal(t, http.StatusOK, resp.StatusCode)
				require.Len(t, src.DiagramInfo.Shapes, 3)

				// Клон повторяет шейпы, связи и комментарии.
				var info diagramInfoResponse
				resp, _ = c.jsonDo(http.MethodGet, "/api/diagrams/"+cloneID, nil, &info)
				require.Equal(t, http.StatusOK, resp.StatusCode)
				require.Len(t, info.DiagramInfo.Shapes, 3)
				require.Len(t, info.DiagramInfo.Connections, 2)
				require.Len(t, info.DiagramInfo.ShapeCommentStats, 1)
				assert.Equal(t, int32(1), info.DiagramInfo.ShapeCommentStats[0].CommentCount)

				// Комментарий доступен у клона шейпа с новым ID.
				var clonedBox string
				for _, shape := range info.DiagramInfo.Shapes {
					if shape.Txt == box.Txt {
						clonedBox = shape.ID
					}
				}
				require.NotEmpty(t, clonedBox)

				var comments commentListResponse
				resp, _ = c.jsonDo(http.MethodGet, "/api/diagrams/"+cloneID+"/comments/"+clonedBox, nil, &comments)
				require.Equal(t, http.StatusOK, resp.StatusCode)
				require.Len(t, comments.Comments, 1)
			},
		},
		{
			name: "deletes connection and shape with comments",
			run: func(t *testing.T) {
				resp, _ := c.jsonDo(http.MethodDelete,
					"/api/diagrams/"+diagramID+"/connections/"+box.ID+"/"+note.ID, nil, nil)
				require.Equal(t, http.StatusNoContent, resp.StatusCode)

				resp, _ = c.jsonDo(http.MethodDelete, "/api/diagrams/"+diagramID+"/shapes/"+box.ID, nil, nil)
				require.Equal(t, http.StatusNoContent, resp.StatusCode)

				// Комментарии шейпа удаляются вместе с ним.
				var list commentListResponse
				resp, _ = c.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/comments/"+box.ID, nil, &list)
				require.Equal(t, http.StatusOK, resp.StatusCode)
				assert.Empty(t, list.Comments)

				var info diagramInfoResponse
				resp, _ = c.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID, nil, &info)
				require.Equal(t, http.StatusOK, resp.StatusCode)
				require.Len(t, info.DiagramInfo.Shapes, 2)
				assert.Empty(t, info.DiagramInfo.ShapeCommentStats)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}

func TestIntegration_ImagePipeline(t *testing.T) {
	truncateAllTest(t)

	c := newClient(t)
	c.createFakeUser()

	diagramID := c.createDiagram("images")
	pngBytes := testPNG(t)

	var uploadedID string

	t.Run("uploads png", func(t *testing.T) {
		resp, got := c.uploadImage("/api/diagrams/"+diagramID+"/images", pngBytes)

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.NotEmpty(t, got.ID)
		assert.Equal(t, "test.png", got.OriginalName)
		assert.Equal(t, "image/png", got.Mime)

		uploadedID = got.ID

		// Оригинал и full-вариант пишутся в хранилище синхронно, до ответа.
		count, err := storageBlobCount()
		require.NoError(t, err)
		assert.Equal(t, 2, count, "original and fullscreen variants are stored")
	})

	t.Run("serves original variant", func(t *testing.T) {
		require.NotEmpty(t, uploadedID)

		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet,
			testSrv.URL+"/api/diagrams/"+diagramID+"/images/"+uploadedID+"/download", nil)
		require.NoError(t, err)

		resp, data := c.do(req)

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "image/png", resp.Header.Get("Content-Type"))
		assert.Equal(t, pngBytes, data)
	})

	t.Run("full variant is downscaled for large images", func(t *testing.T) {
		big := bigPNG(t)

		_, uploaded := c.uploadImage("/api/diagrams/"+diagramID+"/images", big)
		require.NotEmpty(t, uploaded.ID)

		// download — оригинал без изменений.
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet,
			testSrv.URL+"/api/diagrams/"+diagramID+"/images/"+uploaded.ID+"/download", nil)
		require.NoError(t, err)

		resp, original := c.do(req)

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, big, original)

		// full — уменьшенная копия: ширина ужата до лимита fullscreen.
		req, err = http.NewRequestWithContext(context.Background(), http.MethodGet,
			testSrv.URL+"/api/diagrams/"+diagramID+"/images/"+uploaded.ID+"/full", nil)
		require.NoError(t, err)

		resp, full := c.do(req)

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "image/png", resp.Header.Get("Content-Type"))
		assert.NotEqual(t, big, full)

		cfg, _, err := image.DecodeConfig(bytes.NewReader(full))
		require.NoError(t, err)
		assert.Equal(t, fullscreenMaxSidePx, cfg.Width)
	})

	t.Run("rejects non-image upload", func(t *testing.T) {
		resp, _ := c.uploadImage("/api/diagrams/"+diagramID+"/images", []byte("definitely not an image"))

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	})

	t.Run("rejects oversized upload", func(t *testing.T) {
		oversized := bytes.Repeat([]byte{0x50}, imageMaxFileSizeBytes+1024)

		resp, _ := c.uploadImage("/api/diagrams/"+diagramID+"/images", oversized)

		assert.Equal(t, http.StatusRequestEntityTooLarge, resp.StatusCode)
	})

	t.Run("diagram delete cleans storage files", func(t *testing.T) {
		_, uploaded := c.uploadImage("/api/diagrams/"+diagramID+"/images", pngBytes)
		require.NotEmpty(t, uploaded.ID)

		resp, _ := c.jsonDo(http.MethodDelete, "/api/diagrams/"+diagramID, nil, nil)
		require.Equal(t, http.StatusNoContent, resp.StatusCode)

		waitStorageEmpty(t)
	})
}

// Идентичные байты дают один blob на несколько диаграмм: удаление одной
// диаграммы не трогает файлы, пока на них ссылается другая.
func TestIntegration_ImageSharedBlob(t *testing.T) {
	truncateAllTest(t)

	c := newClient(t)
	c.createFakeUser()

	pngBytes := testPNG(t)

	diagramA := c.createDiagram("blob-a")
	diagramB := c.createDiagram("blob-b")

	_, first := c.uploadImage("/api/diagrams/"+diagramA+"/images", pngBytes)
	require.NotEmpty(t, first.ID)

	_, second := c.uploadImage("/api/diagrams/"+diagramB+"/images", pngBytes)
	require.NotEmpty(t, second.ID)
	assert.Equal(t, first.Mime, second.Mime)

	count, err := storageBlobCount()
	require.NoError(t, err)
	assert.Equal(t, 2, count, "original and fullscreen variants are shared by both diagrams")

	resp, _ := c.jsonDo(http.MethodDelete, "/api/diagrams/"+diagramA, nil, nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)

	// Очиститель видит ссылку из второй диаграммы и оставляет файлы.
	count, err = storageBlobCount()
	require.NoError(t, err)
	assert.Equal(t, 2, count, "blob files must survive while another diagram references them")

	resp, _ = c.jsonDo(http.MethodDelete, "/api/diagrams/"+diagramB, nil, nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)

	waitStorageEmpty(t)
}

func TestIntegration_EmbedFlow(t *testing.T) {
	truncateAllTest(t)

	c := newClient(t)
	c.createFakeUser()

	diagramID := c.createDiagram("embeds")
	pngBytes := testPNG(t)

	_, uploaded := c.uploadImage("/api/diagrams/"+diagramID+"/images", pngBytes)
	require.NotEmpty(t, uploaded.ID)

	t.Run("creates embed with token", func(t *testing.T) {
		var got embedResponse
		resp, _ := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/embeds", nil, &got)

		require.Equal(t, http.StatusCreated, resp.StatusCode)
		assert.True(t, got.Embed.IsActive)
		assert.Len(t, got.Embed.EmbedCode, domain.EmbedTokenLength)
	})

	t.Run("public embed data without session", func(t *testing.T) {
		var embed embedResponse
		resp, _ := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/embeds", nil, &embed)
		require.Equal(t, http.StatusCreated, resp.StatusCode)

		token := embed.Embed.EmbedCode

		// Отдельный клиент без cookie: ручка обязана работать анонимно.
		public := newClient(t)

		var data diagramInfoResponse
		resp, _ = public.jsonDo(http.MethodGet, "/api/embed/"+token, nil, &data)

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, diagramID, data.DiagramInfo.ID)

		// Картинка по публичному токену: embed отдаёт только вариант full,
		// 4x4 не уменьшается, поэтому байты совпадают с оригиналом.
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet,
			testSrv.URL+"/api/embed/"+token+"/images/"+uploaded.ID+"/full", nil)
		require.NoError(t, err)

		resp, raw := public.do(req)

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "image/png", resp.Header.Get("Content-Type"))
		assert.Equal(t, pngBytes, raw)

		// Оригинал по публичному токену недоступен: embed отдаёт только full.
		req, err = http.NewRequestWithContext(context.Background(), http.MethodGet,
			testSrv.URL+"/api/embed/"+token+"/images/"+uploaded.ID+"/download", nil)
		require.NoError(t, err)

		resp, _ = public.do(req)
		assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	})

	t.Run("revoked embed token is not found", func(t *testing.T) {
		var embed embedResponse
		resp, _ := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/embeds", nil, &embed)
		require.Equal(t, http.StatusCreated, resp.StatusCode)

		token := embed.Embed.EmbedCode

		resp, _ = c.jsonDo(http.MethodDelete, "/api/diagrams/"+diagramID+"/embeds/"+embed.Embed.ID, nil, nil)
		require.Equal(t, http.StatusNoContent, resp.StatusCode)

		resp, _ = c.jsonDo(http.MethodGet, "/api/embed/"+token, nil, nil)
		assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	})
}

// JSON-импорт диаграммы: шейпы и связи переносятся с новыми ID, Image-шейпы
// отбрасываются вместе со связями, которые на них ссылаются.
func TestIntegration_DiagramImport(t *testing.T) {
	truncateAllTest(t)

	c := newClient(t)
	c.createFakeUser()

	square := testShape(domain.NewID(), "S", "square")
	box := testShape(domain.NewID(), "B", "box")
	note := testShape(domain.NewID(), "T", "note")
	picture := testShape(domain.NewID(), "I", "picture")
	picture.Img = domain.NewID()

	var importedID string

	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "anonymous client is unauthorized",
			run: func(t *testing.T) {
				anon := newClient(t)

				resp, _ := anon.jsonDo(http.MethodPost, "/api/diagrams/import",
					diagramImportRequest{Title: "no session", Shapes: []shapeJSON{square}}, nil)
				assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
			},
		},
		{
			name: "empty shapes list is rejected",
			run: func(t *testing.T) {
				resp, _ := c.jsonDo(http.MethodPost, "/api/diagrams/import",
					diagramImportRequest{Title: "no shapes", Shapes: []shapeJSON{}, Connections: []connectionJSON{}}, nil)
				assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
			},
		},
		{
			name: "imports shapes and drops image shapes with their connections",
			run: func(t *testing.T) {
				var got diagramResponse
				resp, data := c.jsonDo(http.MethodPost, "/api/diagrams/import", diagramImportRequest{
					Title:  "imported diagram",
					Shapes: []shapeJSON{square, box, note, picture},
					Connections: []connectionJSON{
						{FID: square.ID, TID: box.ID},
						{FID: box.ID, TID: picture.ID},
					},
				}, &got)
				require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)

				importedID = got.Diagram.ID
				assert.NotEmpty(t, importedID)
				assert.Equal(t, "OWNER", got.Diagram.Permission)
				// К заголовку добавляется метка времени импорта.
				assert.Regexp(t, `^imported diagram \(imported \d{4}-\d{2}-\d{2} \d{2}:\d{2}\)$`, got.Diagram.Title)

				var info diagramInfoResponse
				resp, _ = c.jsonDo(http.MethodGet, "/api/diagrams/"+importedID, nil, &info)
				require.Equal(t, http.StatusOK, resp.StatusCode)

				// Image-шейп отброшен, остальные три перенесены с новыми ID.
				require.Len(t, info.DiagramInfo.Shapes, 3)
				for _, shape := range info.DiagramInfo.Shapes {
					assert.NotEqual(t, "I", shape.Tp)
					assert.NotContains(t, []string{square.ID, box.ID, note.ID, picture.ID}, shape.ID)
				}

				// Связь на отброшенный image-шейп не переносится.
				require.Len(t, info.DiagramInfo.Connections, 1)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}

// Управление embed'ами от лица владельца: список и получение по ID, доступ
// чужих и анонимных клиентов закрыт, мягко удалённый embed остаётся в списке
// с отозванным токеном.
func TestIntegration_EmbedManagement(t *testing.T) {
	truncateAllTest(t)

	owner := newClient(t)
	owner.createFakeUser()

	stranger := newClient(t)
	stranger.createFakeUser()

	diagramID := owner.createDiagram("embed management")

	var first, second embedResponse

	resp, _ := owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/embeds", nil, &first)
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	resp, _ = owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/embeds", nil, &second)
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "anonymous client is unauthorized",
			run: func(t *testing.T) {
				anon := newClient(t)

				resp, _ := anon.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/embeds", nil, nil)
				assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

				resp, _ = anon.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/embeds/"+first.Embed.ID, nil, nil)
				assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
			},
		},
		{
			name: "stranger gets not found",
			run: func(t *testing.T) {
				resp, _ := stranger.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/embeds", nil, nil)
				assert.Equal(t, http.StatusNotFound, resp.StatusCode)

				resp, _ = stranger.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/embeds/"+first.Embed.ID, nil, nil)
				assert.Equal(t, http.StatusNotFound, resp.StatusCode)
			},
		},
		{
			name: "owner lists created embeds",
			run: func(t *testing.T) {
				var list embedListResponse
				resp, _ := owner.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/embeds", nil, &list)

				require.Equal(t, http.StatusOK, resp.StatusCode)
				require.Len(t, list.Embeds, 2)
				for _, embed := range list.Embeds {
					assert.True(t, embed.IsActive)
					assert.Len(t, embed.EmbedCode, domain.EmbedTokenLength)
					assert.Zero(t, embed.ViewsCount)
				}
			},
		},
		{
			name: "owner gets embed by id",
			run: func(t *testing.T) {
				var got embedResponse
				resp, _ := owner.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/embeds/"+first.Embed.ID, nil, &got)

				require.Equal(t, http.StatusOK, resp.StatusCode)
				assert.Equal(t, first.Embed.ID, got.Embed.ID)
				assert.Equal(t, first.Embed.EmbedCode, got.Embed.EmbedCode)
				assert.True(t, got.Embed.IsActive)
			},
		},
		{
			name: "unknown embed id is not found",
			run: func(t *testing.T) {
				resp, _ := owner.jsonDo(http.MethodGet,
					"/api/diagrams/"+diagramID+"/embeds/"+domain.NewID(), nil, nil)
				assert.Equal(t, http.StatusNotFound, resp.StatusCode)
			},
		},
		{
			name: "revoked embed stays in list without token",
			run: func(t *testing.T) {
				resp, _ := owner.jsonDo(http.MethodDelete, "/api/diagrams/"+diagramID+"/embeds/"+second.Embed.ID, nil, nil)
				require.Equal(t, http.StatusNoContent, resp.StatusCode)

				var list embedListResponse
				resp, _ = owner.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/embeds", nil, &list)
				require.Equal(t, http.StatusOK, resp.StatusCode)
				require.Len(t, list.Embeds, 2)

				// Мягкое удаление: embed виден в списке, но токен скрыт.
				var revoked *embedInfoJSON
				for i := range list.Embeds {
					if list.Embeds[i].ID == second.Embed.ID {
						revoked = &list.Embeds[i]

						break
					}
				}
				require.NotNil(t, revoked, "revoked embed must stay in the list")
				assert.False(t, revoked.IsActive)
				assert.Empty(t, revoked.EmbedCode)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}

// Stat доступен только владельцу, onlineUsers — всем участникам: матрица прав
// у соседних ручек разная. Без WS-подключений обе возвращают пустые значения.
func TestIntegration_DiagramStatAndOnlineUsers(t *testing.T) {
	truncateAllTest(t)

	owner := newClient(t)
	owner.createFakeUser()

	stranger := newClient(t)
	strangerUser := stranger.createFakeUser()

	diagramID := owner.createDiagram("stat")

	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "anonymous client is unauthorized",
			run: func(t *testing.T) {
				anon := newClient(t)

				resp, _ := anon.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/stat", nil, nil)
				assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

				resp, _ = anon.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/onlineUsers", nil, nil)
				assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
			},
		},
		{
			name: "stranger without permission gets not found",
			run: func(t *testing.T) {
				resp, _ := stranger.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/stat", nil, nil)
				assert.Equal(t, http.StatusNotFound, resp.StatusCode)

				resp, _ = stranger.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/onlineUsers", nil, nil)
				assert.Equal(t, http.StatusNotFound, resp.StatusCode)
			},
		},
		{
			name: "owner sees empty stat and online users without websocket",
			run: func(t *testing.T) {
				var stat diagramStatResponse
				resp, _ := owner.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/stat", nil, &stat)

				require.Equal(t, http.StatusOK, resp.StatusCode)
				assert.Zero(t, stat.WebsocketConnections)

				var online diagramOnlineUsersResponse
				resp, _ = owner.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/onlineUsers", nil, &online)

				require.Equal(t, http.StatusOK, resp.StatusCode)
				assert.Empty(t, online.OnlineUsers)
			},
		},
		{
			name: "view collaborator reads online users but not stat",
			run: func(t *testing.T) {
				resp, _ := owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/collaborators",
					collaboratorUpsertRequest{UserNameOrEmail: strangerUser.Username, Permission: "VIEW"}, nil)
				require.Equal(t, http.StatusOK, resp.StatusCode)

				resp, _ = stranger.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/onlineUsers", nil, nil)
				assert.Equal(t, http.StatusOK, resp.StatusCode)

				resp, _ = stranger.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/stat", nil, nil)
				assert.Equal(t, http.StatusForbidden, resp.StatusCode)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}

// Лимит image-шейпов на диаграмме (DIAGRAM_MAX_IMAGE_SHAPES): и одиночный, и
// батч-апсерт отклоняются целиком, а замена существующего image-шейпа лимит
// не расходует.
func TestIntegration_DiagramImageShapeLimit(t *testing.T) {
	truncateAllTest(t)

	c := newClient(t)
	c.createFakeUser()

	diagramID := c.createDiagram("image limit")

	_, uploaded := c.uploadImage("/api/diagrams/"+diagramID+"/images", testPNG(t))
	require.NotEmpty(t, uploaded.ID)

	imageShape := func() shapeJSON {
		shape := testShape(domain.NewID(), "I", "picture")
		shape.Img = uploaded.ID

		return shape
	}

	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "batch upsert up to the limit",
			run: func(t *testing.T) {
				resp, _ := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes/batch",
					shapeBatchUpsertRequest{Shapes: []shapeJSON{imageShape(), imageShape(), imageShape()}}, nil)
				assert.Equal(t, http.StatusNoContent, resp.StatusCode)
			},
		},
		{
			name: "single upsert over the limit is rejected",
			run: func(t *testing.T) {
				resp, _ := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
					shapeUpsertRequest{Shape: imageShape()}, nil)
				assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
			},
		},
		{
			name: "batch upsert over the limit is rejected",
			run: func(t *testing.T) {
				var info diagramInfoResponse
				resp, _ := c.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID, nil, &info)
				require.Equal(t, http.StatusOK, resp.StatusCode)
				require.Len(t, info.DiagramInfo.Shapes, 3)

				// Один шейп заменяется, второй новый: суммарно было бы 4.
				resp, _ = c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes/batch",
					shapeBatchUpsertRequest{Shapes: []shapeJSON{info.DiagramInfo.Shapes[0], imageShape()}}, nil)
				assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

				// Отклонённый батч не оставляет после себя ни одного шейпа.
				resp, _ = c.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID, nil, &info)
				require.Equal(t, http.StatusOK, resp.StatusCode)
				assert.Len(t, info.DiagramInfo.Shapes, 3)
			},
		},
		{
			name: "replacing existing image shapes does not consume the limit",
			run: func(t *testing.T) {
				var info diagramInfoResponse
				resp, _ := c.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID, nil, &info)
				require.Equal(t, http.StatusOK, resp.StatusCode)
				require.Len(t, info.DiagramInfo.Shapes, 3)

				resp, _ = c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes/batch",
					shapeBatchUpsertRequest{Shapes: info.DiagramInfo.Shapes}, nil)
				assert.Equal(t, http.StatusNoContent, resp.StatusCode)
			},
		},
		{
			name: "non-image shapes are not limited",
			run: func(t *testing.T) {
				resp, _ := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
					shapeUpsertRequest{Shape: testShape(domain.NewID(), "S", "plain")}, nil)
				assert.Equal(t, http.StatusNoContent, resp.StatusCode)

				var info diagramInfoResponse
				resp, _ = c.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID, nil, &info)
				require.Equal(t, http.StatusOK, resp.StatusCode)
				require.Len(t, info.DiagramInfo.Shapes, 4)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}
