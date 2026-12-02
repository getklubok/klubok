package image

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"

	xdraw "golang.org/x/image/draw"

	"klubok/internal/application/tracer"
	"klubok/internal/db/sqlc"
	"klubok/internal/domain"
)

const (
	avatarSize        = 100
	avatarJPEGQuality = 85
)

// AvatarConfig задаёт лимиты обработки загружаемых аватарок.
type AvatarConfig struct {
	MaxFileSizeBytes int64
	MaxPixels        int
}

// AvatarQuerier описывает запросы к таблице avatars.
type AvatarQuerier interface {
	AvatarUpsert(ctx context.Context, userID string, data []byte) error
	AvatarGet(ctx context.Context, userID string) ([]byte, error)
	AvatarDelete(ctx context.Context, userID string) error
}

var _ AvatarQuerier = (*sqlc.Queries)(nil)

// AvatarService хранит аватарки пользователей как JPEG 100x100 прямо в БД.
type AvatarService struct {
	querier AvatarQuerier
	cfg     AvatarConfig
}

func NewAvatarService(querier AvatarQuerier, cfg AvatarConfig) *AvatarService {
	return &AvatarService{
		querier: querier,
		cfg:     cfg,
	}
}

// Set декодирует изображение, вырезает центральный квадрат, сжимает его до
// 100x100 и сохраняет JPEG в БД.
func (s *AvatarService) Set(ctx context.Context, userID domain.UserID, body io.Reader) error {
	ctx, span := tracer.Start(ctx, "image.AvatarSet")
	defer span.End()

	avatar, err := avatarJPEG(body, s.cfg.MaxFileSizeBytes, s.cfg.MaxPixels)
	if err != nil {
		return err
	}

	if err := s.querier.AvatarUpsert(ctx, userID.String(), avatar); err != nil {
		return fmt.Errorf("upsert avatar: %w", err)
	}

	return nil
}

// Get возвращает сохранённый JPEG аватарки.
func (s *AvatarService) Get(ctx context.Context, userID domain.UserID) ([]byte, error) {
	ctx, span := tracer.Start(ctx, "image.AvatarGet")
	defer span.End()

	avatar, err := s.querier.AvatarGet(ctx, userID.String())
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrAvatarNotFound
		}

		return nil, fmt.Errorf("get avatar: %w", err)
	}

	return avatar, nil
}

// Delete удаляет аватарку пользователя. Отсутствие аватарки ошибкой не считается.
func (s *AvatarService) Delete(ctx context.Context, userID domain.UserID) error {
	ctx, span := tracer.Start(ctx, "image.AvatarDelete")
	defer span.End()

	if err := s.querier.AvatarDelete(ctx, userID.String()); err != nil {
		return fmt.Errorf("delete avatar: %w", err)
	}

	return nil
}

func avatarJPEG(body io.Reader, maxSize int64, maxPixels int) ([]byte, error) {
	limited := http.MaxBytesReader(nil, io.NopCloser(body), maxSize)

	data, err := io.ReadAll(limited)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, fmt.Errorf("%w: limit %d bytes", ErrFileTooLarge, maxSize)
		}

		return nil, fmt.Errorf("read avatar: %w", err)
	}

	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: decode avatar config: %w", ErrInvalidImage, err)
	}

	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, fmt.Errorf("%w: invalid image dimensions %dx%d", ErrInvalidImage, cfg.Width, cfg.Height)
	}

	if int64(cfg.Width)*int64(cfg.Height) > int64(maxPixels) {
		return nil, fmt.Errorf("%w: %d pixels exceed limit %d", ErrInvalidImage, int64(cfg.Width)*int64(cfg.Height), maxPixels)
	}

	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: decode avatar: %w", ErrInvalidImage, err)
	}

	dst := image.NewRGBA(image.Rect(0, 0, avatarSize, avatarSize))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, centerSquare(src.Bounds()), xdraw.Src, nil)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: avatarJPEGQuality}); err != nil {
		return nil, fmt.Errorf("encode avatar: %w", err)
	}

	return buf.Bytes(), nil
}

// centerSquare возвращает максимальный квадрат по центру изображения.
func centerSquare(bounds image.Rectangle) image.Rectangle {
	side := min(bounds.Dx(), bounds.Dy())
	x0 := bounds.Min.X + (bounds.Dx()-side)/2 //nolint:mnd // 2 — делитель для центрирования
	y0 := bounds.Min.Y + (bounds.Dy()-side)/2 //nolint:mnd // 2 — делитель для центрирования

	return image.Rect(x0, y0, x0+side, y0+side)
}
