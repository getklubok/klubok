package permission

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"klubok/internal/application/service/permission/mocks"
	"klubok/internal/db/sqlc"
	"klubok/internal/domain"
)

func TestService_HasDiagramPermission(t *testing.T) {
	tests := []struct {
		name        string
		diagramID   domain.DiagramID
		userID      domain.UserID
		permissions []domain.DiagramCollaboratorPermission
		handler     func(t *testing.T) *Service
		want        bool
		wantErr     error
	}{
		{
			name:      "Has one of multiple allowed permissions",
			diagramID: domain.DiagramID("diagram-1"),
			userID:    domain.UserID("user-1"),
			permissions: []domain.DiagramCollaboratorPermission{
				domain.DiagramCollaboratorPermissionOwner,
				domain.DiagramCollaboratorPermissionEdit,
				domain.DiagramCollaboratorPermissionView,
			},
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramCollaboratorExist(mock.Anything, "diagram-1", "user-1").
					Return(sqlc.DiagramCollaborator{
						ID:         "collab-1",
						DiagramID:  "diagram-1",
						UserID:     "user-1",
						Permission: domain.DiagramCollaboratorPermissionOwner,
						CreatedAt:  time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC),
						UpdatedAt:  time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC),
					}, nil)

				return &Service{
					querier: q,
				}
			},
			want: true,
		},
		{
			name:        "No matching permission",
			diagramID:   domain.DiagramID("diagram-1"),
			userID:      domain.UserID("user-1"),
			permissions: []domain.DiagramCollaboratorPermission{domain.DiagramCollaboratorPermissionOwner},
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramCollaboratorExist(mock.Anything, "diagram-1", "user-1").
					Return(sqlc.DiagramCollaborator{
						ID:         "collab-1",
						DiagramID:  "diagram-1",
						UserID:     "user-1",
						Permission: domain.DiagramCollaboratorPermissionView,
						CreatedAt:  time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC),
						UpdatedAt:  time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC),
					}, nil)

				return &Service{
					querier: q,
				}
			},
			want: false,
		},
		{
			name:        "No rows - not found",
			diagramID:   domain.DiagramID("diagram-1"),
			userID:      domain.UserID("user-1"),
			permissions: []domain.DiagramCollaboratorPermission{domain.DiagramCollaboratorPermissionOwner},
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramCollaboratorExist(mock.Anything, "diagram-1", "user-1").
					Return(sqlc.DiagramCollaborator{}, sql.ErrNoRows)

				return &Service{
					querier: q,
				}
			},
			want:    false,
			wantErr: domain.ErrDiagramNotFound,
		},
		{
			name:        "Generic database error",
			diagramID:   domain.DiagramID("diagram-1"),
			userID:      domain.UserID("user-1"),
			permissions: []domain.DiagramCollaboratorPermission{domain.DiagramCollaboratorPermissionOwner},
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramCollaboratorExist(mock.Anything, "diagram-1", "user-1").
					Return(sqlc.DiagramCollaborator{}, errors.New("db error"))

				return &Service{
					querier: q,
				}
			},
			want:    false,
			wantErr: errors.New("check diagram collaborator: db error"),
		},
		{
			name:        "Empty permissions list",
			diagramID:   domain.DiagramID("diagram-1"),
			userID:      domain.UserID("user-1"),
			permissions: []domain.DiagramCollaboratorPermission{},
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramCollaboratorExist(mock.Anything, "diagram-1", "user-1").
					Return(sqlc.DiagramCollaborator{
						ID:         "collab-1",
						DiagramID:  "diagram-1",
						UserID:     "user-1",
						Permission: domain.DiagramCollaboratorPermissionOwner,
						CreatedAt:  time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC),
						UpdatedAt:  time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC),
					}, nil)

				return &Service{
					querier: q,
				}
			},
			want: false,
		},
		{
			name:        "Nil permissions list",
			diagramID:   domain.DiagramID("diagram-1"),
			userID:      domain.UserID("user-1"),
			permissions: nil,
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramCollaboratorExist(mock.Anything, "diagram-1", "user-1").
					Return(sqlc.DiagramCollaborator{
						ID:         "collab-1",
						DiagramID:  "diagram-1",
						UserID:     "user-1",
						Permission: domain.DiagramCollaboratorPermissionOwner,
						CreatedAt:  time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC),
						UpdatedAt:  time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC),
					}, nil)

				return &Service{
					querier: q,
				}
			},
			want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := tt.handler(t)
			got, err := svc.HasDiagramPermission(context.Background(), tt.diagramID, tt.userID, tt.permissions)
			if tt.wantErr != nil {
				assert.EqualError(t, err, tt.wantErr.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestService_RequireOwner(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		userID    = domain.UserID("user-1")
	)

	tests := []struct {
		name       string
		handler    func(t *testing.T) *Service
		wantErrIs  error
		wantErrMsg string
	}{
		{
			name: "Owner allowed",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramCollaboratorExist(mock.Anything, "diagram-1", "user-1").
					Return(sqlc.DiagramCollaborator{
						Permission: domain.DiagramCollaboratorPermissionOwner,
					}, nil)

				return &Service{querier: q}
			},
		},
		{
			name: "Edit is forbidden",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramCollaboratorExist(mock.Anything, "diagram-1", "user-1").
					Return(sqlc.DiagramCollaborator{
						Permission: domain.DiagramCollaboratorPermissionEdit,
					}, nil)

				return &Service{querier: q}
			},
			wantErrIs: domain.ErrDiagramForbidden,
		},
		{
			name: "View is forbidden",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramCollaboratorExist(mock.Anything, "diagram-1", "user-1").
					Return(sqlc.DiagramCollaborator{
						Permission: domain.DiagramCollaboratorPermissionView,
					}, nil)

				return &Service{querier: q}
			},
			wantErrIs: domain.ErrDiagramForbidden,
		},
		{
			name: "Diagram not found",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramCollaboratorExist(mock.Anything, "diagram-1", "user-1").
					Return(sqlc.DiagramCollaborator{}, sql.ErrNoRows)

				return &Service{querier: q}
			},
			wantErrIs: domain.ErrDiagramNotFound,
		},
		{
			name: "Internal error",
			handler: func(t *testing.T) *Service {
				t.Helper()

				q := mocks.NewQuerierMock(t)
				q.EXPECT().
					DiagramCollaboratorExist(mock.Anything, "diagram-1", "user-1").
					Return(sqlc.DiagramCollaborator{}, errors.New("db error"))

				return &Service{querier: q}
			},
			wantErrMsg: "check diagram collaborator: db error",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := tt.handler(t)
			err := svc.RequireOwner(context.Background(), diagramID, userID)

			switch {
			case tt.wantErrIs != nil:
				require.ErrorIs(t, err, tt.wantErrIs)
			case tt.wantErrMsg != "":
				require.EqualError(t, err, tt.wantErrMsg)
			default:
				require.NoError(t, err)
			}
		})
	}
}

