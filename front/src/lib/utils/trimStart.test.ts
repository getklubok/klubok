import { describe, expect, it } from 'vitest';
import { trimStart } from './trimStart';

// Детерминированный PRNG — seeded fuzz воспроизводим.
function mulberry32(seed: number): () => number {
    let state = seed;
    return () => {
        state = (state + 0x6d2b79f5) | 0;
        let t = Math.imul(state ^ (state >>> 15), 1 | state);
        t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
        return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
}

describe('trimStart', () => {
    it.each<{
        name: string;
        str: string;
        maxLength: number;
        expected: string;
    }>([
        { name: 'короче лимита', str: 'abc', maxLength: 5, expected: 'abc' },
        { name: 'равно лимиту', str: 'abcde', maxLength: 5, expected: 'abcde' },
        { name: 'пустая строка', str: '', maxLength: 5, expected: '' },
        { name: 'длиннее лимита — многоточие и хвост', str: 'abcdefgh', maxLength: 6, expected: '...fgh' },
        { name: 'лимит 3 — только многоточие', str: 'abcdefgh', maxLength: 3, expected: '...' },
        { name: 'лимит 2 — многоточие', str: 'abcdefgh', maxLength: 2, expected: '...' },
        { name: 'лимит 0 — многоточие', str: 'abcdefgh', maxLength: 0, expected: '...' },
        { name: 'короткая строка при лимите 2', str: 'a', maxLength: 2, expected: 'a' },
    ])('$name', ({ str, maxLength, expected }) => {
        expect(trimStart(str, maxLength)).toBe(expected);
    });

    it('fuzz: результат не длиннее max(maxLength, 3) и сохраняет конец строки', () => {
        const rand = mulberry32(20261212);
        const alphabet = 'abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789абвгд';

        for (let i = 0; i < 1000; i++) {
            const length = Math.floor(rand() * 40);
            const str = Array.from({ length }, () => alphabet[Math.floor(rand() * alphabet.length)]).join('');
            const maxLength = Math.floor(rand() * 33);
            const trimmed = trimStart(str, maxLength);

            expect(trimmed.length <= Math.max(maxLength, 3)).toBe(true);
            if (str.length > maxLength) {
                expect(trimmed.startsWith('...')).toBe(true);
                expect(str.endsWith(trimmed.slice(3))).toBe(true);
            } else {
                expect(trimmed).toBe(str);
            }
        }
    });
});
