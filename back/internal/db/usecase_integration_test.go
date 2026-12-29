//go:build integration && postgres

package db

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/db/sqlc"
	"klubok/internal/domain"
	"klubok/internal/integrationtest"
)

const testTimeout = 30 * time.Second

// Контейнер с БД поднимается один раз на пакет и используется всеми тестами.
var (
	testDB  *integrationtest.Postgres
	testCtx context.Context
)

func TestMain(m *testing.M) {
	ctx := context.Background()

	pg, err := integrationtest.StartPostgres(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "integration setup:", err)
		os.Exit(1)
	}

	testDB = pg

	code := m.Run()
	pg.Terminate(ctx)

	os.Exit(code)
}

// setup возвращает UseCase на пуле тестовой БД и регистрирует очистку таблиц
// после теста.
func setup(t *testing.T) *UseCase {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	testCtx = ctx

	t.Cleanup(func() {
		defer cancel()

		if err := testDB.TruncateAll(testCtx); err != nil {
			t.Errorf("truncate tables: %v", err)
		}
	})

	return NewUseCase(testDB.Pool(), sqlc.New(testDB.Pool()))
}

// createUser создаёт пользователя, privacy log для него пишет сам UseCase.
func createUser(t *testing.T, uc *UseCase, email string) sqlc.User {
	t.Helper()

	params := sqlc.UserCreateParams{
		ID:       domain.NewID(),
		Email:    email,
		Username: email,
		IsFake:   false,
	}

	user, err := uc.UserCreate(testCtx, params, sqlc.PrivacyLogCreateParams{
		UserID:         params.ID,
		Ip:             "127.0.0.1",
		PrivacyVersion: "1.0",
	})
	require.NoError(t, err)

	return user
}

// createDiagram создаёт диаграмму с владельцем.
func createDiagram(t *testing.T, uc *UseCase, userID, title string) string {
	t.Helper()

	diagramID := domain.NewID()

	_, err := uc.DiagramCreate(testCtx, diagramID, title, sqlc.DiagramCollaboratorUpsertParams{
		ID:         domain.NewID(),
		DiagramID:  diagramID,
		UserID:     userID,
		Permission: domain.DiagramCollaboratorPermissionOwner,
	})
	require.NoError(t, err)

	return diagramID
}

func TestIntegration_UserCreate(t *testing.T) {
	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "creates user and privacy log in one transaction",
			run: func(t *testing.T) {
				uc := setup(t)

				params := sqlc.UserCreateParams{
					ID:       domain.NewID(),
					Email:    "user-create@example.com",
					Username: "user-create",
					IsFake:   false,
				}

				user, err := uc.UserCreate(testCtx, params, sqlc.PrivacyLogCreateParams{
					UserID:         params.ID,
					Ip:             "127.0.0.1",
					PrivacyVersion: "1.0",
				})
				require.NoError(t, err)

				assert.Equal(t, params.ID, user.ID)
				assert.Equal(t, params.Email, user.Email)
				assert.Equal(t, params.Username, user.Username)
				assert.False(t, user.IsFake)

				var email, username string
				var isFake bool
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT email, username, is_fake FROM users WHERE id = $1", params.ID,
				).Scan(&email, &username, &isFake)
				require.NoError(t, err)

				assert.Equal(t, params.Email, email)
				assert.Equal(t, params.Username, username)
				assert.False(t, isFake)

				var privacyRecords int
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM privacy_log WHERE user_id = $1", params.ID,
				).Scan(&privacyRecords)
				require.NoError(t, err)

				assert.Equal(t, 1, privacyRecords)
			},
		},
		{
			name: "duplicate email rolls back the whole transaction",
			run: func(t *testing.T) {
				uc := setup(t)

				first := sqlc.UserCreateParams{
					ID:       domain.NewID(),
					Email:    "user-dup@example.com",
					Username: "user-dup",
					IsFake:   false,
				}

				_, err := uc.UserCreate(testCtx, first, sqlc.PrivacyLogCreateParams{
					UserID:         first.ID,
					Ip:             "127.0.0.1",
					PrivacyVersion: "1.0",
				})
				require.NoError(t, err)

				duplicate := first
				duplicate.ID = domain.NewID()
				duplicate.Username = "user-dup-other"

				_, err = uc.UserCreate(testCtx, duplicate, sqlc.PrivacyLogCreateParams{
					UserID:         duplicate.ID,
					Ip:             "127.0.0.1",
					PrivacyVersion: "1.0",
				})
				require.ErrorIs(t, err, domain.ErrUserAlreadyExists)

				// Откатившаяся транзакция не оставила ни пользователя, ни privacy log.
				var users, privacyRecords int

				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM users WHERE id = $1", duplicate.ID,
				).Scan(&users)
				require.NoError(t, err)

				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM privacy_log WHERE user_id = $1", duplicate.ID,
				).Scan(&privacyRecords)
				require.NoError(t, err)

				assert.Zero(t, users)
				assert.Zero(t, privacyRecords)
			},
		},
		{
			name: "duplicate username rolls back the whole transaction",
			run: func(t *testing.T) {
				uc := setup(t)

				first := sqlc.UserCreateParams{
					ID:       domain.NewID(),
					Email:    "user-username-dup@example.com",
					Username: "user-username-dup",
					IsFake:   false,
				}

				_, err := uc.UserCreate(testCtx, first, sqlc.PrivacyLogCreateParams{
					UserID:         first.ID,
					Ip:             "127.0.0.1",
					PrivacyVersion: "1.0",
				})
				require.NoError(t, err)

				// username UNIQUE CITEXT: тот же username при другом email тоже
				// должен уронить транзакцию и не оставить ни пользователя, ни privacy log.
				duplicate := first
				duplicate.ID = domain.NewID()
				duplicate.Email = "user-username-dup-other@example.com"

				_, err = uc.UserCreate(testCtx, duplicate, sqlc.PrivacyLogCreateParams{
					UserID:         duplicate.ID,
					Ip:             "127.0.0.1",
					PrivacyVersion: "1.0",
				})
				require.ErrorIs(t, err, domain.ErrUserAlreadyExists)

				var users, privacyRecords int

				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM users WHERE id = $1", duplicate.ID,
				).Scan(&users)
				require.NoError(t, err)

				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM privacy_log WHERE user_id = $1", duplicate.ID,
				).Scan(&privacyRecords)
				require.NoError(t, err)

				assert.Zero(t, users)
				assert.Zero(t, privacyRecords)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}

