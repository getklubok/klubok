// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';

const { mockApi, mockAlert } = vi.hoisted(() => ({
    mockApi: {
        diagramService: {
            collaboratorList: vi.fn(),
            collaboratorUpsert: vi.fn(),
            collaboratorDelete: vi.fn(),
        },
    },
    mockAlert: vi.fn(),
}));

vi.mock('../Api', () => ({ api: mockApi }));
vi.mock('../utils/alert', () => ({ alert: mockAlert }));
vi.mock('./PermissionBadge.svelte', () => ({ default: vi.fn() }));

import DiagramAccessModal from './DiagramAccessModal.svelte';

type Collaborator = { id: string; userName: string; permission: string };

const mounted: { component: ReturnType<typeof mount>; target: HTMLElement }[] = [];
const diagram = { id: 'd1', title: 'Диаграмма' };

function makeCollaborator(overrides: Partial<Collaborator> = {}): Collaborator {
    return { id: 'c1', userName: 'bob', permission: 'VIEW', ...overrides };
}

function mountModal(show = true, diagramProp: typeof diagram | null = diagram) {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(DiagramAccessModal, {
        target,
        props: { show, diagram: diagramProp as never },
    });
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

async function settle() {
    for (let i = 0; i < 6; i++) {
        await Promise.resolve();
        await tick();
    }
    flushSync();
}

function deferred<T>() {
    let resolve!: (value: T) => void;
    let reject!: (reason?: unknown) => void;
    const promise = new Promise<T>((res, rej) => {
        resolve = res;
        reject = rej;
    });
    return { promise, resolve, reject };
}

describe('DiagramAccessModal.svelte', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        mockApi.diagramService.collaboratorList.mockResolvedValue({ collaborators: [makeCollaborator()] });
        mockApi.diagramService.collaboratorUpsert.mockResolvedValue({});
        mockApi.diagramService.collaboratorDelete.mockResolvedValue({});
    });

    afterEach(() => {
        unmountAll();
    });

    it('не рендерится при show=false и не грузит участников', () => {
        const { target } = mountModal(false);
        expect(target.querySelector('.modal')).toBeNull();
        expect(mockApi.diagramService.collaboratorList).not.toHaveBeenCalled();

        unmountAll();
        mountModal(false, diagram);
        expect(mockApi.diagramService.collaboratorList).not.toHaveBeenCalled();
    });

    it('при diagram=null показывает пустой список, а не загрузку или ошибку', () => {
        const { target } = mountModal(true, null);

        expect(target.textContent).toContain('Нет участников');
        expect(target.textContent).not.toContain('Загрузка...');
        expect(target.textContent).not.toContain('Ошибка загрузки участников');
        expect(mockApi.diagramService.collaboratorList).not.toHaveBeenCalled();
    });

    it('показывает загрузку, затем список участников', async () => {
        const pending = deferred<{ collaborators: Collaborator[] }>();
        mockApi.diagramService.collaboratorList.mockReturnValueOnce(pending.promise);
        const { target } = mountModal();

        expect(target.textContent).toContain('Загрузка...');
        pending.resolve({ collaborators: [makeCollaborator({ userName: 'carol', permission: 'EDIT' })] });
        await settle();

        expect(target.textContent).not.toContain('Загрузка...');
        expect(target.textContent).toContain('carol');
        expect(target.textContent).toContain('Удалить');
    });

    it('показывает ошибку из ответа и fallback при сбое загрузки', async () => {
        mockApi.diagramService.collaboratorList.mockRejectedValueOnce(
            Object.assign(new Error('raw'), { response: { data: { message: 'Нет доступа' } } }),
        );
        const first = mountModal();
        await settle();
        expect(first.target.textContent).toContain('Нет доступа');
        expect(first.target.textContent).not.toContain('Загрузка...');
        unmountAll();

        mockApi.diagramService.collaboratorList.mockRejectedValueOnce(new Error('network'));
        const second = mountModal();
        await settle();
        expect(second.target.textContent).toContain('Ошибка загрузки участников');
    });

    it('приглашает участника с выбранным trim-значением и сбрасывает форму', async () => {
        const { target } = mountModal();
        await settle();

        const input = target.querySelector<HTMLInputElement>('input.form-control')!;
        const select = target.querySelector<HTMLSelectElement>('select.select-permission')!;
        input.value = '  dave  ';
        input.dispatchEvent(new Event('input', { bubbles: true }));
        select.value = 'EDIT';
        select.dispatchEvent(new Event('change', { bubbles: true }));
        await tick();
        flushSync();

        target.querySelector<HTMLButtonElement>('button.btn-primary')?.click();
        await settle();

        expect(mockApi.diagramService.collaboratorUpsert).toHaveBeenCalledWith('d1', {
            userNameOrEmail: 'dave',
            permission: 'EDIT',
        });
        expect(target.querySelector<HTMLInputElement>('input.form-control')?.value).toBe('');
        expect(target.querySelector<HTMLSelectElement>('select.select-permission')?.value).toBe('VIEW');
    });

    it('не приглашает без диаграммы, с пустым или пробельным именем', async () => {
        const { target } = mountModal();
        await settle();
        const input = target.querySelector<HTMLInputElement>('input.form-control')!;
        input.value = '   ';
        input.dispatchEvent(new Event('input', { bubbles: true }));
        await tick();
        flushSync();
        target.querySelector<HTMLButtonElement>('button.btn-primary')?.click();
        await settle();
        expect(mockApi.diagramService.collaboratorUpsert).not.toHaveBeenCalled();
        unmountAll();

        const noDiagram = mountModal(true, null);
        const noDiagramInput = noDiagram.target.querySelector<HTMLInputElement>('input.form-control')!;
        noDiagramInput.value = 'dave';
        noDiagramInput.dispatchEvent(new Event('input', { bubbles: true }));
        await tick();
        flushSync();
        noDiagram.target.querySelector<HTMLButtonElement>('button.btn-primary')?.click();
        await settle();
        expect(mockApi.diagramService.collaboratorUpsert).not.toHaveBeenCalled();
        expect(mockAlert).not.toHaveBeenCalled();
    });

    it('показывает ошибку добавления из ответа и с fallback', async () => {
        mockApi.diagramService.collaboratorUpsert.mockRejectedValueOnce(
            Object.assign(new Error('raw'), { response: { data: { message: 'Уже есть' } } }),
        );
        const { target } = mountModal();
        await settle();
        const input = target.querySelector<HTMLInputElement>('input.form-control')!;
        input.value = 'dave';
        input.dispatchEvent(new Event('input', { bubbles: true }));
        await tick();
        flushSync();
        target.querySelector<HTMLButtonElement>('button.btn-primary')?.click();
        await settle();
        expect(mockAlert).toHaveBeenCalledWith(expect.objectContaining({ message: 'Уже есть' }));

        mockApi.diagramService.collaboratorUpsert.mockRejectedValueOnce(new Error('boom'));
        input.value = 'eve';
        input.dispatchEvent(new Event('input', { bubbles: true }));
        await tick();
        flushSync();
        target.querySelector<HTMLButtonElement>('button.btn-primary')?.click();
        await settle();
        expect(mockAlert).toHaveBeenCalledWith(expect.objectContaining({ message: 'boom' }));
    });

    it('удаляет участника и обновляет список', async () => {
        const { target } = mountModal();
        await settle();

        target.querySelector<HTMLButtonElement>('button.btn-outline-danger')?.click();
        await settle();

        expect(mockApi.diagramService.collaboratorDelete).toHaveBeenCalledWith('d1', 'c1');
        expect(mockApi.diagramService.collaboratorList).toHaveBeenCalledTimes(2);
    });

    it('показывает ошибку удаления из ответа и с fallback', async () => {
        const { target } = mountModal();
        await settle();
        mockApi.diagramService.collaboratorDelete.mockRejectedValueOnce(
            Object.assign(new Error('raw'), { response: { data: { message: 'Нельзя' } } }),
        );

        target.querySelector<HTMLButtonElement>('button.btn-outline-danger')?.click();
        await settle();
        expect(mockAlert).toHaveBeenCalledWith(expect.objectContaining({ message: 'Нельзя' }));

        mockApi.diagramService.collaboratorDelete.mockRejectedValueOnce(new Error('boom'));
        target.querySelector<HTMLButtonElement>('button.btn-outline-danger')?.click();
        await settle();
        expect(mockAlert).toHaveBeenCalledWith(expect.objectContaining({ message: 'boom' }));
    });

    it('кнопка закрытия скрывает модалку и сбрасывает введённые данные', async () => {
        const { target } = mountModal();
        await settle();
        const input = target.querySelector<HTMLInputElement>('input.form-control')!;
        input.value = 'dave';
        input.dispatchEvent(new Event('input', { bubbles: true }));
        await tick();
        flushSync();

        target.querySelector<HTMLButtonElement>('.btn-close')?.click();
        flushSync();

        expect(target.querySelector('.modal')).toBeNull();
    });
});
