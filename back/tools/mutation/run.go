package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	statusKilled   = "killed"
	statusSurvived = "survived"
	statusTimeout  = "timeout"
	statusInvalid  = "invalid"

	workerWaitDelay   = 2 * time.Second
	maxWorkers        = 8
	maxWorkersDivisor = 2
	maxSummaryBytes   = 200
)

type goPackage struct {
	ImportPath   string   `json:"importPath"`
	Dir          string   `json:"dir"`
	GoFiles      []string `json:"goFiles"`
	TestGoFiles  []string `json:"testGoFiles"`
	XTestGoFiles []string `json:"xTestGoFiles"`
	Imports      []string `json:"imports"`
	TestImports  []string `json:"testImports"`
	XTestImports []string `json:"xTestImports"`
}

func listPackages(root string, patterns []string) ([]goPackage, error) {
	args := append([]string{"list", "-json"}, patterns...)
	cmd := exec.CommandContext(context.Background(), "go", args...)
	cmd.Dir = root

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("go list %v: %w: %s", patterns, err, strings.TrimSpace(stderr.String()))
	}

	var packages []goPackage
	decoder := json.NewDecoder(&stdout)
	for {
		var pkg goPackage
		if err := decoder.Decode(&pkg); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("decode go list output: %w", err)
		}
		packages = append(packages, pkg)
	}

	return packages, nil
}

func selectSourceFiles(root string, packages []goPackage) []sourceFile {
	var files []sourceFile

	for _, pkg := range packages {
		if skipPackage(pkg.ImportPath) {
			continue
		}
		for _, name := range pkg.GoFiles {
			rel, err := filepath.Rel(root, filepath.Join(pkg.Dir, name))
			if err != nil {
				continue
			}
			files = append(files, sourceFile{
				Rel:     filepath.ToSlash(rel),
				Package: pkg.ImportPath,
			})
		}
	}

	slices.SortFunc(files, func(a, b sourceFile) int {
		return strings.Compare(a.Rel, b.Rel)
	})

	return files
}

func skipPackage(importPath string) bool {
	for part := range strings.SplitSeq(importPath, "/") {
		switch part {
		case "mocks", "integrationtest", "oas", "sqlc":
			return true
		}
	}

	return false
}

func buildTestTargets(packages []goPackage) map[string][]string {
	byPath := make(map[string]goPackage, len(packages))
	for _, pkg := range packages {
		byPath[pkg.ImportPath] = pkg
	}

	deps := buildDeps(packages, byPath)
	testers := collectTesters(packages, byPath, deps)
	targets := make(map[string][]string, len(packages))
	for _, pkg := range packages {
		if len(pkg.TestGoFiles)+len(pkg.XTestGoFiles) > 0 {
			targets[pkg.ImportPath] = []string{pkg.ImportPath}
			continue
		}
		targets[pkg.ImportPath] = testers[pkg.ImportPath]
	}

	return targets
}

func buildDeps(packages []goPackage, byPath map[string]goPackage) map[string][]string {
	deps := make(map[string][]string, len(packages))
	for _, pkg := range packages {
		for _, imp := range pkg.Imports {
			if _, ok := byPath[imp]; ok {
				deps[pkg.ImportPath] = append(deps[pkg.ImportPath], imp)
			}
		}
	}

	return deps
}

func collectTesters(packages []goPackage, byPath map[string]goPackage, deps map[string][]string) map[string][]string {
	testers := make(map[string][]string)
	for _, pkg := range packages {
		if len(pkg.TestGoFiles)+len(pkg.XTestGoFiles) == 0 {
			continue
		}
		for dep := range reachableForTest(pkg, byPath, deps) {
			testers[dep] = appendUnique(testers[dep], pkg.ImportPath)
		}
	}
	for dep := range testers {
		slices.Sort(testers[dep])
	}

	return testers
}

func reachableForTest(pkg goPackage, byPath map[string]goPackage, deps map[string][]string) map[string]struct{} {
	visited := make(map[string]struct{})
	queue := []string{pkg.ImportPath}
	queue = append(queue, pkg.TestImports...)
	queue = append(queue, pkg.XTestImports...)

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if _, ok := byPath[cur]; !ok {
			continue
		}
		if _, ok := visited[cur]; ok {
			continue
		}
		visited[cur] = struct{}{}
		queue = append(queue, deps[cur]...)
	}

	return visited
}

func appendUnique(values []string, value string) []string {
	if slices.Contains(values, value) {
		return values
	}

	return append(values, value)
}

func findModuleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("getwd: %w", err)
	}

	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("go.mod not found")
		}
		dir = parent
	}
}

func defaultWorkers() int {
	workers := runtime.NumCPU() / maxWorkersDivisor
	if workers < 1 {
		return 1
	}
	if workers > maxWorkers {
		return maxWorkers
	}

	return workers
}

type worker struct {
	dir string
}

