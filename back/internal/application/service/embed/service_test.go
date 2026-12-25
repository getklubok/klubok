package embed

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"klubok/internal/application/service/embed/mocks"
	"klubok/internal/application/zapctx"
	"klubok/internal/db/sqlc"
	"klubok/internal/domain"
)

var testTime = time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC) //nolint:gochecknoglobals // it's ok

func TestService_Create(t *testing.T) {
	tests := []struct {
		name    string
		handler func(t *testing.T) *Service
		want    domain.DiagramEmbedInfo
	}{
		{
			name: "Success",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					EmbedCreate(mock.Anything, sqlc.EmbedCreateParams{
						ID:        "embed-1",
						DiagramID: "diagram-1",
						UserID:    "user-1",
						Token:     "token",
					}).
					Return(sqlc.DiagramEmbed{
						ID:        "embed-1",
						DiagramID: "diagram-1",
						UserID:    "user-1",
						Token:     "token",
						IsActive:  true,
						CreatedAt: testTime,
						UpdatedAt: testTime,
					}, nil)

				return &Service{
					querier: q,
					log:     zapctx.NewLogger(zap.NewNop()),
					idFunc:  func() string { return "embed-1" },
					randFunc: func(l int) string {
						return "token"
					},
				}
			},
			want: domain.DiagramEmbedInfo{
				ID:        domain.EmbedID("embed-1"),
				DiagramID: domain.DiagramID("diagram-1"),
				EmbedCode: "token",
				IsActive:  true,
				CreatedAt: testTime,
				UpdatedAt: testTime,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.handler(t).Create(
				context.Background(),
				domain.DiagramID("diagram-1"),
				domain.UserID("user-1"),
			)
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestService_List(t *testing.T) {
	viewedAtTime := testTime.Add(time.Hour)

	tests := []struct {
		name    string
		handler func(t *testing.T) *Service
		want    []domain.DiagramEmbedInfo
	}{
		{
			name: "Success - maps active and inactive embeds",
			handler: func(t *testing.T) *Service {
				t.Helper()

				viewedAt := pgtype.Timestamptz{Time: viewedAtTime, Valid: true}
				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					EmbedListByDiagram(mock.Anything, "diagram-1").
					Return([]sqlc.DiagramEmbed{
						{
							ID:           "embed-1",
							DiagramID:    "diagram-1",
							Token:        "token-1",
							IsActive:     true,
							ViewsCount:   3,
							LastViewedAt: viewedAt,
							CreatedAt:    testTime,
							UpdatedAt:    testTime,
						},
						{
							ID:        "embed-2",
							DiagramID: "diagram-1",
							Token:     "token-2",
							IsActive:  false,
							CreatedAt: testTime,
							UpdatedAt: testTime,
						},
					}, nil)

				return &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			},
			want: []domain.DiagramEmbedInfo{
				{
					ID:           domain.EmbedID("embed-1"),
					DiagramID:    domain.DiagramID("diagram-1"),
					EmbedCode:    "token-1",
					IsActive:     true,
					ViewsCount:   3,
					LastViewedAt: &viewedAtTime,
					CreatedAt:    testTime,
					UpdatedAt:    testTime,
				},
				{
					ID:        domain.EmbedID("embed-2"),
					DiagramID: domain.DiagramID("diagram-1"),
					EmbedCode: "",
					IsActive:  false,
					CreatedAt: testTime,
					UpdatedAt: testTime,
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.handler(t).List(context.Background(), domain.DiagramID("diagram-1"))
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestService_GetByID(t *testing.T) {
	tests := []struct {
		name    string
		handler func(t *testing.T) *Service
		want    domain.DiagramEmbedInfo
		wantErr error
	}{
		{
			name: "Success",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					EmbedGetByID(mock.Anything, "embed-1").
					Return(sqlc.DiagramEmbed{
						ID:        "embed-1",
						DiagramID: "diagram-1",
						Token:     "token-1",
						IsActive:  true,
						CreatedAt: testTime,
						UpdatedAt: testTime,
					}, nil)

				return &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			},
			want: domain.DiagramEmbedInfo{
				ID:        domain.EmbedID("embed-1"),
				DiagramID: domain.DiagramID("diagram-1"),
				EmbedCode: "token-1",
				IsActive:  true,
				CreatedAt: testTime,
				UpdatedAt: testTime,
			},
		},
		{
			name: "Not found",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					EmbedGetByID(mock.Anything, "embed-1").
					Return(sqlc.DiagramEmbed{}, sql.ErrNoRows)

				return &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			},
			wantErr: domain.ErrEmbedNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.handler(t).GetByID(context.Background(), domain.EmbedID("embed-1"))
			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)

				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestService_GetByToken(t *testing.T) {
	activeEmbed := sqlc.DiagramEmbed{
		ID:        "embed-1",
		DiagramID: "diagram-1",
		Token:     "token-1",
		IsActive:  true,
		CreatedAt: testTime,
		UpdatedAt: testTime,
	}

	tests := []struct {
		name    string
		handler func(t *testing.T) *Service
		want    domain.DiagramEmbedInfo
		wantErr error
	}{
		{
			name: "Success - active embed",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					EmbedGetByToken(mock.Anything, "token-1").
					Return(activeEmbed, nil)

				return &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			},
			want: domain.DiagramEmbedInfo{
				ID:        domain.EmbedID("embed-1"),
				DiagramID: domain.DiagramID("diagram-1"),
				EmbedCode: "token-1",
				IsActive:  true,
				CreatedAt: testTime,
				UpdatedAt: testTime,
			},
		},
		{
			name: "Inactive embed is not found",
			handler: func(t *testing.T) *Service {
				t.Helper()

				inactive := activeEmbed
				inactive.IsActive = false
				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					EmbedGetByToken(mock.Anything, "token-1").
					Return(inactive, nil)

				return &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			},
			wantErr: domain.ErrEmbedNotFound,
		},
		{
			name: "Not found",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					EmbedGetByToken(mock.Anything, "token-1").
					Return(sqlc.DiagramEmbed{}, sql.ErrNoRows)

				return &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			},
			wantErr: domain.ErrEmbedNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.handler(t).GetByToken(context.Background(), "token-1")
			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)

				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestService_SoftDelete(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "Success"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := mocks.NewQuerierMock(t)
			q.EXPECT().
				EmbedSoftDelete(mock.Anything, "embed-1").
				Return(nil)

			svc := &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			assert.NoError(t, svc.SoftDelete(context.Background(), domain.EmbedID("embed-1")))
		})
	}
}

func TestService_IncrementViews(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "Success"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := mocks.NewQuerierMock(t)
			q.EXPECT().
				EmbedIncrementViews(mock.Anything, "embed-1").
				Return(nil)

			svc := &Service{querier: q, log: zapctx.NewLogger(zap.NewNop())}
			assert.NoError(t, svc.IncrementViews(context.Background(), domain.EmbedID("embed-1")))
		})
	}
}
