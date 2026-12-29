package db

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/db/sqlc"
	"klubok/internal/domain"
)

type fakeDBTX struct {
	row pgx.Row
}

func (f fakeDBTX) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errors.New("unexpected Exec")
}

func (f fakeDBTX) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("unexpected Query")
}

func (f fakeDBTX) QueryRow(context.Context, string, ...any) pgx.Row {
	return f.row
}

func (f fakeDBTX) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, errors.New("unexpected CopyFrom")
}

type fakeRow struct {
	scan func(dest ...any) error
}

func (r fakeRow) Scan(dest ...any) error {
	return r.scan(dest...)
}

func setScanDest[T any](dest []any, index int, value T) error {
	ptr, ok := dest[index].(*T)
	if !ok {
		return fmt.Errorf("unexpected scan dest type at %d: %T", index, dest[index])
	}

	*ptr = value

	return nil
}

func TestDiagramShapeGet(t *testing.T) {
	now := time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC)
	shape := sqlc.DiagramShape{
		ID:        "shape-1",
		DiagramID: "diagram-1",
		Data:      domain.DiagramShape{ID: "shape-1", Type: domain.DiagramShapeTypeSquare},
		CreatedAt: now,
		UpdatedAt: now,
	}
	scanErr := errors.New("scan failed")

	tests := []struct {
		name    string
		row     pgx.Row
		want    sqlc.DiagramShape
		wantErr error
	}{
		{
			name: "returns shape",
			row: fakeRow{scan: func(dest ...any) error {
				return errors.Join(
					setScanDest(dest, 0, shape.ID),
					setScanDest(dest, 1, shape.DiagramID),
					setScanDest(dest, 2, shape.Data),
					setScanDest(dest, 3, shape.CreatedAt),
					setScanDest(dest, 4, shape.UpdatedAt),
				)
			}},
			want: shape,
		},
		{
			name:    "returns wrapped error",
			row:     fakeRow{scan: func(...any) error { return scanErr }},
			want:    sqlc.DiagramShape{},
			wantErr: scanErr,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := &UseCase{queries: sqlc.New(fakeDBTX{row: tt.row})}

			got, err := uc.DiagramShapeGet(context.Background(), "diagram-1", "shape-1")
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestBatchUpsertEmpty(t *testing.T) {
	tests := []struct {
		name string
		run  func(*UseCase) error
	}{
		{
			name: "shape upsert with nil slice",
			run: func(uc *UseCase) error {
				return uc.DiagramShapeBatchUpsert(context.Background(), "diagram-1", nil)
			},
		},
		{
			name: "shape upsert with empty slice",
			run: func(uc *UseCase) error {
				return uc.DiagramShapeBatchUpsert(context.Background(), "diagram-1", []domain.DiagramShape{})
			},
		},
		{
			name: "connection upsert with nil slice",
			run: func(uc *UseCase) error {
				return uc.DiagramConnectionBatchUpsert(context.Background(), "diagram-1", nil)
			},
		},
		{
			name: "connection upsert with empty slice",
			run: func(uc *UseCase) error {
				return uc.DiagramConnectionBatchUpsert(context.Background(), "diagram-1", []domain.DiagramConnection{})
			},
		},
		{
			name: "batch apply with empty changes",
			run: func(uc *UseCase) error {
				_, err := uc.DiagramBatchApply(context.Background(), DiagramBatchApplyParams{DiagramID: "diagram-1"})

				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// A nil pool proves the empty-input guard returns without opening a transaction.
			require.NoError(t, tt.run(&UseCase{}))
		})
	}
}

func TestShapeImageID(t *testing.T) {
	tests := []struct {
		name  string
		shape sqlc.DiagramShape
		want  string
	}{
		{
			name:  "Image shape with image",
			shape: sqlc.DiagramShape{Data: domain.DiagramShape{Type: domain.DiagramShapeTypeImage, Img: "image-1"}},
			want:  "image-1",
		},
		{
			name:  "Image shape without image",
			shape: sqlc.DiagramShape{Data: domain.DiagramShape{Type: domain.DiagramShapeTypeImage}},
			want:  "",
		},
		{
			name:  "Square shape ignores img",
			shape: sqlc.DiagramShape{Data: domain.DiagramShape{Type: domain.DiagramShapeTypeSquare, Img: "image-1"}},
			want:  "",
		},
		{
			name:  "Text shape",
			shape: sqlc.DiagramShape{Data: domain.DiagramShape{Type: domain.DiagramShapeTypeText}},
			want:  "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, shapeImageID(tt.shape))
		})
	}
}

func TestImageBlobFromShape(t *testing.T) {
	row := sqlc.ImageDeleteForShapeRow{BlobHash: "hash-1", Mime: "image/png"}

	assert.Equal(t, ImageBlob{Hash: "hash-1", Mime: "image/png"}, imageBlobFromShape(row))
}

func TestImageBlobsFromDiagram(t *testing.T) {
	tests := []struct {
		name string
		rows []sqlc.ImageDeleteForDiagramRow
		want []ImageBlob
	}{
		{
			name: "No images",
			rows: nil,
			want: []ImageBlob{},
		},
		{
			name: "Multiple images",
			rows: []sqlc.ImageDeleteForDiagramRow{
				{BlobHash: "hash-1", Mime: "image/png"},
				{BlobHash: "hash-2", Mime: "image/jpeg"},
			},
			want: []ImageBlob{
				{Hash: "hash-1", Mime: "image/png"},
				{Hash: "hash-2", Mime: "image/jpeg"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, imageBlobsFromDiagram(tt.rows))
		})
	}
}

func TestCloneImageRows(t *testing.T) {
	now := time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC)
	preview := []byte("preview")

	tests := []struct {
		name     string
		images   []ImageClone
		wantRows []sqlc.ImageBulkInsertParams
		wantIDs  map[string]string
	}{
		{
			name:     "No images",
			images:   nil,
			wantRows: []sqlc.ImageBulkInsertParams{},
			wantIDs:  map[string]string{},
		},
		{
			name: "Images get new ids and keep blob hash",
			images: []ImageClone{
				{
					ID:           "image-1",
					BlobHash:     "hash-1",
					Preview:      preview,
					OriginalName: "photo.png",
					Mime:         "image/png",
				},
				{
					ID:           "image-2",
					BlobHash:     "hash-1",
					Preview:      preview,
					OriginalName: "photo.jpg",
					Mime:         "image/jpeg",
				},
			},
			wantRows: []sqlc.ImageBulkInsertParams{
				{
					ID:           "new-image-1",
					DiagramID:    "new-diagram",
					BlobHash:     "hash-1",
					Preview:      preview,
					OriginalName: "photo.png",
					Mime:         "image/png",
					CreatedAt:    now,
				},
				{
					ID:           "new-image-2",
					DiagramID:    "new-diagram",
					BlobHash:     "hash-1",
					Preview:      preview,
					OriginalName: "photo.jpg",
					Mime:         "image/jpeg",
					CreatedAt:    now,
				},
			},
			wantIDs: map[string]string{
				"image-1": "new-image-1",
				"image-2": "new-image-2",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ids := []string{"new-image-1", "new-image-2", "new-image-3"}
			calls := 0

			newID := func() string {
				require.Less(t, calls, len(ids), "unexpected id call")

				id := ids[calls]
				calls++

				return id
			}

			rows, imageIDs := cloneImageRows("new-diagram", tt.images, newID, now)
			assert.Equal(t, tt.wantRows, rows)
			assert.Equal(t, tt.wantIDs, imageIDs)
		})
	}
}