func TestIntegration_UserCreateWithSSO(t *testing.T) {
	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "creates user, privacy log and sso identity in one transaction",
			run: func(t *testing.T) {
				uc := setup(t)

				params := sqlc.UserCreateParams{
					ID:       domain.NewID(),
					Email:    "sso-create@example.com",
					Username: "sso-create",
					IsFake:   false,
				}

				identity := sqlc.UserSSOIdentityCreateParams{
					ID:     domain.NewID(),
					Issuer: "https://accounts.example.com",
					Sub:    "sub-create",
				}

				user, err := uc.UserCreateWithSSO(testCtx, params, sqlc.PrivacyLogCreateParams{
					UserID:         params.ID,
					Ip:             "127.0.0.1",
					PrivacyVersion: "1.0",
				}, identity)
				require.NoError(t, err)

				assert.Equal(t, params.ID, user.ID)

				var users, privacyRecords, identities int

				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM users WHERE id = $1", params.ID,
				).Scan(&users)
				require.NoError(t, err)

				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM privacy_log WHERE user_id = $1", params.ID,
				).Scan(&privacyRecords)
				require.NoError(t, err)

				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM user_sso_identities WHERE issuer = $1 AND sub = $2",
					identity.Issuer, identity.Sub,
				).Scan(&identities)
				require.NoError(t, err)

				assert.Equal(t, 1, users)
				assert.Equal(t, 1, privacyRecords)
				assert.Equal(t, 1, identities)

				var identityUserID string
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT user_id FROM user_sso_identities WHERE id = $1", identity.ID,
				).Scan(&identityUserID)
				require.NoError(t, err)

				assert.Equal(t, params.ID, identityUserID)
			},
		},
		{
			name: "duplicate sso identity rolls back the whole transaction",
			run: func(t *testing.T) {
				uc := setup(t)

				identity := sqlc.UserSSOIdentityCreateParams{
					ID:     domain.NewID(),
					Issuer: "https://accounts.example.com",
					Sub:    "sub-dup",
				}

				first := sqlc.UserCreateParams{
					ID:       domain.NewID(),
					Email:    "sso-first@example.com",
					Username: "sso-first",
					IsFake:   false,
				}

				_, err := uc.UserCreateWithSSO(testCtx, first, sqlc.PrivacyLogCreateParams{
					UserID:         first.ID,
					Ip:             "127.0.0.1",
					PrivacyVersion: "1.0",
				}, identity)
				require.NoError(t, err)

				// Тот же (issuer, sub) у нового пользователя: уникальность
				// идентичности должна откатить и пользователя, и privacy log.
				duplicate := first
				duplicate.ID = domain.NewID()
				duplicate.Email = "sso-second@example.com"
				duplicate.Username = "sso-second"

				_, err = uc.UserCreateWithSSO(testCtx, duplicate, sqlc.PrivacyLogCreateParams{
					UserID:         duplicate.ID,
					Ip:             "127.0.0.1",
					PrivacyVersion: "1.0",
				}, identity)
				require.ErrorIs(t, err, domain.ErrUserAlreadyExists)

				var users, privacyRecords int

				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM users WHERE id = $1", duplicate.ID,
				).Scan(&users)
				require.NoError(t, err)

				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM privacy_log WHERE user_id = $1", duplicate.ID,
				).Scan(&privacyRecords)
				require.NoError(t, err)

				assert.Zero(t, users)
				assert.Zero(t, privacyRecords)

				// Первый пользователь и его идентичность не затронуты.
				var identities int
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM user_sso_identities WHERE issuer = $1 AND sub = $2",
					identity.Issuer, identity.Sub,
				).Scan(&identities)
				require.NoError(t, err)

				assert.Equal(t, 1, identities)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}

func TestIntegration_DiagramCreate(t *testing.T) {
	uc := setup(t)

	user := createUser(t, uc, "diagram-create@example.com")

	diagramID := domain.NewID()

	diagram, err := uc.DiagramCreate(testCtx, diagramID, "my diagram", sqlc.DiagramCollaboratorUpsertParams{
		ID:         domain.NewID(),
		DiagramID:  diagramID,
		UserID:     user.ID,
		Permission: domain.DiagramCollaboratorPermissionOwner,
	})
	require.NoError(t, err)

	assert.Equal(t, diagramID, diagram.ID)
	assert.Equal(t, "my diagram", diagram.Title)
	assert.Equal(t, domain.DiagramCollaboratorPermissionOwner, diagram.Permission)
	assert.False(t, diagram.CreatedAt.IsZero())
	assert.False(t, diagram.UpdatedAt.IsZero())

	var title string
	err = testDB.Pool().QueryRow(testCtx,
		"SELECT title FROM diagrams WHERE id = $1", diagramID,
	).Scan(&title)
	require.NoError(t, err)

	assert.Equal(t, "my diagram", title)

	var permission domain.DiagramCollaboratorPermission
	err = testDB.Pool().QueryRow(testCtx,
		"SELECT permission FROM diagram_collaborators WHERE diagram_id = $1 AND user_id = $2",
		diagramID, user.ID,
	).Scan(&permission)
	require.NoError(t, err)

	assert.Equal(t, domain.DiagramCollaboratorPermissionOwner, permission)
}

