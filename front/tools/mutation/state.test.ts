import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';

import { buildTestGraph, discoverSourceFiles } from './graph';
import { newState, resetStateFiles, syncState, type MutationState, type SourceFile } from './state';

const roots: string[] = [];

function makeRoot(): string {
    const root = mkdtempSync(join(tmpdir(), 'mutation-test-'));
    roots.push(root);

    return root;
}

function write(root: string, rel: string, content: string): void {
    const path = join(root, rel);
    mkdirSync(dirname(path), { recursive: true });
    writeFileSync(path, content);
}

afterEach(() => {
    for (const root of roots.splice(0)) {
        rmSync(root, { recursive: true, force: true });
    }
});

describe('syncState', () => {
    it('regenerates changed files and resets results when tests change', () => {
        const root = makeRoot();
        write(root, 'src/a.ts', 'export const a = (x: number) => x > 0;\n');
        write(root, 'src/b.ts', 'export const b = (x: number) => x + 1;\n');
        const files: SourceFile[] = [{ rel: 'src/a.ts' }, { rel: 'src/b.ts' }];
        const state = newState();

        expect(syncState(state, root, files, 'tests-1')).toBe(2);
        const aID = state.files['src/a.ts']?.mutants[0]?.id;
        const bID = state.files['src/b.ts']?.mutants[0]?.id;
        expect(aID).toBeTruthy();
        expect(bID).toBeTruthy();
        state.files['src/a.ts']!.mutants[0]!.status = 'killed';
        state.files['src/b.ts']!.mutants[0]!.status = 'survived';

        expect(syncState(state, root, files, 'tests-1')).toBe(0);
        expect(state.files['src/a.ts']?.mutants[0]?.status).toBe('killed');

        write(root, 'src/a.ts', 'export const a = (x: number) => x >= 0;\n');
        expect(syncState(state, root, files, 'tests-1')).toBe(1);
        expect(state.files['src/a.ts']?.mutants[0]?.status).toBeUndefined();
        expect(state.files['src/a.ts']?.mutants[0]?.id).not.toBe(aID);
        expect(state.files['src/b.ts']?.mutants[0]?.status).toBe('survived');
        expect(state.files['src/b.ts']?.mutants[0]?.id).toBe(bID);

        expect(syncState(state, root, files, 'tests-2')).toBe(0);
        expect(state.files['src/a.ts']?.mutants[0]?.status).toBeUndefined();
        expect(state.files['src/b.ts']?.mutants[0]?.status).toBeUndefined();
        expect(state.testsHash).toBe('tests-2');

        state.files['src/a.ts']!.mutants[0]!.status = 'killed';
        resetStateFiles(state);
        expect(syncState(state, root, files, 'tests-2')).toBe(2);
        expect(state.files['src/a.ts']?.mutants[0]?.status).toBeUndefined();
    });

    it('prunes deleted files', () => {
        const root = makeRoot();
        write(root, 'src/a.ts', 'export const a = true;\n');
        const state: MutationState = newState();

        syncState(state, root, [{ rel: 'src/a.ts' }], 'tests');
        expect(state.files['src/a.ts']).toBeTruthy();

        rmSync(join(root, 'src/a.ts'));
        expect(syncState(state, root, [], 'tests')).toBe(0);
        expect(state.files['src/a.ts']).toBeUndefined();
    });
});

describe('mutation discovery', () => {
    it('discovers mutable sources and transitive test targets', () => {
        const root = makeRoot();
        write(root, 'src/lib/util.ts', 'export const util = (x: number) => x + 1;\n');
        write(root, 'src/lib/index.ts', "export { util } from './util';\n");
        write(root, 'src/lib/App.svelte', '<script lang="ts">\nimport { util } from "./index";\n</script>\n');
        write(root, 'src/lib/App.svelte.test.ts', 'import App from "./App.svelte";\nvoid App;\n');
        write(root, 'src/lib/helper.test.helpers.ts', 'export const helper = 1;\n');
        write(root, 'src/lib/generated.ts', '/* WAS GENERATED VIA SWAGGER-TYPESCRIPT-API */\nexport const g = true;\n');
        write(root, 'src/lib/missing.ts', 'export const m = (x: number) => x < 0;\n');

        expect(discoverSourceFiles(root, ['src']).map((file) => file.rel)).toEqual([
            'src/lib/App.svelte',
            'src/lib/generated.ts',
            'src/lib/index.ts',
            'src/lib/missing.ts',
            'src/lib/util.ts',
        ]);

        const graph = buildTestGraph(root);
        expect(graph.tests).toEqual(['src/lib/App.svelte.test.ts']);
        expect(graph.targets.get('src/lib/util.ts')).toEqual(['src/lib/App.svelte.test.ts']);
        expect(graph.targets.get('src/lib/index.ts')).toEqual(['src/lib/App.svelte.test.ts']);
        expect(graph.targets.get('src/lib/App.svelte')).toEqual(['src/lib/App.svelte.test.ts']);
        expect(graph.targets.get('src/lib/missing.ts')).toBeUndefined();
    });
});
