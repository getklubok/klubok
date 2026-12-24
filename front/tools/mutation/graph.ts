import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, posix } from 'node:path';

import { extractScriptBlocks } from './generate';
import type { SourceFile } from './state';
import * as ts from 'typescript';

const SOURCE_EXTENSIONS = ['.ts', '.svelte', '.js'];

export function discoverSourceFiles(root: string, patterns: string[]): SourceFile[] {
    const srcRoot = join(root, 'src');
    const rels: string[] = [];
    if (!statSync(srcRoot).isDirectory()) {
        return [];
    }
    walkSourceDir(srcRoot, 'src', rels);

    const filters = patterns.map((pattern) => pattern.replace(/^\.\//u, '').replace(/\/+$/u, ''));
    const sources = rels
        .filter((rel) => filters.some((filter) => rel === filter || rel.startsWith(`${filter}/`)))
        .sort()
        .map((rel) => ({ rel }));

    return sources;
}

function walkSourceDir(dir: string, relDir: string, rels: string[]): void {
    for (const name of readdirSync(dir).sort()) {
        const path = join(dir, name);
        const rel = `${relDir}/${name}`;
        if (statSync(path).isDirectory()) {
            walkSourceDir(path, rel, rels);
            continue;
        }
        if (isMutableSource(name)) {
            rels.push(rel);
        }
    }
}

function isMutableSource(name: string): boolean {
    if (name.endsWith('.d.ts') || name.includes('.test.')) {
        return false;
    }

    return SOURCE_EXTENSIONS.some((ext) => name.endsWith(ext));
}

export interface TestGraph {
    tests: string[];
    targets: Map<string, string[]>;
}

export function buildTestGraph(root: string): TestGraph {
    const modules = new Set<string>();
    const contents = new Map<string, string>();
    collectModules(join(root, 'src'), 'src', modules, contents);

    const deps = new Map<string, string[]>();
    for (const [rel, content] of contents) {
        const resolved: string[] = [];
        for (const spec of extractImports(rel, content)) {
            const target = resolveImport(rel, spec, modules);
            if (target) {
                resolved.push(target);
            }
        }
        deps.set(rel, resolved);
    }

    const tests = [...modules].filter((rel) => rel.endsWith('.test.ts')).sort();
    const targets = new Map<string, string[]>();
    for (const test of tests) {
        for (const dep of reachableModules(test, deps)) {
            const list = targets.get(dep) ?? [];
            list.push(test);
            targets.set(dep, list);
        }
    }
    for (const list of targets.values()) {
        list.sort();
    }

    return { tests, targets };
}

function collectModules(dir: string, relDir: string, modules: Set<string>, contents: Map<string, string>): void {
    for (const name of readdirSync(dir).sort()) {
        const path = join(dir, name);
        const rel = `${relDir}/${name}`;
        if (statSync(path).isDirectory()) {
            collectModules(path, rel, modules, contents);
            continue;
        }
        if (SOURCE_EXTENSIONS.some((ext) => name.endsWith(ext)) && !name.endsWith('.d.ts')) {
            modules.add(rel);
            contents.set(rel, readFileSync(path, 'utf8'));
        }
    }
}

export function extractImports(rel: string, content: string): string[] {
    if (rel.endsWith('.svelte')) {
        const specs: string[] = [];
        const pattern = /(?:from\s*|import\s*|import\(\s*)['"]([^'"]+)['"]/gu;
        for (const block of extractScriptBlocks(rel, content)) {
            let match = pattern.exec(block.text);
            while (match !== null) {
                specs.push(match[1] ?? '');
                match = pattern.exec(block.text);
            }
        }

        return specs;
    }

    const sourceFile = ts.createSourceFile(rel, content, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS);
    const specs: string[] = [];
    visitImports(sourceFile, specs);

    return specs;
}

function visitImports(node: ts.Node, specs: string[]): void {
    if (ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) {
        const spec = node.moduleSpecifier;
        if (spec && ts.isStringLiteral(spec)) {
            specs.push(spec.text);
        }
    }
    if (ts.isCallExpression(node) && node.expression.kind === ts.SyntaxKind.ImportKeyword) {
        const arg = node.arguments[0];
        if (arg && ts.isStringLiteral(arg)) {
            specs.push(arg.text);
        }
    }
    ts.forEachChild(node, (child) => visitImports(child, specs));
}

function resolveImport(fromRel: string, spec: string, modules: Set<string>): string | null {
    if (!spec.startsWith('.')) {
        return null;
    }
    const clean = spec.split(/[?#]/u)[0] ?? spec;
    const base = posix.normalize(posix.join(posix.dirname(fromRel), clean));
    const candidates = [base];
    if (base.endsWith('.js')) {
        candidates.push(`${base.slice(0, -3)}.ts`);
    }
    candidates.push(`${base}.ts`, `${base}.svelte`, `${base}/index.ts`);

    for (const candidate of candidates) {
        if (modules.has(candidate)) {
            return candidate;
        }
    }

    return null;
}

function reachableModules(start: string, deps: Map<string, string[]>): Set<string> {
    const visited = new Set<string>();
    const queue = [start];
    for (let index = 0; index < queue.length; index++) {
        const cur = queue[index];
        if (visited.has(cur)) {
            continue;
        }
        visited.add(cur);
        for (const dep of deps.get(cur) ?? []) {
            queue.push(dep);
        }
    }

    return visited;
}
