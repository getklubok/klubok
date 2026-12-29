package mcp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"klubok/internal/application/service/diagram"
	"klubok/internal/domain"
)

func TestTools_CreateDiagram(t *testing.T) {
	userID := domain.UserID("user-1")
	diagramID := domain.DiagramID("diagram-1")

	tests := []struct {
		name       string
		noClaims   bool
		sanitizer  domain.TextSanitizer
		input      createDiagramInput
		expectCall bool
		serviceRes domain.Diagram
		serviceErr error
		wantOut    diagramCreatedOut
		wantCode   string
		wantText   string
		wantTitle  string
	}{
		{
			name:       "success with sanitized title",
			sanitizer:  sanitizerFunc(func(string) string { return "  Clean title  " }),
			input:      createDiagramInput{Title: "  Title  "},
			expectCall: true,
			serviceRes: domain.Diagram{
				ID:         diagramID,
				Title:      "  Clean title  ",
				Permission: domain.DiagramCollaboratorPermissionOwner,
			},
			wantTitle: "  Clean title  ",
			wantOut: diagramCreatedOut{
				ID:         string(diagramID),
				Title:      "  Clean title  ",
				Permission: "OWNER",
			},
		},
		{
			name:     "empty title rejected",
			input:    createDiagramInput{Title: "   "},
			wantCode: errorCodeValidation,
			wantText: "заголовок",
		},
		{
			name:      "empty title after sanitize rejected",
			sanitizer: sanitizerFunc(func(string) string { return "" }),
			input:     createDiagramInput{Title: "<b>x</b>"},
			wantCode:  errorCodeValidation,
			wantText:  "заголовок",
		},
		{
			name:       "service error",
			input:      createDiagramInput{Title: "Title"},
			expectCall: true,
			serviceErr: errors.New("db failed"),
			wantCode:   errorCodeInternal,
			wantText:   msgInternal,
		},
		{
			name:     "missing claims",
			noClaims: true,
			input:    createDiagramInput{Title: "Title"},
			wantCode: errorCodeInternal,
			wantText: msgInternal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotTitle string
			var gotUser domain.UserID
			svc := &fakeDiagramService{}
			if tt.expectCall {
				svc.createFn = func(_ context.Context, title string, user domain.UserID) (domain.Diagram, error) {
					gotTitle = title
					gotUser = user
					return tt.serviceRes, tt.serviceErr
				}
			}

			tools := newTestTools(svc, nil, tt.sanitizer)
			res, out, err := tools.createDiagram(testContext(tt.noClaims, userID), nil, tt.input)

			require.NoError(t, err)
			if tt.wantCode != "" {
				assertToolErrorCode(t, res, tt.wantCode, tt.wantText)
				return
			}

			assert.Nil(t, res)
			assert.Equal(t, tt.wantOut, out)
			assert.Equal(t, tt.wantTitle, gotTitle)
			assert.Equal(t, userID, gotUser)
		})
	}
}

