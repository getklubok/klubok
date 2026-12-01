//go:build integration && postgres

package db

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/db/sqlc"
	"klubok/internal/domain"
)

// addEditor добавляет участника диаграммы с правом EDIT.
func addEditor(t *testing.T, queries *sqlc.Queries, diagramID, userID string) {
	t.Helper()

	_, err := queries.DiagramCollaboratorUpsert(testCtx, sqlc.DiagramCollaboratorUpsertParams{
		ID:         domain.NewID(),
		DiagramID:  diagramID,
		UserID:     userID,
		Permission: domain.DiagramCollaboratorPermissionEdit,
	})
	require.NoError(t, err)
}

// createShape создаёт шейп диаграммы и возвращает его id.
func createShape(t *testing.T, queries *sqlc.Queries, diagramID string) domain.ShapeID {
	t.Helper()

	shapeID := domain.ShapeID(domain.NewID())
	err := queries.DiagramShapeUpsert(testCtx, sqlc.DiagramShapeUpsertParams{
		ID:        shapeID.String(),
		DiagramID: diagramID,
		Data: domain.DiagramShape{
			ID:     shapeID,
			Type:   domain.DiagramShapeTypeBox,
			Width:  domain.DefaultShapeSize,
			Height: domain.DefaultShapeSize,
		},
	})
	require.NoError(t, err)

	return shapeID
}

// addComment добавляет комментарий с заданным временем создания и возвращает его id.
func addComment(
	t *testing.T,
	queries *sqlc.Queries,
	diagramID string,
	shapeID domain.ShapeID,
	userID string,
	createdAt time.Time,
) string {
	t.Helper()

	commentID := domain.NewID()
	_, err := queries.DiagramCommentBulkInsert(testCtx, []sqlc.DiagramCommentBulkInsertParams{{
		ID:             commentID,
		DiagramID:      diagramID,
		DiagramShapeID: shapeID.String(),
		UserID:         userID,
		Text:           "text",
		CreatedAt:      createdAt,
	}})
	require.NoError(t, err)

	return commentID
}

// commentStats возвращает статистику треда фигуры, userID = nil — анонимный embed.
func commentStats(
	t *testing.T,
	queries *sqlc.Queries,
	diagramID string,
	shapeID domain.ShapeID,
	userID *string,
) sqlc.DiagramCommentStatsRow {
	t.Helper()

	rows, err := queries.DiagramCommentStats(testCtx, diagramID, userID)
	require.NoError(t, err)

	for _, row := range rows {
		if row.ShapeID == shapeID.String() {
			return row
		}
	}

	t.Fatalf("no stats row for shape %s", shapeID)

	return sqlc.DiagramCommentStatsRow{}
}

// commentIsUnread возвращает флаги is_unread треда в порядке создания.
func commentIsUnread(
	t *testing.T,
	queries *sqlc.Queries,
	diagramID string,
	shapeID domain.ShapeID,
	userID string,
) []bool {
	t.Helper()

	rows, err := queries.DiagramCommentList(testCtx, sqlc.DiagramCommentListParams{
		DiagramID:      diagramID,
		DiagramShapeID: shapeID.String(),
		UserID:         userID,
	})
	require.NoError(t, err)

	flags := make([]bool, 0, len(rows))
	for _, row := range rows {
		flags = append(flags, row.IsUnread)
	}

	return flags
}

