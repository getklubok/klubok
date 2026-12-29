package domain

import (
	"strings"

	"github.com/microcosm-cc/bluemonday"
)

// TextSanitizer очищает текст от небезопасной разметки.
type TextSanitizer interface {
	Sanitize(s string) string
}

var _ TextSanitizer = (*bluemonday.Policy)(nil)

// SanitizeNonEmpty санитизирует текст и проверяет, что после санитизации он содержит не только пробельные символы.
// Возвращает очищенный текст и признак непустоты.
func SanitizeNonEmpty(sanitizer TextSanitizer, raw string) (string, bool) {
	text := sanitizer.Sanitize(raw)
	if strings.TrimSpace(text) == "" {
		return "", false
	}

	return text, true
}
