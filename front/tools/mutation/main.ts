import { mkdirSync, writeFileSync } from 'node:fs';
import { availableParallelism } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

import type { Mutant } from './generate';
import { buildTestGraph, discoverSourceFiles } from './graph';
import {
    baselineTimeoutMs,
    createWorker,
    runVitest,
    statusInvalid,
    statusKilled,
    statusSurvived,
    statusTimeout,
    summarizeOutput,
    type MutantResult,
    type TestJob,
    type Worker,
} from './run';
import {
    clearResults,
    computeTestsHash,
    loadState,
    resetStateFiles,
    saveState,
    syncState,
    type MutationState,
    type SourceFile,
} from './state';

const STATE_FILE = 'state.json';
const REPORT_FILE = 'report.json';
const MAX_SHOWN_SURVIVED = 50;
const BASELINE_TIMEOUT = baselineTimeoutMs;

interface Options {
    regenerate: boolean;
    force: boolean;
    verbose: boolean;
    workers: number;
    timeoutMs: number;
    patterns: string[];
}

interface MutationReport {
    score: number;
    total: number;
    killed: number;
    timeout: number;
    survived: number;
    invalid: number;
    pending: number;
    mutants: Mutant[];
}

async function main(): Promise<void> {
    const options = parseArgs(process.argv.slice(2));
    try {
        await run(options);
    } catch (error) {
        const message = error instanceof Error ? error.message : String(error);
        process.stderr.write(`mutation: ${message}\n`);
        process.exit(1);
    }
}

function parseArgs(argv: string[]): Options {
    const options: Options = {
        regenerate: false,
        force: false,
        verbose: false,
        workers: defaultWorkers(),
        timeoutMs: 30_000,
        patterns: [],
    };
    for (let i = 0; i < argv.length; i++) {
        const arg = argv[i];
        if (arg === '--regenerate') {
            options.regenerate = true;
        } else if (arg === '--force') {
            options.force = true;
        } else if (arg === '--verbose') {
            options.verbose = true;
        } else if (arg === '--workers') {
            i++;
            options.workers = Number(argv[i]);
        } else if (arg === '--timeout') {
            i++;
            options.timeoutMs = parseTimeout(argv[i] ?? '');
        } else if (arg?.startsWith('-')) {
            throw new Error(`unknown flag ${arg}`);
        } else if (arg) {
            options.patterns.push(arg);
        }
    }
    if (options.patterns.length === 0) {
        options.patterns = ['src'];
    }
    if (!Number.isInteger(options.workers) || options.workers < 1) {
        throw new Error(`workers must be positive, got ${options.workers}`);
    }

    return options;
}

function parseTimeout(value: string): number {
    if (value.endsWith('ms')) {
        return Number(value.slice(0, -2));
    }
    if (value.endsWith('s')) {
        return Number(value.slice(0, -1)) * 1000;
    }

    return Number(value) * 1000;
}

function defaultWorkers(): number {
    return Math.max(1, Math.min(8, Math.floor(availableParallelism() / 2)));
}

async function run(options: Options): Promise<void> {
    const root = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
    const sources = discoverSourceFiles(root, options.patterns);
    const statePath = join(root, '.mutation', STATE_FILE);
    const reportPath = join(root, '.mutation', REPORT_FILE);
    const state = loadState(statePath);

    if (options.regenerate) {
        resetStateFiles(state);
    }
    const generated = syncState(state, root, sources, computeTestsHash(root));
    if (options.force) {
        clearResults(state, sources);
    }
    saveState(statePath, state);

    const graph = buildTestGraph(root);
    const { jobs, byID } = collectJobs(state, sources, graph.targets);
    writeLine(
        `mutation: files=${sources.length} mutants=${byID.size} regenerated_files=${generated} pending=${jobs.length}`,
    );

    if (jobs.length > 0) {
        await runBaseline(root, jobs);
        await executeJobs(root, jobs, options, byID);
    }

    saveState(statePath, state);
    const report = buildReport(state, sources);
    saveReport(reportPath, report);
    printReport(report, reportPath);
}

function collectJobs(
    state: MutationState,
    sources: SourceFile[],
    targets: Map<string, string[]>,
): { jobs: TestJob[]; byID: Map<string, Mutant> } {
    const byID = new Map<string, Mutant>();
    const jobs: TestJob[] = [];
    for (const source of sources) {
        const fileState = state.files[source.rel];
        if (!fileState) {
            continue;
        }
        for (const mutant of fileState.mutants) {
            byID.set(mutant.id, mutant);
            if (mutant.status) {
                continue;
            }
            jobs.push({ mutant, targets: targets.get(source.rel) ?? [] });
        }
    }
    jobs.sort((a, b) => compareMutant(a.mutant, b.mutant));

    return { jobs, byID };
}

function compareMutant(a: Mutant, b: Mutant): number {
    if (a.file !== b.file) {
        return a.file.localeCompare(b.file);
    }
    if (a.start !== b.start) {
        return a.start - b.start;
    }

    return a.id.localeCompare(b.id);
}

async function runBaseline(root: string, jobs: TestJob[]): Promise<void> {
    const targets = new Set<string>();
    for (const job of jobs) {
        for (const target of job.targets) {
            targets.add(target);
        }
    }
    if (targets.size === 0) {
        return;
    }
    const sorted = [...targets].sort();
    const result = await runVitest(root, sorted, BASELINE_TIMEOUT, false);
    if (result.timedOut) {
        throw new Error(`baseline tests timed out: ${summarizeOutput(result.output)}`);
    }
    if (result.code !== 0) {
        throw new Error(`baseline tests failed: ${summarizeOutput(result.output)}`);
    }
}

