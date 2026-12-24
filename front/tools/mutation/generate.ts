import { createHash } from 'node:crypto';
import * as ts from 'typescript';

export interface Mutant {
    id: string;
    file: string;
    line: number;
    column: number;
    start: number;
    end: number;
    operator: string;
    from: string;
    to: string;
    status?: string;
    detail?: string;
}

interface MutationEdit {
    start: number;
    from: string;
    to: string;
    operator: string;
}

export interface ScriptBlock {
    text: string;
    offset: number;
}

const BINARY_MUTATIONS: Record<string, string> = {
    '&&': '||',
    '||': '&&',
    '===': '!==',
    '!==': '===',
    '==': '!=',
    '!=': '==',
    '<': '<=',
    '<=': '<',
    '>': '>=',
    '>=': '>',
    '+': '-',
    '-': '+',
    '*': '/',
    '/': '*',
};

const ASSIGN_MUTATIONS: Record<string, string> = {
    '+=': '-=',
    '-=': '+=',
    '*=': '/=',
    '/=': '*=',
};

const INC_DEC_MUTATIONS: Record<string, string> = {
    '++': '--',
    '--': '++',
};

export function generateMutants(relPath: string, src: string): Mutant[] {
    if (isGeneratedSource(src)) {
        return [];
    }

    const edits: MutationEdit[] = [];
    for (const block of extractScriptBlocks(relPath, src)) {
        collectBlockEdits(relPath, block, edits);
    }

    return buildMutants(relPath, src, edits);
}

export function isGeneratedSource(src: string): boolean {
    return src.includes('WAS GENERATED VIA SWAGGER-TYPESCRIPT-API') || /@generated\b/u.test(src);
}

export function extractScriptBlocks(relPath: string, src: string): ScriptBlock[] {
    if (!relPath.endsWith('.svelte')) {
        return [{ text: src, offset: 0 }];
    }

    const blocks: ScriptBlock[] = [];
    const scriptPattern = /<script\b[^>]*>([\s\S]*?)<\/script>/gu;
    let match = scriptPattern.exec(src);
    while (match !== null) {
        const openEnd = src.indexOf('>', match.index);
        blocks.push({ text: match[1] ?? '', offset: openEnd + 1 });
        match = scriptPattern.exec(src);
    }

    return blocks;
}

function collectBlockEdits(relPath: string, block: ScriptBlock, edits: MutationEdit[]): void {
    const kind = relPath.endsWith('.ts') || relPath.endsWith('.svelte') ? ts.ScriptKind.TS : ts.ScriptKind.TSX;
    const sourceFile = ts.createSourceFile(relPath, block.text, ts.ScriptTarget.Latest, true, kind);
    visitNode(sourceFile, sourceFile, block.offset, edits);
}

function visitNode(node: ts.Node, sourceFile: ts.SourceFile, offset: number, edits: MutationEdit[]): void {
    if (ts.isTypeAliasDeclaration(node) || ts.isInterfaceDeclaration(node)) {
        return;
    }
    if (ts.isBinaryExpression(node)) {
        addBinaryEdit(node, sourceFile, offset, edits);
    }
    if (ts.isPrefixUnaryExpression(node)) {
        addPrefixUnaryEdit(node, sourceFile, offset, edits);
    }
    if (ts.isPostfixUnaryExpression(node)) {
        addPostfixUnaryEdit(node, sourceFile, offset, edits);
    }
    if (node.kind === ts.SyntaxKind.TrueKeyword || node.kind === ts.SyntaxKind.FalseKeyword) {
        addBoolEdit(node, sourceFile, offset, edits);
    }
    ts.forEachChild(node, (child) => visitNode(child, sourceFile, offset, edits));
}

function addBinaryEdit(
    node: ts.BinaryExpression,
    sourceFile: ts.SourceFile,
    offset: number,
    edits: MutationEdit[],
): void {
    const from = node.operatorToken.getText(sourceFile);
    const isAssign = Object.hasOwn(ASSIGN_MUTATIONS, from);
    const to = (isAssign ? ASSIGN_MUTATIONS[from] : BINARY_MUTATIONS[from]) ?? '';
    if (!to) {
        return;
    }
    const operator = isAssign ? 'assign_op' : 'binary_op';
    edits.push({ start: offset + node.operatorToken.getStart(sourceFile), from, to, operator });
}