func TestCloneShapeData(t *testing.T) {
	imageIDs := map[string]string{"image-1": "new-image-1"}

	tests := []struct {
		name  string
		shape domain.DiagramShape
		want  domain.DiagramShape
	}{
		{
			name:  "Image reference is remapped and preview is dropped",
			shape: domain.DiagramShape{ID: "shape-1", Type: domain.DiagramShapeTypeImage, Img: "image-1", Pv: "data:image/jpeg;base64,preview"},
			want:  domain.DiagramShape{ID: "shape-1", Type: domain.DiagramShapeTypeImage, Img: "new-image-1"},
		},
		{
			name:  "Unknown image reference is kept",
			shape: domain.DiagramShape{ID: "shape-2", Type: domain.DiagramShapeTypeImage, Img: "image-2"},
			want:  domain.DiagramShape{ID: "shape-2", Type: domain.DiagramShapeTypeImage, Img: "image-2"},
		},
		{
			name:  "Other shape types are copied without preview",
			shape: domain.DiagramShape{ID: "shape-3", Type: domain.DiagramShapeTypeSquare, Pv: "data:image/jpeg;base64,preview"},
			want:  domain.DiagramShape{ID: "shape-3", Type: domain.DiagramShapeTypeSquare},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, cloneShapeData(tt.shape, imageIDs))
		})
	}
}

