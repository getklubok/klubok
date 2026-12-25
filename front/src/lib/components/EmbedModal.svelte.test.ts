// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';

const { mockApi, mockAlert, mockConfirm } = vi.hoisted(() => ({
    mockApi: {
        diagramService: {
            embedList: vi.fn(),
            embedCreate: vi.fn(),
            embedDelete: vi.fn(),
        },
    },
    mockAlert: vi.fn(),
    mockConfirm: vi.fn(),
}));

vi.mock('../Api', () => ({ api: mockApi }));
vi.mock('../utils/alert', () => ({ alert: mockAlert }));
vi.mock('../utils/confirm', () => ({ confirm: mockConfirm }));

import EmbedModal from './EmbedModal.svelte';

type Embed = {
    id: string;
    embedCode: string;
    isActive: boolean;
    viewsCount: number;
    lastViewedAt: string | null;
    updatedAt: string | null;
};

const mounted: { component: ReturnType<typeof mount>; target: HTMLElement }[] = [];
const diagram = { id: 'd1', title: 'Диаграмма' };

function makeEmbed(overrides: Partial<Embed> = {}): Embed {
    return {
        id: 'e1',
        embedCode: 'tok-1',
        isActive: true,
        viewsCount: 5,
        lastViewedAt: '2024-05-06T10:20:00',
        updatedAt: '2024-05-06T10:20:00',
        ...overrides,
    };
}

