package domain

import (
	"testing"

	"github.com/microcosm-cc/bluemonday"
	"github.com/stretchr/testify/assert"
)

func TestSanitizeNonEmpty(t *testing.T) {
	policy := bluemonday.UGCPolicy()

	tests := []struct {
		name     string
		input    string
		wantText string
		wantOK   bool
	}{
		{
			name:   "empty text",
			input:  "",
			wantOK: false,
		},
		{
			name:   "only spaces",
			input:  "   \t\n ",
			wantOK: false,
		},
		{
			name:   "script only",
			input:  "<script>alert(1)</script>",
			wantOK: false,
		},
		{
			name:     "plain text",
			input:    "hello",
			wantText: "hello",
			wantOK:   true,
		},
		{
			name:     "text with script is sanitized",
			input:    "hello<script>alert(1)</script>world",
			wantText: "helloworld",
			wantOK:   true,
		},
		{
			name:     "surrounding spaces are kept",
			input:    "  hello  ",
			wantText: "  hello  ",
			wantOK:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotText, gotOK := SanitizeNonEmpty(policy, tt.input)
			assert.Equal(t, tt.wantOK, gotOK)
			assert.Equal(t, tt.wantText, gotText)
		})
	}
}
