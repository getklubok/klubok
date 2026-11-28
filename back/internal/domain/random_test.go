package domain

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNewString(t *testing.T) {
	tests := []struct {
		name    string
		length  int
		wantLen int
	}{
		{
			name:    "new string",
			length:  10,
			wantLen: 10,
		},
		{
			name:    "zero length",
			length:  0,
			wantLen: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NewString(tt.length)
			assert.Len(t, got, tt.wantLen)
		})
	}
}

func TestNewDigitCode(t *testing.T) {
	tests := []struct {
		name    string
		length  int
		wantLen int
	}{
		{
			name:    "new digit code",
			length:  10,
			wantLen: 10,
		},
		{
			name:    "zero length",
			length:  0,
			wantLen: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NewDigitCode(tt.length)
			assert.Len(t, got, tt.wantLen)
		})
	}
}

// Ограничение длины в fuzz-тестах: генерация строк гигантской длины не нужна,
// а отрицательная длина вне контракта функции (panic от make).
const fuzzMaxStringLength = 10000

func FuzzNewString(f *testing.F) {
	f.Add(0)
	f.Add(10)
	f.Add(64)

	f.Fuzz(func(t *testing.T, length int) {
		if length < 0 || length > fuzzMaxStringLength {
			return
		}

		got := NewString(length)

		assert.Len(t, got, length)
		for _, r := range got {
			assert.True(t, strings.ContainsRune(charsetString, r),
				"symbol %q is outside the charset", r)
		}
	})
}

func FuzzNewDigitCode(f *testing.F) {
	f.Add(uint8(0))
	f.Add(uint8(1))
	f.Add(uint8(10))

	f.Fuzz(func(t *testing.T, length uint8) {
		got := NewDigitCode(int(length))

		assert.Len(t, got, int(length))
		for _, r := range got {
			assert.True(t, strings.ContainsRune(charsetDigitCode, r),
				"symbol %q is not a digit", r)
		}
	})
}
