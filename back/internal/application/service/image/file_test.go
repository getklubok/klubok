package image

import (
	"context"
	"io"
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

const (
	testImageID   = domain.ImageID("image-id")
	testDiagramID = domain.DiagramID("diagram-id")
)

func TestParseVariant(t *testing.T) {
	tests := []struct {
		name    string
		variant string
		want    Variant
		wantErr bool
	}{
		{name: "full", variant: "full", want: VariantFull},
		{name: "download", variant: "download", want: VariantDownload},
		{name: "preview is not served", variant: "preview", wantErr: true},
		{name: "empty", variant: "", wantErr: true},
		{name: "case sensitive", variant: "Full", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseVariant(tt.variant)
			if tt.wantErr {
				require.Error(t, err)
				assert.Empty(t, got)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func FuzzParseVariant(f *testing.F) {
	f.Add("full")
	f.Add("download")
	f.Add("preview")
	f.Add("")

	f.Fuzz(func(t *testing.T, v string) {
		got, err := ParseVariant(v)

		switch v {
		case string(VariantFull), string(VariantDownload):
			require.NoError(t, err)
			assert.Equal(t, Variant(v), got)
		default:
			require.Error(t, err)
			assert.Empty(t, got)
		}
	})
}

func TestService_Open(t *testing.T) {
	const (
		hash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		blob = "blob content"
		name = "scheme.png"
	)

	tests := []struct {
		name            string
		variant         Variant
		mime            string
		objects         []string
		wantKey         string
		wantErrContains string
	}{
		{
			name:    "full variant reads fullscreen blob",
			variant: VariantFull,
			mime:    mimePNG,
			objects: []string{storage.OriginalKey(hash, extPNG), storage.FullKey(hash, extPNG)},
			wantKey: storage.FullKey(hash, extPNG),
		},
		{
			name:    "download variant reads original blob",
			variant: VariantDownload,
			mime:    mimeJPEG,
			objects: []string{storage.OriginalKey(hash, extJPEG), storage.FullKey(hash, extJPEG)},
			wantKey: storage.OriginalKey(hash, extJPEG),
		},
		{
			name:            "unsupported mime",
			variant:         VariantFull,
			mime:            "image/gif",
			wantErrContains: "unsupported image mime",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newTrackingStorage()
			for _, key := range tt.objects {
				store.objects[key] = []byte(blob)
			}

			querier := mocks.NewQuerierMock(t)
			querier.EXPECT().
				ImageGet(mock.Anything, testImageID.String(), testDiagramID.String()).
				Return(sqlc.Image{
					ID:           testImageID.String(),
					DiagramID:    testDiagramID.String(),
					BlobHash:     hash,
					Mime:         tt.mime,
					OriginalName: name,
				}, nil)

			svc := NewService(querier, store, nil, Config{}, zapctx.NewLogger(zap.NewNop()))

			got, err := svc.Open(context.Background(), testDiagramID, testImageID, tt.variant)

			if tt.wantErrContains != "" {
				require.Error(t, err)
				assert.ErrorContains(t, err, tt.wantErrContains)
				assert.NotErrorIs(t, err, ErrNotFound)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, int64(len(blob)), got.Size)
			assert.Equal(t, tt.mime, got.Mime)
			assert.Equal(t, name, got.OriginalName)
			assert.Equal(t, tt.wantKey, store.openedKey)

			data, err := io.ReadAll(got.Reader)
			require.NoError(t, err)
			assert.Equal(t, blob, string(data))

			require.NoError(t, got.Reader.Close())
		})
	}
}

// trackingStorage запоминает ключ, открытый через Open.
type trackingStorage struct {
	*fakeStorage

	openedKey string
}

func newTrackingStorage() *trackingStorage {
	return &trackingStorage{fakeStorage: newFakeStorage()}
}

func (s *trackingStorage) Open(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	s.openedKey = key

	return s.fakeStorage.Open(ctx, key)
}
