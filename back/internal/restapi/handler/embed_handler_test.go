package handler

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"klubok/internal/domain"
	"klubok/internal/restapi/handler/mocks"
	"klubok/internal/restapi/oas"
)

func TestEmbed_EmbedGet_BelongsToAnotherDiagram(t *testing.T) {
	embedSvc := mocks.NewEmbedServiceMock(t)
	embedSvc.EXPECT().
		GetByID(mock.Anything, domain.EmbedID("embed-2")).
		Return(domain.DiagramEmbedInfo{ID: "embed-2", DiagramID: "diag-2"}, nil)

	h := &Embed{
		embedService:      embedSvc,
		permissionService: allowPerms(t, "diag-1", "user-1", true, nil, domain.DiagramCollaboratorPermissionOwner),
		log:               zap.NewNop(),
	}

	got, err := h.EmbedGet(userCtx("user-1"), oas.EmbedGetParams{DiagramId: "diag-1", EmbedId: "embed-2"})

	assert.NoError(t, err)
	assert.Equal(t, &oas.EmbedGetNotFound{}, got)
}

func TestEmbed_EmbedDelete_BelongsToAnotherDiagram(t *testing.T) {
	embedSvc := mocks.NewEmbedServiceMock(t)
	embedSvc.EXPECT().
		GetByID(mock.Anything, domain.EmbedID("embed-2")).
		Return(domain.DiagramEmbedInfo{ID: "embed-2", DiagramID: "diag-2"}, nil)

	h := &Embed{
		embedService:      embedSvc,
		permissionService: allowPerms(t, "diag-1", "user-1", true, nil, domain.DiagramCollaboratorPermissionOwner),
		log:               zap.NewNop(),
	}

	got, err := h.EmbedDelete(userCtx("user-1"), oas.EmbedDeleteParams{DiagramId: "diag-1", EmbedId: "embed-2"})

	assert.NoError(t, err)
	assert.Equal(t, &oas.EmbedDeleteNotFound{}, got)
}
