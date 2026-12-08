package image

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"klubok/internal/application/service/image/mocks"
	"klubok/internal/domain"
)

func TestAvatarService_Set(t *testing.T) {
	tests := []struct {
		name       string
		body       []byte
		wantErr    error
		wantUpsert bool
	}{
		{
			name:       "valid image is normalized and saved",
			body:       tinyPNG(),
			wantUpsert: true,
		},
		{
			name:    "invalid image is not saved",
			body:    []byte("not an image"),
			wantErr: ErrInvalidImage,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			querier := mocks.NewAvatarQuerierMock(t)

			if tt.wantUpsert {
				querier.EXPECT().
					AvatarUpsert(mock.Anything, "user-1", mock.MatchedBy(func(data []byte) bool {
						img, format, err := image.Decode(bytes.NewReader(data))

						return err == nil &&
							format == "jpeg" &&
							img.Bounds().Dx() == avatarSize &&
							img.Bounds().Dy() == avatarSize
					})).
					Return(nil)
			}

			svc := NewAvatarService(querier, AvatarConfig{
				MaxFileSizeBytes: 1 << 20,
				MaxPixels:        1000,
			})

			err := svc.Set(context.Background(), domain.UserID("user-1"), bytes.NewReader(tt.body))
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)

				return
			}

			require.NoError(t, err)
		})
	}
}

func TestAvatarService_Get(t *testing.T) {
	tests := []struct {
		name    string
		dbErr   error
		want    []byte
		wantErr error
	}{
		{
			name: "success",
			want: []byte("jpeg"),
		},
		{
			name:    "not found",
			dbErr:   sql.ErrNoRows,
			wantErr: domain.ErrAvatarNotFound,
		},
		{
			name:    "database error",
			dbErr:   errors.New("db error"),
			wantErr: errors.New("get avatar: db error"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			querier := mocks.NewAvatarQuerierMock(t)
			querier.EXPECT().
				AvatarGet(mock.Anything, "user-1").
				Return(tt.want, tt.dbErr)

			svc := NewAvatarService(querier, AvatarConfig{})
			got, err := svc.Get(context.Background(), domain.UserID("user-1"))

			if tt.wantErr != nil {
				require.Error(t, err)
				assert.EqualError(t, err, tt.wantErr.Error())

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
