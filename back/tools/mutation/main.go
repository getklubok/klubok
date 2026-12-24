package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	stateFileName    = "state.json"
	reportFileName   = "report.json"
	defaultTimeout   = 30 * time.Second
	baselineTimeout  = 5 * time.Minute
	maxShownSurvived = 50
	maxOutputBytes   = 4000
	percentScale     = 100
)

type options struct {
	regenerate bool
	force      bool
	verbose    bool
	workers    int
	timeout    time.Duration
	patterns   []string
}

type mutationReport struct {
	Score    float64  `json:"score"`
	Total    int      `json:"total"`
	Killed   int      `json:"killed"`
	Timeout  int      `json:"timeout"`
	Survived int      `json:"survived"`
	Invalid  int      `json:"invalid"`
	Pending  int      `json:"pending"`
	Mutants  []Mutant `json:"mutants"`
}

func main() {
	regenerate := flag.Bool("regenerate", false, "перегенерировать мутантов для выбранных пакетов")
	force := flag.Bool("force", false, "перезапустить тесты для всех мутантов, сбросив кэш результатов")
	verbose := flag.Bool("verbose", false, "печатать результат каждого мутанта")
	workers := flag.Int("workers", defaultWorkers(), "количество параллельных воркеров")
	mutantTimeout := flag.Duration("timeout", defaultTimeout, "таймаут одного запуска тестов")
	flag.Parse()

	patterns := flag.Args()
	if len(patterns) == 0 {
		patterns = []string{"./internal/..."}
	}

	opts := options{
		regenerate: *regenerate,
		force:      *force,
		verbose:    *verbose,
		workers:    *workers,
		timeout:    *mutantTimeout,
		patterns:   patterns,
	}
	if err := run(opts); err != nil {
		fmt.Fprintf(os.Stderr, "mutation: %v\n", err)
		os.Exit(1)
	}
}

func run(opts options) error {
	if opts.workers < 1 {
		return fmt.Errorf("workers must be positive, got %d", opts.workers)
	}

	root, err := findModuleRoot()
	if err != nil {
		return err
	}

	selectedPackages, err := listPackages(root, opts.patterns)
	if err != nil {
		return err
	}
	allPackages, err := listPackages(root, []string{"./..."})
	if err != nil {
		return err
	}

	sources := selectSourceFiles(root, selectedPackages)
	statePath := filepath.Join(root, ".mutation", stateFileName)
	reportPath := filepath.Join(root, ".mutation", reportFileName)

	st, err := loadState(statePath)
	if err != nil {
		return err
	}

	generated, err := prepareState(st, root, sources, opts)
	if err != nil {
		return err
	}
	if err := saveState(statePath, st); err != nil {
		return err
	}

	targets := buildTestTargets(allPackages)
	jobs, byID := collectJobs(st, sources, targets)

	fmt.Printf("mutation: files=%d mutants=%d regenerated_files=%d pending=%d\n", len(sources), len(byID), generated, len(jobs))

	if len(jobs) > 0 {
		if err := runBaseline(root, jobs); err != nil {
			return err
		}
		if err := executeJobs(root, jobs, opts, byID); err != nil {
			return err
		}
	}

	if err := saveState(statePath, st); err != nil {
		return err
	}

	report := buildReport(st, sources)
	if err := saveReport(reportPath, report); err != nil {
		return err
	}

	printReport(report, reportPath)

	return nil
}

func prepareState(st *mutationState, root string, sources []sourceFile, opts options) (int, error) {
	testsHash, err := computeTestsHash(root)
	if err != nil {
		return 0, err
	}

	if opts.regenerate {
		resetStateFiles(st)
	}

	generated, err := syncState(st, root, sources, testsHash)
	if err != nil {
		return 0, err
	}
	if opts.force {
		clearResults(st, sources)
	}

	return generated, nil
}

func clearResults(st *mutationState, sources []sourceFile) {
	for _, sf := range sources {
		fs := st.Files[sf.Rel]
		if fs == nil {
			continue
		}
		for i := range fs.Mutants {
			fs.Mutants[i].Status = ""
			fs.Mutants[i].Detail = ""
		}
	}
}

func collectJobs(st *mutationState, sources []sourceFile, targets map[string][]string) ([]testJob, map[string]*Mutant) {
	byID := make(map[string]*Mutant)
	var jobs []testJob

	for _, sf := range sources {
		fs := st.Files[sf.Rel]
		if fs == nil {
			continue
		}
		for i := range fs.Mutants {
			mutant := &fs.Mutants[i]
			byID[mutant.ID] = mutant
			if mutant.Status != "" {
				continue
			}
			jobs = append(jobs, testJob{
				mutant:  *mutant,
				targets: targets[sf.Package],
			})
		}
	}

	slices.SortFunc(jobs, func(a, b testJob) int {
		return compareMutant(a.mutant, b.mutant)
	})

	return jobs, byID
}

func compareMutant(a, b Mutant) int {
	if a.File != b.File {
		return strings.Compare(a.File, b.File)
	}
	if a.Start != b.Start {
		return a.Start - b.Start
	}

	return strings.Compare(a.ID, b.ID)
}

func runBaseline(root string, jobs []testJob) error {
	seen := make(map[string]struct{})
	var targets []string

	for _, job := range jobs {
		for _, target := range job.targets {
			if _, ok := seen[target]; ok {
				continue
			}
			seen[target] = struct{}{}
			targets = append(targets, target)
		}
	}
	if len(targets) == 0 {
		return nil
	}
	slices.Sort(targets)

	output, timedOut, err := runGoTest(root, baselineTimeout, targets)
	if timedOut {
		return fmt.Errorf("baseline tests timed out: %s", summarizeOutput(output))
	}
	if err != nil {
		return fmt.Errorf("baseline tests failed: %s", summarizeBaselineOutput(output))
	}

	return nil
}