type fakeBeginner struct {
	tx  pgx.Tx
	err error
}

func (b fakeBeginner) Begin(context.Context) (pgx.Tx, error) {
	return b.tx, b.err
}

type fakeTx struct {
	pgx.Tx

	queryRowFn     func(query string) pgx.Row
	queryRowArgsFn func(query string, args ...any) pgx.Row
	execFn         func(query string) error
	execArgsFn     func(query string, args ...any) error
	queryFn        func(query string) (pgx.Rows, error)
	copyFromFn     func(table string) error
	commitErr      error
	commitCalls    int
	rollbackCalls  int
}

func (tx *fakeTx) Commit(context.Context) error {
	tx.commitCalls++

	return tx.commitErr
}

func (tx *fakeTx) Rollback(context.Context) error {
	tx.rollbackCalls++

	return nil
}

func (tx *fakeTx) Exec(_ context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	if tx.execArgsFn != nil {
		if err := tx.execArgsFn(query, args...); err != nil {
			return pgconn.CommandTag{}, err
		}

		return pgconn.NewCommandTag("INSERT 0 1"), nil
	}

	if tx.execFn == nil {
		return pgconn.CommandTag{}, fmt.Errorf("unexpected exec: %s", query)
	}

	if err := tx.execFn(query); err != nil {
		return pgconn.CommandTag{}, err
	}

	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

func (tx *fakeTx) Query(_ context.Context, query string, _ ...any) (pgx.Rows, error) {
	if tx.queryFn == nil {
		return nil, fmt.Errorf("unexpected query: %s", query)
	}

	return tx.queryFn(query)
}

func (tx *fakeTx) QueryRow(_ context.Context, query string, args ...any) pgx.Row {
	if tx.queryRowArgsFn != nil {
		return tx.queryRowArgsFn(query, args...)
	}

	if tx.queryRowFn == nil {
		return fakeRow{scan: func(...any) error {
			return fmt.Errorf("unexpected query row: %s", query)
		}}
	}

	return tx.queryRowFn(query)
}

func (tx *fakeTx) CopyFrom(_ context.Context, table pgx.Identifier, _ []string, _ pgx.CopyFromSource) (int64, error) {
	if tx.copyFromFn == nil {
		return 0, fmt.Errorf("unexpected copy from: %v", table)
	}

	return 0, tx.copyFromFn(table[0])
}

type fakeImageDeleteRows struct {
	pgx.Rows

	rows  []sqlc.ImageDeleteForDiagramRow
	index int
}

func (r *fakeImageDeleteRows) Close() {}

func (r *fakeImageDeleteRows) Next() bool {
	if r.index >= len(r.rows) {
		return false
	}

	r.index++

	return true
}

func (r *fakeImageDeleteRows) Scan(dest ...any) error {
	row := r.rows[r.index-1]

	return errors.Join(
		setScanDest(dest, 0, row.BlobHash),
		setScanDest(dest, 1, row.Mime),
	)
}

func (r *fakeImageDeleteRows) Err() error {
	return nil
}

type fakeConnectionListRows struct {
	pgx.Rows

	rows  []sqlc.DiagramConnection
	index int
}

func (r *fakeConnectionListRows) Close() {}

func (r *fakeConnectionListRows) Next() bool {
	if r.index >= len(r.rows) {
		return false
	}

	r.index++

	return true
}

func (r *fakeConnectionListRows) Scan(dest ...any) error {
	row := r.rows[r.index-1]

	return errors.Join(
		setScanDest(dest, 0, row.ID),
		setScanDest(dest, 1, row.DiagramID),
		setScanDest(dest, 2, row.FromShapeID),
		setScanDest(dest, 3, row.ToShapeID),
		setScanDest(dest, 4, row.CreatedAt),
		setScanDest(dest, 5, row.UpdatedAt),
	)
}

func (r *fakeConnectionListRows) Err() error {
	return nil
}

func newTxUseCase(tx pgx.Tx) *UseCase {
	return &UseCase{
		db:      fakeBeginner{tx: tx},
		queries: sqlc.New(fakeDBTX{}),
		idFunc:  func() string { return "generated-id" },
	}
}

func newSuccessTx() *fakeTx {
	return &fakeTx{
		execFn:     func(string) error { return nil },
		queryRowFn: func(string) pgx.Row { return fakeRow{scan: func(...any) error { return nil }} },
		queryFn: func(string) (pgx.Rows, error) {
			return &fakeImageDeleteRows{}, nil
		},
		copyFromFn: func(string) error { return nil },
	}
}

func scanErrRow(err error) pgx.Row {
	return fakeRow{scan: func(...any) error { return err }}
}

func shapeGetRow(shape sqlc.DiagramShape) pgx.Row {
	return fakeRow{scan: func(dest ...any) error {
		return errors.Join(
			setScanDest(dest, 0, shape.ID),
			setScanDest(dest, 1, shape.DiagramID),
			setScanDest(dest, 2, shape.Data),
			setScanDest(dest, 3, shape.CreatedAt),
			setScanDest(dest, 4, shape.UpdatedAt),
		)
	}}
}

func imageDeleteForShapeRow(row sqlc.ImageDeleteForShapeRow) pgx.Row {
	return fakeRow{scan: func(dest ...any) error {
		return errors.Join(
			setScanDest(dest, 0, row.BlobHash),
			setScanDest(dest, 1, row.Mime),
		)
	}}
}

func TestUseCase_TransactionSuccess(t *testing.T) {
	tests := []struct {
		name string
		run  func(context.Context, *UseCase) error
	}{
		{
			name: "UserCreate",
			run: func(ctx context.Context, uc *UseCase) error {
				user, err := uc.UserCreate(ctx, sqlc.UserCreateParams{ID: "user-1"}, sqlc.PrivacyLogCreateParams{UserID: "user-1"})
				assert.Equal(t, sqlc.User{}, user)

				return err
			},
		},
		{
			name: "UserCreateWithSSO",
			run: func(ctx context.Context, uc *UseCase) error {
				user, err := uc.UserCreateWithSSO(
					ctx,
					sqlc.UserCreateParams{ID: "user-1"},
					sqlc.PrivacyLogCreateParams{UserID: "user-1"},
					sqlc.UserSSOIdentityCreateParams{ID: "identity-1"},
				)
				assert.Equal(t, sqlc.User{}, user)

				return err
			},
		},
		{
			name: "DiagramCreate",
			run: func(ctx context.Context, uc *UseCase) error {
				diagram, err := uc.DiagramCreate(ctx, "diagram-1", "title", sqlc.DiagramCollaboratorUpsertParams{DiagramID: "diagram-1"})
				assert.Equal(t, sqlc.DiagramGetByUserRow{}, diagram)

				return err
			},
		},
		{
			name: "DiagramShapeBatchUpsert",
			run: func(ctx context.Context, uc *UseCase) error {
				return uc.DiagramShapeBatchUpsert(ctx, "diagram-1", []domain.DiagramShape{{ID: domain.ShapeID("shape-1")}})
			},
		},
		{
			name: "DiagramConnectionBatchUpsert",
			run: func(ctx context.Context, uc *UseCase) error {
				return uc.DiagramConnectionBatchUpsert(ctx, "diagram-1", []domain.DiagramConnection{{
					FromShapeID: domain.ShapeID("shape-1"),
					ToShapeID:   domain.ShapeID("shape-2"),
				}})
			},
		},
		{
			name: "DiagramDeleteWithImages",
			run: func(ctx context.Context, uc *UseCase) error {
				blobs, err := uc.DiagramDeleteWithImages(ctx, "diagram-1")
				assert.Empty(t, blobs)

				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx := newSuccessTx()
			uc := newTxUseCase(tx)

			require.NoError(t, tt.run(context.Background(), uc))
			assert.Equal(t, 1, tx.commitCalls)
		})
	}
}

func TestUseCase_DiagramCloneSuccess(t *testing.T) {
	t.Run("populated diagram gets every section copied", func(t *testing.T) {
		tx := newSuccessTx()
		uc := newTxUseCase(tx)

		result, err := uc.DiagramClone(context.Background(), DiagramCloneParams{
			NewDiagramID: "diagram-1",
			NewTitle:     "copy",
			OwnerUserID:  "user-1",
			Images:       []ImageClone{{ID: "image-1", BlobHash: "hash-1", Mime: "image/png"}},
			Shapes: []DiagramShapeClone{{
				ID:   "shape-1",
				Data: domain.DiagramShape{ID: domain.ShapeID("shape-1"), Type: domain.DiagramShapeTypeImage, Img: "image-1"},
			}},
			Connections: []DiagramConnectionClone{{FromShapeID: "shape-1", ToShapeID: "shape-2"}},
			Comments:    []DiagramCommentClone{{ID: "comment-1", DiagramShapeID: "shape-1", UserID: "user-1", Text: "hi"}},
			Collaborators: []DiagramCollaboratorClone{{
				ID:         "collab-1",
				UserID:     "user-2",
				Permission: domain.DiagramCollaboratorPermissionView,
			}},
		})
		require.NoError(t, err)
		assert.Equal(t, domain.DiagramCollaboratorPermissionOwner, result.Permission)
		assert.Equal(t, 1, tx.commitCalls)
	})

	t.Run("empty collections do not call bulk inserts", func(t *testing.T) {
		tx := newSuccessTx()
		tx.copyFromFn = func(table string) error {
			return fmt.Errorf("unexpected bulk insert: %s", table)
		}
		uc := newTxUseCase(tx)

		result, err := uc.DiagramClone(context.Background(), DiagramCloneParams{
			NewDiagramID: "diagram-1",
			NewTitle:     "copy",
			OwnerUserID:  "user-1",
		})
		require.NoError(t, err)
		assert.Equal(t, domain.DiagramCollaboratorPermissionOwner, result.Permission)
		assert.Equal(t, 1, tx.commitCalls)
	})
}

func TestUseCase_DiagramShapeDeleteWithImage(t *testing.T) {
	const (
		diagramID = "diagram-1"
		shapeID   = "shape-1"
	)

	imageShape := sqlc.DiagramShape{Data: domain.DiagramShape{
		Type: domain.DiagramShapeTypeImage,
		Img:  "image-1",
	}}
	squareShape := sqlc.DiagramShape{Data: domain.DiagramShape{Type: domain.DiagramShapeTypeSquare}}

	tests := []struct {
		name       string
		rowFor     func(query string) pgx.Row
		wantErr    string
		wantBlobs  []ImageBlob
		wantCommit int
	}{
		{
			name: "shape without image only deletes shape",
			rowFor: func(query string) pgx.Row {
				if strings.Contains(query, "FROM diagram_shapes") {
					return shapeGetRow(squareShape)
				}

				return scanErrRow(fmt.Errorf("unexpected query row: %s", query))
			},
			wantCommit: 1,
		},
		{
			name: "missing shape is still deleted idempotently",
			rowFor: func(query string) pgx.Row {
				if strings.Contains(query, "FROM diagram_shapes") {
					return scanErrRow(pgx.ErrNoRows)
				}

				return scanErrRow(fmt.Errorf("unexpected query row: %s", query))
			},
			wantCommit: 1,
		},
		{
			name: "other shape lookup error aborts transaction",
			rowFor: func(query string) pgx.Row {
				return scanErrRow(errors.New("lookup failed"))
			},
			wantErr: "get diagram shape",
		},
		{
			name: "image shape deletes image and returns blob",
			rowFor: func(query string) pgx.Row {
				switch {
				case strings.Contains(query, "FROM diagram_shapes"):
					return shapeGetRow(imageShape)
				case strings.Contains(query, "FROM images"):
					return imageDeleteForShapeRow(sqlc.ImageDeleteForShapeRow{BlobHash: "hash-1", Mime: "image/png"})
				default:
					return scanErrRow(fmt.Errorf("unexpected query row: %s", query))
				}
			},
			wantBlobs:  []ImageBlob{{Hash: "hash-1", Mime: "image/png"}},
			wantCommit: 1,
		},
		{
			name: "missing image row is ignored",
			rowFor: func(query string) pgx.Row {
				switch {
				case strings.Contains(query, "FROM diagram_shapes"):
					return shapeGetRow(imageShape)
				case strings.Contains(query, "FROM images"):
					return scanErrRow(pgx.ErrNoRows)
				default:
					return scanErrRow(fmt.Errorf("unexpected query row: %s", query))
				}
			},
			wantCommit: 1,
		},
		{
			name: "image delete error aborts transaction",
			rowFor: func(query string) pgx.Row {
				switch {
				case strings.Contains(query, "FROM diagram_shapes"):
					return shapeGetRow(imageShape)
				case strings.Contains(query, "FROM images"):
					return scanErrRow(errors.New("delete image failed"))
				default:
					return scanErrRow(fmt.Errorf("unexpected query row: %s", query))
				}
			},
			wantErr: "delete shape image",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx := newSuccessTx()
			tx.queryRowFn = tt.rowFor
			uc := newTxUseCase(tx)

			blobs, err := uc.DiagramShapeDeleteWithImage(context.Background(), diagramID, shapeID)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.wantBlobs, blobs)
			}
			assert.Equal(t, tt.wantCommit, tx.commitCalls)
		})
	}
}

