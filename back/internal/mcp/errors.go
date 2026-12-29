package mcp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/zap"

	"klubok/internal/application/service/diagram"
	"klubok/internal/application/zapctx"
	"klubok/internal/domain"
)

const (
	errorCodeValidation = "validation_error"
	errorCodeForbidden  = "forbidden"
	errorCodeNotFound   = "not_found"
	errorCodeInternal   = "internal_error"

	msgDiagramNotFound   = "диаграмма не найдена"
	msgShapeNotFound     = "шейп не найден в диаграмме"
	msgForbidden         = "недостаточно прав для выполнения операции"
	msgInternal          = "внутренняя ошибка сервера"
	msgInvalidShape      = "некорректные данные шейпа"
	msgImageNotInDiagram = "изображение не принадлежит диаграмме"
	msgImageLimit        = "превышен лимит изображений в диаграмме"
)

// validationError — ошибка валидации аргументов инструмента или доменных данных.
type validationError struct {
	message string
}

func (e *validationError) Error() string {
	return e.message
}

func validationErrorf(format string, args ...any) error {
	return &validationError{message: fmt.Sprintf(format, args...)}
}

type toolErrorInfo struct {
	code     string
	message  string
	internal bool
}

func classifyToolError(err error) toolErrorInfo {
	var validationErr *validationError
	if errors.As(err, &validationErr) {
		return toolErrorInfo{code: errorCodeValidation, message: validationErr.message}
	}

	switch {
	case errors.Is(err, domain.ErrInvalidShape):
		return toolErrorInfo{code: errorCodeValidation, message: msgInvalidShape}
	case errors.Is(err, diagram.ErrImageNotInDiagram):
		return toolErrorInfo{code: errorCodeValidation, message: msgImageNotInDiagram}
	case errors.Is(err, diagram.ErrImageLimitExceeded):
		return toolErrorInfo{code: errorCodeValidation, message: msgImageLimit}
	case errors.Is(err, diagram.ErrShapeNotInDiagram):
		return toolErrorInfo{code: errorCodeNotFound, message: msgShapeNotFound}
	case errors.Is(err, domain.ErrDiagramNotFound), errors.Is(err, sql.ErrNoRows):
		return toolErrorInfo{code: errorCodeNotFound, message: msgDiagramNotFound}
	case errors.Is(err, domain.ErrDiagramForbidden):
		return toolErrorInfo{code: errorCodeForbidden, message: msgForbidden}
	default:
		return toolErrorInfo{code: errorCodeInternal, message: msgInternal, internal: true}
	}
}

func (t *Tools) errorResult(
	ctx context.Context,
	toolName string,
	userID string,
	diagramID string,
	err error,
) *sdkmcp.CallToolResult {
	info := classifyToolError(err)
	if info.internal {
		fields := []zap.Field{
			zap.String("tool", toolName),
			zap.String("user_id", userID),
		}
		if diagramID != "" {
			fields = append(fields, zap.String("diagram_id", diagramID))
		}

		zapctx.Grasp(ctx, t.log).Error("MCP tool failed", append(fields, zap.Error(err))...)
	}

	result := &sdkmcp.CallToolResult{
		Content: []sdkmcp.Content{
			&sdkmcp.TextContent{Text: info.code + ": " + info.message},
		},
		IsError: true,
	}
	// Сохраняем исходную ошибку для серверного middleware, клиенту уходит
	// только безопасный текст в Content.
	result.SetError(err)

	return result
}
