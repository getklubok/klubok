// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import ConfirmDialog from './ConfirmDialog.svelte';

const mounted: { component: ReturnType<typeof mount>; target: HTMLElement }[] = [];

function mountDialog() {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(ConfirmDialog, { target });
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

function openConfirm(detail: { message: string; title?: string }) {
    window.dispatchEvent(new CustomEvent('show-confirm', { detail }));
    flushSync();
}

describe('ConfirmDialog.svelte', () => {
    let results: unknown[];
    let addSpy: ReturnType<typeof vi.spyOn>;
    const resultListener = (event: Event) => results.push((event as CustomEvent).detail);

    beforeEach(() => {
        results = [];
        addSpy = vi.spyOn(window, 'addEventListener');
        window.addEventListener('confirm-result', resultListener);
    });

    afterEach(() => {
        unmountAll();
        for (const [type, listener] of addSpy.mock.calls) {
            window.removeEventListener(type, listener as EventListener);
        }
        addSpy.mockRestore();
    });

    it('изначально скрыт и показывает подтверждение с дефолтным заголовком', () => {
        const { target } = mountDialog();
        expect(target.querySelector('.modal')).toBeNull();

        openConfirm({ message: 'Удалить?' });

        expect(target.querySelector('.modal')).not.toBeNull();
        expect(target.querySelector('.modal-title')?.textContent).toBe('Подтверждение');
        expect(target.querySelector('.modal-body')?.textContent?.trim()).toBe('Удалить?');
        expect(target.querySelector('.modal-footer button.btn-primary')?.textContent).toBe('Да');
        expect(target.querySelector('.modal-footer button.btn-secondary')?.textContent).toBe('Нет');
    });

    it('показывает переданный заголовок', () => {
        const { target } = mountDialog();
        openConfirm({ message: 'm', title: 'Вопрос' });

        expect(target.querySelector('.modal-title')?.textContent).toBe('Вопрос');
    });

    it('кнопка Да резолвит true и закрывает диалог', async () => {
        const { target } = mountDialog();
        openConfirm({ message: 'm' });

        target.querySelector<HTMLButtonElement>('.modal-footer button.btn-primary')?.click();
        flushSync();
        await Promise.resolve();

        expect(results).toEqual([true]);
        expect(target.querySelector('.modal')).toBeNull();
    });

    it('кнопка Нет и крестик резолвят false и закрывают диалог', async () => {
        const { target } = mountDialog();
        openConfirm({ message: 'm' });
        target.querySelector<HTMLButtonElement>('.modal-footer button.btn-secondary')?.click();
        flushSync();
        await Promise.resolve();

        openConfirm({ message: 'm2' });
        target.querySelector<HTMLButtonElement>('.btn-close')?.click();
        flushSync();
        await Promise.resolve();

        expect(results).toEqual([false, false]);
        expect(target.querySelector('.modal')).toBeNull();
    });
});
