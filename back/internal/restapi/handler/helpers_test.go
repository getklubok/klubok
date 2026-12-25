package handler

import (
	"context"
	"testing"

	"github.com/stretchr/testify/mock"

	"klubok/internal/application/service/image"
	"klubok/internal/domain"
	"klubok/internal/restapi/handler/mocks"
)

// userCtx строит контекст запроса с клеймами пользователя userID.
func userCtx(userID domain.UserID) context.Context {
	return domain.Claims{UserID: userID, SessionID: "sess-1"}.Context(context.Background())
}

func claimsContext() context.Context {
	return userCtx("user-1")
}

// allowPerms возвращает стаб PermissionService с ожиданием HasDiagramPermission
// для диаграммы diagID и пользователя userID с результатом allowed, err.
func allowPerms(
	t *testing.T,
	diagID domain.DiagramID,
	userID domain.UserID,
	allowed bool,
	err error,
	perms ...domain.DiagramCollaboratorPermission,
) *mocks.PermissionServiceMock {
	t.Helper()

	svc := mocks.NewPermissionServiceMock(t)
	svc.EXPECT().
		HasDiagramPermission(mock.Anything, diagID, userID, perms).
		Return(allowed, err)

	return svc
}

func openImage(
	t *testing.T,
	diagramID domain.DiagramID,
	imageID domain.ImageID,
	variant image.Variant,
	file image.File,
	err error,
) *mocks.ImageServiceMock {
	t.Helper()

	svc := mocks.NewImageServiceMock(t)
	svc.EXPECT().Open(mock.Anything, diagramID, imageID, variant).Return(file, err)

	return svc
}

// identitySanitizer возвращает строку без изменений — для тестов, где важна
// только ветка обработчика, а не правила санитизации.
type identitySanitizer struct{}

func (identitySanitizer) Sanitize(s string) string { return s }

func embedByToken(
	t *testing.T,
	token string,
	diagramID domain.DiagramID,
	err error,
) *mocks.EmbedServiceMock {
	t.Helper()

	svc := mocks.NewEmbedServiceMock(t)
	svc.EXPECT().
		GetByToken(mock.Anything, token).
		Return(domain.DiagramEmbedInfo{DiagramID: diagramID}, err)

	return svc
}