func TestIntegration_DiagramShapeBatchUpsert(t *testing.T) {
	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "inserts several shapes",
			run: func(t *testing.T) {
				uc := setup(t)
				user := createUser(t, uc, "shape-upsert@example.com")

				diagramID := createDiagram(t, uc, user.ID, "shapes-insert")

				shape1 := domain.DiagramShape{
					ID:     domain.ShapeID(domain.NewID()),
					Type:   domain.DiagramShapeTypeSquare,
					Left:   10,
					Top:    20,
					Width:  domain.DefaultShapeSize,
					Height: domain.DefaultShapeSize,
					Fill:   "red",
				}
				shape2 := domain.DiagramShape{
					ID:     domain.ShapeID(domain.NewID()),
					Type:   domain.DiagramShapeTypeEllipse,
					Left:   30,
					Top:    40,
					Width:  domain.DefaultShapeSize,
					Height: domain.DefaultShapeSize,
				}

				err := uc.DiagramShapeBatchUpsert(testCtx, diagramID, []domain.DiagramShape{shape1, shape2})
				require.NoError(t, err)

				var count int
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM diagram_shapes WHERE diagram_id = $1", diagramID,
				).Scan(&count)
				require.NoError(t, err)

				assert.Equal(t, 2, count)

				var got domain.DiagramShape
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT data FROM diagram_shapes WHERE id = $1 AND diagram_id = $2", shape1.ID.String(), diagramID,
				).Scan(&got)
				require.NoError(t, err)

				assert.Equal(t, shape1, got)
			},
		},
		{
			name: "conflict updates shape data and keeps single row",
			run: func(t *testing.T) {
				uc := setup(t)
				user := createUser(t, uc, "shape-upsert@example.com")

				diagramID := createDiagram(t, uc, user.ID, "shapes-update")

				shape := domain.DiagramShape{
					ID:     domain.ShapeID(domain.NewID()),
					Type:   domain.DiagramShapeTypeBox,
					Left:   1,
					Top:    2,
					Width:  domain.DefaultShapeSize,
					Height: domain.DefaultShapeSize,
					Fill:   "red",
				}

				err := uc.DiagramShapeBatchUpsert(testCtx, diagramID, []domain.DiagramShape{shape})
				require.NoError(t, err)

				shape.Fill = "blue"
				err = uc.DiagramShapeBatchUpsert(testCtx, diagramID, []domain.DiagramShape{shape})
				require.NoError(t, err)

				var count int
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM diagram_shapes WHERE diagram_id = $1", diagramID,
				).Scan(&count)
				require.NoError(t, err)

				assert.Equal(t, 1, count)

				var got domain.DiagramShape
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT data FROM diagram_shapes WHERE id = $1 AND diagram_id = $2", shape.ID.String(), diagramID,
				).Scan(&got)
				require.NoError(t, err)

				assert.Equal(t, shape, got)
			},
		},
		{
			name: "empty batch does nothing",
			run: func(t *testing.T) {
				uc := setup(t)
				user := createUser(t, uc, "shape-upsert@example.com")

				diagramID := createDiagram(t, uc, user.ID, "shapes-empty")

				err := uc.DiagramShapeBatchUpsert(testCtx, diagramID, nil)
				require.NoError(t, err)

				var count int
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM diagram_shapes WHERE diagram_id = $1", diagramID,
				).Scan(&count)
				require.NoError(t, err)

				assert.Zero(t, count)
			},
		},
		{
			name: "mixed batch updates existing and inserts new shapes",
			run: func(t *testing.T) {
				uc := setup(t)
				user := createUser(t, uc, "shape-upsert@example.com")

				diagramID := createDiagram(t, uc, user.ID, "shapes-mixed")

				existing := domain.DiagramShape{
					ID:     domain.ShapeID(domain.NewID()),
					Type:   domain.DiagramShapeTypeBox,
					Width:  domain.DefaultShapeSize,
					Height: domain.DefaultShapeSize,
					Fill:   "red",
				}

				err := uc.DiagramShapeBatchUpsert(testCtx, diagramID, []domain.DiagramShape{existing})
				require.NoError(t, err)

				existing.Fill = "blue"

				fresh := domain.DiagramShape{
					ID:     domain.ShapeID(domain.NewID()),
					Type:   domain.DiagramShapeTypeText,
					Text:   "hello",
					Width:  domain.DefaultShapeSize,
					Height: domain.DefaultShapeSize,
				}

				err = uc.DiagramShapeBatchUpsert(testCtx, diagramID, []domain.DiagramShape{existing, fresh})
				require.NoError(t, err)

				var count int
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM diagram_shapes WHERE diagram_id = $1", diagramID,
				).Scan(&count)
				require.NoError(t, err)

				assert.Equal(t, 2, count)

				var gotExisting, gotFresh domain.DiagramShape
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT data FROM diagram_shapes WHERE id = $1 AND diagram_id = $2", existing.ID.String(), diagramID,
				).Scan(&gotExisting)
				require.NoError(t, err)

				assert.Equal(t, existing, gotExisting)

				err = testDB.Pool().QueryRow(testCtx,
					"SELECT data FROM diagram_shapes WHERE id = $1 AND diagram_id = $2", fresh.ID.String(), diagramID,
				).Scan(&gotFresh)
				require.NoError(t, err)

				assert.Equal(t, fresh, gotFresh)
			},
		},
		{
			name: "shape id from another diagram is rejected",
			run: func(t *testing.T) {
				uc := setup(t)
				user := createUser(t, uc, "shape-upsert@example.com")

				diagramA := createDiagram(t, uc, user.ID, "shapes-foreign-a")
				diagramB := createDiagram(t, uc, user.ID, "shapes-foreign-b")

				shape := domain.DiagramShape{
					ID:     domain.ShapeID(domain.NewID()),
					Type:   domain.DiagramShapeTypeBox,
					Width:  domain.DefaultShapeSize,
					Height: domain.DefaultShapeSize,
				}

				err := uc.DiagramShapeBatchUpsert(testCtx, diagramA, []domain.DiagramShape{shape})
				require.NoError(t, err)

				// diagram_shapes.id — глобальный PRIMARY KEY: участник диаграммы B
				// не может «переписать» шейп диаграммы A под свою диаграмму.
				err = uc.DiagramShapeBatchUpsert(testCtx, diagramB, []domain.DiagramShape{shape})
				require.Error(t, err)
				assert.True(t, domain.IsDBUniqueViolationError(err), "expected unique violation, got %v", err)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}

func TestIntegration_DiagramConnectionBatchUpsert(t *testing.T) {
	uc := setup(t)

	user := createUser(t, uc, "connection-upsert@example.com")
	diagramID := createDiagram(t, uc, user.ID, "connections")

	from := domain.ShapeID(domain.NewID())
	to := domain.ShapeID(domain.NewID())

	err := uc.DiagramShapeBatchUpsert(testCtx, diagramID, []domain.DiagramShape{
		{ID: from, Type: domain.DiagramShapeTypeBox, Width: domain.DefaultShapeSize, Height: domain.DefaultShapeSize},
		{ID: to, Type: domain.DiagramShapeTypeBox, Width: domain.DefaultShapeSize, Height: domain.DefaultShapeSize},
	})
	require.NoError(t, err)

	err = uc.DiagramConnectionBatchUpsert(testCtx, diagramID, []domain.DiagramConnection{
		{FromShapeID: from, ToShapeID: to},
	})
	require.NoError(t, err)

	var count int
	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM diagram_connections WHERE diagram_id = $1", diagramID,
	).Scan(&count)
	require.NoError(t, err)

	assert.Equal(t, 1, count)

	// Концы связи сохраняются как присланы: одного count недостаточно.
	var gotFrom, gotTo string
	err = testDB.Pool().QueryRow(testCtx,
		"SELECT from_shape_id, to_shape_id FROM diagram_connections WHERE diagram_id = $1", diagramID,
	).Scan(&gotFrom, &gotTo)
	require.NoError(t, err)

	assert.Equal(t, from.String(), gotFrom)
	assert.Equal(t, to.String(), gotTo)

	// Повторный upsert того же соединения не плодит строки.
	err = uc.DiagramConnectionBatchUpsert(testCtx, diagramID, []domain.DiagramConnection{
		{FromShapeID: from, ToShapeID: to},
	})
	require.NoError(t, err)

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM diagram_connections WHERE diagram_id = $1", diagramID,
	).Scan(&count)
	require.NoError(t, err)

	assert.Equal(t, 1, count)
}

