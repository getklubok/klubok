package image

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"klubok/internal/application/service/image/mocks"
	"klubok/internal/application/zapctx"
	"klubok/internal/db/sqlc"
	"klubok/internal/domain"
	"klubok/internal/provider/storage"
)

const testMaxPixels = 10000

func TestService_Upload(t *testing.T) {
	tests := []struct {
		name              string
		width             int
		height            int
		encode            func(*testing.T, int, int) []byte
		fileName          string
		cfg               Config
		wantMime          string
		wantExt           string
		wantFormat        string
		wantName          string
		wantFullSame      bool
		wantPreviewWidth  int
		wantPreviewHeight int
	}{
		{
			name:       "PNG with jpg name",
			width:      80,
			height:     60,
			encode:     encodePNG,
			fileName:   "photo.jpg",
			cfg:        Config{MaxFileSizeBytes: 1 << 20, MaxPixels: testMaxPixels, PreviewMaxSidePx: 20, FullscreenMaxSidePx: 40},
			wantMime:   mimePNG,
			wantExt:    extPNG,
			wantFormat: formatPNG,
			wantName:   "photo.jpg",

			wantPreviewWidth:  20,
			wantPreviewHeight: 15,
		},
		{
			name:       "Small JPEG is not upscaled",
			width:      10,
			height:     8,
			encode:     encodeJPEG,
			fileName:   "tiny.jpeg",
			cfg:        Config{MaxFileSizeBytes: 1 << 20, MaxPixels: testMaxPixels, PreviewMaxSidePx: 20, FullscreenMaxSidePx: 40},
			wantMime:   mimeJPEG,
			wantExt:    extJPEG,
			wantFormat: formatJPEG,
			wantName:   "tiny.jpeg",
			// fullscreen без уменьшения сохраняет байты оригинала
			wantFullSame: true,

			wantPreviewWidth:  10,
			wantPreviewHeight: 8,
		},
		{
			name:       "Path components are removed from name",
			width:      40,
			height:     30,
			encode:     encodePNG,
			fileName:   `..\photos\scheme.png`,
			cfg:        Config{MaxFileSizeBytes: 1 << 20, MaxPixels: testMaxPixels, PreviewMaxSidePx: 20, FullscreenMaxSidePx: 40},
			wantMime:   mimePNG,
			wantExt:    extPNG,
			wantFormat: formatPNG,
			wantName:   "scheme.png",

			wantPreviewWidth:  20,
			wantPreviewHeight: 15,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := tt.encode(t, tt.width, tt.height)
			hash := sha256Hex(file)

			store := newFakeStorage()

			var created sqlc.ImageCreateParams

			querier := mocks.NewQuerierMock(t)
			querier.EXPECT().
				ImageCreate(mock.Anything, mock.Anything).
				RunAndReturn(func(_ context.Context, arg sqlc.ImageCreateParams) (sqlc.Image, error) {
					created = arg

					return sqlc.Image{ID: arg.ID, DiagramID: arg.DiagramID, BlobHash: arg.BlobHash}, nil
				})

			svc := NewService(querier, store, nil, tt.cfg, zapctx.NewLogger(zap.NewNop()))
			svc.idFunc = func() string { return "image-id" }

			got, err := svc.Upload(context.Background(), domain.DiagramID("diagram-id"), tt.fileName, bytes.NewReader(file))
			require.NoError(t, err)

			assert.Equal(t, "image-id", got.ID)
			assert.Equal(t, tt.wantName, got.OriginalName)
			assert.Equal(t, tt.wantMime, got.Mime)
			assert.Equal(t, tt.width, got.Width)
			assert.Equal(t, tt.height, got.Height)

			previewCfg, previewFormat := decodeDataURL(t, got.Pv)
			assert.Equal(t, formatJPEG, previewFormat)
			assert.Equal(t, tt.wantPreviewWidth, previewCfg.Width)
			assert.Equal(t, tt.wantPreviewHeight, previewCfg.Height)

			originalKey := storage.OriginalKey(hash, tt.wantExt)
			fullKey := storage.FullKey(hash, tt.wantExt)

			original, ok := store.object(originalKey)
			require.True(t, ok)
			assert.Equal(t, file, original)
			assert.Equal(t, tt.wantMime, store.contentType(originalKey))

			fullscreen, ok := store.object(fullKey)
			require.True(t, ok)
			assert.Equal(t, tt.wantMime, store.contentType(fullKey))

			if tt.wantFullSame {
				assert.Equal(t, file, fullscreen)
			} else {
				fullCfg, fullFormat, err := image.DecodeConfig(bytes.NewReader(fullscreen))
				require.NoError(t, err)

				wantWidth, wantHeight := fitSize(tt.width, tt.height, tt.cfg.FullscreenMaxSidePx)
				assert.Equal(t, tt.wantFormat, fullFormat)
				assert.Equal(t, wantWidth, fullCfg.Width)
				assert.Equal(t, wantHeight, fullCfg.Height)
			}

			assert.Equal(t, "image-id", created.ID)
			assert.Equal(t, "diagram-id", created.DiagramID)
			assert.Equal(t, hash, created.BlobHash)
			assert.Equal(t, tt.wantMime, created.Mime)
			assert.Equal(t, tt.wantName, created.OriginalName)
			assert.NotEmpty(t, created.Preview)
			assert.Empty(t, svc.cleaner.queue)
			assert.Len(t, store.objects, 2, "успешная загрузка пишет ровно оригинал и fullscreen")
		})
	}
}

