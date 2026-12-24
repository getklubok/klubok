package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	stateVersion = 1

	dirPerm  = 0o700
	filePerm = 0o600
)

type fileState struct {
	Hash    string   `json:"hash"`
	Package string   `json:"package"`
	Mutants []Mutant `json:"mutants"`
}

type mutationState struct {
	Version   int                   `json:"version"`
	TestsHash string                `json:"testsHash"`
	Files     map[string]*fileState `json:"files"`
}

type sourceFile struct {
	Rel     string
	Package string
}

func newState() *mutationState {
	return &mutationState{
		Version: stateVersion,
		Files:   make(map[string]*fileState),
	}
}

func loadState(path string) (*mutationState, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return newState(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("read state %s: %w", path, err)
	}

	var st mutationState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("decode state %s: %w", path, err)
	}
	if st.Version != stateVersion || st.Files == nil {
		return newState(), nil
	}

	return &st, nil
}

func saveState(path string, st *mutationState) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}

	return writeFileAtomic(path, append(data, '\n'))
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return fmt.Errorf("mkdir for %s: %w", path, err)
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, filePerm); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("rename %s: %w", tmp, err)
	}

	return nil
}

func resetStateFiles(st *mutationState) {
	st.Files = make(map[string]*fileState)
}

func syncState(st *mutationState, root string, files []sourceFile, testsHash string) (int, error) {
	if st.Files == nil {
		st.Files = make(map[string]*fileState)
	}

	pruneMissingFiles(st, root)

	generated := 0
	for _, sf := range files {
		changed, err := syncFile(st, root, sf)
		if err != nil {
			return 0, err
		}
		if changed {
			generated++
		}
	}

	resetResultsIfTestsChanged(st, testsHash)

	return generated, nil
}

func pruneMissingFiles(st *mutationState, root string) {
	for rel := range st.Files {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); errors.Is(err, os.ErrNotExist) {
			delete(st.Files, rel)
		}
	}
}

func syncFile(st *mutationState, root string, sf sourceFile) (bool, error) {
	content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(sf.Rel)))
	if err != nil {
		return false, fmt.Errorf("read %s: %w", sf.Rel, err)
	}

	contentHash := hashBytes(content)
	old := st.Files[sf.Rel]
	if old != nil && old.Hash == contentHash && old.Package == sf.Package {
		return false, nil
	}

	mutants, err := generateMutants(sf.Rel, content)
	if err != nil {
		return false, err
	}
	for i := range mutants {
		mutants[i].Package = sf.Package
	}

	st.Files[sf.Rel] = &fileState{Hash: contentHash, Package: sf.Package, Mutants: mutants}

	return true, nil
}

func resetResultsIfTestsChanged(st *mutationState, testsHash string) {
	if st.TestsHash == testsHash {
		return
	}
	st.TestsHash = testsHash
	for _, fileState := range st.Files {
		for i := range fileState.Mutants {
			fileState.Mutants[i].Status = ""
			fileState.Mutants[i].Detail = ""
		}
	}
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func computeTestsHash(root string) (string, error) {
	hasher := sha256.New()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		return hashWalkEntry(root, path, d, walkErr, hasher)
	})
	if err != nil {
		return "", fmt.Errorf("hash tests: %w", err)
	}

	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func hashWalkEntry(root, path string, d fs.DirEntry, walkErr error, hasher hash.Hash) error {
	if walkErr != nil {
		return walkErr
	}

	rel, err := filepath.Rel(root, path)
	if err != nil {
		return fmt.Errorf("rel %s: %w", path, err)
	}
	relSlash := filepath.ToSlash(rel)

	if d.IsDir() {
		if isIgnoredTestDir(relSlash) {
			return filepath.SkipDir
		}
		return nil
	}
	if !isTestRelated(relSlash, d.Name()) {
		return nil
	}

	content, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return writeHashPart(hasher, relSlash, content)
}

func writeHashPart(hasher hash.Hash, rel string, content []byte) error {
	if _, err := hasher.Write([]byte(rel)); err != nil {
		return fmt.Errorf("hash path %s: %w", rel, err)
	}
	if _, err := hasher.Write([]byte{0}); err != nil {
		return fmt.Errorf("hash delimiter %s: %w", rel, err)
	}
	if _, err := hasher.Write(content); err != nil {
		return fmt.Errorf("hash content %s: %w", rel, err)
	}
	if _, err := hasher.Write([]byte{0}); err != nil {
		return fmt.Errorf("hash delimiter %s: %w", rel, err)
	}

	return nil
}

func isIgnoredTestDir(rel string) bool {
	if rel == "." {
		return false
	}
	switch rel {
	case ".git", ".mutation", ".run", "bin", "storage", "node_modules":
		return true
	default:
		return false
	}
}

func isTestRelated(rel, name string) bool {
	if strings.HasSuffix(name, "_test.go") {
		return true
	}
	if strings.Contains(rel, "testdata/") || strings.Contains(rel, "templates/") {
		return true
	}

	return strings.HasSuffix(name, ".tmpl")
}