func TestIntegration_DiagramClone(t *testing.T) {
	uc := setup(t)

	owner := createUser(t, uc, "clone-owner@example.com")
	editor := createUser(t, uc, "clone-editor@example.com")

	queries := sqlc.New(testDB.Pool())

	srcID := createDiagram(t, uc, owner.ID, "source")

	// Исходное изображение. blob_hash — CHAR(64): в prod это hex SHA-256,
	// фикстура тоже 64-символьная, чтобы bpchar не дополнял её пробелами.
	oldImageID := domain.NewID()
	preview := []byte{1, 2, 3, 4}
	srcHash := "1111111111111111111111111111111111111111111111111111111111111111"

	_, err := queries.ImageBulkInsert(testCtx, []sqlc.ImageBulkInsertParams{{
		ID:           oldImageID,
		DiagramID:    srcID,
		BlobHash:     srcHash,
		Preview:      preview,
		OriginalName: "cat.png",
		Mime:         "image/png",
		CreatedAt:    time.Now(),
	}})
	require.NoError(t, err)

	// Шейпы: прямоугольник и image-шейп со ссылкой на изображение.
	shapeRect := domain.DiagramShape{
		ID:     domain.ShapeID(domain.NewID()),
		Type:   domain.DiagramShapeTypeSquare,
		Left:   1,
		Top:    2,
		Width:  domain.DefaultShapeSize,
		Height: domain.DefaultShapeSize,
		Fill:   "red",
	}
	shapeImg := domain.DiagramShape{
		ID:     domain.ShapeID(domain.NewID()),
		Type:   domain.DiagramShapeTypeImage,
		Left:   5,
		Top:    6,
		Width:  200,
		Height: 100,
		Img:    oldImageID,
		Pv:     "preview-data",
	}

	err = uc.DiagramShapeBatchUpsert(testCtx, srcID, []domain.DiagramShape{shapeRect, shapeImg})
	require.NoError(t, err)

	err = uc.DiagramConnectionBatchUpsert(testCtx, srcID, []domain.DiagramConnection{
		{FromShapeID: shapeRect.ID, ToShapeID: shapeImg.ID},
	})
	require.NoError(t, err)

	now := time.Now()
	_, err = queries.DiagramCommentBulkInsert(testCtx, []sqlc.DiagramCommentBulkInsertParams{{
		ID:             domain.NewID(),
		DiagramID:      srcID,
		DiagramShapeID: shapeRect.ID.String(),
		UserID:         owner.ID,
		Text:           "hello",
		CreatedAt:      now,
	}})
	require.NoError(t, err)

	_, err = queries.DiagramCollaboratorUpsert(testCtx, sqlc.DiagramCollaboratorUpsertParams{
		ID:         domain.NewID(),
		DiagramID:  srcID,
		UserID:     editor.ID,
		Permission: domain.DiagramCollaboratorPermissionEdit,
	})
	require.NoError(t, err)

	// Клонируем. ID шейпов и комментария новые: diagram_shapes.id и
	// diagram_comments.id — глобальные PRIMARY KEY, переиспользовать нельзя.
	cloneRectID := domain.NewID()
	cloneImgID := domain.NewID()
	cloneCommentID := domain.NewID()
	dstID := domain.NewID()

	created, err := uc.DiagramClone(testCtx, DiagramCloneParams{
		NewDiagramID: dstID,
		NewTitle:     "clone",
		OwnerUserID:  owner.ID,
		Shapes: []DiagramShapeClone{
			{ID: cloneRectID, Data: shapeRect},
			{ID: cloneImgID, Data: shapeImg},
		},
		Connections: []DiagramConnectionClone{
			{FromShapeID: cloneRectID, ToShapeID: cloneImgID},
		},
		Comments: []DiagramCommentClone{
			{ID: cloneCommentID, DiagramShapeID: cloneRectID, UserID: owner.ID, Text: "hello"},
		},
		Collaborators: []DiagramCollaboratorClone{
			{ID: domain.NewID(), UserID: editor.ID, Permission: domain.DiagramCollaboratorPermissionEdit},
		},
		Images: []ImageClone{
			{ID: oldImageID, BlobHash: srcHash, Preview: preview, OriginalName: "cat.png", Mime: "image/png"},
		},
	})
	require.NoError(t, err)

	assert.Equal(t, dstID, created.ID)
	assert.Equal(t, "clone", created.Title)
	assert.Equal(t, domain.DiagramCollaboratorPermissionOwner, created.Permission)

	// Изображение скопировано с новым ID, но тем же blob.
	var newImageID, blobHash, mime string
	var newPreview []byte
	var imageCount int

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM images WHERE diagram_id = $1", dstID,
	).Scan(&imageCount)
	require.NoError(t, err)

	assert.Equal(t, 1, imageCount)

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT id, blob_hash, preview, mime FROM images WHERE diagram_id = $1", dstID,
	).Scan(&newImageID, &blobHash, &newPreview, &mime)
	require.NoError(t, err)

	assert.NotEqual(t, oldImageID, newImageID)
	assert.Equal(t, srcHash, blobHash)
	assert.Equal(t, preview, newPreview)
	assert.Equal(t, "image/png", mime)

	// В image-шейпе клона ссылка переклеена на новое изображение, Pv очищен.
	var gotImg domain.DiagramShape
	err = testDB.Pool().QueryRow(testCtx,
		"SELECT data FROM diagram_shapes WHERE id = $1 AND diagram_id = $2", cloneImgID, dstID,
	).Scan(&gotImg)
	require.NoError(t, err)

	assert.Equal(t, domain.DiagramShapeTypeImage, gotImg.Type)
	assert.Equal(t, newImageID, gotImg.Img)
	assert.Empty(t, gotImg.Pv)
	assert.Equal(t, shapeImg.Left, gotImg.Left)
	assert.Equal(t, shapeImg.Top, gotImg.Top)
	assert.Equal(t, shapeImg.Width, gotImg.Width)
	assert.Equal(t, shapeImg.Height, gotImg.Height)

	// Прямоугольный шейп скопирован как есть.
	var gotRect domain.DiagramShape
	err = testDB.Pool().QueryRow(testCtx,
		"SELECT data FROM diagram_shapes WHERE id = $1 AND diagram_id = $2", cloneRectID, dstID,
	).Scan(&gotRect)
	require.NoError(t, err)

	assert.Equal(t, shapeRect, gotRect)

	// Соединение, комментарий и коллабораторы скопированы.
	var connections int

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM diagram_connections WHERE diagram_id = $1 "+
			"AND from_shape_id = $2 AND to_shape_id = $3", dstID, cloneRectID, cloneImgID,
	).Scan(&connections)
	require.NoError(t, err)

	assert.Equal(t, 1, connections)

	// Комментарий скопирован с новым ID: автор, текст и привязка к клону шейпа.
	var commentUserID, commentText, commentShapeID string
	err = testDB.Pool().QueryRow(testCtx,
		"SELECT user_id, text, diagram_shape_id FROM diagram_comments WHERE diagram_id = $1 AND id = $2",
		dstID, cloneCommentID,
	).Scan(&commentUserID, &commentText, &commentShapeID)
	require.NoError(t, err)

	assert.Equal(t, owner.ID, commentUserID)
	assert.Equal(t, "hello", commentText)
	assert.Equal(t, cloneRectID, commentShapeID)

	// Коллабораторы скопированы со своими правами: владелец и редактор.
	var ownerRows, editorRows int

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM diagram_collaborators WHERE diagram_id = $1 AND user_id = $2 "+
			"AND permission = $3", dstID, owner.ID, domain.DiagramCollaboratorPermissionOwner,
	).Scan(&ownerRows)
	require.NoError(t, err)

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM diagram_collaborators WHERE diagram_id = $1 AND user_id = $2 "+
			"AND permission = $3", dstID, editor.ID, domain.DiagramCollaboratorPermissionEdit,
	).Scan(&editorRows)
	require.NoError(t, err)

	assert.Equal(t, 1, ownerRows)
	assert.Equal(t, 1, editorRows)

	// Исходная диаграмма не изменилась, включая её коллабораторов.
	var srcShapes, srcImages, srcCollaborators int

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM diagram_shapes WHERE diagram_id = $1", srcID,
	).Scan(&srcShapes)
	require.NoError(t, err)

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM images WHERE diagram_id = $1", srcID,
	).Scan(&srcImages)
	require.NoError(t, err)

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM diagram_collaborators WHERE diagram_id = $1", srcID,
	).Scan(&srcCollaborators)
	require.NoError(t, err)

	assert.Equal(t, 2, srcShapes)
	assert.Equal(t, 1, srcImages)
	assert.Equal(t, 2, srcCollaborators)

	var srcImg domain.DiagramShape
	err = testDB.Pool().QueryRow(testCtx,
		"SELECT data FROM diagram_shapes WHERE id = $1", shapeImg.ID.String(),
	).Scan(&srcImg)
	require.NoError(t, err)

	assert.Equal(t, shapeImg, srcImg)
}