function addPrefixUnaryEdit(
    node: ts.PrefixUnaryExpression,
    sourceFile: ts.SourceFile,
    offset: number,
    edits: MutationEdit[],
): void {
    if (node.operator === ts.SyntaxKind.ExclamationToken) {
        edits.push({ start: offset + node.getStart(sourceFile), from: '!', to: '', operator: 'unary_op' });
        return;
    }
    if (node.operator === ts.SyntaxKind.MinusToken) {
        edits.push({ start: offset + node.getStart(sourceFile), from: '-', to: '', operator: 'unary_op' });
        return;
    }
    if (node.operator === ts.SyntaxKind.PlusPlusToken || node.operator === ts.SyntaxKind.MinusMinusToken) {
        const from = node.operator === ts.SyntaxKind.PlusPlusToken ? '++' : '--';
        edits.push({
            start: offset + node.getStart(sourceFile),
            from,
            to: INC_DEC_MUTATIONS[from],
            operator: 'inc_dec',
        });
    }
}

function addPostfixUnaryEdit(
    node: ts.PostfixUnaryExpression,
    sourceFile: ts.SourceFile,
    offset: number,
    edits: MutationEdit[],
): void {
    if (node.operator !== ts.SyntaxKind.PlusPlusToken && node.operator !== ts.SyntaxKind.MinusMinusToken) {
        return;
    }
    const from = node.operator === ts.SyntaxKind.PlusPlusToken ? '++' : '--';
    const to = INC_DEC_MUTATIONS[from];
    edits.push({ start: offset + node.getEnd() - from.length, from, to, operator: 'inc_dec' });
}

function addBoolEdit(node: ts.Node, sourceFile: ts.SourceFile, offset: number, edits: MutationEdit[]): void {
    const from = node.kind === ts.SyntaxKind.TrueKeyword ? 'true' : 'false';
    const to = from === 'true' ? 'false' : 'true';
    edits.push({ start: offset + node.getStart(sourceFile), from, to, operator: 'bool_literal' });
}

function buildMutants(relPath: string, src: string, edits: MutationEdit[]): Mutant[] {
    const seen = new Set<string>();
    const mutants: Mutant[] = [];
    const lineStarts = computeLineStarts(src);

    for (const edit of edits) {
        const end = edit.start + edit.from.length;
        if (edit.start < 0 || end > src.length || src.slice(edit.start, end) !== edit.from) {
            throw new Error(`unexpected token ${JSON.stringify(edit.from)} at ${relPath}:${edit.start}`);
        }
        const key = `${edit.start}:${end}:${edit.to}`;
        if (seen.has(key)) {
            continue;
        }
        seen.add(key);

        const position = lineColumn(lineStarts, edit.start);
        mutants.push({
            id: mutantId(relPath, edit),
            file: relPath,
            line: position.line,
            column: position.column,
            start: edit.start,
            end,
            operator: edit.operator,
            from: edit.from,
            to: edit.to,
        });
    }

    mutants.sort((a, b) => a.start - b.start || a.id.localeCompare(b.id));

    return mutants;
}

function mutantId(relPath: string, edit: MutationEdit): string {
    const end = edit.start + edit.from.length;

    return createHash('sha256')
        .update(`${relPath}|${edit.start}|${end}|${edit.from}|${edit.to}`)
        .digest('hex')
        .slice(0, 16);
}

function computeLineStarts(src: string): number[] {
    const starts = [0];
    for (let i = 0; i < src.length; i++) {
        if (src.charCodeAt(i) === 10) {
            starts.push(i + 1);
        }
    }

    return starts;
}

function lineColumn(lineStarts: number[], offset: number): { line: number; column: number } {
    let low = 0;
    let high = lineStarts.length - 1;
    while (low < high) {
        const mid = Math.ceil((low + high) / 2);
        if (lineStarts[mid] <= offset) {
            low = mid;
        } else {
            high = mid - 1;
        }
    }

    return { line: low + 1, column: offset - lineStarts[low] + 1 };
}

export function applyMutant(src: string, mutant: Mutant): string {
    return src.slice(0, mutant.start) + mutant.to + src.slice(mutant.end);
}