//nolint:gocognit // табличный тест покрывает все ветки пакетного применения
func TestUseCase_DiagramBatchApply(t *testing.T) {
	const diagramID = "diagram-1"

	delShape := sqlc.DiagramShape{
		ID:        "shape-del",
		DiagramID: diagramID,
		Data:      domain.DiagramShape{ID: "shape-del", Type: domain.DiagramShapeTypeBox},
	}
	imgShape := sqlc.DiagramShape{
		ID:        "shape-img",
		DiagramID: diagramID,
		Data:      domain.DiagramShape{ID: "shape-img", Type: domain.DiagramShapeTypeImage, Img: "img-1"},
	}

	explicitConn := domain.DiagramConnection{FromShapeID: "shape-a", ToShapeID: "shape-b"}
	incidentConn := domain.DiagramConnection{FromShapeID: "shape-del", ToShapeID: "shape-a"}
	unrelatedConn := domain.DiagramConnection{FromShapeID: "shape-a", ToShapeID: "shape-c"}
	upsertConn := domain.DiagramConnection{FromShapeID: "shape-new", ToShapeID: "shape-a"}

	t.Run("applies all operations and returns deleted connections and image blobs", func(t *testing.T) {
		tx := newSuccessTx()
		execQueries := 0
		tx.execArgsFn = func(string, ...any) error {
			execQueries++

			return nil
		}
		tx.queryFn = func(string) (pgx.Rows, error) {
			return &fakeConnectionListRows{rows: []sqlc.DiagramConnection{
				{DiagramID: diagramID, FromShapeID: incidentConn.FromShapeID.String(), ToShapeID: incidentConn.ToShapeID.String()},
				{DiagramID: diagramID, FromShapeID: unrelatedConn.FromShapeID.String(), ToShapeID: unrelatedConn.ToShapeID.String()},
			}}, nil
		}
		tx.queryRowArgsFn = func(query string, args ...any) pgx.Row {
			switch {
			case strings.Contains(query, "FROM diagram_shapes"):
				shapeID, _ := args[0].(string)

				switch shapeID {
				case delShape.ID:
					return shapeGetRow(delShape)
				case imgShape.ID:
					return shapeGetRow(imgShape)
				default:
					return scanErrRow(pgx.ErrNoRows)
				}
			case strings.Contains(query, "FROM images"):
				return imageDeleteForShapeRow(sqlc.ImageDeleteForShapeRow{BlobHash: "hash-1", Mime: "image/png"})
			default:
				return scanErrRow(fmt.Errorf("unexpected query row: %s", query))
			}
		}
		uc := newTxUseCase(tx)

		result, err := uc.DiagramBatchApply(context.Background(), DiagramBatchApplyParams{
			DiagramID:         diagramID,
			UpsertShapes:      []domain.DiagramShape{{ID: "shape-new", Type: domain.DiagramShapeTypeBox}},
			DeleteShapeIDs:    []string{"shape-del", "shape-img", "shape-missing"},
			UpsertConnections: []domain.DiagramConnection{upsertConn},
			DeleteConnections: []domain.DiagramConnection{explicitConn},
		})
		require.NoError(t, err)
		assert.Equal(t, DiagramBatchApplyResult{
			DeletedConnections: []domain.DiagramConnection{explicitConn, incidentConn},
			ImageBlobs:         []ImageBlob{{Hash: "hash-1", Mime: "image/png"}},
		}, result)
		assert.Equal(t, 7, execQueries)
		assert.Equal(t, 1, tx.commitCalls)
		assert.Zero(t, tx.rollbackCalls)
	})

	tests := []struct {
		name         string
		params       DiagramBatchApplyParams
		setup        func(tx *fakeTx)
		wantErr      string
		wantCommit   int
		wantRollback int
	}{
		{
			name: "delete connection error rolls back",
			params: DiagramBatchApplyParams{
				DiagramID:         diagramID,
				DeleteConnections: []domain.DiagramConnection{explicitConn},
			},
			setup: func(tx *fakeTx) {
				tx.execArgsFn = func(query string, _ ...any) error {
					if strings.Contains(query, "DELETE FROM diagram_connections") {
						return errors.New("delete failed")
					}

					return nil
				}
			},
			wantErr:      "delete diagram connection",
			wantRollback: 1,
		},
		{
			name: "upsert shape error rolls back",
			params: DiagramBatchApplyParams{
				DiagramID:    diagramID,
				UpsertShapes: []domain.DiagramShape{{ID: "shape-new", Type: domain.DiagramShapeTypeBox}},
			},
			setup: func(tx *fakeTx) {
				tx.execArgsFn = func(query string, _ ...any) error {
					if strings.Contains(query, "INSERT INTO diagram_shapes") {
						return errors.New("upsert failed")
					}

					return nil
				}
			},
			wantErr:      "upsert diagram shape",
			wantRollback: 1,
		},
		{
			name: "connection list error rolls back",
			params: DiagramBatchApplyParams{
				DiagramID:      diagramID,
				DeleteShapeIDs: []string{"shape-del"},
			},
			setup: func(tx *fakeTx) {
				tx.queryFn = func(string) (pgx.Rows, error) {
					return nil, errors.New("list failed")
				}
			},
			wantErr:      "list diagram connections",
			wantRollback: 1,
		},
		{
			name: "incident connection delete error rolls back",
			params: DiagramBatchApplyParams{
				DiagramID:      diagramID,
				DeleteShapeIDs: []string{"shape-del"},
			},
			setup: func(tx *fakeTx) {
				tx.queryFn = func(string) (pgx.Rows, error) {
					return &fakeConnectionListRows{rows: []sqlc.DiagramConnection{
						{DiagramID: diagramID, FromShapeID: incidentConn.FromShapeID.String(), ToShapeID: incidentConn.ToShapeID.String()},
					}}, nil
				}
				tx.execArgsFn = func(query string, _ ...any) error {
					if strings.Contains(query, "DELETE FROM diagram_connections") {
						return errors.New("delete failed")
					}

					return nil
				}
			},
			wantErr:      "delete incident diagram connection",
			wantRollback: 1,
		},
		{
			name: "shape lookup error rolls back",
			params: DiagramBatchApplyParams{
				DiagramID:      diagramID,
				DeleteShapeIDs: []string{"shape-del"},
			},
			setup: func(tx *fakeTx) {
				tx.queryFn = func(string) (pgx.Rows, error) {
					return &fakeConnectionListRows{}, nil
				}
				tx.queryRowArgsFn = func(string, ...any) pgx.Row {
					return scanErrRow(errors.New("lookup failed"))
				}
			},
			wantErr:      "get diagram shape",
			wantRollback: 1,
		},
		{
			name: "shape delete error rolls back",
			params: DiagramBatchApplyParams{
				DiagramID:      diagramID,
				DeleteShapeIDs: []string{"shape-del"},
			},
			setup: func(tx *fakeTx) {
				tx.queryFn = func(string) (pgx.Rows, error) {
					return &fakeConnectionListRows{}, nil
				}
				tx.queryRowArgsFn = func(string, ...any) pgx.Row {
					return shapeGetRow(delShape)
				}
				tx.execArgsFn = func(query string, _ ...any) error {
					if strings.Contains(query, "DELETE FROM diagram_shapes") {
						return errors.New("delete failed")
					}

					return nil
				}
			},
			wantErr:      "delete diagram shape",
			wantRollback: 1,
		},
		{
			name: "image delete error rolls back",
			params: DiagramBatchApplyParams{
				DiagramID:      diagramID,
				DeleteShapeIDs: []string{"shape-img"},
			},
			setup: func(tx *fakeTx) {
				tx.queryFn = func(string) (pgx.Rows, error) {
					return &fakeConnectionListRows{}, nil
				}
				tx.queryRowArgsFn = func(query string, _ ...any) pgx.Row {
					if strings.Contains(query, "FROM diagram_shapes") {
						return shapeGetRow(imgShape)
					}

					return scanErrRow(errors.New("delete image failed"))
				}
			},
			wantErr:      "delete shape image",
			wantRollback: 1,
		},
		{
			name: "upsert connection error rolls back",
			params: DiagramBatchApplyParams{
				DiagramID:         diagramID,
				UpsertConnections: []domain.DiagramConnection{upsertConn},
			},
			setup: func(tx *fakeTx) {
				tx.execArgsFn = func(query string, _ ...any) error {
					if strings.Contains(query, "INSERT INTO diagram_connections") {
						return errors.New("upsert failed")
					}

					return nil
				}
			},
			wantErr:      "upsert diagram connection",
			wantRollback: 1,
		},
		{
			name: "commit error rolls back",
			params: DiagramBatchApplyParams{
				DiagramID:    diagramID,
				UpsertShapes: []domain.DiagramShape{{ID: "shape-new", Type: domain.DiagramShapeTypeBox}},
			},
			setup: func(tx *fakeTx) {
				tx.commitErr = errors.New("commit failed")
			},
			wantErr:      "commit transaction",
			wantCommit:   1,
			wantRollback: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx := newSuccessTx()
			tt.setup(tx)
			uc := newTxUseCase(tx)

			result, err := uc.DiagramBatchApply(context.Background(), tt.params)
			require.ErrorContains(t, err, tt.wantErr)
			assert.Equal(t, DiagramBatchApplyResult{}, result)
			assert.Equal(t, tt.wantCommit, tx.commitCalls)
			assert.Equal(t, tt.wantRollback, tx.rollbackCalls)
		})
	}
}