// DiagramClone — транзакция из семи записей: сбой на любой из них должен
// откатить всё, включая созданную диаграмму и владельца.
func TestIntegration_DiagramCloneAtomicity(t *testing.T) {
	uc := setup(t)

	owner := createUser(t, uc, "clone-atomic@example.com")
	srcID := createDiagram(t, uc, owner.ID, "atomic source")

	shape := domain.DiagramShape{
		ID:     domain.ShapeID(domain.NewID()),
		Type:   domain.DiagramShapeTypeBox,
		Width:  domain.DefaultShapeSize,
		Height: domain.DefaultShapeSize,
	}

	err := uc.DiagramShapeBatchUpsert(testCtx, srcID, []domain.DiagramShape{shape})
	require.NoError(t, err)

	// Комментарий ссылается на шейп, которого нет в клоне: FK должен уронить
	// всю транзакцию клонирования.
	dstID := domain.NewID()
	_, err = uc.DiagramClone(testCtx, DiagramCloneParams{
		NewDiagramID: dstID,
		NewTitle:     "broken clone",
		OwnerUserID:  owner.ID,
		Shapes:       []DiagramShapeClone{{ID: domain.NewID(), Data: shape}},
		Comments: []DiagramCommentClone{{
			ID:             domain.NewID(),
			DiagramShapeID: domain.NewID(),
			UserID:         owner.ID,
			Text:           "orphan",
		}},
	})
	require.Error(t, err)

	var diagrams, collaborators int

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM diagrams WHERE id = $1", dstID,
	).Scan(&diagrams)
	require.NoError(t, err)

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM diagram_collaborators WHERE diagram_id = $1", dstID,
	).Scan(&collaborators)
	require.NoError(t, err)

	assert.Zero(t, diagrams)
	assert.Zero(t, collaborators)
}