func TestTools_ListDiagrams(t *testing.T) {
	userID := domain.UserID("user-1")

	tests := []struct {
		name       string
		noClaims   bool
		expectCall bool
		serviceRes []domain.Diagram
		serviceErr error
		wantOut    listDiagramsOut
		wantCode   string
		wantText   string
	}{
		{
			name:       "success",
			expectCall: true,
			serviceRes: []domain.Diagram{
				{
					ID:                 "diagram-1",
					Title:              "Mine",
					Permission:         domain.DiagramCollaboratorPermissionOwner,
					UnreadCommentCount: 3,
				},
				{
					ID:                 "diagram-2",
					Title:              "Shared",
					Permission:         domain.DiagramCollaboratorPermissionView,
					UnreadCommentCount: 1,
				},
			},
			wantOut: listDiagramsOut{Diagrams: []diagramListItemOut{
				{ID: "diagram-1", Title: "Mine", Permission: "OWNER", UnreadCommentCount: 3},
				{ID: "diagram-2", Title: "Shared", Permission: "VIEW", UnreadCommentCount: 1},
			}},
		},
		{
			name:       "empty list",
			expectCall: true,
			serviceRes: nil,
			wantOut:    listDiagramsOut{Diagrams: []diagramListItemOut{}},
		},
		{
			name:       "service error",
			expectCall: true,
			serviceErr: errors.New("db failed"),
			wantCode:   errorCodeInternal,
			wantText:   msgInternal,
		},
		{
			name:     "missing claims",
			noClaims: true,
			wantCode: errorCodeInternal,
			wantText: msgInternal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotUser domain.UserID
			svc := &fakeDiagramService{}
			if tt.expectCall {
				svc.listFn = func(_ context.Context, user domain.UserID) ([]domain.Diagram, error) {
					gotUser = user
					return tt.serviceRes, tt.serviceErr
				}
			}

			tools := newTestTools(svc, nil, nil)
			res, out, err := tools.listDiagrams(testContext(tt.noClaims, userID), nil, listDiagramsInput{})

			require.NoError(t, err)
			if tt.wantCode != "" {
				assertToolErrorCode(t, res, tt.wantCode, tt.wantText)
				return
			}

			assert.Nil(t, res)
			assert.Equal(t, tt.wantOut, out)
			assert.Equal(t, userID, gotUser)
		})
	}
}

func TestTools_GetDiagram(t *testing.T) {
	userID := domain.UserID("user-1")
	diagramID := domain.DiagramID("diagram-1")

	info := domain.DiagramInfo{
		ID:         diagramID,
		Title:      "Diagram",
		Permission: domain.DiagramCollaboratorPermissionView,
		Shapes: []domain.DiagramShape{
			{ID: "shape-1", Type: domain.DiagramShapeTypeBox, Text: "box"},
			{ID: "shape-img", Type: domain.DiagramShapeTypeImage, Text: "i", Img: "image-1", Pv: "secret"},
		},
		Connections: []domain.DiagramConnection{{FromShapeID: "shape-1", ToShapeID: "shape-img"}},
		ShapeCommentStats: []domain.DiagramShapeCommentStat{
			{ShapeID: "shape-1", CommentCount: 2, UnreadCount: 1},
		},
	}

	wantOut := diagramOut{
		ID:         string(diagramID),
		Title:      "Diagram",
		Permission: "VIEW",
		Shapes: []shapeOut{
			{
				ID: "shape-1", Type: "box", Width: 100, Height: 100, Text: "box", TextAlign: "center",
			},
			{
				ID: "shape-img", Type: "image", Width: 100, Height: 100, Text: "i",
				TextAlign: "center", ImageID: "image-1",
			},
		},
		Connections:  []connectionOut{{FromShapeID: "shape-1", ToShapeID: "shape-img"}},
		CommentStats: []commentStatsOut{{ShapeID: "shape-1", CommentCount: 2, UnreadCount: 1}},
	}

	tests := []struct {
		name          string
		noClaims      bool
		input         diagramIDInput
		permissionErr error
		infoRes       domain.DiagramInfo
		infoErr       error
		expectInfo    bool
		wantOut       diagramOut
		wantCode      string
		wantText      string
	}{
		{
			name:       "success",
			input:      diagramIDInput{DiagramID: string(diagramID)},
			infoRes:    info,
			expectInfo: true,
			wantOut:    wantOut,
		},
		{
			name:          "diagram not found or inaccessible",
			input:         diagramIDInput{DiagramID: string(diagramID)},
			permissionErr: domain.ErrDiagramNotFound,
			wantCode:      errorCodeNotFound,
			wantText:      msgDiagramNotFound,
		},
		{
			name:          "forbidden",
			input:         diagramIDInput{DiagramID: string(diagramID)},
			permissionErr: domain.ErrDiagramForbidden,
			wantCode:      errorCodeForbidden,
			wantText:      msgForbidden,
		},
		{
			name:          "permission internal error",
			input:         diagramIDInput{DiagramID: string(diagramID)},
			permissionErr: errors.New("db failed"),
			wantCode:      errorCodeInternal,
			wantText:      msgInternal,
		},
		{
			name:     "missing diagramId",
			input:    diagramIDInput{},
			wantCode: errorCodeValidation,
			wantText: "diagramId",
		},
		{
			name:       "info not found",
			input:      diagramIDInput{DiagramID: string(diagramID)},
			infoErr:    domain.ErrDiagramNotFound,
			expectInfo: true,
			wantCode:   errorCodeNotFound,
			wantText:   msgDiagramNotFound,
		},
		{
			name:       "info internal error",
			input:      diagramIDInput{DiagramID: string(diagramID)},
			infoErr:    errors.New("db failed"),
			expectInfo: true,
			wantCode:   errorCodeInternal,
			wantText:   msgInternal,
		},
		{
			name:       "conversion error",
			input:      diagramIDInput{DiagramID: string(diagramID)},
			infoRes:    domain.DiagramInfo{ID: diagramID, Shapes: []domain.DiagramShape{{ID: "shape-1", Type: "UNKNOWN"}}},
			expectInfo: true,
			wantCode:   errorCodeInternal,
			wantText:   msgInternal,
		},
		{
			name:     "missing claims",
			noClaims: true,
			input:    diagramIDInput{DiagramID: string(diagramID)},
			wantCode: errorCodeInternal,
			wantText: msgInternal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var (
				gotUser          domain.UserID
				gotDiagram       domain.DiagramID
				permissionCalled bool
			)
			perms := &fakePermissionService{
				viewFn: func(_ context.Context, id domain.DiagramID, user domain.UserID) error {
					permissionCalled = true
					gotDiagram = id
					gotUser = user
					return tt.permissionErr
				},
			}
			svc := &fakeDiagramService{}
			if tt.expectInfo {
				svc.infoByUserFn = func(_ context.Context, id domain.DiagramID, user domain.UserID) (domain.DiagramInfo, error) {
					gotDiagram = id
					gotUser = user
					return tt.infoRes, tt.infoErr
				}
			}

			tools := newTestTools(svc, perms, nil)
			res, out, err := tools.getDiagram(testContext(tt.noClaims, userID), nil, tt.input)

			require.NoError(t, err)
			if tt.wantCode != "" {
				assertToolErrorCode(t, res, tt.wantCode, tt.wantText)
				return
			}

			assert.Nil(t, res)
			assert.Equal(t, tt.wantOut, out)
			assert.True(t, permissionCalled)
			assert.Equal(t, diagramID, gotDiagram)
			assert.Equal(t, userID, gotUser)
		})
	}
}

