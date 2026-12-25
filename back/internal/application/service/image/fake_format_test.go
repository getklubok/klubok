package image

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"sync"
)

var (
	fakeImageFormatOnce sync.Once                //nolint:gochecknoglobals // register format once per test binary
	errDB               = errors.New("db error") //nolint:gochecknoglobals // shared test error
)

// fakeImageFile собирает минимальный заголовок для тестового формата,
// позволяющий вернуть из DecodeConfig любые размеры, включая нулевые.
func fakeImageFile(width, height int32) []byte {
	fakeImageFormatOnce.Do(func() {
		image.RegisterFormat("zimg", "ZIMG",
			func(io.Reader) (image.Image, error) {
				return nil, errors.New("fake zimg decode is not expected")
			},
			func(r io.Reader) (image.Config, error) {
				var header [12]byte
				if _, err := io.ReadFull(r, header[:]); err != nil {
					return image.Config{}, fmt.Errorf("read fake image header: %w", err)
				}

				w := int(int32(binary.BigEndian.Uint32(header[4:8])))  //nolint:gosec // test-only dimensions
				h := int(int32(binary.BigEndian.Uint32(header[8:12]))) //nolint:gosec // test-only dimensions

				return image.Config{ColorModel: color.RGBAModel, Width: w, Height: h}, nil
			})
	})

	buf := make([]byte, 12)
	copy(buf, "ZIMG")
	binary.BigEndian.PutUint32(buf[4:8], uint32(width))   //nolint:gosec // test-only dimensions
	binary.BigEndian.PutUint32(buf[8:12], uint32(height)) //nolint:gosec // test-only dimensions

	return buf
}