func TestUseCase_BeginError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	dsn := "postgres://user:pass@" + ln.Addr().String() + "/db?sslmode=disable"
	require.NoError(t, ln.Close())

	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	tests := []struct {
		name string
		run  func(*UseCase) error
	}{
		{
			name: "UserCreate",
			run: func(uc *UseCase) error {
				_, err := uc.UserCreate(ctx, sqlc.UserCreateParams{}, sqlc.PrivacyLogCreateParams{})
				return err
			},
		},
		{
			name: "UserCreateWithSSO",
			run: func(uc *UseCase) error {
				_, err := uc.UserCreateWithSSO(ctx, sqlc.UserCreateParams{}, sqlc.PrivacyLogCreateParams{}, sqlc.UserSSOIdentityCreateParams{})
				return err
			},
		},
		{
			name: "DiagramCreate",
			run: func(uc *UseCase) error {
				_, err := uc.DiagramCreate(ctx, "diagram-1", "title", sqlc.DiagramCollaboratorUpsertParams{})
				return err
			},
		},
		{
			name: "DiagramClone",
			run: func(uc *UseCase) error {
				_, err := uc.DiagramClone(ctx, DiagramCloneParams{NewDiagramID: "diagram-1", NewTitle: "title"})
				return err
			},
		},
		{
			name: "DiagramShapeBatchUpsert",
			run: func(uc *UseCase) error {
				return uc.DiagramShapeBatchUpsert(ctx, "diagram-1", []domain.DiagramShape{{ID: "shape-1"}})
			},
		},
		{
			name: "DiagramConnectionBatchUpsert",
			run: func(uc *UseCase) error {
				return uc.DiagramConnectionBatchUpsert(ctx, "diagram-1", []domain.DiagramConnection{{FromShapeID: "shape-1", ToShapeID: "shape-2"}})
			},
		},
		{
			name: "DiagramShapeDeleteWithImage",
			run: func(uc *UseCase) error {
				_, err := uc.DiagramShapeDeleteWithImage(ctx, "diagram-1", "shape-1")
				return err
			},
		},
		{
			name: "DiagramBatchApply",
			run: func(uc *UseCase) error {
				_, err := uc.DiagramBatchApply(ctx, DiagramBatchApplyParams{
					DiagramID:    "diagram-1",
					UpsertShapes: []domain.DiagramShape{{ID: "shape-1", Type: domain.DiagramShapeTypeBox}},
				})
				return err
			},
		},
		{
			name: "DiagramDeleteWithImages",
			run: func(uc *UseCase) error {
				_, err := uc.DiagramDeleteWithImages(ctx, "diagram-1")
				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := NewUseCase(pool, sqlc.New(pool))

			err := tt.run(uc)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "begin transaction")
		})
	}
}
