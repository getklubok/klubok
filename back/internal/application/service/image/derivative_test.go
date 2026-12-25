package image

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDerivatives(t *testing.T) {
	tests := []struct {
		name              string
		width             int
		height            int
		format            string
		previewMaxSide    int
		fullscreenMaxSide int
		wantPreviewWidth  int
		wantPreviewHeight int
		wantFullSame      bool
		wantFullWidth     int
		wantFullHeight    int
	}{
		{
			name:              "Large PNG",
			width:             400,
			height:            300,
			format:            formatPNG,
			previewMaxSide:    250,
			fullscreenMaxSide: 100,
			wantPreviewWidth:  250,
			wantPreviewHeight: 188,
			wantFullWidth:     100,
			wantFullHeight:    75,
		},
		{
			name:              "Wide JPEG",
			width:             320,
			height:            180,
			format:            formatJPEG,
			previewMaxSide:    250,
			fullscreenMaxSide: 80,
			wantPreviewWidth:  250,
			wantPreviewHeight: 141,
			wantFullWidth:     80,
			wantFullHeight:    45,
		},
		{
			name:              "Small JPEG is not upscaled",
			width:             300,
			height:            200,
			format:            formatJPEG,
			previewMaxSide:    250,
			fullscreenMaxSide: 2048,
			wantPreviewWidth:  250,
			wantPreviewHeight: 167,
			wantFullSame:      true,
		},
		{
			name:              "Small PNG is not upscaled",
			width:             100,
			height:            50,
			format:            formatPNG,
			previewMaxSide:    250,
			fullscreenMaxSide: 2048,
			wantPreviewWidth:  100,
			wantPreviewHeight: 50,
			wantFullSame:      true,
		},
		{
			name:              "Tall PNG",
			width:             50,
			height:            80,
			format:            formatPNG,
			previewMaxSide:    20,
			fullscreenMaxSide: 2048,
			wantPreviewWidth:  13,
			wantPreviewHeight: 20,
			wantFullSame:      true,
		},
		{
			name:              "Long side equals fullscreen limit is not resized",
			width:             100,
			height:            50,
			format:            formatPNG,
			previewMaxSide:    50,
			fullscreenMaxSide: 100,
			wantPreviewWidth:  50,
			wantPreviewHeight: 25,
			wantFullSame:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := encodeImage(t, tt.width, tt.height, tt.format)

			src, _, err := image.Decode(bytes.NewReader(file))
			require.NoError(t, err)

			preview, err := previewJPEG(src, tt.previewMaxSide)
			require.NoError(t, err)

			previewCfg, previewFormat, err := image.DecodeConfig(bytes.NewReader(preview))
			require.NoError(t, err)

			assert.Equal(t, formatJPEG, previewFormat)
			assert.Equal(t, tt.wantPreviewWidth, previewCfg.Width)
			assert.Equal(t, tt.wantPreviewHeight, previewCfg.Height)
			assert.InDelta(t, imageRatio(tt.width, tt.height), imageRatio(previewCfg.Width, previewCfg.Height), 0.05)

			full, resized, err := fullscreenVariant(src, tt.format, tt.fullscreenMaxSide)
			require.NoError(t, err)

			if tt.wantFullSame {
				assert.False(t, resized)
				assert.Nil(t, full)

				return
			}

			assert.True(t, resized)
			require.NotNil(t, full)

			fullCfg, fullFormat, err := image.DecodeConfig(bytes.NewReader(full))
			require.NoError(t, err)

			assert.Equal(t, tt.format, fullFormat)
			assert.Equal(t, tt.wantFullWidth, fullCfg.Width)
			assert.Equal(t, tt.wantFullHeight, fullCfg.Height)
			assert.InDelta(t, imageRatio(tt.width, tt.height), imageRatio(fullCfg.Width, fullCfg.Height), 0.05)
		})
	}
}