func summarizeBaselineOutput(output string) string {
	output = strings.TrimSpace(output)
	if len(output) > maxOutputBytes {
		output = output[:maxOutputBytes] + "..."
	}

	return output
}

func executeJobs(root string, jobs []testJob, opts options, byID map[string]*Mutant) error {
	workers := min(opts.workers, len(jobs))

	pool, err := startWorkers(root, workers)
	if err != nil {
		return err
	}
	defer closeWorkers(pool)

	jobsCh := make(chan testJob)
	resultsCh := make(chan mutantResult, workers)

	var wg sync.WaitGroup
	for _, w := range pool {
		wg.Go(func() {
			for job := range jobsCh {
				resultsCh <- w.run(job, opts.timeout)
			}
		})
	}

	go feedJobs(jobsCh, jobs)
	go func() {
		wg.Wait()
		close(resultsCh)
	}()

	done := 0
	counts := make(map[string]int)
	progress := !opts.verbose
	for result := range resultsCh {
		done++
		counts[result.status]++
		mutant := applyResult(result, byID)
		if opts.verbose && mutant != nil {
			fmt.Printf("%-8s %s:%d:%d %s %q -> %q\n", result.status, mutant.File, mutant.Line, mutant.Column, mutant.Operator, mutant.From, mutant.To)
		}
		if progress {
			fmt.Fprintf(
				os.Stderr,
				"\rmutation: progress=%d/%d (%.1f%%) killed=%d timeout=%d survived=%d invalid=%d",
				done,
				len(jobs),
				float64(done)*percentScale/float64(len(jobs)),
				counts[statusKilled],
				counts[statusTimeout],
				counts[statusSurvived],
				counts[statusInvalid],
			)
		}
	}
	if progress {
		fmt.Fprintln(os.Stderr)
	}

	return nil
}

func startWorkers(root string, count int) ([]*worker, error) {
	pool := make([]*worker, 0, count)
	for range count {
		w, err := newWorker(root)
		if err != nil {
			closeWorkers(pool)
			return nil, err
		}
		pool = append(pool, w)
	}

	return pool, nil
}

func closeWorkers(pool []*worker) {
	for _, w := range pool {
		w.close()
	}
}

func feedJobs(jobsCh chan<- testJob, jobs []testJob) {
	for _, job := range jobs {
		jobsCh <- job
	}
	close(jobsCh)
}

func applyResult(result mutantResult, byID map[string]*Mutant) *Mutant {
	mutant, ok := byID[result.id]
	if !ok {
		return nil
	}
	mutant.Status = result.status
	mutant.Detail = result.detail

	return mutant
}

func buildReport(st *mutationState, sources []sourceFile) mutationReport {
	report := mutationReport{}
	for _, sf := range sources {
		report.addFile(st.Files[sf.Rel])
	}

	slices.SortFunc(report.Mutants, compareReportMutant)
	report.Total = len(report.Mutants)
	report.Score = mutationScore(report)

	return report
}

func (r *mutationReport) addFile(fs *fileState) {
	if fs == nil {
		return
	}
	for _, mutant := range fs.Mutants {
		r.Mutants = append(r.Mutants, mutant)
		r.addCount(mutant.Status)
	}
}

func (r *mutationReport) addCount(status string) {
	switch status {
	case statusKilled:
		r.Killed++
	case statusTimeout:
		r.Timeout++
	case statusSurvived:
		r.Survived++
	case statusInvalid:
		r.Invalid++
	default:
		r.Pending++
	}
}

func compareReportMutant(a, b Mutant) int {
	if a.File != b.File {
		return strings.Compare(a.File, b.File)
	}
	if a.Line != b.Line {
		return a.Line - b.Line
	}
	if a.Column != b.Column {
		return a.Column - b.Column
	}
	if a.Operator != b.Operator {
		return strings.Compare(a.Operator, b.Operator)
	}

	return strings.Compare(a.To, b.To)
}

func mutationScore(report mutationReport) float64 {
	valid := report.Killed + report.Timeout + report.Survived
	if valid == 0 {
		return 0
	}
	score := float64(report.Killed+report.Timeout) * percentScale / float64(valid)

	return math.Round(score*percentScale) / percentScale
}

func saveReport(path string, report mutationReport) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("encode report: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return fmt.Errorf("mkdir for %s: %w", path, err)
	}
	if err := os.WriteFile(path, append(data, '\n'), filePerm); err != nil {
		return fmt.Errorf("write report %s: %w", path, err)
	}

	return nil
}

func printReport(report mutationReport, path string) {
	fmt.Printf(
		"mutation score: %.2f%% (killed=%d, timeout=%d, survived=%d, invalid=%d, pending=%d)\n",
		report.Score,
		report.Killed,
		report.Timeout,
		report.Survived,
		report.Invalid,
		report.Pending,
	)

	shown := 0
	for _, mutant := range report.Mutants {
		if mutant.Status != statusSurvived {
			continue
		}
		if shown >= maxShownSurvived {
			fmt.Printf("... and %d more survived, see %s\n", report.Survived-shown, path)
			break
		}
		fmt.Printf("SURVIVED %s:%d:%d %s %q -> %q\n", mutant.File, mutant.Line, mutant.Column, mutant.Operator, mutant.From, mutant.To)
		shown++
	}
	fmt.Printf("report: %s\n", path)
}