func TestIntegration_DiagramCommentReads(t *testing.T) {
	base := time.Now().Add(-time.Hour)

	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "каждый участник читает независимо",
			run: func(t *testing.T) {
				uc := setup(t)
				queries := sqlc.New(testDB.Pool())

				owner := createUser(t, uc, "reads-owner@example.com")
				viewer := createUser(t, uc, "reads-viewer@example.com")
				diagramID := createDiagram(t, uc, owner.ID, "Reads")
				addEditor(t, queries, diagramID, viewer.ID)
				shapeID := createShape(t, queries, diagramID)

				addComment(t, queries, diagramID, shapeID, owner.ID, base)
				lastID := addComment(t, queries, diagramID, shapeID, viewer.ID, base.Add(time.Minute))

				assert.Equal(t, []bool{false, true}, commentIsUnread(t, queries, diagramID, shapeID, owner.ID))
				assert.Equal(t, []bool{true, false}, commentIsUnread(t, queries, diagramID, shapeID, viewer.ID))

				require.NoError(t, queries.DiagramCommentReadUpsert(testCtx, sqlc.DiagramCommentReadUpsertParams{
					ID:             lastID,
					DiagramID:      diagramID,
					DiagramShapeID: shapeID.String(),
					UserID:         owner.ID,
				}))

				// Отметка владельца не влияет на непрочитанные второго участника.
				assert.Zero(t, commentStats(t, queries, diagramID, shapeID, &owner.ID).UnreadCount)
				assert.Equal(t, int32(1), commentStats(t, queries, diagramID, shapeID, &viewer.ID).UnreadCount)
			},
		},
		{
			name: "свои комментарии не считаются непрочитанными",
			run: func(t *testing.T) {
				uc := setup(t)
				queries := sqlc.New(testDB.Pool())

				owner := createUser(t, uc, "own-owner@example.com")
				viewer := createUser(t, uc, "own-viewer@example.com")
				diagramID := createDiagram(t, uc, owner.ID, "Own")
				addEditor(t, queries, diagramID, viewer.ID)
				shapeID := createShape(t, queries, diagramID)

				addComment(t, queries, diagramID, shapeID, owner.ID, base)

				stats := commentStats(t, queries, diagramID, shapeID, &owner.ID)
				assert.Equal(t, int32(1), stats.CommentCount)
				assert.Zero(t, stats.UnreadCount)
				assert.Equal(t, []bool{false}, commentIsUnread(t, queries, diagramID, shapeID, owner.ID))
			},
		},
		{
			name: "анонимный embed видит общий счётчик без непрочитанных",
			run: func(t *testing.T) {
				uc := setup(t)
				queries := sqlc.New(testDB.Pool())

				owner := createUser(t, uc, "embed-owner@example.com")
				diagramID := createDiagram(t, uc, owner.ID, "Embed")
				shapeID := createShape(t, queries, diagramID)

				addComment(t, queries, diagramID, shapeID, owner.ID, base)

				stats := commentStats(t, queries, diagramID, shapeID, nil)
				assert.Equal(t, int32(1), stats.CommentCount)
				assert.Zero(t, stats.UnreadCount)
			},
		},
		{
			name: "повторная отметка не откатывает прочитанное",
			run: func(t *testing.T) {
				uc := setup(t)
				queries := sqlc.New(testDB.Pool())

				owner := createUser(t, uc, "monotonic-owner@example.com")
				viewer := createUser(t, uc, "monotonic-viewer@example.com")
				diagramID := createDiagram(t, uc, owner.ID, "Monotonic")
				addEditor(t, queries, diagramID, viewer.ID)
				shapeID := createShape(t, queries, diagramID)

				firstID := addComment(t, queries, diagramID, shapeID, viewer.ID, base)
				lastID := addComment(t, queries, diagramID, shapeID, viewer.ID, base.Add(time.Minute))

				markRead := func(commentID string) {
					require.NoError(t, queries.DiagramCommentReadUpsert(testCtx, sqlc.DiagramCommentReadUpsertParams{
						ID:             commentID,
						DiagramID:      diagramID,
						DiagramShapeID: shapeID.String(),
						UserID:         owner.ID,
					}))
				}

				markRead(lastID)
				markRead(firstID)

				var lastReadAt time.Time
				err := testDB.Pool().QueryRow(testCtx,
					`SELECT last_read_at FROM diagram_comment_reads
					WHERE diagram_shape_id = $1 AND user_id = $2`,
					shapeID.String(), owner.ID,
				).Scan(&lastReadAt)
				require.NoError(t, err)

				assert.WithinDuration(t, base.Add(time.Minute), lastReadAt, time.Second)
				assert.Zero(t, commentStats(t, queries, diagramID, shapeID, &owner.ID).UnreadCount)
			},
		},
		{
			name: "чужой lastCommentId не меняет отметку",
			run: func(t *testing.T) {
				uc := setup(t)
				queries := sqlc.New(testDB.Pool())

				owner := createUser(t, uc, "foreign-owner@example.com")
				diagramID := createDiagram(t, uc, owner.ID, "Foreign")
				shapeID := createShape(t, queries, diagramID)
				otherShapeID := createShape(t, queries, diagramID)

				addComment(t, queries, diagramID, shapeID, owner.ID, base)
				foreignID := addComment(t, queries, diagramID, otherShapeID, owner.ID, base)

				require.NoError(t, queries.DiagramCommentReadUpsert(testCtx, sqlc.DiagramCommentReadUpsertParams{
					ID:             foreignID,
					DiagramID:      diagramID,
					DiagramShapeID: shapeID.String(),
					UserID:         owner.ID,
				}))

				var reads int
				err := testDB.Pool().QueryRow(testCtx,
					`SELECT count(*) FROM diagram_comment_reads
					WHERE diagram_shape_id = $1 AND user_id = $2`,
					shapeID.String(), owner.ID,
				).Scan(&reads)
				require.NoError(t, err)

				assert.Zero(t, reads)
			},
		},
		{
			name: "список диаграмм суммирует непрочитанные по фигурам",
			run: func(t *testing.T) {
				uc := setup(t)
				queries := sqlc.New(testDB.Pool())

				owner := createUser(t, uc, "list-owner@example.com")
				viewer := createUser(t, uc, "list-viewer@example.com")
				diagramID := createDiagram(t, uc, owner.ID, "List")
				addEditor(t, queries, diagramID, viewer.ID)

				shapeID := createShape(t, queries, diagramID)
				otherShapeID := createShape(t, queries, diagramID)
				firstID := addComment(t, queries, diagramID, shapeID, owner.ID, base)
				addComment(t, queries, diagramID, otherShapeID, owner.ID, base.Add(time.Minute))

				unreadCount := func() int32 {
					rows, err := queries.DiagramList(testCtx, viewer.ID)
					require.NoError(t, err)

					for _, row := range rows {
						if row.ID == diagramID {
							return row.UnreadCommentCount
						}
					}

					t.Fatalf("diagram %s is missing in list", diagramID)

					return 0
				}

				assert.Equal(t, int32(2), unreadCount())

				require.NoError(t, queries.DiagramCommentReadUpsert(testCtx, sqlc.DiagramCommentReadUpsertParams{
					ID:             firstID,
					DiagramID:      diagramID,
					DiagramShapeID: shapeID.String(),
					UserID:         viewer.ID,
				}))

				assert.Equal(t, int32(1), unreadCount())
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}