func TestTools_UpdateDiagramTitle(t *testing.T) {
	userID := domain.UserID("user-1")
	diagramID := domain.DiagramID("diagram-1")

	tests := []struct {
		name      string
		noClaims  bool
		sanitizer domain.TextSanitizer
		input     updateDiagramTitleInput
		editErr   error
		expectSet bool
		setErr    error
		wantOut   updateTitleOut
		wantTitle string
		wantCode  string
		wantText  string
	}{
		{
			name:      "owner or edit success",
			sanitizer: sanitizerFunc(func(string) string { return "Updated" }),
			input:     updateDiagramTitleInput{DiagramID: string(diagramID), Title: " raw "},
			expectSet: true,
			wantTitle: "Updated",
			wantOut:   updateTitleOut{ID: string(diagramID), Title: "Updated"},
		},
		{
			name:     "view forbidden",
			input:    updateDiagramTitleInput{DiagramID: string(diagramID), Title: "Updated"},
			editErr:  domain.ErrDiagramForbidden,
			wantCode: errorCodeForbidden,
			wantText: msgForbidden,
		},
		{
			name:     "diagram not found",
			input:    updateDiagramTitleInput{DiagramID: string(diagramID), Title: "Updated"},
			editErr:  domain.ErrDiagramNotFound,
			wantCode: errorCodeNotFound,
			wantText: msgDiagramNotFound,
		},
		{
			name:     "empty title rejected",
			input:    updateDiagramTitleInput{DiagramID: string(diagramID), Title: " \t "},
			wantCode: errorCodeValidation,
			wantText: "заголовок",
		},
		{
			name:     "missing diagramId",
			input:    updateDiagramTitleInput{Title: "Updated"},
			wantCode: errorCodeValidation,
			wantText: "diagramId",
		},
		{
			name:      "service error",
			input:     updateDiagramTitleInput{DiagramID: string(diagramID), Title: "Updated"},
			expectSet: true,
			setErr:    errors.New("db failed"),
			wantCode:  errorCodeInternal,
			wantText:  msgInternal,
		},
		{
			name:     "missing claims",
			noClaims: true,
			input:    updateDiagramTitleInput{DiagramID: string(diagramID), Title: "Updated"},
			wantCode: errorCodeInternal,
			wantText: msgInternal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotTitle string
			svc := &fakeDiagramService{}
			if tt.expectSet {
				svc.setTitleFn = func(_ context.Context, id domain.DiagramID, title string) error {
					assert.Equal(t, diagramID, id)
					gotTitle = title
					return tt.setErr
				}
			}

			perms := &fakePermissionService{
				editFn: func(_ context.Context, id domain.DiagramID, user domain.UserID) error {
					assert.Equal(t, diagramID, id)
					assert.Equal(t, userID, user)
					return tt.editErr
				},
			}

			tools := newTestTools(svc, perms, tt.sanitizer)
			res, out, err := tools.updateDiagramTitle(testContext(tt.noClaims, userID), nil, tt.input)

			require.NoError(t, err)
			if tt.wantCode != "" {
				assertToolErrorCode(t, res, tt.wantCode, tt.wantText)
				return
			}

			assert.Nil(t, res)
			assert.Equal(t, tt.wantOut, out)
			assert.Equal(t, tt.wantTitle, gotTitle)
		})
	}
}

