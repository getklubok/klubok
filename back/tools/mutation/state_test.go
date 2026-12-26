package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSyncStateRegeneratesChangedFiles(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeSource(t, root, "pkg/a.go", "package pkg\nfunc A(x int) bool {\n\treturn x > 0\n}\n")
	writeSource(t, root, "pkg/b.go", "package pkg\nfunc B(x int) int {\n\treturn x + 1\n}\n")

	files := []sourceFile{
		{Rel: "pkg/a.go", Package: "klubok/pkg"},
		{Rel: "pkg/b.go", Package: "klubok/pkg"},
	}
	st := newState()

	generated, err := syncState(st, root, files, "tests-1")
	require.NoError(t, err)
	assert.Equal(t, 2, generated)

	aMutants := st.Files["pkg/a.go"].Mutants
	bMutants := st.Files["pkg/b.go"].Mutants
	require.NotEmpty(t, aMutants)
	require.NotEmpty(t, bMutants)
	aID := aMutants[0].ID
	bID := bMutants[0].ID
	st.Files["pkg/a.go"].Mutants[0].Status = statusKilled
	st.Files["pkg/b.go"].Mutants[0].Status = statusSurvived

	generated, err = syncState(st, root, files, "tests-1")
	require.NoError(t, err)
	assert.Zero(t, generated)
	assert.Equal(t, statusKilled, st.Files["pkg/a.go"].Mutants[0].Status)
	assert.Equal(t, aID, st.Files["pkg/a.go"].Mutants[0].ID)

	writeSource(t, root, "pkg/a.go", "package pkg\nfunc A(x int) bool {\n\treturn x >= 0\n}\n")
	generated, err = syncState(st, root, files, "tests-1")
	require.NoError(t, err)
	assert.Equal(t, 1, generated)
	assert.Empty(t, st.Files["pkg/a.go"].Mutants[0].Status)
	assert.NotEqual(t, aID, st.Files["pkg/a.go"].Mutants[0].ID)
	assert.Equal(t, statusSurvived, st.Files["pkg/b.go"].Mutants[0].Status)
	assert.Equal(t, bID, st.Files["pkg/b.go"].Mutants[0].ID)

	generated, err = syncState(st, root, files, "tests-2")
	require.NoError(t, err)
	assert.Zero(t, generated)
	assert.Empty(t, st.Files["pkg/a.go"].Mutants[0].Status)
	assert.Empty(t, st.Files["pkg/b.go"].Mutants[0].Status)
	assert.Equal(t, "tests-2", st.TestsHash)

	st.Files["pkg/a.go"].Mutants[0].Status = statusKilled
	st.Files = make(map[string]*fileState)
	generated, err = syncState(st, root, files, "tests-2")
	require.NoError(t, err)
	assert.Equal(t, 2, generated)
	assert.Empty(t, st.Files["pkg/a.go"].Mutants[0].Status)
	assert.Empty(t, st.Files["pkg/b.go"].Mutants[0].Status)
}

func TestSyncStatePrunesDeletedFiles(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeSource(t, root, "pkg/a.go", "package pkg\nfunc A() bool { return true }\n")
	files := []sourceFile{{Rel: "pkg/a.go", Package: "klubok/pkg"}}
	st := newState()

	_, err := syncState(st, root, files, "tests")
	require.NoError(t, err)
	require.Contains(t, st.Files, "pkg/a.go")

	require.NoError(t, os.Remove(filepath.Join(root, "pkg/a.go")))
	generated, err := syncState(st, root, nil, "tests")
	require.NoError(t, err)
	assert.Zero(t, generated)
	assert.NotContains(t, st.Files, "pkg/a.go")
}

func TestBuildTestTargets(t *testing.T) {
	t.Parallel()

	packages := []goPackage{
		{ImportPath: "m/lib"},
		{ImportPath: "m/app", Imports: []string{"m/lib"}, TestGoFiles: []string{"app_test.go"}},
		{ImportPath: "m/own", TestGoFiles: []string{"own_test.go"}},
	}

	targets := buildTestTargets(packages)

	assert.Equal(t, []string{"m/app"}, targets["m/lib"])
	assert.Equal(t, []string{"m/app"}, targets["m/app"])
	assert.Equal(t, []string{"m/own"}, targets["m/own"])
}

func writeSource(t *testing.T, root, rel, content string) {
	t.Helper()

	path := filepath.Join(root, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}
