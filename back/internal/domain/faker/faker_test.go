package faker

import (
	"bytes"
	cryptorand "crypto/rand"
	"encoding/binary"
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestID(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "id"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ID()

			assert.Len(t, got, 20)

			for _, r := range got {
				assert.True(
					t,
					strings.ContainsRune(idAlphabet, r),
					"symbol %q is outside the alphabet",
					r,
				)
			}
		})
	}
}

func TestNumber(t *testing.T) {
	tests := []struct {
		name  string
		min   int
		max   int
		fixed bool
		want  int
	}{
		{
			name:  "min equals max",
			min:   5,
			max:   5,
			fixed: true,
			want:  5,
		},
		{
			name: "min greater than max",
			min:  10,
			max:  3,
		},
		{
			name: "negative min greater than max",
			min:  -1,
			max:  -100,
		},
		{
			name: "negative range",
			min:  -100,
			max:  -50,
		},
		{
			name: "mixed range",
			min:  -50,
			max:  50,
		},
		{
			name: "adjacent bounds",
			min:  0,
			max:  1,
		},
		{
			name: "reverse adjacent bounds",
			min:  1,
			max:  0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lo, hi := tt.min, tt.max
			if lo > hi {
				lo, hi = hi, lo
			}

			for range 100 {
				got := Number(tt.min, tt.max)

				assert.GreaterOrEqual(t, got, lo)
				assert.LessOrEqual(t, got, hi)

				if tt.fixed {
					assert.Equal(t, tt.want, got)
				}
			}
		})
	}
}

func TestNumber_CoversBothBounds(t *testing.T) {
	seen := make(map[int]struct{})

	for range 200 {
		seen[Number(0, 1)] = struct{}{}
	}

	assert.Len(t, seen, 2, "Number(0, 1) must be able to return both bounds")
}

func TestRandUintNRejectsLimit(t *testing.T) {
	const n = uint64(10)

	limit := ^uint64(0) - ^uint64(0)%n
	if limit%n != 0 {
		t.Fatalf("test setup: limit %d must be divisible by %d", limit, n)
	}

	var buf [16]byte
	binary.LittleEndian.PutUint64(buf[:8], limit)
	binary.LittleEndian.PutUint64(buf[8:], 3)

	original := cryptorand.Reader
	cryptorand.Reader = bytes.NewReader(buf[:])
	t.Cleanup(func() { cryptorand.Reader = original })

	require.Equal(t, uint64(3), randUintN(n))
}

func TestDigitN(t *testing.T) {
	tests := []struct {
		name    string
		n       uint
		wantLen int
	}{
		{
			name:    "zero means one",
			n:       0,
			wantLen: 1,
		},
		{
			name:    "several digits",
			n:       4,
			wantLen: 4,
		},
		{
			name:    "long digits",
			n:       100,
			wantLen: 100,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DigitN(tt.n)

			assert.Len(t, got, tt.wantLen)

			for _, r := range got {
				assert.True(
					t,
					strings.ContainsRune(digitAlphabet, r),
					"symbol %q is not a digit",
					r,
				)
			}
		})
	}
}

func TestWords(t *testing.T) {
	tests := []struct {
		name string
		word string
		list []string
	}{
		{
			name: "fruit",
			word: Fruit(),
			list: fruits,
		},
		{
			name: "vegetable",
			word: Vegetable(),
			list: vegetables,
		},
		{
			name: "animal",
			word: Animal(),
			list: animals,
		},
		{
			name: "bird",
			word: Bird(),
			list: birds,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.NotEmpty(t, tt.word)
			assert.Contains(t, tt.list, tt.word)
		})
	}
}

func TestWordListsNormalized(t *testing.T) {
	tests := []struct {
		name string
		list []string
	}{
		{name: "fruits", list: fruits},
		{name: "vegetables", list: vegetables},
		{name: "animals", list: animals},
		{name: "birds", list: birds},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seen := make(map[string]struct{}, len(tt.list))

			for _, w := range tt.list {
				assert.NotEmpty(t, w)
				assert.True(t, utf8.ValidString(w))

				for _, r := range w {
					ok := r == ' ' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
					assert.True(t, ok, "word %q has a non-letter %q", w, r)
				}

				_, dup := seen[w]
				assert.False(t, dup, "duplicate word %q", w)
				seen[w] = struct{}{}
			}
		})
	}
}

func FuzzNumber(f *testing.F) {
	f.Add(0, 100)
	f.Add(-50, 50)
	f.Add(10, 3)
	f.Add(-1, -1)
	f.Add(math.MinInt, math.MaxInt)
	f.Add(math.MinInt+1, math.MaxInt-1)

	f.Fuzz(func(t *testing.T, minVal int, maxVal int) {
		got := Number(minVal, maxVal)

		lo, hi := minVal, maxVal
		if lo > hi {
			lo, hi = hi, lo
		}

		assert.GreaterOrEqual(t, got, lo)
		assert.LessOrEqual(t, got, hi)
	})
}

func FuzzDigitN(f *testing.F) {
	f.Add(uint(0))
	f.Add(uint(1))
	f.Add(uint(4))
	f.Add(uint(100))

	f.Fuzz(func(t *testing.T, n uint) {
		// Длинная строка ничего нового не проверяет, а память съедает мгновенно.
		if n > 10000 {
			return
		}

		got := DigitN(n)

		wantLen := n
		if wantLen == 0 {
			wantLen = 1
		}

		assert.Len(t, got, int(wantLen))

		for _, r := range got {
			assert.True(t,
				strings.ContainsRune(digitAlphabet, r),
				"symbol %q is not a digit",
				r,
			)
		}
	})
}