func TestTools_ListComments(t *testing.T) {
	userID := domain.UserID("user-1")
	diagramID := domain.DiagramID("diagram-1")
	shapeID := domain.ShapeID("shape-1")

	comments := []domain.DiagramComment{
		{
			ID:             "comment-1",
			DiagramID:      diagramID,
			DiagramShapeID: shapeID,
			UserID:         userID,
			UserName:       "Alice",
			Text:           "first",
			CreatedAt:      testTime(),
			IsUnread:       true,
		},
	}
	wantOut := listCommentsOut{Comments: []commentOut{{
		ID:        "comment-1",
		UserID:    string(userID),
		UserName:  "Alice",
		Text:      "first",
		CreatedAt: testTime().Format(time.RFC3339),
		IsUnread:  true,
	}}}

	tests := []struct {
		name          string
		noClaims      bool
		input         listCommentsInput
		permissionErr error
		expectList    bool
		listRes       []domain.DiagramComment
		listErr       error
		wantOut       listCommentsOut
		wantCode      string
		wantText      string
	}{
		{
			name:       "success",
			input:      listCommentsInput{DiagramID: string(diagramID), ShapeID: string(shapeID)},
			expectList: true,
			listRes:    comments,
			wantOut:    wantOut,
		},
		{
			name:       "empty comments",
			input:      listCommentsInput{DiagramID: string(diagramID), ShapeID: string(shapeID)},
			expectList: true,
			listRes:    nil,
			wantOut:    listCommentsOut{Comments: []commentOut{}},
		},
		{
			name:          "view forbidden",
			input:         listCommentsInput{DiagramID: string(diagramID), ShapeID: string(shapeID)},
			permissionErr: domain.ErrDiagramForbidden,
			wantCode:      errorCodeForbidden,
			wantText:      msgForbidden,
		},
		{
			name:          "diagram not found",
			input:         listCommentsInput{DiagramID: string(diagramID), ShapeID: string(shapeID)},
			permissionErr: domain.ErrDiagramNotFound,
			wantCode:      errorCodeNotFound,
			wantText:      msgDiagramNotFound,
		},
		{
			name:     "missing diagramId",
			input:    listCommentsInput{ShapeID: string(shapeID)},
			wantCode: errorCodeValidation,
			wantText: "diagramId",
		},
		{
			name:     "missing shapeId",
			input:    listCommentsInput{DiagramID: string(diagramID)},
			wantCode: errorCodeValidation,
			wantText: "shapeId",
		},
		{
			name:       "service error",
			input:      listCommentsInput{DiagramID: string(diagramID), ShapeID: string(shapeID)},
			expectList: true,
			listErr:    errors.New("db failed"),
			wantCode:   errorCodeInternal,
			wantText:   msgInternal,
		},
		{
			name:     "missing claims",
			noClaims: true,
			input:    listCommentsInput{DiagramID: string(diagramID), ShapeID: string(shapeID)},
			wantCode: errorCodeInternal,
			wantText: msgInternal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotDiagram domain.DiagramID
			var gotShape domain.ShapeID
			var gotUser domain.UserID
			svc := &fakeDiagramService{}
			if tt.expectList {
				svc.commentListFn = func(
					_ context.Context,
					user domain.UserID,
					diagramID domain.DiagramID,
					shapeID domain.ShapeID,
				) ([]domain.DiagramComment, error) {
					gotUser = user
					gotDiagram = diagramID
					gotShape = shapeID
					return tt.listRes, tt.listErr
				}
			}

			perms := &fakePermissionService{
				viewFn: func(_ context.Context, id domain.DiagramID, user domain.UserID) error {
					assert.Equal(t, diagramID, id)
					assert.Equal(t, userID, user)
					return tt.permissionErr
				},
			}

			tools := newTestTools(svc, perms, nil)
			res, out, err := tools.listComments(testContext(tt.noClaims, userID), nil, tt.input)

			require.NoError(t, err)
			if tt.wantCode != "" {
				assertToolErrorCode(t, res, tt.wantCode, tt.wantText)
				return
			}

			assert.Nil(t, res)
			assert.Equal(t, tt.wantOut, out)
			assert.Equal(t, diagramID, gotDiagram)
			assert.Equal(t, shapeID, gotShape)
			assert.Equal(t, userID, gotUser)
		})
	}
}

