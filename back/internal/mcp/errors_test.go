package mcp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"klubok/internal/application/service/diagram"
	"klubok/internal/domain"
)

func TestClassifyToolError(t *testing.T) {
	tests := []struct {
		name         string
		err          error
		wantCode     string
		wantMessage  string
		wantInternal bool
	}{
		{
			name:        "validation error",
			err:         validationErrorf("неверные координаты"),
			wantCode:    errorCodeValidation,
			wantMessage: "неверные координаты",
		},
		{
			name:        "invalid shape",
			err:         fmt.Errorf("shape: %w", domain.ErrInvalidShape),
			wantCode:    errorCodeValidation,
			wantMessage: msgInvalidShape,
		},
		{
			name:        "image not in diagram",
			err:         fmt.Errorf("image: %w", diagram.ErrImageNotInDiagram),
			wantCode:    errorCodeValidation,
			wantMessage: msgImageNotInDiagram,
		},
		{
			name:        "image limit exceeded",
			err:         fmt.Errorf("limit: %w", diagram.ErrImageLimitExceeded),
			wantCode:    errorCodeValidation,
			wantMessage: msgImageLimit,
		},
		{
			name:        "shape not in diagram",
			err:         fmt.Errorf("shape: %w", diagram.ErrShapeNotInDiagram),
			wantCode:    errorCodeNotFound,
			wantMessage: msgShapeNotFound,
		},
		{
			name:        "diagram not found",
			err:         fmt.Errorf("diagram: %w", domain.ErrDiagramNotFound),
			wantCode:    errorCodeNotFound,
			wantMessage: msgDiagramNotFound,
		},
		{
			name:        "sql no rows",
			err:         sql.ErrNoRows,
			wantCode:    errorCodeNotFound,
			wantMessage: msgDiagramNotFound,
		},
		{
			name:        "diagram forbidden",
			err:         fmt.Errorf("diagram: %w", domain.ErrDiagramForbidden),
			wantCode:    errorCodeForbidden,
			wantMessage: msgForbidden,
		},
		{
			name:         "unknown error",
			err:          errors.New("database unavailable"),
			wantCode:     errorCodeInternal,
			wantMessage:  msgInternal,
			wantInternal: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := classifyToolError(tt.err)
			assert.Equal(t, tt.wantCode, got.code)
			assert.Equal(t, tt.wantMessage, got.message)
			assert.Equal(t, tt.wantInternal, got.internal)
		})
	}
}

func TestTools_ErrorResult(t *testing.T) {
	tests := []struct {
		name          string
		err           error
		wantText      string
		wantLogged    bool
		wantLogFields map[string]any
	}{
		{
			name:       "validation error is not logged",
			err:        validationErrorf("пустой заголовок"),
			wantText:   "validation_error: пустой заголовок",
			wantLogged: false,
		},
		{
			name:     "forbidden is not logged",
			err:      domain.ErrDiagramForbidden,
			wantText: "forbidden: " + msgForbidden,
		},
		{
			name:     "not found is not logged",
			err:      domain.ErrDiagramNotFound,
			wantText: "not_found: " + msgDiagramNotFound,
		},
		{
			name:       "internal error is logged with safe client text",
			err:        errors.New("connection refused: secret detail"),
			wantText:   "internal_error: " + msgInternal,
			wantLogged: true,
			wantLogFields: map[string]any{
				"tool":       toolGetDiagram,
				"user_id":    "user-1",
				"diagram_id": "diagram-1",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			core, logs := observer.New(zapcore.ErrorLevel)
			tools := NewTools(Deps{
				Logger: zap.New(core),
			})

			res := tools.errorResult(context.Background(), toolGetDiagram, "user-1", "diagram-1", tt.err)

			require.NotNil(t, res)
			assert.True(t, res.IsError)
			require.Len(t, res.Content, 1)
			content, ok := res.Content[0].(*sdkmcp.TextContent)
			require.True(t, ok)
			assert.Equal(t, tt.wantText, content.Text)
			assert.Equal(t, tt.err, res.GetError())
			assert.NotContains(t, content.Text, "secret detail")

			if !tt.wantLogged {
				assert.Empty(t, logs.All())
				return
			}

			require.Len(t, logs.All(), 1)
			fields := logs.All()[0].ContextMap()
			for key, want := range tt.wantLogFields {
				assert.Equal(t, want, fields[key])
			}
		})
	}
}
