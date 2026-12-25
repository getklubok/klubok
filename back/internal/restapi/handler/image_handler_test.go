package handler

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"klubok/internal/application/service/image"
	"klubok/internal/domain"
	"klubok/internal/restapi/oas"
)

// trackingReader запоминает, закрыл ли его хендлер.
type trackingReader struct {
	io.Reader

	closed bool
}

func (r *trackingReader) Close() error {
	r.closed = true

	return nil
}

func TestImage_UnsupportedMime(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diag-1")
		imageID   = domain.ImageID("image-1")
		token     = "token"
	)

	tests := []struct {
		name   string
		want   any
		handle func(t *testing.T, reader *trackingReader) any
	}{
		{
			name: "ImageGet",
			want: &oas.ImageGetInternalServerError{},
			handle: func(t *testing.T, reader *trackingReader) any {
				t.Helper()

				h := &Image{
					permissionService: allowPerms(t, diagramID, "user-1", true, nil,
						domain.DiagramCollaboratorPermissionOwner,
						domain.DiagramCollaboratorPermissionEdit,
						domain.DiagramCollaboratorPermissionView,
					),
					imageService: openImage(t, diagramID, imageID, image.VariantFull, image.File{
						Reader:       reader,
						Mime:         "image/gif",
						OriginalName: "scheme.gif",
					}, nil),
					log: zap.NewNop(),
				}

				got, err := h.ImageGet(claimsContext(), oas.ImageGetParams{
					DiagramId: oas.Ulid(diagramID),
					ImageId:   oas.Ulid(imageID),
					Variant:   oas.ImageVariantEnumFull,
				})
				require.NoError(t, err)

				return got
			},
		},
		{
			name: "EmbedImageGet",
			want: &oas.EmbedImageGetInternalServerError{},
			handle: func(t *testing.T, reader *trackingReader) any {
				t.Helper()

				h := &Image{
					embedService: embedByToken(t, token, diagramID, nil),
					imageService: openImage(t, diagramID, imageID, image.VariantFull, image.File{
						Reader:       reader,
						Mime:         "image/gif",
						OriginalName: "scheme.gif",
					}, nil),
					log: zap.NewNop(),
				}

				got, err := h.EmbedImageGet(context.Background(), oas.EmbedImageGetParams{
					Token:   token,
					ImageId: oas.Ulid(imageID),
					Variant: oas.ImageVariantEnumFull,
				})
				require.NoError(t, err)

				return got
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := &trackingReader{Reader: strings.NewReader("gif bytes")}

			assert.Equal(t, tt.want, tt.handle(t, reader))
			assert.True(t, reader.closed, "reader must be closed when the body is not sent")
		})
	}
}

func TestImage_EmbedImageGet(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diag-1")
		imageID   = domain.ImageID("image-1")
		token     = "token"
	)

	tests := []struct {
		name    string
		params  oas.EmbedImageGetParams
		handler func(t *testing.T) *Image
		want    oas.EmbedImageGetRes
	}{
		{
			name:   "Preview is rejected in embed",
			params: oas.EmbedImageGetParams{Token: token, ImageId: oas.Ulid(imageID), Variant: oas.ImageVariantEnum("preview")},
			handler: func(t *testing.T) *Image {
				t.Helper()

				return &Image{log: zap.NewNop()}
			},
			want: &oas.EmbedImageGetBadRequest{},
		},
		{
			name:   "Image of another diagram",
			params: oas.EmbedImageGetParams{Token: token, ImageId: oas.Ulid(imageID), Variant: oas.ImageVariantEnumFull},
			handler: func(t *testing.T) *Image {
				t.Helper()

				return &Image{
					embedService: embedByToken(t, token, diagramID, nil),
					imageService: openImage(t, diagramID, imageID, image.VariantFull, image.File{}, image.ErrNotFound),
					log:          zap.NewNop(),
				}
			},
			want: &oas.EmbedImageGetNotFound{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.handler(t).EmbedImageGet(context.Background(), tt.params)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestEmbedImageGetResponse(t *testing.T) {
	tests := []struct {
		name     string
		mime     string
		wantType any
		wantErr  string
	}{
		{
			name:     "png",
			mime:     imageMimePNG,
			wantType: &oas.ImageVariantsImagePNGHeaders{},
		},
		{
			name:     "jpeg",
			mime:     imageMimeJPEG,
			wantType: &oas.ImageVariantsImageJpegHeaders{},
		},
		{
			name:    "unsupported mime",
			mime:    "image/gif",
			wantErr: `unsupported image mime "image/gif"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := image.File{
				Reader:       &trackingReader{Reader: strings.NewReader("image bytes")},
				Mime:         tt.mime,
				OriginalName: "scheme.png",
				Size:         11,
			}

			got, err := embedImageGetResponse(file)
			if tt.wantErr != "" {
				require.EqualError(t, err, tt.wantErr)
				assert.Nil(t, got)

				return
			}

			require.NoError(t, err)
			assert.IsType(t, tt.wantType, got)
		})
	}
}

func TestContentDisposition(t *testing.T) {
	tests := []struct {
		name    string
		variant image.Variant
		file    string
		want    string
	}{
		{
			name:    "Inline ASCII name",
			variant: image.VariantFull,
			file:    "scheme.png",
			want:    `inline; filename="scheme.png"; filename*=UTF-8''scheme.png`,
		},
		{
			name:    "Attachment ASCII name",
			variant: image.VariantDownload,
			file:    "scheme-1_v2.png",
			want:    `attachment; filename="scheme-1_v2.png"; filename*=UTF-8''scheme-1_v2.png`,
		},
		{
			name:    "Non ASCII name keeps ASCII fallback",
			variant: image.VariantDownload,
			file:    "схема.png",
			want:    `attachment; filename="image.png"; filename*=UTF-8''%D1%81%D1%85%D0%B5%D0%BC%D0%B0.png`,
		},
		{
			name:    "Quotes and backslash are neutralized",
			variant: image.VariantFull,
			file:    `a"b\c.png`,
			want:    `inline; filename="a_b_c.png"; filename*=UTF-8''a%22b%5Cc.png`,
		},
		{
			name:    "Control characters are replaced",
			variant: image.VariantFull,
			file:    "bad\x00name\x1f.png",
			want:    `inline; filename="bad_name_.png"; filename*=UTF-8''bad%00name%1F.png`,
		},
		{
			name:    "Empty name",
			variant: image.VariantFull,
			file:    "",
			want:    `inline; filename="image"; filename*=UTF-8''image`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, contentDisposition(tt.variant, tt.file))
		})
	}
}

// FuzzContentDisposition проверяет, что заголовок остаётся безопасным для
// вставки в HTTP-ответ при любом имени файла.
func FuzzContentDisposition(f *testing.F) {
	for _, seed := range []string{
		"scheme.png",
		`a"b\c.png`,
		"bad\x00name\x1f.png",
		".png",
		"",
		"日本",
		"схема.png",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, name string) {
		got := contentDisposition(image.VariantFull, name)

		for i := range len(got) {
			require.True(t, got[i] >= ' ' && got[i] < 0x7f, "byte %q is not printable ASCII in %q", got[i], got)
		}

		rest, ok := strings.CutPrefix(got, `inline; filename="`)
		require.True(t, ok, got)

		value, rest, ok := strings.Cut(rest, `"; filename*=UTF-8''`)
		require.True(t, ok, got)
		assert.NotContains(t, value, `"`)
		assert.NotContains(t, value, `\`)
		assert.NotContains(t, rest, `"`)
		assert.NotContains(t, rest, `\`)
	})
}
