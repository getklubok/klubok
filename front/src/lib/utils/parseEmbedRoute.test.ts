import { describe, expect, it } from 'vitest';
import { parseEmbedRoute } from './parseEmbedRoute';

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

describe('parseEmbedRoute', () => {
    it.each<{
        name: string;
        hash: string;
        expected: { token: string; theme: 'light' | 'dark' | 'system' } | null;
    }>([
        {
            name: 'только токен — тема system',
            hash: '/token/abc123',
            expected: { token: 'abc123', theme: 'system' },
        },
        {
            name: 'theme=dark',
            hash: '/token/abc123?theme=dark',
            expected: { token: 'abc123', theme: 'dark' },
        },
        {
            name: 'theme=light',
            hash: '/token/abc123?theme=light',
            expected: { token: 'abc123', theme: 'light' },
        },
        {
            name: 'theme=system — явно',
            hash: '/token/abc123?theme=system',
            expected: { token: 'abc123', theme: 'system' },
        },
        {
            name: 'неизвестная тема — system',
            hash: '/token/abc123?theme=neon',
            expected: { token: 'abc123', theme: 'system' },
        },
        {
            name: 'пустой theme — system',
            hash: '/token/abc123?theme=',
            expected: { token: 'abc123', theme: 'system' },
        },
        {
            name: 'тема регистронезависимой не является: DARK — system',
            hash: '/token/abc123?theme=DARK',
            expected: { token: 'abc123', theme: 'system' },
        },
        {
            name: 'тема не первым параметром',
            hash: '/token/abc123?foo=1&theme=dark',
            expected: { token: 'abc123', theme: 'dark' },
        },
        {
            name: 'query без theme — system',
            hash: '/token/abc123?foo=1',
            expected: { token: 'abc123', theme: 'system' },
        },
        {
            name: 'лишний сегмент — не embed',
            hash: '/token/abc123/extra',
            expected: null,
        },
        {
            name: 'лишний сегмент с query — не embed',
            hash: '/token/abc123/extra?theme=dark',
            expected: null,
        },
        {
            // Текущее поведение: пустой токен считается embed (ошибку покажет EmbedPage)
            name: 'пустой токен — embed с пустым токеном',
            hash: '/token/',
            expected: { token: '', theme: 'system' },
        },
        {
            name: 'другой маршрут с тремя сегментами — не embed',
            hash: '/foo/bar/baz',
            expected: null,
        },
        {
            name: 'token не первым сегментом — не embed',
            hash: '/embed/token/abc123',
            expected: null,
        },
        {
            name: 'пустой hash — не embed',
            hash: '',
            expected: null,
        },
        {
            name: 'корень — не embed',
            hash: '/',
            expected: null,
        },
        {
            name: 'ссылка активации — не embed',
            hash: '/activate/1/code',
            expected: null,
        },
        {
            name: 'маршрут диаграммы — не embed',
            hash: '/diagram/42',
            expected: null,
        },
        {
            name: 'theme= внутри токена без ? — часть токена, не тема',
            hash: '/token/theme=dark',
            expected: { token: 'theme=dark', theme: 'system' },
        },
        {
            name: 'закодированный ?theme= остаётся частью токена',
            hash: '/token/abc%3Ftheme%3Ddark',
            expected: { token: 'abc%3Ftheme%3Ddark', theme: 'system' },
        },
        {
            name: 'theme= в значении другого query-параметра не задаёт тему',
            hash: '/token/abc123?redirect=theme=dark',
            expected: { token: 'abc123', theme: 'system' },
        },
        {
            name: 'чужой hash с /token/ не в начале — не embed',
            hash: '/foo/token/abc123',
            expected: null,
        },
        {
            name: 'похожий префикс /tokenx — не embed',
            hash: '/tokenx/abc123',
            expected: null,
        },
        {
            name: 'hash с theme= вместо токена — не embed',
            hash: '/theme=dark/token/abc123',
            expected: null,
        },
    ])('$name', ({ hash, expected }) => {
        expect(parseEmbedRoute(hash)).toEqual(expected);
    });

    it('fuzz: произвольный токен возвращается как есть', () => {
        const rand = mulberry32(20261212);
        const alphabet = 'abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_%?=&#/';

        for (let i = 0; i < 1000; i++) {
            const token = Array.from(
                { length: Math.floor(rand() * 40) },
                () => alphabet[Math.floor(rand() * alphabet.length)],
            ).join('');
            const hash = `/token/${encodeURIComponent(token)}`;

            expect(parseEmbedRoute(hash)?.token).toBe(encodeURIComponent(token));
        }
    });

    it('fuzz: произвольный hash не бросает исключение и даёт допустимую тему', () => {
        const rand = mulberry32(20261213);
        const alphabet = '/tokenhmes?=&abcdeklo01#';

        for (let i = 0; i < 1000; i++) {
            const hash = Array.from(
                { length: Math.floor(rand() * 30) },
                () => alphabet[Math.floor(rand() * alphabet.length)],
            ).join('');
            const route = parseEmbedRoute(hash);

            expect(route === null || ['light', 'dark', 'system'].includes(route.theme)).toBe(true);
        }
    });
});
