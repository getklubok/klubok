package image

import (
	"bytes"
	"context"
	"database/sql"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"klubok/internal/application/service/image/mocks"
	"klubok/internal/domain"
)

func TestAvatarService_Set(t *testing.T) {
	file := encodePNG(t, 20, 10)

	tests := []struct {
		name    string
		body    []byte
		setup   func(q *mocks.AvatarQuerierMock, captured *[]byte)
		wantErr error
	}{
		{
			name: "Success stores 100x100 JPEG",
			body: file,
			setup: func(q *mocks.AvatarQuerierMock, captured *[]byte) {
				q.EXPECT().
					AvatarUpsert(mock.Anything, "user-1", mock.Anything).
					Run(func(_ context.Context, _ string, data []byte) {
						*captured = data
					}).
					Return(nil)
			},
		},
		{
			name:    "Invalid image is rejected before upsert",
			body:    []byte("not an image"),
			wantErr: ErrInvalidImage,
		},
		{
			name: "Upsert error is wrapped",
			body: file,
			setup: func(q *mocks.AvatarQuerierMock, _ *[]byte) {
				q.EXPECT().
					AvatarUpsert(mock.Anything, "user-1", mock.Anything).
					Return(errDB)
			},
			wantErr: errDB,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := mocks.NewAvatarQuerierMock(t)
			var captured []byte
			if tt.setup != nil {
				tt.setup(q, &captured)
			}

			svc := NewAvatarService(q, AvatarConfig{MaxFileSizeBytes: 1 << 20, MaxPixels: 10_000})
			err := svc.Set(context.Background(), "user-1", bytes.NewReader(tt.body))
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)

				return
			}

			require.NoError(t, err)
			require.NotEmpty(t, captured)

			img, format, err := image.Decode(bytes.NewReader(captured))
			require.NoError(t, err)
			assert.Equal(t, "jpeg", format)
			assert.Equal(t, avatarSize, img.Bounds().Dx())
			assert.Equal(t, avatarSize, img.Bounds().Dy())
		})
	}
}

func TestAvatarService_Get(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(q *mocks.AvatarQuerierMock)
		want    []byte
		wantErr error
	}{
		{
			name: "Success returns avatar bytes",
			setup: func(q *mocks.AvatarQuerierMock) {
				q.EXPECT().
					AvatarGet(mock.Anything, "user-1").
					Return([]byte("jpeg-data"), nil)
			},
			want: []byte("jpeg-data"),
		},
		{
			name: "No rows returns avatar not found",
			setup: func(q *mocks.AvatarQuerierMock) {
				q.EXPECT().
					AvatarGet(mock.Anything, "user-1").
					Return(nil, sql.ErrNoRows)
			},
			wantErr: domain.ErrAvatarNotFound,
		},
		{
			name: "Get error is wrapped",
			setup: func(q *mocks.AvatarQuerierMock) {
				q.EXPECT().
					AvatarGet(mock.Anything, "user-1").
					Return(nil, errDB)
			},
			wantErr: errDB,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := mocks.NewAvatarQuerierMock(t)
			tt.setup(q)

			got, err := NewAvatarService(q, AvatarConfig{}).Get(context.Background(), "user-1")
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)

				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestAvatarService_Delete(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(q *mocks.AvatarQuerierMock)
		wantErr error
	}{
		{
			name: "Success deletes avatar",
			setup: func(q *mocks.AvatarQuerierMock) {
				q.EXPECT().
					AvatarDelete(mock.Anything, "user-1").
					Return(nil)
			},
		},
		{
			name: "Delete error is wrapped",
			setup: func(q *mocks.AvatarQuerierMock) {
				q.EXPECT().
					AvatarDelete(mock.Anything, "user-1").
					Return(errDB)
			},
			wantErr: errDB,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := mocks.NewAvatarQuerierMock(t)
			tt.setup(q)

			err := NewAvatarService(q, AvatarConfig{}).Delete(context.Background(), "user-1")
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)

				return
			}
			require.NoError(t, err)
		})
	}
}

func TestAvatarJPEGDimensionsAndLimits(t *testing.T) {
	pngBytes := func(width, height int) []byte {
		var buf bytes.Buffer
		require.NoError(t, png.Encode(&buf, solid(width, height, color.RGBA{R: 255, A: 255})))

		return buf.Bytes()
	}

	tests := []struct {
		name        string
		file        []byte
		maxPixels   int
		wantErr     error
		wantErrText string
	}{
		{
			name:        "zero width is invalid",
			file:        fakeImageFile(0, 10),
			maxPixels:   1000,
			wantErr:     ErrInvalidImage,
			wantErrText: "invalid image dimensions",
		},
		{
			name:        "zero height is invalid",
			file:        fakeImageFile(10, 0),
			maxPixels:   1000,
			wantErr:     ErrInvalidImage,
			wantErrText: "invalid image dimensions",
		},
		{
			name:      "pixel count equals limit is allowed",
			file:      pngBytes(10, 10),
			maxPixels: 100,
		},
		{
			name:        "pixel count over limit reports actual pixels",
			file:        pngBytes(20, 20),
			maxPixels:   100,
			wantErr:     ErrInvalidImage,
			wantErrText: "400 pixels exceed limit 100",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := avatarJPEG(bytes.NewReader(tt.file), 1<<20, tt.maxPixels)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				if tt.wantErrText != "" {
					assert.Contains(t, err.Error(), tt.wantErrText)
				}

				return
			}
			require.NoError(t, err)
		})
	}
}
