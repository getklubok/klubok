import { createHash } from 'node:crypto';
import { existsSync, mkdirSync, readFileSync, readdirSync, renameSync, statSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';

import { generateMutants, type Mutant } from './generate';

export const stateVersion = 1;

const IGNORED_DIRS = new Set(['.git', '.mutation', '.run', 'node_modules', 'dist', 'e2e', 'tools']);

export interface FileState {
    hash: string;
    mutants: Mutant[];
}

export interface MutationState {
    version: number;
    testsHash: string;
    files: Record<string, FileState>;
}

export interface SourceFile {
    rel: string;
}

export function newState(): MutationState {
    return { version: stateVersion, testsHash: '', files: {} };
}

export function loadState(path: string): MutationState {
    if (!existsSync(path)) {
        return newState();
    }

    const parsed = JSON.parse(readFileSync(path, 'utf8')) as MutationState;
    if (parsed.version !== stateVersion || !parsed.files) {
        return newState();
    }

    return parsed;
}

export function saveState(path: string, state: MutationState): void {
    writeFileAtomic(path, `${JSON.stringify(state, null, 2)}\n`);
}

function writeFileAtomic(path: string, data: string): void {
    mkdirSync(dirname(path), { recursive: true, mode: 0o700 });
    const tmp = `${path}.tmp`;
    writeFileSync(tmp, data, { encoding: 'utf8', mode: 0o600 });
    renameSync(tmp, path);
}

export function resetStateFiles(state: MutationState): void {
    state.files = {};
}

export function syncState(state: MutationState, root: string, sources: SourceFile[], testsHash: string): number {
    pruneMissingFiles(state, root);

    let generated = 0;
    for (const source of sources) {
        if (syncFile(state, root, source)) {
            generated++;
        }
    }

    resetResultsIfTestsChanged(state, testsHash);

    return generated;
}

function pruneMissingFiles(state: MutationState, root: string): void {
    for (const rel of Object.keys(state.files)) {
        if (!existsSync(join(root, rel))) {
            delete state.files[rel];
        }
    }
}

function syncFile(state: MutationState, root: string, source: SourceFile): boolean {
    const content = readFileSync(join(root, source.rel), 'utf8');
    const contentHash = hashBytes(content);
    const old = state.files[source.rel];
    if (old && old.hash === contentHash) {
        return false;
    }

    state.files[source.rel] = {
        hash: contentHash,
        mutants: generateMutants(source.rel, content),
    };

    return true;
}

function resetResultsIfTestsChanged(state: MutationState, testsHash: string): void {
    if (state.testsHash === testsHash) {
        return;
    }
    state.testsHash = testsHash;
    for (const fileState of Object.values(state.files)) {
        for (const mutant of fileState.mutants) {
            delete mutant.status;
            delete mutant.detail;
        }
    }
}

export function clearResults(state: MutationState, sources: SourceFile[]): void {
    for (const source of sources) {
        const fileState = state.files[source.rel];
        if (!fileState) {
            continue;
        }
        for (const mutant of fileState.mutants) {
            delete mutant.status;
            delete mutant.detail;
        }
    }
}

export function hashBytes(data: string): string {
    return createHash('sha256').update(data).digest('hex');
}

export function computeTestsHash(root: string): string {
    const hasher = createHash('sha256');
    walkTestFiles(root, root, hasher);

    return hasher.digest('hex');
}

function walkTestFiles(root: string, dir: string, hasher: ReturnType<typeof createHash>): void {
    const entries = readdirSync(dir).sort();
    for (const name of entries) {
        const path = join(dir, name);
        const stat = statSync(path);
        const rel = path.slice(root.length + 1).replace(/\\/gu, '/');
        if (stat.isDirectory()) {
            if (!IGNORED_DIRS.has(name)) {
                walkTestFiles(root, path, hasher);
            }
            continue;
        }
        if (isTestRelated(rel)) {
            hasher.update(rel);
            hasher.update('\0');
            hasher.update(readFileSync(path));
            hasher.update('\0');
        }
    }
}

function isTestRelated(rel: string): boolean {
    const name = rel.slice(rel.lastIndexOf('/') + 1);
    if (name.includes('.test.')) {
        return true;
    }
    if (['vitest.config.ts', 'vitest.setup.ts', 'vitest-setup-client.ts'].includes(rel)) {
        return true;
    }

    return /^src\/.*\/Test[A-Za-z0-9_]+\.svelte$/u.test(rel);
}
