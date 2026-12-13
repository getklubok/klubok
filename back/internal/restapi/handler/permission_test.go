package handler

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/domain"
	"klubok/internal/restapi/oas"
)

func TestDiagramPermissionToDomain(t *testing.T) {
	tests := []struct {
		name    string
		src     oas.DiagramCollaboratorPermissionEnum
		want    domain.DiagramCollaboratorPermission
		wantErr bool
	}{
		{
			name: "OWNER",
			src:  oas.DiagramCollaboratorPermissionEnumOWNER,
			want: domain.DiagramCollaboratorPermissionOwner,
		},
		{
			name: "VIEW",
			src:  oas.DiagramCollaboratorPermissionEnumVIEW,
			want: domain.DiagramCollaboratorPermissionView,
		},
		{
			name: "EDIT",
			src:  oas.DiagramCollaboratorPermissionEnumEDIT,
			want: domain.DiagramCollaboratorPermissionEdit,
		},
		{
			name:    "unknown permission",
			src:     oas.DiagramCollaboratorPermissionEnum("ADMIN"),
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := diagramPermissionToDomain(tt.src)
			if tt.wantErr {
				require.ErrorContains(t, err, "unknown permission")

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestDiagramPermissionFromDomain(t *testing.T) {
	tests := []struct {
		name    string
		src     domain.DiagramCollaboratorPermission
		want    oas.DiagramCollaboratorPermissionEnum
		wantErr bool
	}{
		{
			name: "OWNER",
			src:  domain.DiagramCollaboratorPermissionOwner,
			want: oas.DiagramCollaboratorPermissionEnumOWNER,
		},
		{
			name: "VIEW",
			src:  domain.DiagramCollaboratorPermissionView,
			want: oas.DiagramCollaboratorPermissionEnumVIEW,
		},
		{
			name: "EDIT",
			src:  domain.DiagramCollaboratorPermissionEdit,
			want: oas.DiagramCollaboratorPermissionEnumEDIT,
		},
		{
			name:    "unknown permission",
			src:     domain.DiagramCollaboratorPermission("ADMIN"),
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := diagramPermissionFromDomain(tt.src)
			if tt.wantErr {
				require.ErrorContains(t, err, "unknown permission")

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
