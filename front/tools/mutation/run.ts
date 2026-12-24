import { spawn } from 'node:child_process';
import {
    copyFileSync,
    mkdirSync,
    lstatSync,
    mkdtempSync,
    readFileSync,
    readdirSync,
    readlinkSync,
    rmSync,
    symlinkSync,
    writeFileSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import { applyMutant, type Mutant } from './generate';

export const statusKilled = 'killed';
export const statusSurvived = 'survived';
export const statusTimeout = 'timeout';
export const statusInvalid = 'invalid';
export const baselineTimeoutMs = 5 * 60 * 1000;

const IGNORED_COPY = new Set(['.git', '.mutation', '.run', 'node_modules', 'dist', 'e2e', 'coverage']);
const MAX_OUTPUT_BYTES = 64 * 1024;
const MAX_SUMMARY_BYTES = 200;

export interface TestJob {
    mutant: Mutant;
    targets: string[];
}

export interface MutantResult {
    id: string;
    status: string;
    detail: string;
}

interface ProcessResult {
    output: string;
    timedOut: boolean;
    code: number | null;
    error: string | null;
}

export function createWorker(root: string): Worker {
    const dir = mkdtempSync(join(tmpdir(), 'klubok-mutation-'));
    try {
        copyFrontTree(root, dir);
        linkNodeModules(root, dir);
    } catch (error) {
        rmSync(dir, { recursive: true, force: true });
        throw error;
    }

    return new Worker(dir);
}

export class Worker {
    constructor(readonly dir: string) {}

    close(): void {
        rmSync(this.dir, { recursive: true, force: true });
    }

    async run(job: TestJob, timeoutMs: number): Promise<MutantResult> {
        if (job.targets.length === 0) {
            return { id: job.mutant.id, status: statusSurvived, detail: 'no tests' };
        }

        const path = join(this.dir, job.mutant.file);
        const original = readFileSync(path, 'utf8');
        let result: ProcessResult;
        try {
            writeFileSync(path, applyMutant(original, job.mutant), 'utf8');
            result = await runVitest(this.dir, job.targets, timeoutMs, true);
        } finally {
            writeFileSync(path, original, 'utf8');
        }

        return evaluateResult(job.mutant.id, result, timeoutMs);
    }
}

function evaluateResult(id: string, result: ProcessResult, timeoutMs: number): MutantResult {
    if (result.timedOut) {
        return { id, status: statusTimeout, detail: `timeout after ${timeoutMs}ms` };
    }
    if (result.error) {
        return { id, status: statusInvalid, detail: result.error };
    }
    if (result.code === 0) {
        return { id, status: statusSurvived, detail: '' };
    }
    if (isTransformFailure(result.output)) {
        return { id, status: statusInvalid, detail: summarizeOutput(result.output) };
    }

    return { id, status: statusKilled, detail: summarizeOutput(result.output) };
}

function isTransformFailure(output: string): boolean {
    return /Transform failed|Failed to parse source|Parse failure/u.test(output);
}

function summarizeOutput(output: string): string {
    const lines = output.trim().split('\n');
    const line = (lines[lines.length - 1] ?? '').trim();

    return line.length > MAX_SUMMARY_BYTES ? line.slice(0, MAX_SUMMARY_BYTES) : line;
}

function copyFrontTree(src: string, dst: string): void {
    for (const entry of readdirSync(src, { withFileTypes: true })) {
        if (IGNORED_COPY.has(entry.name)) {
            continue;
        }
        copyEntry(join(src, entry.name), join(dst, entry.name));
    }
}

function copyEntry(src: string, dst: string): void {
    const stat = lstatSync(src);
    if (stat.isDirectory()) {
        mkdirSync(dst, { recursive: true });
        for (const name of readdirSync(src)) {
            copyEntry(join(src, name), join(dst, name));
        }
        return;
    }
    if (stat.isSymbolicLink()) {
        symlinkSync(readlinkSync(src), dst);
        return;
    }
    copyFileSync(src, dst);
}

function linkNodeModules(root: string, dst: string): void {
    const source = join(root, 'node_modules');
    const target = join(dst, 'node_modules');
    mkdirSync(target, { recursive: true });
    for (const name of readdirSync(source)) {
        if (name === '.vite' || name === '.cache') {
            continue;
        }
        symlinkSync(join(source, name), join(target, name));
    }
}

export function runVitest(dir: string, targets: string[], timeoutMs: number, bail: boolean): Promise<ProcessResult> {
    const args = ['node_modules/vitest/vitest.mjs', 'run', '--reporter=dot', '--maxWorkers=1'];
    if (bail) {
        args.push('--bail=1');
    }
    args.push(...targets);

    return runProcess(process.execPath, args, dir, timeoutMs);
}

function runProcess(cmd: string, args: string[], cwd: string, timeoutMs: number): Promise<ProcessResult> {
    return new Promise((resolve) => {
        let output = '';
        let timedOut = false;
        let settled = false;
        const child = spawn(cmd, args, {
            cwd,
            detached: true,
            stdio: ['ignore', 'pipe', 'pipe'],
            env: { ...process.env, CI: '1', NO_COLOR: '1', FORCE_COLOR: '0' },
        });
        const timer = setTimeout(() => {
            timedOut = true;
            if (child.pid) {
                try {
                    process.kill(-child.pid, 'SIGKILL');
                } catch {
                    /* process may have exited */
                }
            }
        }, timeoutMs);
        const append = (chunk: Buffer): void => {
            if (output.length < MAX_OUTPUT_BYTES) {
                output += chunk.toString('utf8');
            }
        };
        const finish = (code: number | null, error: string | null): void => {
            if (settled) {
                return;
            }
            settled = true;
            clearTimeout(timer);
            resolve({ output, timedOut, code, error });
        };
        child.stdout.on('data', append);
        child.stderr.on('data', append);
        child.on('error', (error) => finish(null, error.message));
        child.on('close', (code) => finish(code, null));
    });
}

export { summarizeOutput };
