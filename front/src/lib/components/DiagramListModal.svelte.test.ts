// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';

const { mockApi, mockAlert, mockConfirm, mockPrompt, mockImporter, mockAccessModal, mockEmbedModal } = vi.hoisted(
    () => ({
        mockApi: {
            diagramService: {
                diagramList: vi.fn(),
                diagramCreate: vi.fn(),
                diagramSetTitle: vi.fn(),
                diagramDelete: vi.fn(),
                diagramClone: vi.fn(),
            },
        },
        mockAlert: vi.fn(),
        mockConfirm: vi.fn(),
        mockPrompt: vi.fn(),
        mockImporter: { fromFile: vi.fn() },
        mockAccessModal: vi.fn(),
        mockEmbedModal: vi.fn(),
    }),
);

vi.mock('../Api', () => ({ api: mockApi }));
vi.mock('./DiagramAccessModal.svelte', () => ({ default: mockAccessModal }));
vi.mock('./EmbedModal.svelte', () => ({ default: mockEmbedModal }));
vi.mock('./PermissionBadge.svelte', () => ({ default: vi.fn() }));
vi.mock('../utils/alert', () => ({ alert: mockAlert }));
vi.mock('../utils/confirm', () => ({ confirm: mockConfirm }));
vi.mock('../utils/prompt', () => ({ prompt: mockPrompt }));
vi.mock('../services/ImporterManager', () => ({ importerManager: mockImporter }));

import DiagramListModal from './DiagramListModal.svelte';
import { currentUser } from '../stores';

type Diagram = {
    id: string;
    title: string;
    permission: string;
    hasCollaborators?: boolean;
    hasEmbeds?: boolean;
    unreadCommentCount?: number;
};

const mounted: { component: ReturnType<typeof mount>; target: HTMLElement }[] = [];

function makeDiagram(overrides: Partial<Diagram> = {}): Diagram {
    return {
        id: 'd1',
        title: 'Диаграмма 1',
        permission: 'OWNER',
        hasCollaborators: false,
        hasEmbeds: false,
        unreadCommentCount: 0,
        ...overrides,
    };
}

