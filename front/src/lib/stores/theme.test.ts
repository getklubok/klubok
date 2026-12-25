import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest';
import { get } from 'svelte/store';

const STORAGE_KEY = 'klubok-theme';
let originalMatchMedia: typeof window.matchMedia | undefined;

function installMatchMedia(initialDark: boolean) {
    const listeners: Array<(event: MediaQueryListEvent) => void> = [];
    const addEventListener = vi.fn((event: string, listener: (event: MediaQueryListEvent) => void) => {
        if (event === 'change') listeners.push(listener);
    });
    const mql = { matches: initialDark, addEventListener };
    Object.defineProperty(window, 'matchMedia', {
        value: vi.fn(() => mql),
        configurable: true,
        writable: true,
    });
    return {
        mql,
        addEventListener,
        emit(matches: boolean) {
            listeners.forEach((listener) => listener({ matches } as MediaQueryListEvent));
        },
    };
}

describe('theme store', () => {
    beforeEach(() => {
        vi.resetModules();
        originalMatchMedia = window.matchMedia;
    });

    afterEach(() => {
        vi.unstubAllEnvs();
        vi.restoreAllMocks();
        if (originalMatchMedia) {
            Object.defineProperty(window, 'matchMedia', {
                value: originalMatchMedia,
                configurable: true,
                writable: true,
            });
        } else {
            Reflect.deleteProperty(window, 'matchMedia');
        }
    });

    it.each([
        { name: 'нет сохранённого значения', stored: null, expected: 'system' },
        { name: 'light', stored: 'light', expected: 'light' },
        { name: 'dark', stored: 'dark', expected: 'dark' },
        { name: 'system', stored: 'system', expected: 'system' },
        { name: 'неизвестное значение', stored: 'blue', expected: 'system' },
    ] as const)('$name → тема $expected', async ({ stored, expected }) => {
        installMatchMedia(false);
        if (stored !== null) localStorage.setItem(STORAGE_KEY, stored);
        const { themeStore } = await import('./theme');

        expect(get(themeStore)).toBe(expected);
    });

    it('сохраняет выбранную тему в localStorage', async () => {
        installMatchMedia(false);
        const { themeStore } = await import('./theme');

        themeStore.set('dark');

        expect(localStorage.getItem(STORAGE_KEY)).toBe('dark');
    });

    it('при ошибке чтения localStorage использует систему', async () => {
        installMatchMedia(false);
        vi.spyOn(localStorage, 'getItem').mockImplementation(() => {
            throw new Error('denied');
        });

        const { themeStore } = await import('./theme');

        expect(get(themeStore)).toBe('system');
    });

    it('не падает при ошибке записи в localStorage', async () => {
        installMatchMedia(false);
        const { themeStore } = await import('./theme');
        vi.spyOn(localStorage, 'setItem').mockImplementation(() => {
            throw new Error('denied');
        });

        expect(() => themeStore.set('dark')).not.toThrow();
        expect(get(themeStore)).toBe('dark');
    });

    it('resolvedThemeStore учитывает явную тему и prefers-color-scheme', async () => {
        const media = installMatchMedia(true);
        const { themeStore, resolvedThemeStore } = await import('./theme');

        expect(media.addEventListener).toHaveBeenCalledWith('change', expect.any(Function));
        expect(get(resolvedThemeStore)).toBe('dark');

        themeStore.set('light');
        expect(get(resolvedThemeStore)).toBe('light');

        themeStore.set('dark');
        expect(get(resolvedThemeStore)).toBe('dark');

        themeStore.set('system');
        expect(get(resolvedThemeStore)).toBe('dark');

        media.emit(false);
        expect(get(resolvedThemeStore)).toBe('light');

        media.emit(true);
        expect(get(resolvedThemeStore)).toBe('dark');
    });

    it('при системной светлой теме resolvedThemeStore возвращает light', async () => {
        installMatchMedia(false);
        const { resolvedThemeStore } = await import('./theme');

        expect(get(resolvedThemeStore)).toBe('light');
    });

    it('VITE_FORCE_DARK_THEME=1 включает тёмную систему в dev', async () => {
        const media = installMatchMedia(false);
        vi.stubEnv('VITE_FORCE_DARK_THEME', '1');
        const { resolvedThemeStore } = await import('./theme');

        expect(get(resolvedThemeStore)).toBe('dark');
        expect(media.addEventListener).not.toHaveBeenCalled();
    });

    it('без matchMedia считает системную тему светлой', async () => {
        installMatchMedia(false);
        Reflect.deleteProperty(window, 'matchMedia');
        const { resolvedThemeStore } = await import('./theme');

        expect(get(resolvedThemeStore)).toBe('light');
    });
});
