// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import { get } from 'svelte/store';

const { mockCanvasManager, mockGroupActionManager, mockGetImageUrl } = vi.hoisted(() => ({
    mockCanvasManager: {
        setTextAlign: vi.fn(),
        moveObject: vi.fn(),
    },
    mockGroupActionManager: {
        showComments: vi.fn(),
        startEditing: vi.fn(),
        cloneObject: vi.fn(),
        deleteObject: vi.fn(),
    },
    mockGetImageUrl: vi.fn(),
}));

vi.mock('../services/CanvasManager', () => ({ canvasManager: mockCanvasManager }));
vi.mock('../services/GroupActionManager', () => ({ groupActionManager: mockGroupActionManager }));
vi.mock('../Api', () => ({ getImageUrl: mockGetImageUrl }));

import GroupPanel from './GroupPanel.svelte';
import { imageViewerUrl, selectedObject, shapes } from '../stores';

type Mounted = {
    component: ReturnType<typeof mount>;
    target: HTMLElement;
};

const mounted: Mounted[] = [];
const fabricObject = { name: 'shape-1' };

function mountPanel(...args: [permission?: string | null, diagramId?: string]) {
    const permission = args.length > 0 ? args[0] : 'EDIT';
    const diagramId = args[1] ?? 'diagram-1';
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(GroupPanel, {
        target,
        props: { permission: permission as never, diagramId },
    });
    mounted.push({ component, target });
    flushSync();
    return { component, target };
}

function buttonByTitle(target: HTMLElement, title: string): HTMLButtonElement | null {
    return target.querySelector<HTMLButtonElement>(`button[title="${title}"]`);
}

function unmountAll() {
    for (const { component, target } of mounted.splice(0)) {
        unmount(component);
        target.remove();
    }
    document.body.innerHTML = '';
    flushSync();
}