async function executeJobs(root: string, jobs: TestJob[], options: Options, byID: Map<string, Mutant>): Promise<void> {
    const workers = startWorkers(root, Math.min(options.workers, jobs.length));
    try {
        await runJobsLoop(workers, jobs, options, byID);
    } finally {
        closeWorkers(workers);
    }
}

async function runJobsLoop(
    workers: Worker[],
    jobs: TestJob[],
    options: Options,
    byID: Map<string, Mutant>,
): Promise<void> {
    let next = 0;
    let done = 0;
    const counts = new Map<string, number>();
    const progress = !options.verbose;
    const loops = workers.map(async (worker) => {
        for (;;) {
            const index = next++;
            if (index >= jobs.length) {
                return;
            }
            const result = await worker.run(jobs[index], options.timeoutMs);
            applyResult(result, byID);
            done++;
            counts.set(result.status, (counts.get(result.status) ?? 0) + 1);
            const mutant = byID.get(result.id);
            if (options.verbose && mutant) {
                writeLine(
                    `${result.status.padEnd(8)} ${mutant.file}:${mutant.line}:${mutant.column} ${mutant.operator} ${JSON.stringify(mutant.from)} -> ${JSON.stringify(mutant.to)}`,
                );
            }
            if (progress) {
                process.stderr.write(
                    `\rmutation: progress=${done}/${jobs.length} (${((done * 100) / jobs.length).toFixed(1)}%) killed=${counts.get(statusKilled) ?? 0} timeout=${counts.get(statusTimeout) ?? 0} survived=${counts.get(statusSurvived) ?? 0} invalid=${counts.get(statusInvalid) ?? 0}`,
                );
            }
        }
    });

    try {
        await Promise.all(loops);
    } finally {
        if (progress) {
            process.stderr.write('\n');
        }
    }
}

function startWorkers(root: string, count: number): Worker[] {
    const workers: Worker[] = [];
    try {
        for (let i = 0; i < count; i++) {
            workers.push(createWorker(root));
        }
    } catch (error) {
        closeWorkers(workers);
        throw error;
    }

    return workers;
}

function closeWorkers(workers: Worker[]): void {
    for (const worker of workers) {
        worker.close();
    }
}

function applyResult(result: MutantResult, byID: Map<string, Mutant>): void {
    const mutant = byID.get(result.id);
    if (!mutant) {
        return;
    }
    mutant.status = result.status;
    if (result.detail) {
        mutant.detail = result.detail;
    }
}

function buildReport(state: MutationState, sources: SourceFile[]): MutationReport {
    const report: MutationReport = {
        score: 0,
        total: 0,
        killed: 0,
        timeout: 0,
        survived: 0,
        invalid: 0,
        pending: 0,
        mutants: [],
    };
    for (const source of sources) {
        const fileState = state.files[source.rel];
        if (!fileState) {
            continue;
        }
        for (const mutant of fileState.mutants) {
            report.mutants.push(mutant);
            addCount(report, mutant.status);
        }
    }
    report.mutants.sort(compareReportMutant);
    report.total = report.mutants.length;
    report.score = mutationScore(report);

    return report;
}

function addCount(report: MutationReport, status: string | undefined): void {
    if (status === statusKilled) {
        report.killed++;
    } else if (status === statusTimeout) {
        report.timeout++;
    } else if (status === statusSurvived) {
        report.survived++;
    } else if (status === statusInvalid) {
        report.invalid++;
    } else {
        report.pending++;
    }
}

function compareReportMutant(a: Mutant, b: Mutant): number {
    if (a.file !== b.file) {
        return a.file.localeCompare(b.file);
    }
    if (a.line !== b.line) {
        return a.line - b.line;
    }
    if (a.column !== b.column) {
        return a.column - b.column;
    }
    if (a.operator !== b.operator) {
        return a.operator.localeCompare(b.operator);
    }

    return a.to.localeCompare(b.to);
}

function mutationScore(report: MutationReport): number {
    const valid = report.killed + report.timeout + report.survived;
    if (valid === 0) {
        return 0;
    }

    return Math.round(((report.killed + report.timeout) * 10000) / valid) / 100;
}

function saveReport(path: string, report: MutationReport): void {
    mkdirSync(dirname(path), { recursive: true, mode: 0o700 });
    writeFileSync(path, `${JSON.stringify(report, null, 2)}\n`, { encoding: 'utf8', mode: 0o600 });
}

function printReport(report: MutationReport, path: string): void {
    writeLine(
        `mutation score: ${report.score.toFixed(2)}% (killed=${report.killed}, timeout=${report.timeout}, survived=${report.survived}, invalid=${report.invalid}, pending=${report.pending})`,
    );
    let shown = 0;
    for (const mutant of report.mutants) {
        if (mutant.status !== statusSurvived) {
            continue;
        }
        if (shown >= MAX_SHOWN_SURVIVED) {
            writeLine(`... and ${report.survived - shown} more survived, see ${path}`);
            break;
        }
        writeLine(
            `SURVIVED ${mutant.file}:${mutant.line}:${mutant.column} ${mutant.operator} ${JSON.stringify(mutant.from)} -> ${JSON.stringify(mutant.to)}`,
        );
        shown++;
    }
    writeLine(`report: ${path}`);
}

function writeLine(line: string): void {
    process.stdout.write(`${line}\n`);
}

void main();
