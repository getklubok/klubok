// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';

const { mockFetch, mockSanitize, mockParse } = vi.hoisted(() => ({
    mockFetch: vi.fn(),
    mockSanitize: vi.fn(),
    mockParse: vi.fn(),
}));

vi.mock('dompurify', async (importOriginal) => {
    const actual = await importOriginal<typeof import('dompurify')>();
    const real = actual.default;
    return {
        default: {
            sanitize: (...args: Parameters<typeof real.sanitize>) => {
                mockSanitize(...args);
                return real.sanitize(...args);
            },
        },
    };
});

vi.mock('marked', async (importOriginal) => {
    const actual = await importOriginal<typeof import('marked')>();
    return {
        marked: {
            parse: (md: string) => {
                mockParse(md);
                return actual.marked.parse(md);
            },
        },
    };
});

import Privacy from './Privacy.svelte';

type Mounted = {
    component: ReturnType<typeof mount>;
    target: HTMLElement;
};

const mounted: Mounted[] = [];

async function settle() {
    for (let i = 0; i < 6; i++) {
        await Promise.resolve();
        flushSync();
    }
}

function mountPrivacy(show = true) {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(Privacy, { target, props: { show } });
    mounted.push({ component, target });
    flushSync();
    return { component, target };
}

function unmountAll() {
    for (const { component, target } of mounted.splice(0)) {
        unmount(component);
        target.remove();
    }
    document.body.innerHTML = '';
    flushSync();
}

describe('Privacy.svelte', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        vi.stubGlobal('fetch', mockFetch);
    });

    afterEach(() => {
        unmountAll();
        vi.unstubAllGlobals();
    });

    it('показывает загрузку, затем санитизированный Markdown', async () => {
        let resolveFetch!: (value: { ok: boolean; text: () => Promise<string> }) => void;
        mockFetch.mockReturnValue(
            new Promise((resolve) => {
                resolveFetch = resolve;
            }),
        );
        const md = '# Политика\n\n<script>alert(1)</script><img src="x" onerror="alert(2)">';
        const { target } = mountPrivacy();

        expect(target.querySelector('.spinner-border')).not.toBeNull();

        resolveFetch({ ok: true, text: () => Promise.resolve(md) });
        await settle();

        expect(mockFetch).toHaveBeenCalledWith('/privacy.md');
        expect(mockParse).toHaveBeenCalledWith(md);
        expect(mockSanitize).toHaveBeenCalledWith(expect.stringContaining('<script>'));
        expect(target.querySelector('.spinner-border')).toBeNull();
        expect(target.querySelector('.policy-content h1')?.textContent).toBe('Политика');
        expect(target.querySelector('.policy-content script')).toBeNull();
        expect(target.querySelector('.policy-content [onerror]')).toBeNull();
        expect(target.querySelector('.policy-content')?.innerHTML).not.toContain('<script');
        expect(target.querySelector('.policy-content')?.innerHTML).not.toContain('onerror');
    });

    it('показывает ошибку при неуспешном ответе fetch', async () => {
        mockFetch.mockResolvedValue({ ok: false, text: vi.fn() });
        const { target } = mountPrivacy();
        await settle();

        expect(target.textContent).toContain('Файл политики не найден.');
        expect(target.querySelector('.policy-content')).toBeNull();
        expect(mockParse).not.toHaveBeenCalled();
        expect(mockSanitize).not.toHaveBeenCalled();
    });

    it('показывает ошибку при исключении fetch', async () => {
        mockFetch.mockRejectedValue(new Error('network'));
        const { target } = mountPrivacy();
        await settle();

        expect(target.textContent).toContain('Файл политики не найден.');
        expect(target.querySelector('.policy-content')).toBeNull();
    });

    it('закрывает модальное окно кнопкой', async () => {
        mockFetch.mockResolvedValue({ ok: true, text: () => Promise.resolve('Текст') });
        const { target } = mountPrivacy();
        await settle();

        target.querySelector<HTMLButtonElement>('.btn-close')?.click();
        flushSync();

        expect(target.querySelector('.modal')).toBeNull();
    });
});