func TestService_Upload_Invalid(t *testing.T) {
	validPNG := encodePNG(t, 40, 30)
	validJPEG := encodeJPEG(t, 40, 30)

	tests := []struct {
		name    string
		file    []byte
		cfg     Config
		wantErr error
	}{
		{
			name:    "Truncated PNG",
			file:    validPNG[:len(validPNG)/2],
			cfg:     Config{MaxFileSizeBytes: 1 << 20, MaxPixels: testMaxPixels, PreviewMaxSidePx: 10, FullscreenMaxSidePx: 20},
			wantErr: ErrInvalidImage,
		},
		{
			name:    "Truncated JPEG",
			file:    validJPEG[:len(validJPEG)/2],
			cfg:     Config{MaxFileSizeBytes: 1 << 20, MaxPixels: testMaxPixels, PreviewMaxSidePx: 10, FullscreenMaxSidePx: 20},
			wantErr: ErrInvalidImage,
		},
		{
			name:    "Empty file",
			file:    nil,
			cfg:     Config{MaxFileSizeBytes: 1 << 20, MaxPixels: testMaxPixels, PreviewMaxSidePx: 10, FullscreenMaxSidePx: 20},
			wantErr: ErrInvalidImage,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStorage()
			querier := mocks.NewQuerierMock(t)
			svc := NewService(querier, store, nil, tt.cfg, zapctx.NewLogger(zap.NewNop()))

			_, err := svc.Upload(context.Background(), domain.DiagramID("diagram-id"), "image.png", bytes.NewReader(tt.file))
			require.ErrorIs(t, err, tt.wantErr)

			assert.Zero(t, store.putCallCount())
			assert.Empty(t, svc.cleaner.queue)
		})
	}
}

