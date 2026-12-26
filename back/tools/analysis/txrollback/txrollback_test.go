package txrollback_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/analysis/analysistest"

	"klubok/tools/analysis/txrollback"
)

func TestAnalyzer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		file string
	}{
		{name: "control flow", file: "a"},
		{name: "non-transaction types", file: "b"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			results := analysistest.Run(t, analysistest.TestData(), txrollback.New(), tt.file)
			require.Len(t, results, 1)
		})
	}
}