func TestTools_AddComment(t *testing.T) {
	userID := domain.UserID("user-1")
	diagramID := domain.DiagramID("diagram-1")
	shapeID := domain.ShapeID("shape-1")

	created := domain.DiagramComment{
		ID:             "comment-1",
		DiagramID:      diagramID,
		DiagramShapeID: shapeID,
		UserID:         userID,
		Text:           "sanitized",
		CreatedAt:      testTime(),
	}
	withAuthor := created
	withAuthor.UserName = "Alice"

	tests := []struct {
		name           string
		noClaims       bool
		sanitizer      domain.TextSanitizer
		input          addCommentInput
		permissionErr  error
		expectCreate   bool
		createRes      domain.DiagramComment
		createErr      error
		expectList     bool
		listRes        []domain.DiagramComment
		listErr        error
		wantOut        commentOut
		wantCode       string
		wantText       string
		wantCreateText string
	}{
		{
			name:           "view user adds comment",
			sanitizer:      sanitizerFunc(func(string) string { return "sanitized" }),
			input:          addCommentInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: " <b>hello</b>"},
			expectCreate:   true,
			createRes:      created,
			expectList:     true,
			listRes:        []domain.DiagramComment{withAuthor},
			wantCreateText: "sanitized",
			wantOut: commentOut{
				ID:        "comment-1",
				UserID:    string(userID),
				UserName:  "Alice",
				Text:      "sanitized",
				CreatedAt: testTime().Format(time.RFC3339),
				IsUnread:  false,
			},
		},
		{
			name:     "empty comment rejected",
			input:    addCommentInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: "   "},
			wantCode: errorCodeValidation,
			wantText: "комментария",
		},
		{
			name:      "comment empty after sanitize rejected",
			sanitizer: sanitizerFunc(func(string) string { return " " }),
			input:     addCommentInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: "<b>x</b>"},
			wantCode:  errorCodeValidation,
			wantText:  "комментария",
		},
		{
			name:          "view forbidden",
			input:         addCommentInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: "hi"},
			permissionErr: domain.ErrDiagramForbidden,
			wantCode:      errorCodeForbidden,
			wantText:      msgForbidden,
		},
		{
			name:          "diagram not found",
			input:         addCommentInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: "hi"},
			permissionErr: domain.ErrDiagramNotFound,
			wantCode:      errorCodeNotFound,
			wantText:      msgDiagramNotFound,
		},
		{
			name:     "missing diagramId",
			input:    addCommentInput{ShapeID: string(shapeID), Text: "hi"},
			wantCode: errorCodeValidation,
			wantText: "diagramId",
		},
		{
			name:     "missing shapeId",
			input:    addCommentInput{DiagramID: string(diagramID), Text: "hi"},
			wantCode: errorCodeValidation,
			wantText: "shapeId",
		},
		{
			name:         "shape not in diagram",
			input:        addCommentInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: "hi"},
			expectCreate: true,
			createErr:    diagram.ErrShapeNotInDiagram,
			wantCode:     errorCodeNotFound,
			wantText:     msgShapeNotFound,
		},
		{
			name:         "create service error",
			input:        addCommentInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: "hi"},
			expectCreate: true,
			createErr:    errors.New("db failed"),
			wantCode:     errorCodeInternal,
			wantText:     msgInternal,
		},
		{
			name:         "fallback when created comment is not in list",
			input:        addCommentInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: "hi"},
			expectCreate: true,
			createRes:    created,
			expectList:   true,
			listRes:      []domain.DiagramComment{{ID: "other"}},
			wantOut: commentOut{
				ID:        "comment-1",
				UserID:    string(userID),
				Text:      "sanitized",
				CreatedAt: testTime().Format(time.RFC3339),
			},
		},
		{
			name:         "list service error after create returns created comment",
			input:        addCommentInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: "hi"},
			expectCreate: true,
			createRes:    created,
			expectList:   true,
			listErr:      errors.New("db failed"),
			wantOut: commentOut{
				ID:        "comment-1",
				UserID:    string(userID),
				Text:      "sanitized",
				CreatedAt: testTime().Format(time.RFC3339),
			},
		},
		{
			name:     "missing claims",
			noClaims: true,
			input:    addCommentInput{DiagramID: string(diagramID), ShapeID: string(shapeID), Text: "hi"},
			wantCode: errorCodeInternal,
			wantText: msgInternal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var (
				gotComment   domain.DiagramComment
				createCalled bool
			)
			svc := &fakeDiagramService{}
			if tt.expectCreate {
				svc.commentCreateFn = func(
					_ context.Context,
					user domain.UserID,
					comment domain.DiagramComment,
				) (domain.DiagramComment, error) {
					createCalled = true
					gotComment = comment
					return tt.createRes, tt.createErr
				}
			}
			if tt.expectList {
				svc.commentListFn = func(
					_ context.Context,
					user domain.UserID,
					diagramID domain.DiagramID,
					gotShapeID domain.ShapeID,
				) ([]domain.DiagramComment, error) {
					assert.Equal(t, userID, user)
					assert.Equal(t, domain.DiagramID("diagram-1"), diagramID)
					assert.Equal(t, shapeID, gotShapeID)
					return tt.listRes, tt.listErr
				}
			}

			perms := &fakePermissionService{
				viewFn: func(_ context.Context, id domain.DiagramID, user domain.UserID) error {
					assert.Equal(t, domain.DiagramID("diagram-1"), id)
					assert.Equal(t, userID, user)
					return tt.permissionErr
				},
			}

			tools := newTestTools(svc, perms, tt.sanitizer)
			res, out, err := tools.addComment(testContext(tt.noClaims, userID), nil, tt.input)

			require.NoError(t, err)
			if tt.wantCode != "" {
				assertToolErrorCode(t, res, tt.wantCode, tt.wantText)
				return
			}

			assert.Nil(t, res)
			assert.Equal(t, tt.wantOut, out)
			assert.True(t, createCalled)
			assert.Equal(t, diagramID, gotComment.DiagramID)
			assert.Equal(t, shapeID, gotComment.DiagramShapeID)
			assert.Equal(t, userID, gotComment.UserID)
			if tt.wantCreateText != "" {
				assert.Equal(t, tt.wantCreateText, gotComment.Text)
			}
		})
	}
}
