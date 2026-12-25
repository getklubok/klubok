// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { createRawSnippet, flushSync, mount, unmount } from 'svelte';

const { mockPrivacy } = vi.hoisted(() => ({ mockPrivacy: vi.fn() }));
vi.mock('./Privacy.svelte', () => ({ default: mockPrivacy }));

import CookieConsent from './CookieConsent.svelte';

const mounted: { component: ReturnType<typeof mount>; target: HTMLElement }[] = [];
const children = createRawSnippet(() => ({ render: () => '<div class="app-child">app</div>' }));

function mountConsent(skipConsent?: boolean) {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const props = skipConsent === undefined ? { children } : { skipConsent, children };
    const component = mount(CookieConsent, { target, props });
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

function privacyShow(): unknown {
    const calls = vi.mocked(mockPrivacy).mock.calls;
    return (calls[calls.length - 1]?.[1] as { show?: unknown } | undefined)?.show;
}

describe('CookieConsent.svelte', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        localStorage.removeItem('cookieConsent');
    });

    afterEach(() => {
        unmountAll();
        localStorage.removeItem('cookieConsent');
    });

    it('по умолчанию показывает баннер согласия и скрывает privacy', () => {
        const { target } = mountConsent();

        expect(target.querySelector('.cookie-overlay')).not.toBeNull();
        expect(target.textContent).toContain('Использование cookie-файлов');
        expect(target.querySelector('.app-child')).toBeNull();
        expect(privacyShow()).toBe(false);
    });

    it('ссылка на политику открывает Privacy', () => {
        const { target } = mountConsent();
        const link = target.querySelector<HTMLAnchorElement>('a');

        link?.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }));
        flushSync();

        expect(privacyShow()).toBe(true);
    });

    it('reject сохраняет отказ и показывает сообщение без доступа', () => {
        const { target } = mountConsent();

        [...target.querySelectorAll<HTMLButtonElement>('button')]
            .find((button) => button.textContent?.trim() === 'Отказаться')
            ?.click();
        flushSync();

        expect(localStorage.getItem('cookieConsent')).toBe('rejected');
        expect(target.textContent).toContain('Cookie-файлы отключены');
    });

    it('skipConsent и accepted показывают дочерний контент', () => {
        const first = mountConsent(true);
        expect(first.target.querySelector('.app-child')).not.toBeNull();
        unmountAll();

        localStorage.setItem('cookieConsent', 'accepted');
        const second = mountConsent();
        expect(second.target.querySelector('.app-child')).not.toBeNull();
    });
});
