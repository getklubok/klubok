import { describe, expect, it } from 'vitest';

import { applyMutant, generateMutants } from './generate';

describe('generateMutants', () => {
    it.each<{ name: string; src: string; want: string[] }>([
        {
            name: 'logical and comparisons',
            src: 'export function f(a: number, b: number) {\n    return (a === b && a !== b) || a < b;\n}\n',
            want: ['===->!==', '&&->||', '!==->===', '||->&&', '<-><='],
        },
        {
            name: 'boundaries and loose equality',
            src: 'export function f(a: number, b: number) {\n    return a <= b || (a > b && a >= b) || a == b || a != b;\n}\n',
            want: ['<=-><', '||->&&', '>->>=', '&&->||', '>=->>', '||->&&', '==->!=', '||->&&', '!=->=='],
        },
        {
            name: 'arithmetic assign unary and incdec',
            src: 'export function f(a: number, b: number) {\n    a += b;\n    a++;\n    --b;\n    if (!(a < b)) {\n        return -a * b + a / b;\n    }\n    return ~a;\n}\n',
            want: ['+=->-=', '++->--', '--->++', '<-><=', '!->', '-->', '*->/', '+->-', '/->*'],
        },
        {
            name: 'bool literals',
            src: 'export function f() {\n    return true && !false;\n}\n',
            want: ['true->false', '&&->||', '!->', 'false->true'],
        },
        {
            name: 'generated file is skipped',
            src: '/* WAS GENERATED VIA SWAGGER-TYPESCRIPT-API */\nexport const flag = true;\n',
            want: [],
        },
    ])('$name', ({ src, want }) => {
        const mutants = generateMutants('src/test.ts', src);

        expect(mutants.map((mutant) => `${mutant.from}->${mutant.to}`).sort()).toEqual([...want].sort());
        for (const mutant of mutants) {
            expect(mutant.id).not.toBe('');
            expect(mutant.file).toBe('src/test.ts');
            expect(src.slice(mutant.start, mutant.end)).toBe(mutant.from);
            expect(mutant.line).toBeGreaterThanOrEqual(1);
            expect(mutant.column).toBeGreaterThanOrEqual(1);
        }
    });

    it('mutates only script blocks of svelte files with absolute offsets', () => {
        const src = '<script lang="ts">\nlet visible = true;\n</script>\n\n<p>{visible ? "yes" : "no"}</p>\n';
        const mutants = generateMutants('src/App.svelte', src);

        expect(mutants).toHaveLength(1);
        expect(mutants[0]?.from).toBe('true');
        expect(mutants[0]?.line).toBe(2);
        expect(applyMutant(src, mutants[0]!)).toBe(
            '<script lang="ts">\nlet visible = false;\n</script>\n\n<p>{visible ? "yes" : "no"}</p>\n',
        );
    });

    it('applies each mutant to produce a different source', () => {
        const src = 'export function f(a: number, b: number) {\n    return a < b && true;\n}\n';
        const mutants = generateMutants('src/f.ts', src);

        expect(mutants).toHaveLength(3);
        for (const mutant of mutants) {
            expect(applyMutant(src, mutant)).not.toBe(src);
        }
    });
});
