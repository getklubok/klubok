package handler

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsEmail(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{name: "empty", in: "", want: false},
		{name: "at sign at start", in: "@b", want: false},
		{name: "at sign at end", in: "a@", want: false},
		{name: "two at signs", in: "a@b@c", want: true},
		{name: "valid email", in: "a@b.c", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isEmail(tt.in))
		})
	}
}
