// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import { get } from 'svelte/store';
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

import { api } from '../Api';
import DiagramListModal from './DiagramListModal.svelte';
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

        expect(target.textContent).not.toContain('Скопировано!');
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
    it('обрезает длинный username до 20 символов и не обрезает граничный', () => {
        unmountAll();
        currentUser.set({ id: 'u1', username: 'abcdefghijklmnopqrstu' } as never);
        const first = mountTools();
        expect(first.target.querySelector('button.dropdown-toggle')?.textContent).toContain('abcdefghijklmnopq...');

        unmountAll();
        currentUser.set({ id: 'u1', username: 'abcdefghijklmnopqrst' } as never);
        const second = mountTools();
        expect(second.target.querySelector('button.dropdown-toggle')?.textContent).toContain('abcdefghijklmnopqrst');
        expect(second.target.querySelector('button.dropdown-toggle')?.textContent).not.toContain('...');
    });

    it('показывает список диаграмм только после нажатия кнопки', () => {
        const { target } = mountTools();
        const modal = vi.mocked(DiagramListModal);
        expect(modal).not.toHaveBeenCalled();

        [...target.querySelectorAll<HTMLButtonElement>('button')]
            .find((button) => button.textContent?.includes('Мои диаграммы'))
            ?.click();
        flushSync();

        expect(modal).toHaveBeenCalled();
    });

    it('кнопки аватарки изначально активны', () => {
        const { target } = mountTools();
        const upload = target.querySelector<HTMLButtonElement>('button[title="Сменить аватарку"]');
        const remove = target.querySelector<HTMLButtonElement>('button[title="Удалить аватарку"]');
        expect(upload?.disabled).toBe(false);
        expect(remove?.disabled).toBe(false);
    });

    it('не вызывает загрузку аватарки без выбранного файла', () => {
        const { target } = mountTools();
        const input = target.querySelector<HTMLInputElement>('input[type="file"]')!;
        Object.defineProperty(input, 'files', { value: [], configurable: true });
        input.dispatchEvent(new Event('change', { bubbles: true }));
        flushSync();

        expect(api.userService.userAvatarSet).not.toHaveBeenCalled();
    });

    it('во время загрузки аватарки блокирует кнопки, затем обновляет версию', async () => {
        let resolveSet!: () => void;
        vi.mocked(api.userService.userAvatarSet).mockImplementationOnce(
            () =>
                new Promise<void>((resolve) => {
                    resolveSet = resolve;
                }),
        );
        const { target } = mountTools();
        const input = target.querySelector<HTMLInputElement>('input[type="file"]')!;
        const file = new File(['x'], 'avatar.png', { type: 'image/png' });
        Object.defineProperty(input, 'files', { value: [file], configurable: true });
        input.dispatchEvent(new Event('change', { bubbles: true }));
        await Promise.resolve();
        flushSync();

        expect(api.userService.userAvatarSet).toHaveBeenCalledWith({ file });
        const upload = target.querySelector<HTMLButtonElement>('button[title="Сменить аватарку"]');
        const remove = target.querySelector<HTMLButtonElement>('button[title="Удалить аватарку"]');
        expect(upload?.disabled).toBe(true);
        expect(remove?.disabled).toBe(true);

        resolveSet();
        await Promise.resolve();
        await Promise.resolve();
        flushSync();

        expect(avatarVersion).toBeDefined();
        expect(get(avatarVersion)).toBe(1);
        expect(upload?.disabled).toBe(false);
        expect(remove?.disabled).toBe(false);
    });

    it('показывает ошибку загрузки и удаления аватарки из ответа и fallback', async () => {
        vi.mocked(api.userService.userAvatarSet).mockRejectedValueOnce(
            Object.assign(new Error('raw'), { response: { data: { message: 'Слишком большой' } } }),
        );
        const { target } = mountTools();
        const input = target.querySelector<HTMLInputElement>('input[type="file"]')!;
        Object.defineProperty(input, 'files', { value: [new File(['x'], 'a.png')], configurable: true });
        input.dispatchEvent(new Event('change', { bubbles: true }));
        await Promise.resolve();
        await Promise.resolve();
        flushSync();
        expect(target.textContent).toContain('Слишком большой');

        vi.mocked(api.userService.userAvatarDelete).mockRejectedValueOnce(new Error('network'));
        target.querySelector<HTMLButtonElement>('button[title="Удалить аватарку"]')?.click();
        await Promise.resolve();
        await Promise.resolve();
        flushSync();
        expect(target.textContent).toContain('Не удалось удалить аватарку');
    });

    it('удаляет аватарку, обновляет версию и снимает блокировку', async () => {
        const { target } = mountTools();
        target.querySelector<HTMLButtonElement>('button[title="Удалить аватарку"]')?.click();
        await Promise.resolve();
        await Promise.resolve();
        flushSync();

        expect(api.userService.userAvatarDelete).toHaveBeenCalled();
        expect(get(avatarVersion)).toBe(1);
        expect(target.querySelector<HTMLButtonElement>('button[title="Удалить аватарку"]')?.disabled).toBe(false);
    });
    it('во время удаления аватарки блокирует кнопки и снимает загрузку после завершения', async () => {
        let resolveDelete!: () => void;
        vi.mocked(api.userService.userAvatarDelete).mockImplementationOnce(
            () =>
                new Promise<void>((resolve) => {
                    resolveDelete = resolve;
                }),
        );
        const { target } = mountTools();
        target.querySelector<HTMLButtonElement>('button[title="Удалить аватарку"]')?.click();
        await Promise.resolve();
        flushSync();

        const upload = target.querySelector<HTMLButtonElement>('button[title="Сменить аватарку"]');
        const remove = target.querySelector<HTMLButtonElement>('button[title="Удалить аватарку"]');
        expect(upload?.disabled).toBe(true);
        expect(remove?.disabled).toBe(true);

        resolveDelete();
        await Promise.resolve();
        await Promise.resolve();
        flushSync();
        expect(remove?.disabled).toBe(false);
    });
});