describe('GroupPanel.svelte', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        selectedObject.set(null);
        shapes.set([]);
        imageViewerUrl.set(null);
        mockGetImageUrl.mockImplementation(
            (diagramId: string, imageId: string, variant: string) =>
                `/api/diagrams/${diagramId}/images/${imageId}/${variant}`,
        );
    });

    afterEach(() => {
        unmountAll();
        selectedObject.set(null);
        shapes.set([]);
        imageViewerUrl.set(null);
    });

    it('без выбранного объекта ничего не показывает', () => {
        const { target } = mountPanel();

        expect(target.querySelector('.section-title')).toBeNull();
        expect(target.querySelectorAll('button')).toHaveLength(0);
    });

    it('для выбранного box без найденной в store фигуры показывает действия и выравнивание по центру', () => {
        selectedObject.set({ name: 'shape-1', type: 'box', object: fabricObject } as never);
        const { target } = mountPanel('EDIT');

        expect(target.querySelectorAll('.section-title')).toHaveLength(3);
        expect(buttonByTitle(target, 'Редактировать текст')).not.toBeNull();
        expect(buttonByTitle(target, 'Клонировать')).not.toBeNull();
        expect(buttonByTitle(target, 'Удалить')).not.toBeNull();
        expect(buttonByTitle(target, 'На весь экран')).toBeNull();
        expect(buttonByTitle(target, 'По левому краю')?.getAttribute('aria-pressed')).toBe('false');
        expect(buttonByTitle(target, 'По центру')?.getAttribute('aria-pressed')).toBe('true');
        expect(buttonByTitle(target, 'По правому краю')?.getAttribute('aria-pressed')).toBe('false');
        expect(buttonByTitle(target, 'На задний план')).not.toBeNull();
    });

    it('для изображения показывает комментарии, viewer, скачивание и удаление без текста и клона', () => {
        selectedObject.set({ name: 'shape-1', type: 'image', object: fabricObject } as never);
        shapes.set([{ id: 'shape-1', type: 'image', img: 'img-1' } as never]);
        const { target } = mountPanel('EDIT', 'd1');

        expect(buttonByTitle(target, 'Открыть комментарии')).not.toBeNull();
        expect(buttonByTitle(target, 'На весь экран')).not.toBeNull();
        expect(buttonByTitle(target, 'Редактировать текст')).toBeNull();
        expect(buttonByTitle(target, 'Клонировать')).toBeNull();
        expect(buttonByTitle(target, 'Удалить')).not.toBeNull();
        expect(target.querySelector('.section-title')?.textContent).toBe('Действия');
        expect(target.querySelectorAll('.section-title')).toHaveLength(2);
        expect(target.querySelector<HTMLAnchorElement>('a[title="Скачать оригинал"]')?.getAttribute('href')).toBe(
            '/api/diagrams/d1/images/img-1/download',
        );
        expect(mockGetImageUrl).toHaveBeenCalledWith('d1', 'img-1', 'download');
    });

    it('кнопки редактирования, клонирования и удаления вызывают сервисы', () => {
        selectedObject.set({ name: 'shape-1', type: 'square', object: fabricObject } as never);
        shapes.set([{ id: 'shape-1', type: 'square' } as never]);
        const { target } = mountPanel('OWNER');

        buttonByTitle(target, 'Редактировать текст')?.click();
        buttonByTitle(target, 'Клонировать')?.click();
        buttonByTitle(target, 'Удалить')?.click();

        expect(mockGroupActionManager.startEditing).toHaveBeenCalledWith(fabricObject);
        expect(mockGroupActionManager.cloneObject).toHaveBeenCalledWith(fabricObject);
        expect(mockGroupActionManager.deleteObject).toHaveBeenCalledWith(fabricObject);
    });

    it('«На весь экран» устанавливает imageViewerUrl', () => {
        selectedObject.set({ name: 'shape-1', type: 'image', object: fabricObject } as never);
        shapes.set([{ id: 'shape-1', type: 'image', img: 'img-1' } as never]);
        const { target } = mountPanel('EDIT', 'd2');

        buttonByTitle(target, 'На весь экран')?.click();

        expect(get(imageViewerUrl)).toBe('/api/diagrams/d2/images/img-1/full');
    });

    it.each([
        ['По левому краю', 'left'],
        ['По центру', 'center'],
        ['По правому краю', 'right'],
    ] as const)('выравнивание «%s» вызывает setTextAlign с %s', (title, align) => {
        selectedObject.set({ name: 'shape-1', type: 'text', object: fabricObject } as never);
        shapes.set([{ id: 'shape-1', type: 'text', textAlign: 'left' } as never]);
        const { target } = mountPanel('EDIT');

        expect(buttonByTitle(target, 'По левому краю')?.getAttribute('aria-pressed')).toBe('true');
        expect(buttonByTitle(target, 'По центру')?.getAttribute('aria-pressed')).toBe('false');

        buttonByTitle(target, title)?.click();

        expect(mockCanvasManager.setTextAlign).toHaveBeenCalledWith('shape-1', align);
    });

    it.each([
        ['На задний план', 'back'],
        ['Переместить назад', 'down'],
        ['Переместить вперёд', 'up'],
        ['На передний план', 'front'],
    ] as const)('слой «%s» вызывает moveObject с %s', (title, direction) => {
        selectedObject.set({ name: 'shape-1', type: 'square', object: fabricObject } as never);
        shapes.set([{ id: 'shape-1', type: 'square' } as never]);
        const { target } = mountPanel('EDIT');

        buttonByTitle(target, title)?.click();

        expect(mockCanvasManager.moveObject).toHaveBeenCalledWith('shape-1', direction);
    });

    it.each([
        { permission: null, editable: false },
        { permission: undefined, editable: false },
        { permission: 'VIEW', editable: false },
        { permission: 'EDIT', editable: true },
        { permission: 'OWNER', editable: true },
    ])('permission=$permission → действия редактирования: $editable', ({ permission, editable }) => {
        selectedObject.set({ name: 'shape-1', type: 'text', object: fabricObject } as never);
        shapes.set([{ id: 'shape-1', type: 'text' } as never]);
        const { target } = mountPanel(permission);

        expect(buttonByTitle(target, 'Открыть комментарии')).not.toBeNull();
        expect(buttonByTitle(target, 'Редактировать текст') !== null).toBe(editable);
        expect(buttonByTitle(target, 'Клонировать') !== null).toBe(editable);
        expect(buttonByTitle(target, 'Удалить') !== null).toBe(editable);
        expect(buttonByTitle(target, 'На задний план') !== null).toBe(editable);
        expect(buttonByTitle(target, 'По левому краю') !== null).toBe(editable);
    });
});
