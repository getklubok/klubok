package image

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAvatarJPEG(t *testing.T) {
	tests := []struct {
		name      string
		src       image.Image
		maxSize   int64
		maxPixels int
		wantErr   error
		wantColor color.RGBA
	}{
		{
			name:      "landscape center crop",
			src:       horizontalStripes(300, 100),
			maxSize:   1 << 20,
			maxPixels: 1_000_000,
			wantColor: color.RGBA{G: 255, A: 255},
		},
		{
			name:      "portrait center crop",
			src:       verticalStripes(100, 300),
			maxSize:   1 << 20,
			maxPixels: 1_000_000,
			wantColor: color.RGBA{G: 255, A: 255},
		},
		{
			name:      "already square",
			src:       solid(100, 100, color.RGBA{B: 255, A: 255}),
			maxSize:   1 << 20,
			maxPixels: 1_000_000,
			wantColor: color.RGBA{B: 255, A: 255},
		},
		{
			name:      "file too large",
			src:       solid(10, 10, color.RGBA{R: 255, A: 255}),
			maxSize:   10,
			maxPixels: 1_000_000,
			wantErr:   ErrFileTooLarge,
		},
		{
			name:      "too many pixels",
			src:       solid(20, 20, color.RGBA{R: 255, A: 255}),
			maxSize:   1 << 20,
			maxPixels: 100,
			wantErr:   ErrInvalidImage,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var src bytes.Buffer
			require.NoError(t, png.Encode(&src, tt.src))

			got, err := avatarJPEG(&src, tt.maxSize, tt.maxPixels)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)

				return
			}

			require.NoError(t, err)

			img, format, err := image.Decode(bytes.NewReader(got))
			require.NoError(t, err)
			assert.Equal(t, "jpeg", format)
			assert.Equal(t, avatarSize, img.Bounds().Dx())
			assert.Equal(t, avatarSize, img.Bounds().Dy())
			rgba, ok := color.RGBAModel.Convert(img.At(avatarSize/2, avatarSize/2)).(color.RGBA)
			require.True(t, ok)
			assertColorApprox(t, tt.wantColor, rgba)
		})
	}
}

func TestAvatarJPEGInvalidData(t *testing.T) {
	got, err := avatarJPEG(bytes.NewBufferString("not an image"), 1<<20, 1_000_000)
	require.ErrorIs(t, err, ErrInvalidImage)
	assert.Nil(t, got)
}

func TestCenterSquare(t *testing.T) {
	tests := []struct {
		name   string
		bounds image.Rectangle
		want   image.Rectangle
	}{
		{
			name:   "landscape 5x3",
			bounds: image.Rect(0, 0, 5, 3),
			want:   image.Rect(1, 0, 4, 3),
		},
		{
			name:   "portrait 3x5",
			bounds: image.Rect(0, 0, 3, 5),
			want:   image.Rect(0, 1, 3, 4),
		},
		{
			name:   "already square",
			bounds: image.Rect(0, 0, 4, 4),
			want:   image.Rect(0, 0, 4, 4),
		},
		{
			name:   "subimage with offset min",
			bounds: image.Rect(10, 20, 15, 23),
			want:   image.Rect(11, 20, 14, 23),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, centerSquare(tt.bounds))
		})
	}
}

func FuzzAvatarJPEG(f *testing.F) {
	f.Add(tinyPNG(), int64(1<<20), 1_000_000)
	f.Add([]byte("not an image"), int64(1<<20), 1_000_000)

	f.Fuzz(func(t *testing.T, data []byte, maxSize int64, maxPixels int) {
		if maxSize <= 0 {
			maxSize = 1
		}
		if maxPixels <= 0 {
			maxPixels = 1
		}

		got, err := avatarJPEG(bytes.NewReader(data), maxSize, maxPixels)
		if err != nil {
			return
		}

		img, format, err := image.Decode(bytes.NewReader(got))
		require.NoError(t, err)
		assert.Equal(t, "jpeg", format)
		assert.Equal(t, avatarSize, img.Bounds().Dx())
		assert.Equal(t, avatarSize, img.Bounds().Dy())
	})
}

// horizontalStripes рисует красную, зелёную и синюю полосы по вертикали.
func horizontalStripes(width, height int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	third := width / 3

	for y := range height {
		for x := range width {
			switch {
			case x < third:
				img.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
			case x < 2*third:
				img.SetRGBA(x, y, color.RGBA{G: 255, A: 255})
			default:
				img.SetRGBA(x, y, color.RGBA{B: 255, A: 255})
			}
		}
	}

	return img
}

// verticalStripes рисует красную, зелёную и синюю полосы по горизонтали.
func verticalStripes(width, height int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	third := height / 3

	for y := range height {
		for x := range width {
			switch {
			case y < third:
				img.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
			case y < 2*third:
				img.SetRGBA(x, y, color.RGBA{G: 255, A: 255})
			default:
				img.SetRGBA(x, y, color.RGBA{B: 255, A: 255})
			}
		}
	}

	return img
}

func solid(width, height int, c color.RGBA) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, width, height))

	for y := range height {
		for x := range width {
			img.SetRGBA(x, y, c)
		}
	}

	return img
}

func tinyPNG() []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		panic(err)
	}

	return buf.Bytes()
}

func assertColorApprox(t *testing.T, want, got color.RGBA) {
	t.Helper()

	const delta = 8

	assert.InDelta(t, want.R, got.R, delta)
	assert.InDelta(t, want.G, got.G, delta)
	assert.InDelta(t, want.B, got.B, delta)
	assert.InDelta(t, want.A, got.A, delta)
}