func TestService_Upload_PutErrors(t *testing.T) {
	errPut := errors.New("put failed")

	tests := []struct {
		name        string
		putErrOn    int
		wantObjects int
		wantEnqueue bool
	}{
		{
			name:     "Original put error",
			putErrOn: 1,
		},
		{
			// Оригинал уже записан; его файл удалит очиститель.
			name:        "Fullscreen put error",
			putErrOn:    2,
			wantObjects: 1,
			wantEnqueue: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := encodePNG(t, 80, 60)
			store := newFakeStorage()
			store.putErrOn = tt.putErrOn
			store.putErr = errPut

			querier := mocks.NewQuerierMock(t)
			svc := NewService(querier, store, nil, Config{
				MaxFileSizeBytes:    1 << 20,
				MaxPixels:           testMaxPixels,
				PreviewMaxSidePx:    20,
				FullscreenMaxSidePx: 40,
			}, zapctx.NewLogger(zap.NewNop()))

			_, err := svc.Upload(context.Background(), domain.DiagramID("diagram-id"), "image.png", bytes.NewReader(file))
			assert.ErrorIs(t, err, errPut)
			assert.Len(t, store.objects, tt.wantObjects)

			if tt.wantEnqueue {
				assert.Len(t, svc.cleaner.queue, 1)
			} else {
				assert.Empty(t, svc.cleaner.queue)
			}
		})
	}
}

func TestService_Upload_SizeLimits(t *testing.T) {
	file := encodePNG(t, 40, 30)
	size := int64(len(file))

	const pixels = 40 * 30

	tests := []struct {
		name        string
		maxFileSize int64
		maxPixels   int
		wantErr     error
	}{
		{
			name:        "File size equals limit",
			maxFileSize: size,
			maxPixels:   testMaxPixels,
		},
		{
			name:        "File size over limit by one",
			maxFileSize: size - 1,
			maxPixels:   testMaxPixels,
			wantErr:     ErrFileTooLarge,
		},
		{
			name:        "Pixel count equals limit",
			maxFileSize: 1 << 20,
			maxPixels:   pixels,
		},
		{
			name:        "Pixel count over limit by one",
			maxFileSize: 1 << 20,
			maxPixels:   pixels - 1,
			wantErr:     ErrInvalidImage,
		},
		{
			name:        "Zero file size limit",
			maxFileSize: 0,
			maxPixels:   testMaxPixels,
			wantErr:     ErrFileTooLarge,
		},
		{
			name:        "Zero pixel limit",
			maxFileSize: 1 << 20,
			maxPixels:   0,
			wantErr:     ErrInvalidImage,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStorage()

			querier := mocks.NewQuerierMock(t)
			querier.EXPECT().
				ImageCreate(mock.Anything, mock.Anything).
				Return(sqlc.Image{}, nil).
				Maybe()

			svc := NewService(querier, store, nil, Config{
				MaxFileSizeBytes:    tt.maxFileSize,
				MaxPixels:           tt.maxPixels,
				PreviewMaxSidePx:    20,
				FullscreenMaxSidePx: 40,
			}, zapctx.NewLogger(zap.NewNop()))

			_, err := svc.Upload(context.Background(), domain.DiagramID("diagram-id"), "image.png", bytes.NewReader(file))
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.Zero(t, store.putCallCount())

				return
			}

			require.NoError(t, err)
			assert.Equal(t, 2, store.putCallCount())
		})
	}
}

func TestDetectedFormat(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		wantFormat  string
		wantOK      bool
		wantExt     string
		wantExtErr  bool
	}{
		{name: "png", contentType: "image/png", wantFormat: formatPNG, wantOK: true, wantExt: extPNG},
		{name: "jpeg", contentType: "image/jpeg", wantFormat: formatJPEG, wantOK: true, wantExt: extJPEG},
		{name: "gif", contentType: "image/gif", wantExtErr: true},
		{name: "webp", contentType: "image/webp", wantExtErr: true},
		{name: "text with charset", contentType: "text/plain; charset=utf-8", wantExtErr: true},
		{name: "octet stream", contentType: "application/octet-stream", wantExtErr: true},
		{name: "empty", contentType: "", wantExtErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			format, ok := detectedFormat(tt.contentType)
			assert.Equal(t, tt.wantFormat, format)
			assert.Equal(t, tt.wantOK, ok)

			ext, err := extForMime(tt.contentType)
			if tt.wantExtErr {
				require.Error(t, err)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.wantExt, ext)
		})
	}
}

