//go:build integration && postgres

package application

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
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
		"ENVIRONMENT":                 "local",
		"LOG_LEVEL":                   "error",
		"APP_BASE_URL":                "http://localhost",
		"HTTP_PORT":                   "0",
		"HTTP_CORS_ENABLED":           "false",
		"HTTP_CORS_ALLOW_ORIGINS":     "http://localhost:5173",
		"HTTP_CORS_ALLOW_CREDENTIALS": "false",
		"COOKIE_NAME":                 "KLUBOK_SID",
		"COOKIE_EXPIRES_DAYS":         "365",
		"COOKIE_SECURE":               "false",
		"COOKIE_DOMAIN":               "",
		"WEBSOCKET_PORT":              strconv.Itoa(testWSPort),
		"STORAGE_PROVIDER":            "local",
		"STORAGE_LOCAL_PATH":          storageDir,
		"IMAGE_MAX_FILE_SIZE":         "2097152",
		// Низкий лимит пикселей: изображение 400x400 (160k) должно отклоняться,
		// текущие тестовые картинки 4x4 и 2049x4 проходят.
		"IMAGE_MAX_PIXELS":             "100000",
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
		"FEATURE_MCP_ENABLED":                   "true",
		"FEATURE_MCP_MAX_BODY_BYTES":            "1048576",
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
	return resp, data
}

// get выполняет GET без декодирования тела: скачивание файлов и embed-варианты.
func (c *e2eClient) get(path string) (*http.Response, []byte) {
	c.t.Helper()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, c.baseURL+path, nil)
	require.NoError(c.t, err)

	return c.do(req)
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

// newImageUploadRequest собирает multipart-запрос загрузки изображения.
func newImageUploadRequest(baseURL, path, filename string, pngBytes []byte) (*http.Request, error) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return nil, err
	}

	if _, err := part.Write(pngBytes); err != nil {
		return nil, err
	}

	if err := writer.Close(); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, baseURL+path, body)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", writer.FormDataContentType())

	return req, nil
}

// uploadImage отправляет PNG через multipart/form-data, как это делает фронт.
func (c *e2eClient) uploadImage(path string, pngBytes []byte) (*http.Response, imageUploadResponse) {
	c.t.Helper()

	req, err := newImageUploadRequest(c.baseURL, path, "test.png", pngBytes)
	require.NoError(c.t, err)

	resp, data := c.do(req)

	// Тело нужно только при успехе: у 4xx бывает не JSON, а служебный ответ.
	var into imageUploadResponse
	if resp.StatusCode == http.StatusOK && len(data) > 0 {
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
	return got.Diagram.ID
}

// addCollaborator выдаёт пользователю доступ к диаграмме от лица владельца.
func (c *e2eClient) addCollaborator(diagramID, username, permission string) collaboratorJSON {
	c.t.Helper()

	var got collaboratorUpsertResponse
	resp, data := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/collaborators",
		collaboratorUpsertRequest{UserNameOrEmail: username, Permission: permission}, &got)
	require.Equal(c.t, http.StatusOK, resp.StatusCode, "%s", data)

	return got.Collaborator
}

// diagramInfo читает состояние диаграммы через GET /diagrams/{id}.
func (c *e2eClient) diagramInfo(diagramID string) diagramInfoResponse {
	c.t.Helper()

	var info diagramInfoResponse
	resp, data := c.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID, nil, &info)
	require.Equal(c.t, http.StatusOK, resp.StatusCode, "%s", data)

	return info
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

// testJPEG генерирует настоящее JPEG-изображение.
func testJPEG(t *testing.T) []byte {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for x := range 4 {
		for y := range 4 {
			img.Set(x, y, color.RGBA{R: 200, G: uint8(y * 60), B: 100, A: 255})
		}
	}

	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, img, nil))

	return buf.Bytes()
}

// pngOfSize генерирует PNG заданного размера: проверки лимита пикселей.
func pngOfSize(t *testing.T, width, height int) []byte {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, width, height))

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
	Pv  string  `json:"pv"`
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
	UnreadCount  int32  `json:"unreadCount"`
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

type commentMarkReadRequest struct {
	LastCommentID string `json:"lastCommentId"`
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
	Width        int32  `json:"width"`
	Height       int32  `json:"height"`
	Pv           string `json:"pv"`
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
	WebsocketConnections int32                `json:"websocketConnections"`
	CursorPositions      []cursorPositionJSON `json:"cursorPositions"`
}