func TestFitSize(t *testing.T) {
	tests := []struct {
		name       string
		width      int
		height     int
		maxSide    int
		wantWidth  int
		wantHeight int
	}{
		{
			name:       "extremely wide is clamped to 1px height",
			width:      1000,
			height:     1,
			maxSide:    20,
			wantWidth:  20,
			wantHeight: 1,
		},
		{
			name:       "extremely tall is clamped to 1px width",
			width:      1,
			height:     1000,
			maxSide:    20,
			wantWidth:  1,
			wantHeight: 20,
		},
		{
			name:       "exact limit is not resized",
			width:      20,
			height:     20,
			maxSide:    20,
			wantWidth:  20,
			wantHeight: 20,
		},
		{
			name:       "large exact limit is not resized",
			width:      1<<53 + 1,
			height:     1,
			maxSide:    1<<53 + 1,
			wantWidth:  1<<53 + 1,
			wantHeight: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotWidth, gotHeight := fitSize(tt.width, tt.height, tt.maxSide)
			assert.Equal(t, tt.wantWidth, gotWidth)
			assert.Equal(t, tt.wantHeight, gotHeight)
		})
	}
}

func FuzzFitSize(f *testing.F) {
	f.Add(1000, 1, 20)
	f.Add(1, 1000, 20)
	f.Add(20, 20, 20)
	f.Add(400, 300, 250)

	f.Fuzz(func(t *testing.T, width, height, maxSide int) {
		// fitSize ожидает положительные размеры — отрицательные вне домена функции.
		if width < 1 || height < 1 || maxSide < 1 {
			return
		}

		gotWidth, gotHeight := fitSize(width, height, maxSide)

		require.GreaterOrEqual(t, gotWidth, 1)
		require.GreaterOrEqual(t, gotHeight, 1)
		require.LessOrEqual(t, gotWidth, maxSide)
		require.LessOrEqual(t, gotHeight, maxSide)

		longSide := max(width, height)
		if longSide <= maxSide {
			assert.Equal(t, width, gotWidth)
			assert.Equal(t, height, gotHeight)

			return
		}

		// Длинная сторона упирается в лимит, пропорции — с точностью до округления.
		assert.Equal(t, maxSide, max(gotWidth, gotHeight))

		scale := float64(maxSide) / float64(longSide)
		assert.LessOrEqual(t, math.Abs(float64(gotWidth)-float64(width)*scale), 1.0)
		assert.LessOrEqual(t, math.Abs(float64(gotHeight)-float64(height)*scale), 1.0)
	})
}

func imageRatio(width, height int) float64 {
	return float64(width) / float64(height)
}

func TestFullscreenVariantErrors(t *testing.T) {
	tests := []struct {
		name        string
		src         image.Image
		format      string
		maxSide     int
		wantErrText string
	}{
		{
			name:        "Unsupported format",
			src:         solid(100, 50, color.RGBA{R: 255, A: 255}),
			format:      "gif",
			maxSide:     10,
			wantErrText: `unsupported image format "gif"`,
		},
		{
			name:        "JPEG encode rejects too tall result",
			src:         solid(1, 65537, color.RGBA{R: 255, A: 255}),
			format:      formatJPEG,
			maxSide:     65536,
			wantErrText: "encode fullscreen jpeg",
		},
		{
			name:        "PNG encode rejects invalid image size",
			src:         hugeBlankImage{bounds: image.Rect(0, 0, 1<<54, 1)},
			format:      formatPNG,
			maxSide:     1<<54 - 1,
			wantErrText: "encode fullscreen png",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, resized, err := fullscreenVariant(tt.src, tt.format, tt.maxSide)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErrText)
			assert.False(t, resized)
			assert.Nil(t, got)
		})
	}
}

type hugeBlankImage struct {
	bounds image.Rectangle
}

func (i hugeBlankImage) ColorModel() color.Model { return color.RGBAModel }

func (i hugeBlankImage) Bounds() image.Rectangle { return i.bounds }

func (i hugeBlankImage) At(int, int) color.Color { return color.RGBA{R: 255, A: 255} }

func TestScaleToIdentity(t *testing.T) {
	t.Run("No resize returns source image", func(t *testing.T) {
		src := solid(10, 10, color.RGBA{R: 255, A: 255})

		got := scaleTo(src, 10)
		assert.Same(t, src, got)
	})

	t.Run("One unchanged side still triggers scaling", func(t *testing.T) {
		src := solid(1, 100, color.RGBA{R: 255, A: 255})

		got := scaleTo(src, 50)
		assert.NotSame(t, src, got)
		assert.Equal(t, 1, got.Bounds().Dx())
		assert.Equal(t, 50, got.Bounds().Dy())
	})
}