// Клон с заполненными только Shapes — путь JSON-импорта: охраны len(...) > 0
// пропускают пустые секции, изображения и коллабораторы не переносятся.
func TestIntegration_DiagramCloneEmptySections(t *testing.T) {
	uc := setup(t)

	owner := createUser(t, uc, "clone-empty@example.com")
	editor := createUser(t, uc, "clone-empty-editor@example.com")
	srcID := createDiagram(t, uc, owner.ID, "with images")

	queries := sqlc.New(testDB.Pool())

	oldImageID := domain.NewID()
	_, err := queries.ImageBulkInsert(testCtx, []sqlc.ImageBulkInsertParams{{
		ID:           oldImageID,
		DiagramID:    srcID,
		BlobHash:     "4444444444444444444444444444444444444444444444444444444444444444",
		Preview:      []byte{1},
		OriginalName: "cat.png",
		Mime:         "image/png",
		CreatedAt:    time.Now(),
	}})
	require.NoError(t, err)

	shapeImg := domain.DiagramShape{
		ID:     domain.ShapeID(domain.NewID()),
		Type:   domain.DiagramShapeTypeImage,
		Width:  domain.DefaultShapeSize,
		Height: domain.DefaultShapeSize,
		Img:    oldImageID,
		Pv:     "preview-data",
	}

	err = uc.DiagramShapeBatchUpsert(testCtx, srcID, []domain.DiagramShape{shapeImg})
	require.NoError(t, err)

	_, err = queries.DiagramCollaboratorUpsert(testCtx, sqlc.DiagramCollaboratorUpsertParams{
		ID:         domain.NewID(),
		DiagramID:  srcID,
		UserID:     editor.ID,
		Permission: domain.DiagramCollaboratorPermissionEdit,
	})
	require.NoError(t, err)

	dstID := domain.NewID()
	created, err := uc.DiagramClone(testCtx, DiagramCloneParams{
		NewDiagramID: dstID,
		NewTitle:     "imported",
		OwnerUserID:  owner.ID,
		Shapes:       []DiagramShapeClone{{ID: domain.NewID(), Data: shapeImg}},
	})
	require.NoError(t, err)

	assert.Equal(t, dstID, created.ID)
	assert.Equal(t, domain.DiagramCollaboratorPermissionOwner, created.Permission)

	// Пустые секции пропущены: images, связи и комментарии не появились.
	var images, connections, comments, collaborators int

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM images WHERE diagram_id = $1", dstID,
	).Scan(&images)
	require.NoError(t, err)

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM diagram_connections WHERE diagram_id = $1", dstID,
	).Scan(&connections)
	require.NoError(t, err)

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM diagram_comments WHERE diagram_id = $1", dstID,
	).Scan(&comments)
	require.NoError(t, err)

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM diagram_collaborators WHERE diagram_id = $1", dstID,
	).Scan(&collaborators)
	require.NoError(t, err)

	assert.Zero(t, images)
	assert.Zero(t, connections)
	assert.Zero(t, comments)
	assert.Equal(t, 1, collaborators)

	// Шейп скопирован как есть: ссылка на изображение остаётся старой (map
	// переноса пуст), pv очищен.
	var got domain.DiagramShape
	err = testDB.Pool().QueryRow(testCtx,
		"SELECT data FROM diagram_shapes WHERE diagram_id = $1", dstID,
	).Scan(&got)
	require.NoError(t, err)

	assert.Equal(t, domain.DiagramShapeTypeImage, got.Type)
	assert.Equal(t, oldImageID, got.Img)
	assert.Empty(t, got.Pv)
}

func TestIntegration_DiagramDeleteWithImages(t *testing.T) {
	uc := setup(t)

	user := createUser(t, uc, "diagram-delete@example.com")
	diagramID := createDiagram(t, uc, user.ID, "with images")

	queries := sqlc.New(testDB.Pool())

	imageID := domain.NewID()
	deleteHash := "2222222222222222222222222222222222222222222222222222222222222222"

	_, err := queries.ImageBulkInsert(testCtx, []sqlc.ImageBulkInsertParams{{
		ID:           imageID,
		DiagramID:    diagramID,
		BlobHash:     deleteHash,
		Preview:      []byte{9, 9},
		OriginalName: "dog.png",
		Mime:         "image/jpeg",
		CreatedAt:    time.Now(),
	}})
	require.NoError(t, err)

	err = uc.DiagramShapeBatchUpsert(testCtx, diagramID, []domain.DiagramShape{{
		ID:     domain.ShapeID(domain.NewID()),
		Type:   domain.DiagramShapeTypeImage,
		Width:  domain.DefaultShapeSize,
		Height: domain.DefaultShapeSize,
		Img:    imageID,
	}})
	require.NoError(t, err)

	// Зависимые строки, которые должны уйти каскадом вместе с диаграммой.
	editor := createUser(t, uc, "diagram-delete-editor@example.com")
	_, err = queries.DiagramCollaboratorUpsert(testCtx, sqlc.DiagramCollaboratorUpsertParams{
		ID:         domain.NewID(),
		DiagramID:  diagramID,
		UserID:     editor.ID,
		Permission: domain.DiagramCollaboratorPermissionEdit,
	})
	require.NoError(t, err)

	shapeID := domain.ShapeID(domain.NewID())
	err = uc.DiagramShapeBatchUpsert(testCtx, diagramID, []domain.DiagramShape{{
		ID:     shapeID,
		Type:   domain.DiagramShapeTypeBox,
		Width:  domain.DefaultShapeSize,
		Height: domain.DefaultShapeSize,
	}})
	require.NoError(t, err)

	err = uc.DiagramConnectionBatchUpsert(testCtx, diagramID, []domain.DiagramConnection{{
		FromShapeID: shapeID,
		ToShapeID:   shapeID,
	}})
	require.NoError(t, err)

	_, err = queries.DiagramCommentBulkInsert(testCtx, []sqlc.DiagramCommentBulkInsertParams{{
		ID:             domain.NewID(),
		DiagramID:      diagramID,
		DiagramShapeID: shapeID.String(),
		UserID:         user.ID,
		Text:           "hello",
		CreatedAt:      time.Now(),
	}})
	require.NoError(t, err)

	_, err = queries.EmbedCreate(testCtx, sqlc.EmbedCreateParams{
		ID:        domain.NewID(),
		DiagramID: diagramID,
		UserID:    user.ID,
		Token:     strings.Repeat("d", domain.EmbedTokenLength),
	})
	require.NoError(t, err)

	blobs, err := uc.DiagramDeleteWithImages(testCtx, diagramID)
	require.NoError(t, err)

	require.Len(t, blobs, 1)
	assert.Equal(t, deleteHash, blobs[0].Hash)
	assert.Equal(t, "image/jpeg", blobs[0].Mime)

	// Диаграмма, изображения и шейпы удалены (шейпы — каскадом), вместе с ними
	// ушли связь, комментарий, коллаборатор и embed.
	var diagrams, images, shapes, connections, comments, collaborators, embeds int

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM diagrams WHERE id = $1", diagramID,
	).Scan(&diagrams)
	require.NoError(t, err)

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM images WHERE diagram_id = $1", diagramID,
	).Scan(&images)
	require.NoError(t, err)

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM diagram_shapes WHERE diagram_id = $1", diagramID,
	).Scan(&shapes)
	require.NoError(t, err)

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM diagram_connections WHERE diagram_id = $1", diagramID,
	).Scan(&connections)
	require.NoError(t, err)

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM diagram_comments WHERE diagram_id = $1", diagramID,
	).Scan(&comments)
	require.NoError(t, err)

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM diagram_collaborators WHERE diagram_id = $1", diagramID,
	).Scan(&collaborators)
	require.NoError(t, err)

	err = testDB.Pool().QueryRow(testCtx,
		"SELECT count(*) FROM diagram_embeds WHERE diagram_id = $1", diagramID,
	).Scan(&embeds)
	require.NoError(t, err)

	assert.Zero(t, diagrams)
	assert.Zero(t, images)
	assert.Zero(t, shapes)
	assert.Zero(t, connections)
	assert.Zero(t, comments)
	assert.Zero(t, collaborators)
	assert.Zero(t, embeds)

	// Повторное удаление отсутствующей диаграммы — без ошибок и без blob'ов.
	blobs, err = uc.DiagramDeleteWithImages(testCtx, diagramID)
	require.NoError(t, err)
	assert.Empty(t, blobs)
}