func FuzzWriteUpload(f *testing.F) {
	f.Add([]byte{}, int64(0))
	f.Add([]byte("a"), int64(1))
	f.Add([]byte("abc"), int64(2))
	f.Add([]byte("abc"), int64(3))

	f.Fuzz(func(t *testing.T, data []byte, maxSize int64) {
		if maxSize < 0 {
			return
		}

		var dst bytes.Buffer

		hash, size, err := writeUpload(&dst, bytes.NewReader(data), maxSize)
		if errors.Is(err, ErrFileTooLarge) {
			if int64(len(data)) <= maxSize {
				t.Fatalf("ErrFileTooLarge for %d bytes with limit %d", len(data), maxSize)
			}

			return
		}
		require.NoError(t, err)

		if int64(len(data)) > maxSize {
			t.Fatalf("no ErrFileTooLarge for %d bytes with limit %d", len(data), maxSize)
		}

		assert.Equal(t, int64(len(data)), size)
		assert.True(t, bytes.Equal(data, dst.Bytes()))
		assert.Equal(t, sha256Hex(data), hash)
	})
}

func TestService_Upload_InsertErrorEnqueuesCleanup(t *testing.T) {
	errInsert := errors.New("insert failed")

	file := encodePNG(t, 80, 60)
	hash := sha256Hex(file)

	store := newFakeStorage()
	querier := mocks.NewQuerierMock(t)
	querier.EXPECT().
		ImageCreate(mock.Anything, mock.Anything).
		Return(sqlc.Image{}, errInsert)

	svc := NewService(querier, store, nil, Config{
		MaxFileSizeBytes:    1 << 20,
		MaxPixels:           testMaxPixels,
		PreviewMaxSidePx:    20,
		FullscreenMaxSidePx: 40,
	}, zapctx.NewLogger(zap.NewNop()))

	_, err := svc.Upload(context.Background(), domain.DiagramID("diagram-id"), "image.png", bytes.NewReader(file))
	require.ErrorIs(t, err, errInsert)

	require.Len(t, svc.cleaner.queue, 1)

	task := <-svc.cleaner.queue
	require.Len(t, task, 1)
	assert.Equal(t, Blob{Hash: hash, Mime: mimePNG}, task[0])
}

func TestDecodeSize(t *testing.T) {
	tests := []struct {
		name        string
		file        []byte
		maxPixels   int
		wantWidth   int
		wantHeight  int
		wantErr     error
		wantErrText string
	}{
		{
			name:       "Valid PNG returns dimensions",
			file:       encodePNG(t, 40, 30),
			maxPixels:  10000,
			wantWidth:  40,
			wantHeight: 30,
		},
		{
			name:      "Zero width is invalid",
			file:      fakeImageFile(0, 10),
			maxPixels: 10000,
			wantErr:   ErrInvalidImage,
		},
		{
			name:      "Zero height is invalid",
			file:      fakeImageFile(10, 0),
			maxPixels: 10000,
			wantErr:   ErrInvalidImage,
		},
		{
			name:       "Pixel count equals limit is allowed",
			file:       encodePNG(t, 40, 30),
			maxPixels:  40 * 30,
			wantWidth:  40,
			wantHeight: 30,
		},
		{
			name:        "Pixel count over limit reports actual pixels",
			file:        encodePNG(t, 40, 30),
			maxPixels:   1199,
			wantErr:     ErrInvalidImage,
			wantErrText: "1200 pixels exceed limit 1199",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := os.CreateTemp(t.TempDir(), "decode-size-*")
			require.NoError(t, err)
			_, err = f.Write(tt.file)
			require.NoError(t, err)
			t.Cleanup(func() { _ = f.Close() })

			width, height, err := decodeSize(f, tt.maxPixels)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				if tt.wantErrText != "" {
					assert.Contains(t, err.Error(), tt.wantErrText)
				}

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.wantWidth, width)
			assert.Equal(t, tt.wantHeight, height)
		})
	}
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}
