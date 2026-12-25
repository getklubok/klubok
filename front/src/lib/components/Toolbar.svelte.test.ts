// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';

const { mockCanvasManager, mockExporterManager, mockHistoryManager } = vi.hoisted(() => ({
    mockCanvasManager: { expandPage: vi.fn(), uploadImage: vi.fn() },
    mockExporterManager: { toPNG: vi.fn(), toFile: vi.fn() },
    mockHistoryManager: { undo: vi.fn(), redo: vi.fn() },
}));

vi.mock('../services/CanvasManager', () => ({ canvasManager: mockCanvasManager }));
vi.mock('../services/ExporterManager', () => ({ exporterManager: mockExporterManager }));
vi.mock('../services/HistoryManager', () => ({ historyManager: mockHistoryManager }));

import Toolbar from './Toolbar.svelte';
import { canRedo, canUndo, drawingMode, type DrawingMode } from '../stores';

const mounted: { component: ReturnType<typeof mount>; target: HTMLElement }[] = [];

function mountToolbar(permission: string | null = 'OWNER') {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(Toolbar, { target, props: { permission: permission as never } });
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

function activeTitles(target: HTMLElement): Array<string | null> {
    return [...target.querySelectorAll<HTMLButtonElement>('button.active')].map((b) => b.title);
}

describe('Toolbar.svelte', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        drawingMode.set('select');
        canUndo.set(false);
        canRedo.set(false);
    });

    afterEach(() => {
        unmountAll();
        drawingMode.set('select');
        canUndo.set(false);
        canRedo.set(false);
    });

    it.each<{ mode: DrawingMode; title: string }>([
        { mode: 'select', title: 'Выбор' },
        { mode: 'pan', title: 'Рука: Панорамирование' },
        { mode: 'square', title: 'Квадрат' },
        { mode: 'ellipse', title: 'Круг' },
        { mode: 'diamond', title: 'Ромб' },
        { mode: 'box', title: 'Контейнер' },
        { mode: 'text', title: 'Текст' },
        { mode: 'arrow', title: 'Стрелка' },
    ])('режим $mode активирует только кнопку «$title»', ({ mode, title }) => {
        const { target } = mountToolbar();
        drawingMode.set(mode);
        flushSync();

        expect(activeTitles(target)).toEqual([title]);
    });

    it('клик по кнопке меняет drawingMode', () => {
        const { target } = mountToolbar();

        target.querySelector<HTMLButtonElement>('button[title="Квадрат"]')?.click();
        flushSync();
        expect(drawingMode).toBeDefined();
        expect(activeTitles(target)).toEqual(['Квадрат']);
    });

    it('для VIEW скрывает инструменты создания и undo/redo', () => {
        const { target } = mountToolbar('VIEW');

        expect(target.querySelector('button[title="Квадрат"]')).toBeNull();
        expect(target.querySelector('button[title="Отменить (Ctrl+Z)"]')).toBeNull();
        expect(target.querySelector('button[title="Выбор"]')).not.toBeNull();
        expect(target.querySelector('button[title="Экспорт в PNG"]')).not.toBeNull();
    });

    it('кнопки undo/redo учитывают canUndo/canRedo и вызывают историю', () => {
        const { target } = mountToolbar();
        const undo = target.querySelector<HTMLButtonElement>('button[title="Отменить (Ctrl+Z)"]')!;
        const redo = target.querySelector<HTMLButtonElement>('button[title="Вернуть (Ctrl+Shift+Z)"]')!;
        expect(undo.disabled).toBe(true);
        expect(redo.disabled).toBe(true);

        canUndo.set(true);
        canRedo.set(true);
        flushSync();
        expect(undo.disabled).toBe(false);
        expect(redo.disabled).toBe(false);

        undo.click();
        redo.click();
        expect(mockHistoryManager.undo).toHaveBeenCalled();
        expect(mockHistoryManager.redo).toHaveBeenCalled();
    });

    it('кнопки расширения, экспорта и загрузки изображения вызывают сервисы', () => {
        const { target } = mountToolbar();

        target.querySelector<HTMLButtonElement>('button[title="Расширить влево"]')?.click();
        target.querySelector<HTMLButtonElement>('button[title="Расширить вверх"]')?.click();
        target.querySelector<HTMLButtonElement>('button[title="Расширить вниз"]')?.click();
        target.querySelector<HTMLButtonElement>('button[title="Расширить вправо"]')?.click();
        expect(mockCanvasManager.expandPage).toHaveBeenCalledWith('left');
        expect(mockCanvasManager.expandPage).toHaveBeenCalledWith('top');
        expect(mockCanvasManager.expandPage).toHaveBeenCalledWith('bottom');
        expect(mockCanvasManager.expandPage).toHaveBeenCalledWith('right');

        target.querySelector<HTMLButtonElement>('button[title="Экспорт в PNG"]')?.click();
        target.querySelector<HTMLButtonElement>('button[title="Экспорт в файл"]')?.click();
        expect(mockExporterManager.toPNG).toHaveBeenCalled();
        expect(mockExporterManager.toFile).toHaveBeenCalled();

        const input = target.querySelector<HTMLInputElement>('input[type="file"]')!;
        const file = new File(['x'], 'a.png', { type: 'image/png' });
        Object.defineProperty(input, 'files', { value: [file], configurable: true });
        input.dispatchEvent(new Event('change', { bubbles: true }));
        expect(mockCanvasManager.uploadImage).toHaveBeenCalledWith(file);
    });
});