function mountModal(show = true) {
    const target = document.createElement('div');
    document.body.appendChild(target);
    let showValue = show;
    const props = {
        get show() {
            return showValue;
        },
        set show(value: boolean) {
            showValue = value;
        },
    };
    const component = mount(DiagramListModal, { target, props: props as never });
    mounted.push({ component, target });
    flushSync();
    return { component, target, isShow: () => showValue };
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

function buttonByTitle(target: HTMLElement, title: string): HTMLButtonElement | null {
    return target.querySelector<HTMLButtonElement>(`button[title="${title}"]`);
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

describe('DiagramListModal.svelte', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        currentUser.set({ id: 'u1', username: 'alice' } as never);
        window.history.replaceState(null, '', '/');
        mockApi.diagramService.diagramList.mockResolvedValue({ diagrams: [makeDiagram()] });
        mockApi.diagramService.diagramCreate.mockResolvedValue({ diagram: makeDiagram({ id: 'new', title: 'Новая' }) });
        mockApi.diagramService.diagramSetTitle.mockResolvedValue({});
        mockApi.diagramService.diagramDelete.mockResolvedValue({});
        mockApi.diagramService.diagramClone.mockResolvedValue({
            diagram: makeDiagram({ id: 'clone', title: 'Копия' }),
        });
        mockPrompt.mockResolvedValue('Новая');
        mockConfirm.mockResolvedValue(true);
    });

    afterEach(() => {
        unmountAll();
        currentUser.set(null);
        window.history.replaceState(null, '', '/');
    });

    it('показывает загрузку, затем список диаграмм с индикаторами и правами', async () => {
        const pending = deferred<{ diagrams: Diagram[] }>();
        mockApi.diagramService.diagramList.mockReturnValueOnce(pending.promise);
        const { target } = mountModal();

        expect(target.textContent).toContain('Загрузка...');

        currentUser.set({ id: 'u1', username: 'alice', isFake: true } as never);
        pending.resolve({
            diagrams: [
                makeDiagram({
                    permission: 'EDIT',
                    hasCollaborators: true,
                    hasEmbeds: true,
                    unreadCommentCount: 3,
                }),
            ],
        });
        await settle();

        expect(target.textContent).not.toContain('Загрузка...');
        expect(target.querySelector('.fake-account-banner')).not.toBeNull();
        expect(target.textContent).toContain('Диаграмма 1');
        expect(target.textContent).toContain('3');
        expect(buttonByTitle(target, 'Изменить название')).not.toBeNull();
        expect(buttonByTitle(target, 'Удалить диаграмму')).toBeNull();
        expect(target.querySelectorAll('.badge.bg-info')).toHaveLength(1);
        expect(target.querySelectorAll('.badge.bg-success')).toHaveLength(1);
    });

    it('для VIEW скрывает редактирование и показывает плейсхолдеры', async () => {
        mockApi.diagramService.diagramList.mockResolvedValue({
            diagrams: [makeDiagram({ permission: 'VIEW' })],
        });
        const { target } = mountModal();
        await settle();

        expect(buttonByTitle(target, 'Изменить название')).toBeNull();
        expect(buttonByTitle(target, 'Удалить диаграмму')).toBeNull();
        expect(buttonByTitle(target, 'Клонировать диаграмму')).not.toBeNull();
    });

    it('показывает ошибку загрузки из ответа и fallback без ответа, затем инвалидирует загрузку', async () => {
        const apiError = Object.assign(new Error('raw'), {
            response: { data: { message: 'Сервер недоступен' } },
        });
        mockApi.diagramService.diagramList.mockRejectedValueOnce(apiError);
        const first = mountModal();
        await settle();
        expect(first.target.textContent).toContain('Сервер недоступен');
        expect(first.target.textContent).not.toContain('Загрузка...');
        unmountAll();

        mockApi.diagramService.diagramList.mockRejectedValueOnce(new Error('network'));
        const second = mountModal();
        await settle();
        expect(second.target.textContent).toContain('Ошибка загрузки диаграмм');
    });

    it('автосоздаёт диаграмму при пустом списке и переходит на неё', async () => {
        mockApi.diagramService.diagramList.mockResolvedValue({ diagrams: [] });
        mockApi.diagramService.diagramCreate.mockResolvedValue({
            diagram: makeDiagram({ id: 'auto', title: 'Моя диаграмма' }),
        });
        mountModal();
        await settle();

        expect(mockApi.diagramService.diagramCreate).toHaveBeenCalledWith({ title: 'Моя диаграмма' });
        expect(window.location.hash).toBe('#/diagrams/auto');
    });

    it('не автосоздаёт диаграмму, если список не пуст', async () => {
        mountModal();
        await settle();

        expect(mockApi.diagramService.diagramCreate).not.toHaveBeenCalled();
    });

    it('после автоперехода подтверждённый prompt не создаёт диаграмму повторно', async () => {
        mockApi.diagramService.diagramList.mockResolvedValue({ diagrams: [] });
        mockApi.diagramService.diagramCreate.mockResolvedValue({
            diagram: makeDiagram({ id: 'auto', title: 'Моя диаграмма' }),
        });
        const { target } = mountModal();
        await settle();
        expect(mockApi.diagramService.diagramCreate).toHaveBeenCalledTimes(1);

        mockPrompt.mockResolvedValueOnce('Вторая диаграмма');
        [...target.querySelectorAll<HTMLButtonElement>('button')]
            .find((button) => button.textContent?.includes('Создать'))
            ?.click();
        await settle();

        expect(mockApi.diagramService.diagramCreate).toHaveBeenCalledTimes(1);
    });

    it('создаёт диаграмму по кнопке и переходит на неё', async () => {
        const { target } = mountModal();
        await settle();

        mockPrompt.mockResolvedValueOnce('Ручная');
        [...target.querySelectorAll<HTMLButtonElement>('button')]
            .find((button) => button.textContent?.includes('Создать'))
            ?.click();
        await settle();

        expect(mockApi.diagramService.diagramCreate).toHaveBeenCalledWith({ title: 'Ручная' });
        expect(window.location.hash).toBe('#/diagrams/new');
    });

    it('не создаёт диаграмму при отмене prompt', async () => {
        const { target } = mountModal();
        await settle();
        mockPrompt.mockResolvedValueOnce(null);

        [...target.querySelectorAll<HTMLButtonElement>('button')]
            .find((button) => button.textContent?.includes('Создать'))
            ?.click();
        await settle();

        expect(mockApi.diagramService.diagramCreate).not.toHaveBeenCalled();
    });

    it('игнорирует повторное создание во время запроса и разрешает следующее после завершения', async () => {
        const { target } = mountModal();
        await settle();
        const pending = deferred<{ diagram: Diagram }>();
        mockApi.diagramService.diagramCreate.mockReturnValueOnce(pending.promise);
        const createButton = [...target.querySelectorAll<HTMLButtonElement>('button')].find((button) =>
            button.textContent?.includes('Создать'),
        )!;

        createButton.click();
        await tick();
        createButton.click();
        await settle();
        expect(mockApi.diagramService.diagramCreate).toHaveBeenCalledTimes(1);

        pending.resolve({ diagram: makeDiagram({ id: 'created' }) });
        await settle();
        mockPrompt.mockResolvedValueOnce('Ещё');
        createButton.click();
        await settle();
        expect(mockApi.diagramService.diagramCreate).toHaveBeenCalledTimes(2);
    });

    it('при ошибке создания показывает сообщение из ответа и не переходит', async () => {
        const { target } = mountModal();
        await settle();
        mockApi.diagramService.diagramCreate.mockRejectedValueOnce(
            Object.assign(new Error('raw'), { response: { data: { message: 'Лимит' } } }),
        );

        [...target.querySelectorAll<HTMLButtonElement>('button')]
            .find((button) => button.textContent?.includes('Создать'))
            ?.click();
        await settle();

        expect(mockAlert).toHaveBeenCalledWith(expect.objectContaining({ message: 'Лимит' }));
        expect(window.location.hash).toBe('');
    });

    it('обновляет название только при изменённом непустом значении', async () => {
        const { target } = mountModal();
        await settle();

        mockPrompt.mockResolvedValueOnce(null);
        buttonByTitle(target, 'Изменить название')?.click();
        await settle();
        expect(mockApi.diagramService.diagramSetTitle).not.toHaveBeenCalled();

        mockPrompt.mockResolvedValueOnce('Диаграмма 1');
        buttonByTitle(target, 'Изменить название')?.click();
        await settle();
        expect(mockApi.diagramService.diagramSetTitle).not.toHaveBeenCalled();

        mockPrompt.mockResolvedValueOnce('Новое имя');
        buttonByTitle(target, 'Изменить название')?.click();
        await settle();
        expect(mockApi.diagramService.diagramSetTitle).toHaveBeenCalledWith('d1', { title: 'Новое имя' });
        expect(target.textContent).toContain('Новое имя');
    });

    it('при ошибке обновления названия показывает сообщение из ответа', async () => {
        const { target } = mountModal();
        await settle();
        mockApi.diagramService.diagramSetTitle.mockRejectedValueOnce(
            Object.assign(new Error('raw'), { response: { data: { message: 'Нельзя' } } }),
        );
        mockPrompt.mockResolvedValueOnce('Новое имя');

        buttonByTitle(target, 'Изменить название')?.click();
        await settle();

        expect(mockAlert).toHaveBeenCalledWith(expect.objectContaining({ message: 'Нельзя' }));
        expect(target.textContent).not.toContain('Новое имя');
    });

    it('удаляет диаграмму только после подтверждения и сбрасывает hash при удалении текущей', async () => {
        mockApi.diagramService.diagramList.mockResolvedValue({
            diagrams: [makeDiagram({ id: 'd1', title: 'Первая' }), makeDiagram({ id: 'd2', title: 'Вторая' })],
        });
        const { target } = mountModal();
        await settle();

        mockConfirm.mockResolvedValueOnce(false);
        buttonByTitle(target, 'Удалить диаграмму')?.click();
        await settle();
        expect(mockApi.diagramService.diagramDelete).not.toHaveBeenCalled();

        window.location.hash = '#/diagrams/d1';
        mockConfirm.mockResolvedValueOnce(true);
        buttonByTitle(target, 'Удалить диаграмму')?.click();
        await settle();

        expect(mockApi.diagramService.diagramDelete).toHaveBeenCalledWith('d1');
        expect(window.location.hash).toBe('#/diagrams');
        expect(target.textContent).not.toContain('Первая');
        expect(target.textContent).toContain('Вторая');
    });

    it('не сбрасывает hash при удалении другой диаграммы и сообщает об ошибке удаления', async () => {
        mockApi.diagramService.diagramList.mockResolvedValue({
            diagrams: [makeDiagram({ id: 'd1', title: 'Первая' })],
        });
        const { target } = mountModal();
        await settle();

        window.location.hash = '#/diagrams/other';
        mockConfirm.mockResolvedValueOnce(true);
        mockApi.diagramService.diagramDelete.mockRejectedValueOnce(
            Object.assign(new Error('raw'), { response: { data: { message: 'Занято' } } }),
        );
        buttonByTitle(target, 'Удалить диаграмму')?.click();
        await settle();

        expect(window.location.hash).toBe('#/diagrams/other');
        expect(mockAlert).toHaveBeenCalledWith(expect.objectContaining({ message: 'Занято' }));
        expect(target.textContent).toContain('Первая');
    });

    it('клонирует диаграмму после подтверждения и сообщает об ошибке', async () => {
        const { target, isShow } = mountModal();
        await settle();

        mockConfirm.mockResolvedValueOnce(false);
        buttonByTitle(target, 'Клонировать диаграмму')?.click();
        await settle();
        expect(mockApi.diagramService.diagramClone).not.toHaveBeenCalled();

        mockConfirm.mockResolvedValueOnce(true);
        buttonByTitle(target, 'Клонировать диаграмму')?.click();
        await settle();
        expect(mockApi.diagramService.diagramClone).toHaveBeenCalledWith('d1');
        expect(window.location.hash).toBe('#/diagrams/clone');
        expect(target.textContent).toContain('Копия');
        expect(isShow()).toBe(false);

        mockConfirm.mockResolvedValueOnce(true);
        mockApi.diagramService.diagramClone.mockRejectedValueOnce(
            Object.assign(new Error('raw'), { response: { data: { message: 'Нет места' } } }),
        );
        buttonByTitle(target, 'Клонировать диаграмму')?.click();
        await settle();
        expect(mockAlert).toHaveBeenCalledWith(expect.objectContaining({ message: 'Нет места' }));
    });

    it('открывает модалки доступа и встраивания с выбранной диаграммой', async () => {
        const { target } = mountModal();
        await settle();

        const lastProps = (fn: ReturnType<typeof vi.fn>) => fn.mock.calls[fn.mock.calls.length - 1]?.[1];
        expect(lastProps(mockAccessModal)).toMatchObject({ show: false });
        expect(lastProps(mockEmbedModal)).toMatchObject({ show: false });

        buttonByTitle(target, 'Настроить доступ')?.click();
        flushSync();
        expect(lastProps(mockAccessModal)).toMatchObject({ show: true, diagram: { id: 'd1' } });

        buttonByTitle(target, 'Встраивание диаграммы')?.click();
        flushSync();
        expect(lastProps(mockEmbedModal)).toMatchObject({ show: true, diagram: { id: 'd1' } });
    });
    it('кнопка закрытия скрывает модалку', async () => {
        const { target, isShow } = mountModal();
        await settle();

        target.querySelector<HTMLButtonElement>('.modal-header .btn-close')?.click();
        flushSync();

        expect(isShow()).toBe(false);
    });
    it('создаёт диаграмму по кнопке и при show=false', async () => {
        const { target } = mountModal(false);
        await settle();
        mockPrompt.mockResolvedValueOnce('Скрытая');

        [...target.querySelectorAll<HTMLButtonElement>('button')]
            .find((button) => button.textContent?.includes('Создать'))
            ?.click();
        await settle();

        expect(mockApi.diagramService.diagramCreate).toHaveBeenCalledWith({ title: 'Скрытая' });
    });
});
