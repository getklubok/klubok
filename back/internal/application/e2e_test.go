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
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/domain"
	"klubok/internal/integrationtest"
)

// Стек приложения с real-зависимостями (Postgres через testcontainers,
// локальное хранилище во временном каталоге) поднимается один раз на пакет:
// buildApp регистрирует /metrics в глобальном http.DefaultServeMux, поэтому
// второй стек в том же бинарнике невозможен. Изоляция тестов — TruncateAll.
var (
	testDB     *integrationtest.Postgres
	testSrv    *httptest.Server
	storageDir string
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

	return m.Run()
}

// setTestEnv делает окружение теста герметичным: задаёт все переменные
// конфигурации, влияющие на поведение. Без этого тест наследует .envrc
// разработчика (direnv): например, FEATURE_AUTH_EMAIL_ENABLED=true при
// FEATURE_FAKE_AUTO_ACCOUNTS_ENABLED=false валит валидацию конфига и весь
// пакет — контейнер здесь ни при чём.
func setTestEnv(pg *integrationtest.Postgres) {
	envs := map[string]string{
		"ENVIRONMENT":                           "local",
		"LOG_LEVEL":                             "error",
		"APP_BASE_URL":                          "http://localhost",
		"HTTP_PORT":                             "0",
		"HTTP_CORS_ENABLED":                     "false",
		"HTTP_CORS_ALLOW_ORIGINS":               "http://localhost:5173",
		"HTTP_CORS_ALLOW_CREDENTIALS":           "false",
		"COOKIE_NAME":                           "KLUBOK_SID",
		"COOKIE_EXPIRES_DAYS":                   "365",
		"COOKIE_SECURE":                         "false",
		"COOKIE_DOMAIN":                         "",
		"WEBSOCKET_PORT":                        "0",
		"STORAGE_PROVIDER":                      "local",
		"STORAGE_LOCAL_PATH":                    storageDir,
		"IMAGE_MAX_FILE_SIZE":                   "2097152",
		"IMAGE_MAX_PIXELS":                      "12000000",
		"IMAGE_PREVIEW_MAX_SIDE_PX":             "250",
		"IMAGE_FULLSCREEN_MAX_SIDE_PX":          "2048",
		"DIAGRAM_MAX_IMAGE_SHAPES":              "50",
		"METRICS_PORT":                          "0",
		"TRACER_ENABLED":                        "false",
		"FEATURE_FAKE_AUTO_ACCOUNTS_ENABLED":    "true",
		"FEATURE_AUTH_EMAIL_ENABLED":            "false",
		"FEATURE_AUTH_SSO_ENABLED":              "false",
		"FEATURE_CAPTCHA_ENABLED":               "false",
		"FEATURE_STATIC_CLAIMS_ENABLED":         "false",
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

// e2eClient — HTTP-клиент с cookie-jar: сценарии ведут себя как браузер.
type e2eClient struct {
	t      *testing.T
	client *http.Client
}

func newClient(t *testing.T) *e2eClient {
	t.Helper()

	jar, err := cookiejar.New(nil)
	require.NoError(t, err)

	return &e2eClient{t: t, client: &http.Client{Jar: jar}}
}

func (c *e2eClient) do(req *http.Request) (*http.Response, []byte) {
	c.t.Helper()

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

	req, err := http.NewRequestWithContext(context.Background(), method, testSrv.URL+path, body)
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

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, testSrv.URL+path, body)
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

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, testSrv.URL+"/api/users/fake", nil)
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

// truncateAllTest очищает таблицы после теста.
func truncateAllTest(t *testing.T) {
	t.Helper()

	t.Cleanup(func() {
		if err := testDB.TruncateAll(context.Background()); err != nil {
			t.Errorf("truncate tables: %v", err)
		}
	})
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

// storageBlobCount возвращает число blob-файлов в локальном хранилище.
func storageBlobCount(t *testing.T) int {
	t.Helper()

	count := 0

	err := filepath.WalkDir(storageDir, func(_ string, d os.DirEntry, err error) error {
		require.NoError(t, err)

		if d.IsDir() {
			return nil
		}

		count++

		return nil
	})
	require.NoError(t, err)

	return count
}

// waitStorageEmpty ждёт, пока очиститель удалит файлы из хранилища.
func waitStorageEmpty(t *testing.T) {
	t.Helper()

	require.Eventually(t, func() bool {
		return storageBlobCount(t) == 0
	}, 5*time.Second, 100*time.Millisecond, "storage files were not cleaned up")
}

// --- ответы API (минимальные срезы схем openapi) ---

type userMeResponse struct {
	ID       string `json:"id"`
	Email    string `json:"email"`
	Username string `json:"username"`
	IsFake   bool   `json:"isFake"`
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

type diagramInfoResponse struct {
	DiagramInfo struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	} `json:"diagramInfo"`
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

type embedDataResponse struct {
	DiagramInfo struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	} `json:"diagramInfo"`
}

// --- тесты ---

func TestIntegration_Health(t *testing.T) {
	truncateAllTest(t)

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
		resp, _ := c.jsonDo(http.MethodGet, "/api/users/me", nil, nil)
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	})

	t.Run("fake account creates session", func(t *testing.T) {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, testSrv.URL+"/api/users/fake", nil)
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
				// не находит запись, поэтому даже владелец получает 403, а не 404.
				assert.Equal(t, http.StatusForbidden, resp.StatusCode, "deleted diagram must be inaccessible even for its owner")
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

	t.Run("uploads png", func(t *testing.T) {
		resp, got := c.uploadImage("/api/diagrams/"+diagramID+"/images", pngBytes)

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.NotEmpty(t, got.ID)
		assert.Equal(t, "test.png", got.OriginalName)
		assert.Equal(t, "image/png", got.Mime)
	})

	t.Run("serves original variant", func(t *testing.T) {
		_, uploaded := c.uploadImage("/api/diagrams/"+diagramID+"/images", pngBytes)

		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet,
			testSrv.URL+"/api/diagrams/"+diagramID+"/images/"+uploaded.ID+"/download", nil)
		require.NoError(t, err)

		resp, data := c.do(req)

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "image/png", resp.Header.Get("Content-Type"))
		assert.Equal(t, pngBytes, data)
	})

	t.Run("diagram delete cleans storage files", func(t *testing.T) {
		_, uploaded := c.uploadImage("/api/diagrams/"+diagramID+"/images", pngBytes)
		require.NotEmpty(t, uploaded.ID)

		require.Eventually(t, func() bool {
			return storageBlobCount(t) > 0
		}, 5*time.Second, 100*time.Millisecond, "uploaded image files are missing in storage")

		resp, _ := c.jsonDo(http.MethodDelete, "/api/diagrams/"+diagramID, nil, nil)
		require.Equal(t, http.StatusNoContent, resp.StatusCode)

		waitStorageEmpty(t)
	})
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

		// Публичная ручка не требует сессии.
		var data embedDataResponse
		resp, _ = c.jsonDo(http.MethodGet, "/api/embed/"+token, nil, &data)

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, diagramID, data.DiagramInfo.ID)

		// Картинка по публичному токену: embed отдаёт только вариант full.
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet,
			testSrv.URL+"/api/embed/"+token+"/images/"+uploaded.ID+"/full", nil)
		require.NoError(t, err)

		resp, raw := c.do(req)

		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.NotEmpty(t, raw)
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
