// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import { currentUser, avatarVersion } from '../stores';
import { themeStore } from '../stores/theme';

vi.mock('../Api', () => ({
    api: {
        userService: {
            userAvatarSet: vi.fn(),
            userAvatarDelete: vi.fn(),
            userLogout: vi.fn(),
        },
    },
}));
vi.mock('./DiagramListModal.svelte', () => ({ default: vi.fn() }));
vi.mock('./UserAvatar.svelte', () => ({ default: vi.fn() }));

import Tools from './Tools.svelte';

const mounted: { component: ReturnType<typeof mount>; target: HTMLElement }[] = [];

function mountTools() {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(Tools, { target });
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

async function clickCopy(target: HTMLElement) {
    target.querySelector<HTMLButtonElement>('.copy-btn')?.click();
    await Promise.resolve();
    await Promise.resolve();
    flushSync();
}

describe('Tools.svelte', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        vi.useRealTimers();
        currentUser.set({ id: 'u1', username: 'alice' } as never);
        avatarVersion.set(0);
        themeStore.set('system');
    });

    afterEach(() => {
        unmountAll();
        vi.useRealTimers();
        vi.restoreAllMocks();
        currentUser.set(null);
        avatarVersion.set(0);
        themeStore.set('system');
    });

    it('при успешном копировании показывает подтверждение и скрывает его через 2 секунды', async () => {
        vi.useFakeTimers();
        Object.defineProperty(navigator, 'clipboard', {
            value: { writeText: vi.fn().mockResolvedValue(undefined) },
            configurable: true,
        });
        const { target } = mountTools();

        await clickCopy(target);
        expect(navigator.clipboard.writeText).toHaveBeenCalledWith('alice');
        expect(target.textContent).toContain('Скопировано!');

        vi.advanceTimersByTime(2000);
        flushSync();

        expect(target.textContent).not.toContain('Скопировано!');
    });

    it('при ошибке clipboard не показывает подтверждение', async () => {
        Object.defineProperty(navigator, 'clipboard', {
            value: { writeText: vi.fn().mockRejectedValue(new Error('denied')) },
            configurable: true,
        });
        const { target } = mountTools();

        await clickCopy(target);

        expect(target.textContent).not.toContain('Скопировано!');
    });

    it('снимает таймер скрытия подтверждения при уничтожении', async () => {
        vi.useFakeTimers();
        const setTimeoutSpy = vi.spyOn(globalThis, 'setTimeout');
        const clearTimeoutSpy = vi.spyOn(globalThis, 'clearTimeout');
        Object.defineProperty(navigator, 'clipboard', {
            value: { writeText: vi.fn().mockResolvedValue(undefined) },
            configurable: true,
        });
        const { component, target } = mountTools();

        await clickCopy(target);
        const results = setTimeoutSpy.mock.results;
        const timerId = results[results.length - 1]?.value as number;

        unmount(component);
        mounted.splice(0, 1);
        target.remove();
        flushSync();

        expect(clearTimeoutSpy).toHaveBeenCalledWith(timerId);
    });
});
