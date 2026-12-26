package errcover_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/analysis/analysistest"

	"klubok/tools/analysis/errcover"
)

func TestAnalyzer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		file  string // handler-пакет; пакеты сервисов загружаются вместе с ним, чтобы получить их факты
		allow string
	}{
		{name: "uncovered domain errors", file: "a"},
		{name: "covered domain errors", file: "b"},
		{name: "allowlist", file: "c", allow: "ByFlag"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			analyzer := errcover.New()
			if tt.allow != "" {
				require.NoError(t, analyzer.Flags.Set("allow", tt.allow))
			}

			packages := []string{tt.file, "domain", "repo", "service"}

			results := analysistest.Run(t, analysistest.TestData(), analyzer, packages...)
			require.Len(t, results, len(packages))
		})
	}
}
