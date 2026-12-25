// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';

const { mockCanvasManager, mockGroupActionManager, mockGetImageUrl } = vi.hoisted(() => ({
    mockCanvasManager: { moveObject: vi.fn() },
    mockGroupActionManager: {
        showComments: vi.fn(),
        startEditing: vi.fn(),
        cloneObject: vi.fn(),
        deleteObject: vi.fn(),
    },
    mockGetImageUrl: vi.fn(),
}));

vi.mock('fabric/es', () => ({ Group: class {} }));
vi.mock('../services/CanvasManager', () => ({ canvasManager: mockCanvasManager }));
vi.mock('../services/GroupActionManager', () => ({ groupActionManager: mockGroupActionManager }));
vi.mock('../Api', () => ({ getImageUrl: mockGetImageUrl }));

import ContextMenu from './ContextMenu.svelte';
import { imageViewerUrl, shapes } from '../stores';

const mounted: { component: ReturnType<typeof mount>; target: HTMLElement }[] = [];

function mountMenu(overrides: { name?: string; permission?: string } = {}) {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const group = { name: overrides.name ?? 's1' } as never;
    const onClose = vi.fn();
    const component = mount(ContextMenu, {
        target,
        props: {
            x: 10,
            y: 20,
            target: group,
            permission: (overrides.permission ?? 'OWNER') as never,
            diagramId: 'd1',
            onClose,
        },
    });
    mounted.push({ component, target });
    flushSync();
    return { component, target, onClose };
}

function unmountAll() {
    for (const { component, target } of mounted.splice(0)) {
        unmount(component);
        target.remove();
    }
    document.body.innerHTML = '';
    flushSync();
}

function menuButton(target: HTMLElement, label: string): HTMLButtonElement | null {
    return (
        [...target.querySelectorAll<HTMLButtonElement>('button.menu-item')].find(
            (button) => button.textContent?.trim() === label,
        ) ?? null
    );
}

describe('ContextMenu.svelte', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        shapes.set([]);
        imageViewerUrl.set(null);
        mockGetImageUrl.mockImplementation(
            (diagramId: string, imageId: string, variant: string) =>
                `/api/diagrams/${diagramId}/images/${imageId}/${variant}`,
        );
    });

    afterEach(() => {
        unmountAll();
        shapes.set([]);
        imageViewerUrl.set(null);
    });

    it('для обычной фигуры показывает комментарии, действия и слои с разделителями', () => {
        shapes.set([{ id: 's1', type: 'square' } as never]);
        const { target, onClose } = mountMenu();

        expect(menuButton(target, 'Открыть комментарии')).not.toBeNull();
        expect(menuButton(target, 'Редактировать текст')).not.toBeNull();
        expect(menuButton(target, 'Клонировать')).not.toBeNull();
        expect(menuButton(target, 'Удалить')).not.toBeNull();
        expect(menuButton(target, 'На весь экран')).toBeNull();
        expect(target.querySelectorAll('.separator')).toHaveLength(2);

        menuButton(target, 'Открыть комментарии')?.click();
        expect(mockGroupActionManager.showComments).toHaveBeenCalledWith({ name: 's1' });
        expect(onClose).toHaveBeenCalled();
    });

    it('для image-фигуры показывает просмотр и скачивание, скрывает текст и клон', () => {
        shapes.set([{ id: 's1', type: 'image', img: 'img-1' } as never]);
        const { target, onClose } = mountMenu();

        expect(menuButton(target, 'На весь экран')).not.toBeNull();
        expect(menuButton(target, 'Скачать оригинал')).not.toBeNull();
        expect(menuButton(target, 'Редактировать текст')).toBeNull();
        expect(menuButton(target, 'Клонировать')).toBeNull();
        expect(menuButton(target, 'Удалить')).not.toBeNull();
        expect(mockGetImageUrl).toHaveBeenCalledWith('d1', 'img-1', 'full');
        expect(mockGetImageUrl).toHaveBeenCalledWith('d1', 'img-1', 'download');

        menuButton(target, 'На весь экран')?.click();
        expect(imageViewerUrl).toBeDefined();
        expect(mockGetImageUrl).toHaveBeenCalledWith('d1', 'img-1', 'full');

        menuButton(target, 'Удалить')?.click();
        expect(mockGroupActionManager.deleteObject).toHaveBeenCalledWith({ name: 's1' });
        expect(onClose).toHaveBeenCalled();
        expect(target.querySelectorAll('.separator')).toHaveLength(3);
    });

    it('не путает выбранную фигуру с фигурой из store по другому id', () => {
        shapes.set([{ id: 's1', type: 'image', img: 'img-1' } as never]);
        const { target } = mountMenu({ name: 'other' });

        expect(menuButton(target, 'На весь экран')).toBeNull();
        expect(menuButton(target, 'Редактировать текст')).not.toBeNull();
    });

    it('для VIEW оставляет только комментарии и просмотр', () => {
        shapes.set([{ id: 's1', type: 'square' } as never]);
        const { target } = mountMenu({ permission: 'VIEW' });

        expect(menuButton(target, 'Открыть комментарии')).not.toBeNull();
        expect(menuButton(target, 'Редактировать текст')).toBeNull();
        expect(menuButton(target, 'Удалить')).toBeNull();
        expect(menuButton(target, 'На задний план')).toBeNull();
        expect(target.querySelectorAll('.separator')).toHaveLength(0);
    });

    it('слой перемещает объект по имени группы и закрывает меню', () => {
        shapes.set([{ id: 's1', type: 'square' } as never]);
        const { target, onClose } = mountMenu();

        menuButton(target, 'На задний план')?.click();

        expect(mockCanvasManager.moveObject).toHaveBeenCalledWith('s1', 'back');
        expect(onClose).toHaveBeenCalled();
    });

    it('слой без имени группы ничего не делает', () => {
        const { target, onClose } = mountMenu({ name: '' });

        menuButton(target, 'На задний план')?.click();

        expect(mockCanvasManager.moveObject).not.toHaveBeenCalled();
        expect(onClose).not.toHaveBeenCalled();
    });

    it('клик вне меню закрывает, клик внутри — нет', () => {
        shapes.set([{ id: 's1', type: 'square' } as never]);
        const { target, onClose } = mountMenu();

        menuButton(target, 'Клонировать')?.dispatchEvent(new Event('pointerdown', { bubbles: true }));
        expect(onClose).not.toHaveBeenCalled();

        document.body.dispatchEvent(new Event('pointerdown', { bubbles: true }));
        expect(onClose).toHaveBeenCalled();
    });
});
