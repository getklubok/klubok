// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';
import PromptDialog from './PromptDialog.svelte';

const mounted: { component: ReturnType<typeof mount>; target: HTMLElement }[] = [];

function mountDialog() {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(PromptDialog, { target });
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

async function openPrompt(detail: { message: string; title?: string; defaultValue?: string }) {
    window.dispatchEvent(new CustomEvent('show-prompt', { detail }));
    flushSync();
    await tick();
    flushSync();
}

describe('PromptDialog.svelte', () => {
    let results: unknown[];
    let addSpy: ReturnType<typeof vi.spyOn>;
    const resultListener = (event: Event) => results.push((event as CustomEvent).detail);

    beforeEach(() => {
        results = [];
        addSpy = vi.spyOn(window, 'addEventListener');
        window.addEventListener('prompt-result', resultListener);
    });

    afterEach(() => {
        unmountAll();
        for (const [type, listener] of addSpy.mock.calls) {
            window.removeEventListener(type, listener as EventListener);
        }
        addSpy.mockRestore();
    });

    it('изначально скрыт и показывает дефолтные заголовок и значение', async () => {
        const { target } = mountDialog();
        expect(target.querySelector('.modal')).toBeNull();

        await openPrompt({ message: 'Введите имя' });

        expect(target.querySelector('.modal')).not.toBeNull();
        expect(target.querySelector('.modal-title')?.textContent).toBe('Ввод');
        expect(target.querySelector<HTMLInputElement>('input')?.value).toBe('');
    });

    it('подставляет defaultValue и переданный заголовок', async () => {
        const { target } = mountDialog();
        await openPrompt({ message: 'm', title: 'Переименовать', defaultValue: 'Старое' });

        expect(target.querySelector('.modal-title')?.textContent).toBe('Переименовать');
        expect(target.querySelector<HTMLInputElement>('input')?.value).toBe('Старое');
    });

    it('кнопка ОК резолвит trim-значение и закрывает диалог', async () => {
        const { target } = mountDialog();
        await openPrompt({ message: 'm', defaultValue: '  Иван  ' });

        target.querySelector<HTMLButtonElement>('.modal-footer button.btn-primary')?.click();
        flushSync();
        await Promise.resolve();

        expect(results).toEqual(['Иван']);
        expect(target.querySelector('.modal')).toBeNull();
    });

    it('пустой и пробельный ввод резолвится как null', async () => {
        const { target } = mountDialog();
        await openPrompt({ message: 'm', defaultValue: '   ' });

        target.querySelector<HTMLButtonElement>('.modal-footer button.btn-primary')?.click();
        flushSync();
        await Promise.resolve();

        expect(results).toEqual([null]);
    });

    it('отмена резолвит null и закрывает диалог', async () => {
        const { target } = mountDialog();
        await openPrompt({ message: 'm' });

        target.querySelector<HTMLButtonElement>('.modal-footer button.btn-secondary')?.click();
        flushSync();
        await Promise.resolve();

        expect(results).toEqual([null]);
        expect(target.querySelector('.modal')).toBeNull();
    });
});