function mountModal(show = true, diagramProp: typeof diagram | null = diagram) {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(EmbedModal, {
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

describe('EmbedModal.svelte', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        mockApi.diagramService.embedList.mockResolvedValue({ embeds: [makeEmbed()] });
        mockApi.diagramService.embedCreate.mockResolvedValue({ embed: makeEmbed({ id: 'e2', embedCode: 'tok-2' }) });
        mockApi.diagramService.embedDelete.mockResolvedValue({});
        mockConfirm.mockResolvedValue(true);
    });

    afterEach(() => {
        unmountAll();
    });

    it('не рендерится при show=false и не грузит коды', () => {
        const { target } = mountModal(false);
        expect(target.querySelector('.modal')).toBeNull();
        expect(mockApi.diagramService.embedList).not.toHaveBeenCalled();

        unmountAll();
        mountModal(false, diagram);
        expect(mockApi.diagramService.embedList).not.toHaveBeenCalled();
    });

    it('при diagram=null показывает пустой список, а не загрузку или ошибку', () => {
        const { target } = mountModal(true, null);

        expect(target.textContent).toContain('Нет созданных кодов встраивания');
        expect(target.textContent).not.toContain('Загрузка...');
        expect(target.textContent).not.toContain('Ошибка загрузки кодов встраивания');
        expect(mockApi.diagramService.embedList).not.toHaveBeenCalled();
    });

    it('показывает загрузку, затем коды и iframe-превью', async () => {
        const pending = deferred<{ embeds: Embed[] }>();
        mockApi.diagramService.embedList.mockReturnValueOnce(pending.promise);
        const { target } = mountModal();

        expect(target.textContent).toContain('Загрузка...');
        pending.resolve({ embeds: [makeEmbed()] });
        await settle();

        expect(target.textContent).not.toContain('Загрузка...');
        expect(target.textContent).toContain('Активен');
        expect(target.textContent).toContain('Просмотров: 5');
        const code = target.querySelector('.embed-code code')?.textContent ?? '';
        expect(code).toContain(`/embed/#/token/tok-1`);
        expect(code).toContain('width="800" height="600"');
    });

    it('отзывает код после подтверждения и обновляет только выбранный', async () => {
        mockApi.diagramService.embedList.mockResolvedValue({
            embeds: [makeEmbed({ id: 'e1' }), makeEmbed({ id: 'e2', embedCode: 'tok-2' })],
        });
        const { target } = mountModal();
        await settle();

        mockConfirm.mockResolvedValueOnce(false);
        target.querySelector<HTMLButtonElement>('button.btn-outline-danger')?.click();
        await settle();
        expect(mockApi.diagramService.embedDelete).not.toHaveBeenCalled();

        mockConfirm.mockResolvedValueOnce(true);
        target.querySelector<HTMLButtonElement>('button.btn-outline-danger')?.click();
        await settle();

        expect(mockApi.diagramService.embedDelete).toHaveBeenCalledWith('d1', 'e1');
        expect(target.querySelectorAll('.embed-item')).toHaveLength(2);
        expect(target.querySelectorAll('.embed-item')[0].classList.contains('inactive')).toBe(true);
        expect(target.querySelectorAll('.embed-item')[1].classList.contains('inactive')).toBe(false);
        expect(target.textContent).toContain('Отозван');
    });

    it('создаёт код встраивания и добавляет его в список', async () => {
        const { target } = mountModal();
        await settle();

        [...target.querySelectorAll<HTMLButtonElement>('button')]
            .find((button) => button.textContent?.trim() === 'Создать')
            ?.click();
        await settle();

        expect(mockApi.diagramService.embedCreate).toHaveBeenCalledWith('d1');
        expect(target.querySelectorAll('.embed-item')).toHaveLength(2);
    });

    it('не создаёт код без диаграммы', async () => {
        const { target } = mountModal(true, null);

        [...target.querySelectorAll<HTMLButtonElement>('button')]
            .find((button) => button.textContent?.trim() === 'Создать')
            ?.click();
        await settle();

        expect(mockApi.diagramService.embedCreate).not.toHaveBeenCalled();
        expect(mockAlert).not.toHaveBeenCalled();
    });

    it('при ошибках загрузки/создания/отзыва показывает сообщение из ответа и fallback', async () => {
        mockApi.diagramService.embedList.mockRejectedValueOnce(
            Object.assign(new Error('raw'), { response: { data: { message: 'Нет доступа' } } }),
        );
        const first = mountModal();
        await settle();
        expect(first.target.textContent).toContain('Нет доступа');
        expect(first.target.textContent).not.toContain('Загрузка...');
        unmountAll();

        mockApi.diagramService.embedList.mockRejectedValueOnce(new Error('network'));
        const second = mountModal();
        await settle();
        expect(second.target.textContent).toContain('Ошибка загрузки кодов встраивания');

        const { target } = mountModal();
        await settle();
        mockApi.diagramService.embedCreate.mockRejectedValueOnce(
            Object.assign(new Error('raw'), { response: { data: { message: 'Лимит' } } }),
        );
        [...target.querySelectorAll<HTMLButtonElement>('button')]
            .find((button) => button.textContent?.trim() === 'Создать')
            ?.click();
        await settle();
        expect(mockAlert).toHaveBeenCalledWith(expect.objectContaining({ message: 'Лимит' }));

        mockApi.diagramService.embedCreate.mockRejectedValueOnce(new Error('boom'));
        [...target.querySelectorAll<HTMLButtonElement>('button')]
            .find((button) => button.textContent?.trim() === 'Создать')
            ?.click();
        await settle();
        expect(mockAlert).toHaveBeenCalledWith(expect.objectContaining({ message: 'boom' }));

        mockApi.diagramService.embedDelete.mockRejectedValueOnce(
            Object.assign(new Error('raw'), { response: { data: { message: 'Нельзя' } } }),
        );
        target.querySelector<HTMLButtonElement>('button.btn-outline-danger')?.click();
        await settle();
        expect(mockAlert).toHaveBeenCalledWith(expect.objectContaining({ message: 'Нельзя' }));

        mockApi.diagramService.embedDelete.mockRejectedValueOnce(new Error('boom'));
        target.querySelector<HTMLButtonElement>('button.btn-outline-danger')?.click();
        await settle();
        expect(mockAlert).toHaveBeenCalledWith(expect.objectContaining({ message: 'boom' }));
    });

    it('копирует iframe-код в буфер обмена', async () => {
        const writeText = vi.fn().mockResolvedValue(undefined);
        Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
        const { target } = mountModal();
        await settle();

        target.querySelector<HTMLButtonElement>('button.btn-outline-primary')?.click();
        await settle();

        expect(writeText).toHaveBeenCalledWith(expect.stringContaining('/embed/#/token/tok-1'));
        expect(mockAlert).toHaveBeenCalledWith(
            expect.objectContaining({ message: 'Скопировано в буфер обмена', type: 'success' }),
        );
    });

    it('без даты показывает прочерк, с датой — локализованную дату', async () => {
        mockApi.diagramService.embedList.mockResolvedValue({
            embeds: [
                makeEmbed({ id: 'e1', isActive: false, updatedAt: null, lastViewedAt: null }),
                makeEmbed({ id: 'e2', lastViewedAt: '2024-05-06T10:20:00' }),
            ],
        });
        const { target } = mountModal();
        await settle();

        const items = target.querySelectorAll('.embed-item');
        expect(items[0].textContent?.replace(/\s+/g, ' ')).toContain('Отозван —');
        expect(items[1].textContent).toContain(
            `Последний просмотр: ${new Date('2024-05-06T10:20:00').toLocaleString('ru-RU')}`,
        );
    });

    it('кнопка закрытия скрывает модалку', async () => {
        const { target } = mountModal();
        await settle();

        target.querySelector<HTMLButtonElement>('.btn-close')?.click();
        flushSync();

        expect(target.querySelector('.modal')).toBeNull();
    });
});