type cursorPositionJSON struct {
	UserID   string  `json:"userId"`
	Username string  `json:"username"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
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

	var created userMeResponse

	t.Run("fake account creates session cookie", func(t *testing.T) {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, c.baseURL+"/api/users/fake", nil)
		require.NoError(t, err)

		resp, data := c.do(req)
		require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
		require.NoError(t, json.Unmarshal(data, &created))
		assert.NotEmpty(t, created.ID)
		assert.True(t, created.IsFake)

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
		var me userMeResponse
		resp, data := c.jsonDo(http.MethodGet, "/api/users/me", nil, &me)

		require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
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

// Непрочитанные комментарии: статистика считается на пользователя, автор своих
// комментариев не видит непрочитанными, отметка о прочтении идемпотентна.
func TestIntegration_CommentReads(t *testing.T) {
	truncateAllTest(t)

	owner := newClient(t)
	owner.createFakeUser()

	editor := newClient(t)
	editorUser := editor.createFakeUser()

	stranger := newClient(t)
	stranger.createFakeUser()

	diagramID := owner.createDiagram("comment reads")

	owner.addCollaborator(diagramID, editorUser.Username, "VIEW")

	shape := testShape(domain.NewID(), "S", "commented")
	resp, data := owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
		shapeUpsertRequest{Shape: shape}, nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

	var commentID string

	t.Run("owner comments the shape", func(t *testing.T) {
		var got commentCreateResponse
		resp, data := owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/comments/"+shape.ID,
			commentCreateRequest{Text: "hello"}, &got)
		require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)

		commentID = got.Comment.ID
		require.NotEmpty(t, commentID)
	})

	readStat := func(t *testing.T, c *e2eClient) shapeCommentStatJSON {
		t.Helper()

		info := c.diagramInfo(diagramID)
		require.Len(t, info.DiagramInfo.ShapeCommentStats, 1)

		return info.DiagramInfo.ShapeCommentStats[0]
	}

	t.Run("editor sees the comment as unread, author does not", func(t *testing.T) {
		editorStat := readStat(t, editor)
		assert.Equal(t, int32(1), editorStat.CommentCount)
		assert.Equal(t, int32(1), editorStat.UnreadCount)

		ownerStat := readStat(t, owner)
		assert.Equal(t, int32(1), ownerStat.CommentCount)
		assert.Zero(t, ownerStat.UnreadCount)
	})

	t.Run("mark read resets unread count and is idempotent", func(t *testing.T) {
		for range 2 {
			resp, data := editor.jsonDo(http.MethodPut,
				"/api/diagrams/"+diagramID+"/comments/"+shape.ID+"/read",
				commentMarkReadRequest{LastCommentID: commentID}, nil)
			require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)
		}

		editorStat := readStat(t, editor)
		assert.Equal(t, int32(1), editorStat.CommentCount)
		assert.Zero(t, editorStat.UnreadCount)
	})

	t.Run("stranger gets not found, anonymous gets unauthorized", func(t *testing.T) {
		resp, _ := stranger.jsonDo(http.MethodPut,
			"/api/diagrams/"+diagramID+"/comments/"+shape.ID+"/read",
			commentMarkReadRequest{LastCommentID: commentID}, nil)
		assert.Equal(t, http.StatusNotFound, resp.StatusCode)

		anon := newClient(t)
		resp, _ = anon.jsonDo(http.MethodPut,
			"/api/diagrams/"+diagramID+"/comments/"+shape.ID+"/read",
			commentMarkReadRequest{LastCommentID: commentID}, nil)
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	})
}

// Аватарки пользователя: загрузка PNG сжимается в JPEG 100x100, отдаётся
// только авторизованным, замена и удаление работают, лимиты размера действуют.
func TestIntegration_Avatar(t *testing.T) {
	truncateAllTest(t)

	c := newClient(t)
	me := c.createFakeUser()

	avatarURL := "/api/users/" + me.ID + "/avatar"

	t.Run("anonymous gets unauthorized", func(t *testing.T) {
		anon := newClient(t)

		resp, _ := anon.jsonDo(http.MethodGet, avatarURL, nil, nil)
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

		resp, _ = anon.uploadImage("/api/users/me/avatar", testPNG(t))
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	})

	t.Run("sets png and serves jpeg 100x100", func(t *testing.T) {
		resp, _ := c.uploadImage("/api/users/me/avatar", testPNG(t))
		require.Equal(t, http.StatusNoContent, resp.StatusCode)

		resp, data := c.get(avatarURL)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "image/jpeg", resp.Header.Get("Content-Type"))
		assert.Contains(t, resp.Header.Get("Cache-Control"), "private")

		cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
		require.NoError(t, err)
		assert.Equal(t, "jpeg", format)
		assert.Equal(t, 100, cfg.Width)
		assert.Equal(t, 100, cfg.Height)
	})

	t.Run("replaces avatar", func(t *testing.T) {
		resp, _ := c.uploadImage("/api/users/me/avatar", pngOfSize(t, 8, 8))
		require.Equal(t, http.StatusNoContent, resp.StatusCode)

		resp, data := c.get(avatarURL)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.NotEmpty(t, data)
	})

	t.Run("rejects invalid file", func(t *testing.T) {
		resp, _ := c.uploadImage("/api/users/me/avatar", []byte("definitely not an image"))
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	})

	t.Run("rejects oversized file", func(t *testing.T) {
		resp, _ := c.uploadImage("/api/users/me/avatar", bytes.Repeat([]byte{0x50}, imageMaxFileSizeBytes+1024))
		assert.Equal(t, http.StatusRequestEntityTooLarge, resp.StatusCode)
	})

	t.Run("deletes avatar", func(t *testing.T) {
		resp, _ := c.jsonDo(http.MethodDelete, "/api/users/me/avatar", nil, nil)
		require.Equal(t, http.StatusNoContent, resp.StatusCode)

		resp, _ = c.get(avatarURL)
		assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	})
}

// Реальный санитайзер (bluemonday UGC): скрипты вырезаются из заголовка,
// текста шейпа и комментария, а ввод, от которого ничего не осталось, — 400.
func TestIntegration_TextSanitization(t *testing.T) {
	truncateAllTest(t)

	c := newClient(t)
	c.createFakeUser()

	t.Run("diagram title keeps text without script", func(t *testing.T) {
		var got diagramResponse
		resp, data := c.jsonDo(http.MethodPost, "/api/diagrams",
			diagramCreateRequest{Title: "hello<script>alert(1)</script>world"}, &got)
		require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)

		assert.NotContains(t, got.Diagram.Title, "<script>")
		assert.NotContains(t, got.Diagram.Title, "alert")
		assert.Contains(t, got.Diagram.Title, "hello")
		assert.Contains(t, got.Diagram.Title, "world")
	})

	diagramID := c.createDiagram("sanitize")

	t.Run("shape and comment keep text without script", func(t *testing.T) {
		shape := testShape(domain.NewID(), "S", "pre<script>alert(1)</script>post")

		resp, data := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
			shapeUpsertRequest{Shape: shape}, nil)
		require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

		info := c.diagramInfo(diagramID)
		require.Len(t, info.DiagramInfo.Shapes, 1)
		assert.NotContains(t, info.DiagramInfo.Shapes[0].Txt, "<script>")
		assert.Contains(t, info.DiagramInfo.Shapes[0].Txt, "pre")
		assert.Contains(t, info.DiagramInfo.Shapes[0].Txt, "post")

		var comment commentCreateResponse
		resp, data = c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/comments/"+shape.ID,
			commentCreateRequest{Text: "x<script>alert(1)</script>y"}, &comment)
		require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)
		assert.NotContains(t, comment.Comment.Text, "<script>")
		assert.Contains(t, comment.Comment.Text, "x")
		assert.Contains(t, comment.Comment.Text, "y")
	})

	t.Run("script-only input is rejected", func(t *testing.T) {
		const scriptOnly = "<script>alert(1)</script>"

		resp, _ := c.jsonDo(http.MethodPost, "/api/diagrams", diagramCreateRequest{Title: scriptOnly}, nil)
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

		shape := testShape(domain.NewID(), "S", scriptOnly)
		resp, _ = c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
			shapeUpsertRequest{Shape: shape}, nil)
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

		resp, _ = c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/comments/"+shape.ID,
			commentCreateRequest{Text: scriptOnly}, nil)
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	})
}

// Лимит запросов ключуется по X-Real-IP: один клиент за минуту получает 100
// ответов, 101-й — 429.
func TestIntegration_RateLimit(t *testing.T) {
	c := newClient(t)

	for range 100 {
		resp, data := c.jsonDo(http.MethodGet, "/api/features", nil, nil)
		require.NotEqual(t, http.StatusTooManyRequests, resp.StatusCode, "%s", data)
	}

	resp, data := c.jsonDo(http.MethodGet, "/api/features", nil, nil)
	assert.Equal(t, http.StatusTooManyRequests, resp.StatusCode, "%s", data)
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

	intruder := newClient(t)
	intruderUser := intruder.createFakeUser()

	diagramID := owner.createDiagram("shared")

	// Картинка владельца нужна VIEW-коллаборатору для чтения full-варианта.
	_, sharedImage := owner.uploadImage("/api/diagrams/"+diagramID+"/images", testPNG(t))
	require.NotEmpty(t, sharedImage.ID)

	// Шейп в чужой диаграмме: комментарий и связь на него из shared — 400.
	foreignDiagramID := owner.createDiagram("foreign")
	foreignShape := testShape(domain.NewID(), "S", "foreign")
	resp, data := owner.jsonDo(http.MethodPost, "/api/diagrams/"+foreignDiagramID+"/shapes",
		shapeUpsertRequest{Shape: foreignShape}, nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

	var strangerCollaboratorID string
	var viewShape shapeJSON

	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "non-members cannot access diagram endpoints",
			run: func(t *testing.T) {
				anon := newClient(t)
				tests := []struct {
					name   string
					client *e2eClient
					method string
					path   string
					body   any
					want   int
				}{
					{"anon get", anon, http.MethodGet, "/api/diagrams/" + diagramID, nil, http.StatusUnauthorized},
					{"anon list", anon, http.MethodGet, "/api/diagrams", nil, http.StatusUnauthorized},
					{"anon delete", anon, http.MethodDelete, "/api/diagrams/" + diagramID, nil, http.StatusUnauthorized},
					{"anon comment", anon, http.MethodPost, "/api/diagrams/" + diagramID + "/comments/" + foreignShape.ID, commentCreateRequest{Text: "no session"}, http.StatusUnauthorized},
					{"anon connection", anon, http.MethodPost, "/api/diagrams/" + diagramID + "/connections", connectionUpsertRequest{Connection: connectionJSON{FID: foreignShape.ID, TID: foreignShape.ID}}, http.StatusUnauthorized},
					{"stranger get", stranger, http.MethodGet, "/api/diagrams/" + diagramID, nil, http.StatusNotFound},
					{"stranger rename", stranger, http.MethodPatch, "/api/diagrams/" + diagramID + "/title", diagramSetTitleRequest{Title: "hacked"}, http.StatusNotFound},
					{"stranger shape", stranger, http.MethodPost, "/api/diagrams/" + diagramID + "/shapes", shapeUpsertRequest{Shape: testShape(domain.NewID(), "S", "intruder")}, http.StatusNotFound},
					{"stranger delete", stranger, http.MethodDelete, "/api/diagrams/" + diagramID, nil, http.StatusNotFound},
					{"stranger embed", stranger, http.MethodPost, "/api/diagrams/" + diagramID + "/embeds", nil, http.StatusNotFound},
					{"stranger comment", stranger, http.MethodPost, "/api/diagrams/" + diagramID + "/comments/" + foreignShape.ID, commentCreateRequest{Text: "intruder"}, http.StatusNotFound},
					{"stranger connection", stranger, http.MethodPost, "/api/diagrams/" + diagramID + "/connections", connectionUpsertRequest{Connection: connectionJSON{FID: foreignShape.ID, TID: foreignShape.ID}}, http.StatusNotFound},
				}
				for _, tt := range tests {
					resp, _ := tt.client.jsonDo(tt.method, tt.path, tt.body, nil)
					assert.Equal(t, tt.want, resp.StatusCode, tt.name)
				}

				resp, _ := anon.uploadImage("/api/diagrams/"+diagramID+"/images", testPNG(t))
				assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

				resp, _ = stranger.uploadImage("/api/diagrams/"+diagramID+"/images", testPNG(t))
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

				// Добавление по email запрещено: ищем только по нику.
				resp, _ = owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/collaborators",
					collaboratorUpsertRequest{UserNameOrEmail: "someone@example.com", Permission: "VIEW"}, nil)
				assert.Equal(t, http.StatusNotFound, resp.StatusCode)

				// Владелец не может удалить себя по своему userID.
				resp, _ = owner.jsonDo(http.MethodDelete,
					"/api/diagrams/"+diagramID+"/collaborators/"+ownerUser.ID, nil, nil)
				assert.Equal(t, http.StatusForbidden, resp.StatusCode)
			},
		},
		{
			name: "view collaborator can read but not edit",
			run: func(t *testing.T) {
				collab := owner.addCollaborator(diagramID, strangerUser.Username, "VIEW")
				strangerCollaboratorID = collab.ID
				assert.NotEmpty(t, strangerCollaboratorID)
				assert.Equal(t, strangerUser.Username, collab.UserName)
				assert.Equal(t, "VIEW", collab.Permission)

				info := stranger.diagramInfo(diagramID)
				assert.Equal(t, "VIEW", info.DiagramInfo.Permission)

				resp, _ = stranger.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
					shapeUpsertRequest{Shape: testShape(domain.NewID(), "S", "no-edit")}, nil)
				assert.Equal(t, http.StatusForbidden, resp.StatusCode)

				// VIEW комментирует и читает, но не грузит изображения и не создаёт связи.
				viewShape = testShape(domain.NewID(), "B", "viewer shape")
				resp, data := owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
					shapeUpsertRequest{Shape: viewShape}, nil)
				require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

				resp, data = stranger.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/comments/"+viewShape.ID,
					commentCreateRequest{Text: "view comment"}, nil)
				require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)

				var comments commentListResponse
				resp, _ = stranger.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/comments/"+viewShape.ID, nil, &comments)
				assert.Equal(t, http.StatusOK, resp.StatusCode)
				assert.Len(t, comments.Comments, 1)

				resp, _ = stranger.uploadImage("/api/diagrams/"+diagramID+"/images", testPNG(t))
				assert.Equal(t, http.StatusForbidden, resp.StatusCode)

				resp, _ = stranger.get("/api/diagrams/" + diagramID + "/images/" + sharedImage.ID + "/full")
				assert.Equal(t, http.StatusOK, resp.StatusCode)

				resp, _ = stranger.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/connections",
					connectionUpsertRequest{Connection: connectionJSON{FID: viewShape.ID, TID: viewShape.ID}}, nil)
				assert.Equal(t, http.StatusForbidden, resp.StatusCode)
			},
		},
		{
			name: "edit collaborator can edit but not manage",
			run: func(t *testing.T) {
				editorShape := testShape(domain.NewID(), "B", "edited by collaborator")

				owner.addCollaborator(diagramID, strangerUser.Username, "EDIT")

				resp, _ := stranger.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
					shapeUpsertRequest{Shape: editorShape}, nil)
				require.Equal(t, http.StatusNoContent, resp.StatusCode)

				info := stranger.diagramInfo(diagramID)
				assert.Equal(t, "EDIT", info.DiagramInfo.Permission)
				require.Len(t, info.DiagramInfo.Shapes, 2)
				assert.Contains(t, []string{info.DiagramInfo.Shapes[0].ID, info.DiagramInfo.Shapes[1].ID}, editorShape.ID)

				// EDIT грузит изображения.
				resp, uploaded := stranger.uploadImage("/api/diagrams/"+diagramID+"/images", testPNG(t))
				assert.Equal(t, http.StatusOK, resp.StatusCode)
				assert.NotEmpty(t, uploaded.ID)

				// Добавлять коллабораторов может только владелец.
				resp, _ = stranger.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/collaborators",
					collaboratorUpsertRequest{UserNameOrEmail: intruderUser.Username, Permission: "VIEW"}, nil)
				assert.Equal(t, http.StatusForbidden, resp.StatusCode)

				// Ссылки на сущности чужой диаграммы — 400.
				resp, _ = stranger.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/comments/"+foreignShape.ID,
					commentCreateRequest{Text: "foreign shape"}, nil)
				assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

				resp, _ = stranger.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/connections",
					connectionUpsertRequest{Connection: connectionJSON{FID: editorShape.ID, TID: foreignShape.ID}}, nil)
				assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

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

// Редактирование диаграммы через HTTP: шейпы, связи и комментарии.
func TestIntegration_DiagramEditing(t *testing.T) {
	truncateAllTest(t)

	c := newClient(t)
	c.createFakeUser()

	diagramID := c.createDiagram("editing")

	rect := testShape(domain.NewID(), "S", "rect")
	box := testShape(domain.NewID(), "B", "box")
	note := testShape(domain.NewID(), "T", "note")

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
				info := c.diagramInfo(diagramID)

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

				info := c.diagramInfo(diagramID)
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
		assert.Equal(t, int32(4), got.Width)
		assert.Equal(t, int32(4), got.Height)
		assert.True(t, strings.HasPrefix(got.Pv, "data:image/jpeg;base64,"), "preview must be a jpeg data URL")

		uploadedID = got.ID

		// Оригинал и full-вариант пишутся в хранилище синхронно, до ответа.
		count, err := storageBlobCount()
		require.NoError(t, err)
		assert.Equal(t, 2, count, "original and fullscreen variants are stored")
	})

	t.Run("serves original variant", func(t *testing.T) {
		require.NotEmpty(t, uploadedID)

		resp, data := c.get("/api/diagrams/" + diagramID + "/images/" + uploadedID + "/download")

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "image/png", resp.Header.Get("Content-Type"))
		assert.Contains(t, resp.Header.Get("Content-Disposition"), "attachment")
		assert.Equal(t, pngBytes, data)
	})

	t.Run("uploads jpeg", func(t *testing.T) {
		jpegBytes := testJPEG(t)

		resp, got := c.uploadImage("/api/diagrams/"+diagramID+"/images", jpegBytes)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "image/jpeg", got.Mime)
		assert.Equal(t, int32(4), got.Width)
		assert.Equal(t, int32(4), got.Height)

		resp, data := c.get("/api/diagrams/" + diagramID + "/images/" + got.ID + "/download")

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "image/jpeg", resp.Header.Get("Content-Type"))
		assert.Equal(t, jpegBytes, data)
	})

	t.Run("full variant is downscaled for large images", func(t *testing.T) {
		big := bigPNG(t)

		_, uploaded := c.uploadImage("/api/diagrams/"+diagramID+"/images", big)
		require.NotEmpty(t, uploaded.ID)

		// download — оригинал без изменений.
		resp, original := c.get("/api/diagrams/" + diagramID + "/images/" + uploaded.ID + "/download")

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, big, original)

		// full — уменьшенная копия: ширина ужата до лимита fullscreen.
		resp, full := c.get("/api/diagrams/" + diagramID + "/images/" + uploaded.ID + "/full")

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "image/png", resp.Header.Get("Content-Type"))
		assert.Contains(t, resp.Header.Get("Content-Disposition"), "inline")
		assert.NotEqual(t, big, full)

		cfg, _, err := image.DecodeConfig(bytes.NewReader(full))
		require.NoError(t, err)
		assert.Equal(t, fullscreenMaxSidePx, cfg.Width)
	})

	t.Run("image shape carries preview", func(t *testing.T) {
		require.NotEmpty(t, uploadedID)

		imageShape := testShape(domain.NewID(), "I", "picture")
		imageShape.Img = uploadedID

		resp, _ := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
			shapeUpsertRequest{Shape: imageShape}, nil)
		require.Equal(t, http.StatusNoContent, resp.StatusCode)

		info := c.diagramInfo(diagramID)

		var found *shapeJSON
		for i := range info.DiagramInfo.Shapes {
			if info.DiagramInfo.Shapes[i].ID == imageShape.ID {
				found = &info.DiagramInfo.Shapes[i]
			}
		}
		require.NotNil(t, found)
		assert.NotEmpty(t, found.Pv)
	})

	t.Run("rejects image above pixel limit", func(t *testing.T) {
		resp, _ := c.uploadImage("/api/diagrams/"+diagramID+"/images", pngOfSize(t, 400, 400))
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	})

	t.Run("unknown image id is not found", func(t *testing.T) {
		resp, _ := c.get("/api/diagrams/" + diagramID + "/images/" + domain.NewID() + "/download")
		assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	})

	t.Run("image from another diagram is not found", func(t *testing.T) {
		otherID := c.createDiagram("other images")

		_, other := c.uploadImage("/api/diagrams/"+otherID+"/images", pngBytes)
		require.NotEmpty(t, other.ID)

		resp, _ := c.get("/api/diagrams/" + diagramID + "/images/" + other.ID + "/download")
		assert.Equal(t, http.StatusNotFound, resp.StatusCode)

		// Image-шейп с картинкой чужой диаграммы — 400.
		foreignImageShape := testShape(domain.NewID(), "I", "foreign picture")
		foreignImageShape.Img = other.ID

		resp, _ = c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
			shapeUpsertRequest{Shape: foreignImageShape}, nil)
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

		// Убираем вторую диаграмму: финальная проверка ждёт пустое хранилище.
		resp, _ = c.jsonDo(http.MethodDelete, "/api/diagrams/"+otherID, nil, nil)
		require.Equal(t, http.StatusNoContent, resp.StatusCode)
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

	t.Run("rejects upload without file field", func(t *testing.T) {
		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		require.NoError(t, writer.WriteField("note", "no file"))
		require.NoError(t, writer.Close())

		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost,
			c.baseURL+"/api/diagrams/"+diagramID+"/images", body)
		require.NoError(t, err)
		req.Header.Set("Content-Type", writer.FormDataContentType())

		resp, data := c.do(req)
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode, "%s", data)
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

	var first embedResponse

	t.Run("creates embed with token", func(t *testing.T) {
		resp, data := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/embeds", nil, &first)
		require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)
		assert.True(t, first.Embed.IsActive)
		assert.Len(t, first.Embed.EmbedCode, domain.EmbedTokenLength)
	})

	t.Run("public embed data without session", func(t *testing.T) {
		// Отдельный клиент без cookie: ручка обязана работать анонимно.
		public := newClient(t)

		var data diagramInfoResponse
		resp, raw := public.jsonDo(http.MethodGet, "/api/embed/"+first.Embed.EmbedCode, nil, &data)
		require.Equal(t, http.StatusOK, resp.StatusCode, "%s", raw)
		assert.Equal(t, diagramID, data.DiagramInfo.ID)

		// Картинка по публичному токену: embed отдаёт только вариант full,
		// 4x4 не уменьшается, поэтому байты совпадают с оригиналом.
		resp, raw = public.get("/api/embed/" + first.Embed.EmbedCode + "/images/" + uploaded.ID + "/full")
		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "image/png", resp.Header.Get("Content-Type"))
		assert.Equal(t, pngBytes, raw)

		// Оригинал по публичному токену недоступен: embed отдаёт только full.
		resp, _ = public.get("/api/embed/" + first.Embed.EmbedCode + "/images/" + uploaded.ID + "/download")
		assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	})

	var second embedResponse

	t.Run("public views are counted and embed codes differ", func(t *testing.T) {
		resp, data := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/embeds", nil, &second)
		require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)
		assert.NotEqual(t, first.Embed.EmbedCode, second.Embed.EmbedCode)

		public := newClient(t)
		for range 2 {
			resp, data = public.jsonDo(http.MethodGet, "/api/embed/"+second.Embed.EmbedCode, nil, nil)
			require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
		}

		var list embedListResponse
		resp, _ = c.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/embeds", nil, &list)
		require.Equal(t, http.StatusOK, resp.StatusCode)

		var found *embedInfoJSON
		for i := range list.Embeds {
			if list.Embeds[i].ID == second.Embed.ID {
				found = &list.Embeds[i]
			}
		}
		require.NotNil(t, found)
		assert.Equal(t, int32(2), found.ViewsCount)
	})

	t.Run("revoked embed token is not found", func(t *testing.T) {
		resp, data := c.jsonDo(http.MethodDelete,
			"/api/diagrams/"+diagramID+"/embeds/"+second.Embed.ID, nil, nil)
		require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

		resp, _ = newClient(t).jsonDo(http.MethodGet, "/api/embed/"+second.Embed.EmbedCode, nil, nil)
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

				info := c.diagramInfo(importedID)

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
			name: "non-owner access is rejected",
			run: func(t *testing.T) {
				anon := newClient(t)
				tests := []struct {
					name   string
					client *e2eClient
					path   string
					want   int
				}{
					{"anonymous list", anon, "/api/diagrams/" + diagramID + "/embeds", http.StatusUnauthorized},
					{"anonymous get", anon, "/api/diagrams/" + diagramID + "/embeds/" + first.Embed.ID, http.StatusUnauthorized},
					{"stranger list", stranger, "/api/diagrams/" + diagramID + "/embeds", http.StatusNotFound},
					{"stranger get", stranger, "/api/diagrams/" + diagramID + "/embeds/" + first.Embed.ID, http.StatusNotFound},
				}
				for _, tt := range tests {
					resp, _ := tt.client.jsonDo(http.MethodGet, tt.path, nil, nil)
					assert.Equal(t, tt.want, resp.StatusCode, tt.name)
				}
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
			name: "non-members are rejected",
			run: func(t *testing.T) {
				anon := newClient(t)
				tests := []struct {
					name   string
					client *e2eClient
					path   string
					want   int
				}{
					{"anonymous stat", anon, "/api/diagrams/" + diagramID + "/stat", http.StatusUnauthorized},
					{"anonymous onlineUsers", anon, "/api/diagrams/" + diagramID + "/onlineUsers", http.StatusUnauthorized},
					{"stranger stat", stranger, "/api/diagrams/" + diagramID + "/stat", http.StatusNotFound},
					{"stranger onlineUsers", stranger, "/api/diagrams/" + diagramID + "/onlineUsers", http.StatusNotFound},
				}
				for _, tt := range tests {
					resp, _ := tt.client.jsonDo(http.MethodGet, tt.path, nil, nil)
					assert.Equal(t, tt.want, resp.StatusCode, tt.name)
				}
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
				owner.addCollaborator(diagramID, strangerUser.Username, "VIEW")

				resp, _ := stranger.jsonDo(http.MethodGet, "/api/diagrams/"+diagramID+"/onlineUsers", nil, nil)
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
				info := c.diagramInfo(diagramID)
				require.Len(t, info.DiagramInfo.Shapes, 3)

				// Один шейп заменяется, второй новый: суммарно было бы 4.
				resp, _ := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes/batch",
					shapeBatchUpsertRequest{Shapes: []shapeJSON{info.DiagramInfo.Shapes[0], imageShape()}}, nil)
				assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

				// Отклонённый батч не оставляет после себя ни одного шейпа.
				info = c.diagramInfo(diagramID)
				assert.Len(t, info.DiagramInfo.Shapes, 3)
			},
		},
		{
			name: "replacing existing image shapes does not consume the limit",
			run: func(t *testing.T) {
				info := c.diagramInfo(diagramID)
				require.Len(t, info.DiagramInfo.Shapes, 3)

				resp, _ := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes/batch",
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

				info := c.diagramInfo(diagramID)
				require.Len(t, info.DiagramInfo.Shapes, 4)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}

// Логаут удаляет сессию на сервере, а не только стирает cookie в браузере:
// повтор старой cookie получает 401, а вторая сессия того же пользователя
// продолжает работать. Прогрев /me перед логаутом проверяет инвалидацию кэша.
func TestIntegration_SessionLogoutReplay(t *testing.T) {
	stack := startEmailStack(t)
	truncateAllTestIn(t, stack.storageDir)

	const (
		email    = "logout-replay@example.com"
		username = "logoutreplay"
	)

	first := newClientFor(t, stack.baseURL, stack.wsPort)
	second := newClientFor(t, stack.baseURL, stack.wsPort)

	var userID string

	t.Run("activate creates first session", func(t *testing.T) {
		var got userRegisterResponse
		resp, data := first.jsonDo(http.MethodPost, "/api/users/register",
			userRegisterRequest{Email: email, Username: username, CaptchaToken: "test"}, &got)
		require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)

		userID = got.ID

		resp, data = first.jsonDo(http.MethodPost, "/api/users/activate",
			userActivateRequest{UserID: userID, Code: testActivateCode(t, userID)}, nil)
		require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

		// GET /me прогревает кэш сессий: logout обязан инвалидировать и его.
		resp, data = first.jsonDo(http.MethodGet, "/api/users/me", nil, nil)
		require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
	})

	firstCookie := first.sessionCookie()

	t.Run("login creates second independent session", func(t *testing.T) {
		resp, data := second.jsonDo(http.MethodPost, "/api/users/login",
			userLoginRequest{Email: email, CaptchaToken: "test"}, nil)
		require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

		resp, data = second.jsonDo(http.MethodPost, "/api/users/login/verify",
			userLoginVerifyRequest{Email: email, Code: testAuthCode(t, email)}, nil)
		require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

		resp, data = second.jsonDo(http.MethodGet, "/api/users/me", nil, nil)
		require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
	})

	t.Run("logout clears cookie and kills only its session", func(t *testing.T) {
		resp, data := first.jsonDo(http.MethodDelete, "/api/users/logout", nil, nil)
		require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

		var cleared *http.Cookie
		for _, cookie := range resp.Cookies() {
			if cookie.Name == "KLUBOK_SID" {
				cleared = cookie
			}
		}
		require.NotNil(t, cleared, "logout must clear the session cookie")
		assert.Empty(t, cleared.Value)
		assert.True(t, cleared.MaxAge < 0 || cleared.Expires.Before(time.Now()))

		// Старая cookie не принимается даже в обход cookie-jar: сессия удалена
		// на сервере, а не только стёрта в браузере.
		replay := newClientFor(t, stack.baseURL, stack.wsPort)
		req, err := http.NewRequestWithContext(context.Background(),
			http.MethodGet, stack.baseURL+"/api/users/me", nil)
		require.NoError(t, err)
		req.AddCookie(&http.Cookie{Name: "KLUBOK_SID", Value: firstCookie})

		resp, _ = replay.do(req)
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

		// Вторая сессия того же пользователя продолжает работать.
		resp, _ = second.jsonDo(http.MethodGet, "/api/users/me", nil, nil)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})
}

// Одновременные загрузки одинакового содержимого не повреждают блоб:
// каждая получает свою строку images, а файлы в хранилище общие.
func TestIntegration_ImageConcurrentSameContent(t *testing.T) {
	truncateAllTest(t)

	c := newClient(t)
	c.createFakeUser()

	diagramID := c.createDiagram("concurrent uploads")
	pngBytes := testPNG(t)

	const uploads = 4

	type uploadResult struct {
		idx    int
		status int
		body   []byte
		err    error
	}

	results := make(chan uploadResult, uploads)

	for i := range uploads {
		go func(idx int) {
			req, err := newImageUploadRequest(c.baseURL, "/api/diagrams/"+diagramID+"/images", "concurrent.png", pngBytes)
			if err != nil {
				results <- uploadResult{idx: idx, err: err}
				return
			}
			req.Header.Set("X-Real-IP", c.ip)

			resp, err := c.client.Do(req)
			if err != nil {
				results <- uploadResult{idx: idx, err: err}
				return
			}
			defer resp.Body.Close()

			data, err := io.ReadAll(resp.Body)
			results <- uploadResult{idx: idx, status: resp.StatusCode, body: data, err: err}
		}(i)
	}

	ids := make(map[string]struct{}, uploads)
	for range uploads {
		res := <-results
		require.NoError(t, res.err, "upload %d", res.idx)
		require.Equal(t, http.StatusOK, res.status, "upload %d: %s", res.idx, res.body)

		var got imageUploadResponse
		require.NoError(t, json.Unmarshal(res.body, &got), "upload %d", res.idx)
		require.NotEmpty(t, got.ID)

		_, duplicate := ids[got.ID]
		assert.False(t, duplicate, "upload %d returned duplicate id %s", res.idx, got.ID)
		ids[got.ID] = struct{}{}
	}

	count, err := storageBlobCount()
	require.NoError(t, err)
	assert.Equal(t, 2, count, "identical content must share original and fullscreen blobs")

	for id := range ids {
		resp, data := c.get("/api/diagrams/" + diagramID + "/images/" + id + "/download")
		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, pngBytes, data)
	}
}

// Удаление Image-шейпа удаляет строку images и освобождает блоб: после
// асинхронной очистки файлы исчезают, а вариант изображения отвечает 404.
func TestIntegration_ImageShapeDeleteCleansStorage(t *testing.T) {
	truncateAllTest(t)

	c := newClient(t)
	c.createFakeUser()

	diagramID := c.createDiagram("image shape delete")

	resp, uploaded := c.uploadImage("/api/diagrams/"+diagramID+"/images", testPNG(t))
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.NotEmpty(t, uploaded.ID)

	shape := testShape(domain.NewID(), "I", "picture")
	shape.Img = uploaded.ID

	resp, data := c.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
		shapeUpsertRequest{Shape: shape}, nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

	resp, _ = c.jsonDo(http.MethodDelete, "/api/diagrams/"+diagramID+"/shapes/"+shape.ID, nil, nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)

	waitStorageEmpty(t)

	resp, _ = c.get("/api/diagrams/" + diagramID + "/images/" + uploaded.ID + "/download")
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

// Клон диаграммы с изображением получает новые строки images с тем же блобом
// и новой ссылкой в Image-шейпе. Удаление клона не трогает файлы оригинала.
func TestIntegration_DiagramCloneImages(t *testing.T) {
	truncateAllTest(t)

	c := newClient(t)
	c.createFakeUser()

	sourceID := c.createDiagram("clone images")

	pngBytes := testPNG(t)

	_, uploaded := c.uploadImage("/api/diagrams/"+sourceID+"/images", pngBytes)
	require.NotEmpty(t, uploaded.ID)

	shape := testShape(domain.NewID(), "I", "picture")
	shape.Img = uploaded.ID

	resp, data := c.jsonDo(http.MethodPost, "/api/diagrams/"+sourceID+"/shapes",
		shapeUpsertRequest{Shape: shape}, nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

	var clone diagramResponse
	resp, data = c.jsonDo(http.MethodPost, "/api/diagrams/"+sourceID+"/clone", nil, &clone)
	require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)

	cloneID := clone.Diagram.ID

	info := c.diagramInfo(cloneID)
	require.Len(t, info.DiagramInfo.Shapes, 1)

	cloned := info.DiagramInfo.Shapes[0]
	assert.NotEqual(t, uploaded.ID, cloned.Img, "clone must reference its own images row")
	assert.NotEmpty(t, cloned.Pv, "cloned image shape must carry a preview")

	resp, _ = c.get("/api/diagrams/" + cloneID + "/images/" + cloned.Img + "/full")
	require.Equal(t, http.StatusOK, resp.StatusCode)

	count, err := storageBlobCount()
	require.NoError(t, err)
	assert.Equal(t, 2, count, "clone must reuse the blobs without copying files")

	resp, _ = c.jsonDo(http.MethodDelete, "/api/diagrams/"+cloneID, nil, nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)

	// Очиститель обрабатывает задачи по очереди: удаляем диаграмму с другим
	// блобом и ждём, пока её файлы исчезнут. Значит, задача от клона уже
	// обработана, а общие файлы оригинала остались.
	sentinelID := c.createDiagram("cleanup sentinel")
	_, sentinelImage := c.uploadImage("/api/diagrams/"+sentinelID+"/images", testJPEG(t))
	require.NotEmpty(t, sentinelImage.ID)

	resp, _ = c.jsonDo(http.MethodDelete, "/api/diagrams/"+sentinelID, nil, nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)

	require.Eventually(t, func() bool {
		count, err := storageBlobCount()
		return err == nil && count == 2
	}, 5*time.Second, 100*time.Millisecond, "clone cleanup must keep blobs referenced by the original")

	resp, _ = c.get("/api/diagrams/" + sourceID + "/images/" + uploaded.ID + "/full")
	require.Equal(t, http.StatusOK, resp.StatusCode)

	resp, _ = c.jsonDo(http.MethodDelete, "/api/diagrams/"+sourceID, nil, nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	waitStorageEmpty(t)
}

// Публичный embed: preview в шейпах есть, непрочитанные комментарии для
// анонима нулевые при сохранённом общем счётчике, а изображения ограничены
// диаграммой токена и активностью самого токена.
func TestIntegration_EmbedPublicAccess(t *testing.T) {
	truncateAllTest(t)

	owner := newClient(t)
	owner.createFakeUser()

	diagramID := owner.createDiagram("embed access")

	_, uploaded := owner.uploadImage("/api/diagrams/"+diagramID+"/images", testPNG(t))
	require.NotEmpty(t, uploaded.ID)

	imageShape := testShape(domain.NewID(), "I", "picture")
	imageShape.Img = uploaded.ID

	resp, data := owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
		shapeUpsertRequest{Shape: imageShape}, nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

	commented := testShape(domain.NewID(), "S", "commented")

	resp, data = owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/shapes",
		shapeUpsertRequest{Shape: commented}, nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

	resp, data = owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/comments/"+commented.ID,
		commentCreateRequest{Text: "hello"}, &commentCreateResponse{})
	require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)

	var embed embedResponse
	resp, data = owner.jsonDo(http.MethodPost, "/api/diagrams/"+diagramID+"/embeds", nil, &embed)
	require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)
	token := embed.Embed.EmbedCode

	otherID := owner.createDiagram("embed foreign")
	_, foreignImage := owner.uploadImage("/api/diagrams/"+otherID+"/images", testJPEG(t))
	require.NotEmpty(t, foreignImage.ID)

	public := newClient(t)

	t.Run("data gives preview and comment stats without unread", func(t *testing.T) {
		var got diagramInfoResponse
		resp, data := public.jsonDo(http.MethodGet, "/api/embed/"+token, nil, &got)
		require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)

		var foundImage, foundCommented bool
		for _, shape := range got.DiagramInfo.Shapes {
			switch shape.ID {
			case imageShape.ID:
				foundImage = true
				assert.NotEmpty(t, shape.Pv, "embed must include image preview")
			case commented.ID:
				foundCommented = true
			}
		}
		assert.True(t, foundImage)
		assert.True(t, foundCommented)

		require.Len(t, got.DiagramInfo.ShapeCommentStats, 1)
		assert.Equal(t, commented.ID, got.DiagramInfo.ShapeCommentStats[0].ShapeID)
		assert.Equal(t, int32(1), got.DiagramInfo.ShapeCommentStats[0].CommentCount)
		assert.Zero(t, got.DiagramInfo.ShapeCommentStats[0].UnreadCount)
	})

	tests := []struct {
		name string
		path string
		want int
	}{
		{
			name: "preview variant is rejected",
			path: "/api/embed/" + token + "/images/" + uploaded.ID + "/preview",
			want: http.StatusBadRequest,
		},
		{
			name: "image of another diagram is not found",
			path: "/api/embed/" + token + "/images/" + foreignImage.ID + "/full",
			want: http.StatusNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, _ := public.get(tt.path)
			assert.Equal(t, tt.want, resp.StatusCode)
		})
	}

	t.Run("revoked token image is not found", func(t *testing.T) {
		resp, data := owner.jsonDo(http.MethodDelete,
			"/api/diagrams/"+diagramID+"/embeds/"+embed.Embed.ID, nil, nil)
		require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", data)

		resp, _ = public.get("/api/embed/" + token + "/images/" + uploaded.ID + "/full")
		assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	})
}

// Невалидный шейп в JSON-импорте отклоняется с 400, и диаграмма не создаётся
// (раньше битый шейп молча пропускался, а импорт продолжался).
func TestIntegration_DiagramImportValidation(t *testing.T) {
	truncateAllTest(t)

	c := newClient(t)
	c.createFakeUser()

	valid := testShape(domain.NewID(), "S", "ok")

	withImg := func(shape shapeJSON, img string) shapeJSON {
		shape.Img = img

		return shape
	}

	tests := []struct {
		name string
		bad  shapeJSON
	}{
		{
			name: "image shape with invalid img",
			bad:  withImg(testShape(domain.NewID(), "I", "picture"), "not-a-ulid"),
		},
		{
			name: "non-image shape with img",
			bad:  withImg(testShape(domain.NewID(), "S", "plain"), domain.NewID()),
		},
		{
			name: "unknown shape type",
			bad:  testShape(domain.NewID(), "X", "unknown"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, data := c.jsonDo(http.MethodPost, "/api/diagrams/import",
				diagramImportRequest{
					Title:       "invalid import",
					Shapes:      []shapeJSON{valid, tt.bad},
					Connections: []connectionJSON{},
				}, nil)
			assert.Equal(t, http.StatusBadRequest, resp.StatusCode, "%s", data)

			var list diagramListResponse
			resp, _ = c.jsonDo(http.MethodGet, "/api/diagrams", nil, &list)
			require.Equal(t, http.StatusOK, resp.StatusCode)
			assert.Empty(t, list.Diagrams, "rejected import must not create a diagram")
		})
	}
}