func TestIntegration_DiagramShapeDeleteWithImage(t *testing.T) {
	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "image shape removal returns blob and deletes image row",
			run: func(t *testing.T) {
				uc := setup(t)
				user := createUser(t, uc, "shape-delete@example.com")
				diagramID := createDiagram(t, uc, user.ID, "shape delete")
				queries := sqlc.New(testDB.Pool())

				imageID := domain.NewID()
				shapeHash := "3333333333333333333333333333333333333333333333333333333333333333"

				_, err := queries.ImageBulkInsert(testCtx, []sqlc.ImageBulkInsertParams{{
					ID:           imageID,
					DiagramID:    diagramID,
					BlobHash:     shapeHash,
					Preview:      []byte{1},
					OriginalName: "bird.png",
					Mime:         "image/png",
					CreatedAt:    time.Now(),
				}})
				require.NoError(t, err)

				shapeID := domain.NewID()

				err = uc.DiagramShapeBatchUpsert(testCtx, diagramID, []domain.DiagramShape{{
					ID:     domain.ShapeID(shapeID),
					Type:   domain.DiagramShapeTypeImage,
					Width:  domain.DefaultShapeSize,
					Height: domain.DefaultShapeSize,
					Img:    imageID,
				}})
				require.NoError(t, err)

				blobs, err := uc.DiagramShapeDeleteWithImage(testCtx, diagramID, shapeID)
				require.NoError(t, err)

				require.Len(t, blobs, 1)
				assert.Equal(t, shapeHash, blobs[0].Hash)
				assert.Equal(t, "image/png", blobs[0].Mime)

				var shapes, images int

				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM diagram_shapes WHERE diagram_id = $1 AND id = $2", diagramID, shapeID,
				).Scan(&shapes)
				require.NoError(t, err)

				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM images WHERE diagram_id = $1 AND id = $2", diagramID, imageID,
				).Scan(&images)
				require.NoError(t, err)

				assert.Zero(t, shapes)
				assert.Zero(t, images)
			},
		},
		{
			name: "regular shape removal returns no blobs",
			run: func(t *testing.T) {
				uc := setup(t)
				user := createUser(t, uc, "shape-delete@example.com")
				diagramID := createDiagram(t, uc, user.ID, "shape delete")

				shapeID := domain.NewID()

				err := uc.DiagramShapeBatchUpsert(testCtx, diagramID, []domain.DiagramShape{{
					ID:     domain.ShapeID(shapeID),
					Type:   domain.DiagramShapeTypeSquare,
					Width:  domain.DefaultShapeSize,
					Height: domain.DefaultShapeSize,
				}})
				require.NoError(t, err)

				blobs, err := uc.DiagramShapeDeleteWithImage(testCtx, diagramID, shapeID)
				require.NoError(t, err)
				assert.Empty(t, blobs)

				var shapes int
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM diagram_shapes WHERE diagram_id = $1 AND id = $2", diagramID, shapeID,
				).Scan(&shapes)
				require.NoError(t, err)

				assert.Zero(t, shapes)
			},
		},
		{
			name: "missing shape is a no-op",
			run: func(t *testing.T) {
				uc := setup(t)
				user := createUser(t, uc, "shape-delete@example.com")
				diagramID := createDiagram(t, uc, user.ID, "shape delete")

				keepID := domain.ShapeID(domain.NewID())
				err := uc.DiagramShapeBatchUpsert(testCtx, diagramID, []domain.DiagramShape{{
					ID:     keepID,
					Type:   domain.DiagramShapeTypeSquare,
					Width:  domain.DefaultShapeSize,
					Height: domain.DefaultShapeSize,
				}})
				require.NoError(t, err)

				blobs, err := uc.DiagramShapeDeleteWithImage(testCtx, diagramID, domain.NewID())
				require.NoError(t, err)
				assert.Empty(t, blobs)

				// Соседние шейпы не задеты.
				var shapes int
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM diagram_shapes WHERE diagram_id = $1", diagramID,
				).Scan(&shapes)
				require.NoError(t, err)

				assert.Equal(t, 1, shapes)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}