func newWorker(root string) (*worker, error) {
	dir, err := os.MkdirTemp("", "klubok-mutation-*")
	if err != nil {
		return nil, fmt.Errorf("create worker dir: %w", err)
	}

	if err := copyTree(root, dir); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}

	return &worker{dir: dir}, nil
}

func (w *worker) close() {
	_ = os.RemoveAll(w.dir)
}

func copyTree(src, dst string) error {
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, walkErr error) error {
		return copyWalkEntry(src, dst, path, d, walkErr)
	})
	if err != nil {
		return fmt.Errorf("copy module tree: %w", err)
	}

	return nil
}

func copyWalkEntry(src, dst, path string, d fs.DirEntry, walkErr error) error {
	if walkErr != nil {
		return walkErr
	}

	rel, err := filepath.Rel(src, path)
	if err != nil {
		return fmt.Errorf("rel %s: %w", path, err)
	}
	if rel == "." {
		return nil
	}

	if d.IsDir() && isIgnoredCopyPath(filepath.ToSlash(rel)) {
		return filepath.SkipDir
	}

	target := filepath.Join(dst, rel)
	if d.IsDir() {
		if err := os.MkdirAll(target, dirPerm); err != nil {
			return fmt.Errorf("mkdir %s: %w", target, err)
		}
		return nil
	}

	return copyFileEntry(path, target, d)
}

func copyFileEntry(src, dst string, d fs.DirEntry) error {
	if d.Type()&os.ModeSymlink != 0 {
		link, err := os.Readlink(src)
		if err != nil {
			return fmt.Errorf("readlink %s: %w", src, err)
		}
		if err := os.Symlink(link, dst); err != nil {
			return fmt.Errorf("symlink %s: %w", dst, err)
		}
		return nil
	}

	content, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("read %s: %w", src, err)
	}
	if err := os.WriteFile(dst, content, filePerm); err != nil { //nolint:gosec // путь внутри временной копии модуля
		return fmt.Errorf("write %s: %w", dst, err)
	}

	return nil
}

func isIgnoredCopyPath(rel string) bool {
	switch rel {
	case ".git", ".mutation", ".run", "bin", "storage", "node_modules":
		return true
	default:
		return false
	}
}

type testJob struct {
	mutant  Mutant
	targets []string
}

type mutantResult struct {
	id     string
	status string
	detail string
}

func (w *worker) run(job testJob, timeout time.Duration) mutantResult {
	result := mutantResult{id: job.mutant.ID}
	if len(job.targets) == 0 {
		result.status = statusSurvived
		result.detail = "no tests"
		return result
	}

	path := filepath.Join(w.dir, filepath.FromSlash(job.mutant.File))
	original, err := os.ReadFile(path)
	if err != nil {
		result.status = statusInvalid
		result.detail = err.Error()
		return result
	}

	mutated := applyMutant(original, job.mutant)
	if err := os.WriteFile(path, mutated, filePerm); err != nil { //nolint:gosec // путь внутри временной копии модуля
		result.status = statusInvalid
		result.detail = err.Error()
		return result
	}

	output, timedOut, err := runGoTest(w.dir, timeout, job.targets)
	if restoreErr := os.WriteFile(path, original, filePerm); restoreErr != nil { //nolint:gosec // путь внутри временной копии модуля
		result.status = statusInvalid
		result.detail = restoreErr.Error()
		return result
	}

	if timedOut {
		result.status = statusTimeout
		result.detail = fmt.Sprintf("timeout after %s", timeout)
		return result
	}
	if err == nil {
		result.status = statusSurvived
		return result
	}
	if isBuildFailure(output) {
		result.status = statusInvalid
		result.detail = summarizeOutput(output)
		return result
	}

	result.status = statusKilled
	result.detail = summarizeOutput(output)

	return result
}

func applyMutant(src []byte, mutant Mutant) []byte {
	out := make([]byte, 0, len(src)-(mutant.End-mutant.Start)+len(mutant.To))
	out = append(out, src[:mutant.Start]...)
	out = append(out, mutant.To...)
	out = append(out, src[mutant.End:]...)

	return out
}

func runGoTest(dir string, timeout time.Duration, targets []string) (string, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	args := append([]string{"test", "-count=1", "-vet=off"}, targets...)
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = workerWaitDelay

	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output

	err := cmd.Run()
	if ctx.Err() != nil {
		return output.String(), true, err
	}

	return output.String(), false, err
}

func isBuildFailure(output string) bool {
	return strings.Contains(output, "[build failed]") || strings.Contains(output, "[setup failed]")
}

func summarizeOutput(output string) string {
	line := strings.TrimSpace(output)
	if idx := strings.LastIndex(line, "\n"); idx >= 0 {
		line = line[idx+1:]
	}
	if len(line) > maxSummaryBytes {
		line = line[:maxSummaryBytes]
	}

	return line
}