func TestService_RequireViewAndEdit(t *testing.T) {
	const (
		diagramID = domain.DiagramID("diagram-1")
		userID    = domain.UserID("user-1")
	)

	tests := []struct {
		name             string
		recordPermission domain.DiagramCollaboratorPermission
		call             func(*Service, context.Context, domain.DiagramID, domain.UserID) error
		wantErrIs        error
		wantErrMsg       string
	}{
		{
			name:             "RequireView allows owner",
			recordPermission: domain.DiagramCollaboratorPermissionOwner,
			call:             (*Service).RequireView,
		},
		{
			name:             "RequireView allows edit",
			recordPermission: domain.DiagramCollaboratorPermissionEdit,
			call:             (*Service).RequireView,
		},
		{
			name:             "RequireView allows view",
			recordPermission: domain.DiagramCollaboratorPermissionView,
			call:             (*Service).RequireView,
		},
		{
			name:             "RequireEdit allows owner",
			recordPermission: domain.DiagramCollaboratorPermissionOwner,
			call:             (*Service).RequireEdit,
		},
		{
			name:             "RequireEdit allows edit",
			recordPermission: domain.DiagramCollaboratorPermissionEdit,
			call:             (*Service).RequireEdit,
		},
		{
			name:             "RequireEdit rejects view",
			recordPermission: domain.DiagramCollaboratorPermissionView,
			call:             (*Service).RequireEdit,
			wantErrIs:        domain.ErrDiagramForbidden,
		},
		{
			name:             "RequireView propagates not found",
			recordPermission: "",
			call:             (*Service).RequireView,
			wantErrIs:        domain.ErrDiagramNotFound,
		},
		{
			name:             "RequireEdit propagates internal error",
			recordPermission: "",
			call:             (*Service).RequireEdit,
			wantErrMsg:       "check diagram collaborator: db error",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := mocks.NewQuerierMock(t)
			switch {
			case errors.Is(tt.wantErrIs, domain.ErrDiagramNotFound):
				q.EXPECT().
					DiagramCollaboratorExist(mock.Anything, "diagram-1", "user-1").
					Return(sqlc.DiagramCollaborator{}, sql.ErrNoRows)
			case tt.wantErrMsg != "":
				q.EXPECT().
					DiagramCollaboratorExist(mock.Anything, "diagram-1", "user-1").
					Return(sqlc.DiagramCollaborator{}, errors.New("db error"))
			default:
				q.EXPECT().
					DiagramCollaboratorExist(mock.Anything, "diagram-1", "user-1").
					Return(sqlc.DiagramCollaborator{Permission: tt.recordPermission}, nil)
			}

			svc := &Service{querier: q}
			err := tt.call(svc, context.Background(), diagramID, userID)

			switch {
			case tt.wantErrIs != nil:
				require.ErrorIs(t, err, tt.wantErrIs)
			case tt.wantErrMsg != "":
				require.EqualError(t, err, tt.wantErrMsg)
			default:
				require.NoError(t, err)
			}
		})
	}
}