func TestIntegration_DiagramBatchApply(t *testing.T) {
	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "applies upserts, deletes and incident connections consistently",
			run: func(t *testing.T) {
				uc := setup(t)
				user := createUser(t, uc, "batch-apply@example.com")
				diagramID := createDiagram(t, uc, user.ID, "batch apply")

				keep1 := domain.ShapeID(domain.NewID())
				deleted := domain.ShapeID(domain.NewID())
				keep2 := domain.ShapeID(domain.NewID())
				created := domain.ShapeID(domain.NewID())

				err := uc.DiagramShapeBatchUpsert(testCtx, diagramID, []domain.DiagramShape{
					{ID: keep1, Type: domain.DiagramShapeTypeBox, Width: domain.DefaultShapeSize, Height: domain.DefaultShapeSize, Fill: "red"},
					{ID: deleted, Type: domain.DiagramShapeTypeBox, Width: domain.DefaultShapeSize, Height: domain.DefaultShapeSize},
					{ID: keep2, Type: domain.DiagramShapeTypeBox, Width: domain.DefaultShapeSize, Height: domain.DefaultShapeSize},
				})
				require.NoError(t, err)

				connKeep1Deleted := domain.DiagramConnection{FromShapeID: keep1, ToShapeID: deleted}
				connDeletedKeep2 := domain.DiagramConnection{FromShapeID: deleted, ToShapeID: keep2}
				connExplicitDelete := domain.DiagramConnection{FromShapeID: keep2, ToShapeID: keep1}
				connUpsert := domain.DiagramConnection{FromShapeID: keep1, ToShapeID: created}

				err = uc.DiagramConnectionBatchUpsert(testCtx, diagramID, []domain.DiagramConnection{
					connKeep1Deleted,
					connDeletedKeep2,
					connExplicitDelete,
				})
				require.NoError(t, err)

				result, err := uc.DiagramBatchApply(testCtx, DiagramBatchApplyParams{
					DiagramID: diagramID,
					UpsertShapes: []domain.DiagramShape{
						{ID: keep1, Type: domain.DiagramShapeTypeBox, Width: domain.DefaultShapeSize, Height: domain.DefaultShapeSize, Fill: "blue"},
						{ID: created, Type: domain.DiagramShapeTypeText, Width: domain.DefaultShapeSize, Height: domain.DefaultShapeSize, Text: "new"},
					},
					DeleteShapeIDs:    []string{deleted.String()},
					UpsertConnections: []domain.DiagramConnection{connUpsert},
					DeleteConnections: []domain.DiagramConnection{connExplicitDelete},
				})
				require.NoError(t, err)
				assert.ElementsMatch(t, []domain.DiagramConnection{
					connExplicitDelete,
					connKeep1Deleted,
					connDeletedKeep2,
				}, result.DeletedConnections)
				assert.Empty(t, result.ImageBlobs)

				var shapeIDs []string
				rows, err := testDB.Pool().Query(testCtx,
					"SELECT id FROM diagram_shapes WHERE diagram_id = $1 ORDER BY id", diagramID)
				require.NoError(t, err)
				for rows.Next() {
					var id string
					require.NoError(t, rows.Scan(&id))
					shapeIDs = append(shapeIDs, id)
				}
				require.NoError(t, rows.Err())
				assert.ElementsMatch(t, []string{keep1.String(), keep2.String(), created.String()}, shapeIDs)

				var fill string
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT data->>'fc' FROM diagram_shapes WHERE id = $1 AND diagram_id = $2", keep1, diagramID,
				).Scan(&fill)
				require.NoError(t, err)
				assert.Equal(t, "blue", fill)

				var connections []string
				rows, err = testDB.Pool().Query(testCtx,
					"SELECT from_shape_id || '->' || to_shape_id FROM diagram_connections WHERE diagram_id = $1", diagramID)
				require.NoError(t, err)
				for rows.Next() {
					var conn string
					require.NoError(t, rows.Scan(&conn))
					connections = append(connections, conn)
				}
				require.NoError(t, rows.Err())
				assert.Equal(t, []string{connUpsert.FromShapeID.String() + "->" + connUpsert.ToShapeID.String()}, connections)
			},
		},
		{
			name: "error rolls back all changes",
			run: func(t *testing.T) {
				uc := setup(t)
				user := createUser(t, uc, "batch-rollback@example.com")
				diagramA := createDiagram(t, uc, user.ID, "batch rollback A")
				diagramB := createDiagram(t, uc, user.ID, "batch rollback B")

				keep := domain.ShapeID(domain.NewID())
				toDelete := domain.ShapeID(domain.NewID())
				fresh := domain.ShapeID(domain.NewID())
				foreign := domain.ShapeID(domain.NewID())

				err := uc.DiagramShapeBatchUpsert(testCtx, diagramA, []domain.DiagramShape{
					{ID: keep, Type: domain.DiagramShapeTypeBox, Width: domain.DefaultShapeSize, Height: domain.DefaultShapeSize},
					{ID: toDelete, Type: domain.DiagramShapeTypeBox, Width: domain.DefaultShapeSize, Height: domain.DefaultShapeSize},
				})
				require.NoError(t, err)

				err = uc.DiagramShapeBatchUpsert(testCtx, diagramB, []domain.DiagramShape{
					{ID: foreign, Type: domain.DiagramShapeTypeBox, Width: domain.DefaultShapeSize, Height: domain.DefaultShapeSize},
				})
				require.NoError(t, err)

				conn := domain.DiagramConnection{FromShapeID: keep, ToShapeID: toDelete}

				err = uc.DiagramConnectionBatchUpsert(testCtx, diagramA, []domain.DiagramConnection{conn})
				require.NoError(t, err)

				// foreign.ID уже принадлежит diagramB: вставка в diagramA падает
				// на PRIMARY KEY diagram_shapes и должна откатить весь пакет.
				_, err = uc.DiagramBatchApply(testCtx, DiagramBatchApplyParams{
					DiagramID: diagramA,
					UpsertShapes: []domain.DiagramShape{
						{ID: fresh, Type: domain.DiagramShapeTypeText, Width: domain.DefaultShapeSize, Height: domain.DefaultShapeSize, Text: "fresh"},
						{ID: foreign, Type: domain.DiagramShapeTypeBox, Width: domain.DefaultShapeSize, Height: domain.DefaultShapeSize},
					},
					DeleteShapeIDs:    []string{toDelete.String()},
					DeleteConnections: []domain.DiagramConnection{conn},
				})
				require.Error(t, err)

				var shapes int
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM diagram_shapes WHERE diagram_id = $1", diagramA,
				).Scan(&shapes)
				require.NoError(t, err)
				assert.Equal(t, 2, shapes)

				var freshCount int
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM diagram_shapes WHERE diagram_id = $1 AND id = $2", diagramA, fresh,
				).Scan(&freshCount)
				require.NoError(t, err)
				assert.Zero(t, freshCount)

				var connections int
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT count(*) FROM diagram_connections WHERE diagram_id = $1", diagramA,
				).Scan(&connections)
				require.NoError(t, err)
				assert.Equal(t, 1, connections)

				var foreignDiagramID string
				err = testDB.Pool().QueryRow(testCtx,
					"SELECT diagram_id FROM diagram_shapes WHERE id = $1", foreign,
				).Scan(&foreignDiagramID)
				require.NoError(t, err)
				assert.Equal(t, diagramB, foreignDiagramID)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}
