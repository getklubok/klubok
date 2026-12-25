package handler

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"klubok/internal/application/service/image"
	"klubok/internal/domain"
	"klubok/internal/restapi/handler/mocks"
	"klubok/internal/restapi/oas"
)

func TestImage_ImageUpload(t *testing.T) {
	const diagramID = domain.DiagramID("diag-1")

	t.Run("success", func(t *testing.T) {
		imageSvc := mocks.NewImageServiceMock(t)
		imageSvc.EXPECT().
			Upload(mock.Anything, diagramID, "pic.png", mock.Anything).
			Return(image.UploadResult{
				ID:           "image-1",
				OriginalName: "pic.png",
				Mime:         "image/png",
				Width:        100,
				Height:       80,
				Pv:           "data:image/png;base64,AAAA",
			}, nil)

		h := &Image{
			imageService: imageSvc,
			permissionService: allowPerms(t, diagramID, "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionEdit,
			),
			log: zap.NewNop(),
		}

		req := &oas.ImageUploadReq{}
		req.File.Name = "pic.png"
		req.File.File = strings.NewReader("png bytes")

		got, err := h.ImageUpload(userCtx("user-1"), req, oas.ImageUploadParams{DiagramId: "diag-1"})
		require.NoError(t, err)
		res, ok := got.(*oas.ImageUploadResponse)
		require.True(t, ok)
		assert.Equal(t, oas.Ulid("image-1"), res.ID)
		assert.Equal(t, "pic.png", res.OriginalName)
		assert.Equal(t, "image/png", res.Mime)
		assert.Equal(t, int32(100), res.Width)
		assert.Equal(t, int32(80), res.Height)
		assert.Equal(t, "data:image/png;base64,AAAA", res.Pv)
	})

	t.Run("empty file returns bad request", func(t *testing.T) {
		h := &Image{
			permissionService: allowPerms(t, diagramID, "user-1", true, nil,
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionEdit,
			),
			log: zap.NewNop(),
		}

		got, err := h.ImageUpload(userCtx("user-1"), &oas.ImageUploadReq{}, oas.ImageUploadParams{DiagramId: "diag-1"})
		require.NoError(t, err)
		assert.Equal(t, &oas.ImageUploadBadRequest{}, got)
	})

	t.Run("upload error mapping", func(t *testing.T) {
		tests := []struct {
			name string
			err  error
			want oas.ImageUploadRes
		}{
			{name: "too large", err: image.ErrFileTooLarge, want: &oas.ImageUploadRequestEntityTooLarge{}},
			{name: "invalid image", err: image.ErrInvalidImage, want: &oas.ImageUploadBadRequest{}},
			{name: "internal", err: assert.AnError, want: &oas.ImageUploadInternalServerError{}},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				imageSvc := mocks.NewImageServiceMock(t)
				imageSvc.EXPECT().
					Upload(mock.Anything, diagramID, "pic.png", mock.Anything).
					Return(image.UploadResult{}, tt.err)

				h := &Image{
					imageService: imageSvc,
					permissionService: allowPerms(t, diagramID, "user-1", true, nil,
						domain.DiagramCollaboratorPermissionOwner,
						domain.DiagramCollaboratorPermissionEdit,
					),
					log: zap.NewNop(),
				}

				req := &oas.ImageUploadReq{}
				req.File.Name = "pic.png"
				req.File.File = strings.NewReader("bytes")

				got, err := h.ImageUpload(userCtx("user-1"), req, oas.ImageUploadParams{DiagramId: "diag-1"})
				require.NoError(t, err)
				assert.Equal(t, tt.want, got)
			})
		}
	})
}

func TestASCIIPartAndFilenameBoundaries(t *testing.T) {
	t.Run("asciiPart collapse and boundaries", func(t *testing.T) {
		tests := []struct {
			name string
			in   string
			want string
		}{
			{name: "printable boundary space kept", in: "a b", want: "a b"},
			{name: "tilde kept", in: "a~b", want: "a~b"},
			{name: "DEL is invalid", in: "a\x7fb", want: "a_b"},
			{name: "quote and backslash invalid", in: `a"b\c`, want: "a_b_c"},
			{name: "leading invalid keeps underscore", in: "\x00a", want: "_a"},
			{name: "consecutive invalid collapse", in: "a\x00\x01b", want: "a_b"},
			{name: "non-ascii collapses to single underscore", in: "日a", want: "_a"},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				assert.Equal(t, tt.want, asciiPart(tt.in))
			})
		}
	})

	t.Run("isAlnum boundaries", func(t *testing.T) {
		for _, r := range []rune{'a', 'z', 'A', 'Z', '0', '9'} {
			assert.True(t, isAlnum(r), "rune %q must be alnum", r)
		}
		for _, r := range []rune{'`', '{', '@', '[', '/', ':', ' ', '~'} {
			assert.False(t, isAlnum(r), "rune %q must not be alnum", r)
		}
	})

	t.Run("isAttrChar boundaries", func(t *testing.T) {
		for _, r := range []byte{'a', 'z', 'A', 'Z', '0', '9'} {
			assert.True(t, isAttrChar(r), "byte %q must be attr char", r)
		}
		for i := range len("!#$&+-.^_`|~") {
			assert.True(t, isAttrChar("!#$&+-.^_`|~"[i]))
		}
		for _, r := range []byte{' ', '"', '%', '*', '@', '<', '?'} {
			assert.False(t, isAttrChar(r), "byte %q must not be attr char", r)
		}
	})

	t.Run("file name fallback and boundaries", func(t *testing.T) {
		assert.Equal(t, "image", rfc5987Encode(""))
		assert.Equal(t, "a%20b!.png", rfc5987Encode("a b!.png"))
		assert.Equal(t, "a_b.png", asciiFileName("a\x00b.png"))
		assert.Equal(t, "image.png", asciiFileName("схема.png"))
		assert.Equal(t, "_a.png", asciiFileName("\x00a.png"))
		assert.Equal(t, `inline; filename="_a.png"; filename*=UTF-8''%00a.png`, contentDisposition(image.VariantFull, "\x00a.png"))
	})
}
