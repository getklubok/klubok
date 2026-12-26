// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';

const {
    mockCanvasManager,
    mockAutoSaveService,
    mockCoordinatesManager,
    mockViewportManager,
    mockTextEditorManager,
    mockCommentBadgeManager,
    mockExporterManager,
    mockGroupActionManager,
    mockHistoryManager,
    mockTutorialService,
    MockFabricCanvas,
    MockFabricObject,
    MockFabricActiveSelection,
} = vi.hoisted(() => {
    class CanvasStub {
        static instances: CanvasStub[] = [];
        upperCanvasEl: HTMLCanvasElement;
        backgroundColor = '';
        on = vi.fn();
        dispose = vi.fn();
        requestRenderAll = vi.fn();
        getScenePoint = vi.fn(() => ({ x: 10, y: 20 }));
        options: Record<string, unknown> = {};

        constructor(element: HTMLCanvasElement, options: Record<string, unknown> = {}) {
            this.upperCanvasEl = element;
            this.options = options;
            CanvasStub.instances.push(this);
        }
    }

    class FabricObjectStub {}

    class ActiveSelectionStub {
        static ownDefaults = { hasControls: true, hasBorders: false };
    }

    return {
        mockCanvasManager: {
            onMouseDown: vi.fn(),
            onMouseDownBefore: vi.fn(),
            onMouseMove: vi.fn(),
            onMouseUp: vi.fn(),
            onMouseWheel: vi.fn(),
            onDoubleClick: vi.fn(),
            onSelectionCreated: vi.fn(),
            onSelectionUpdated: vi.fn(),
            onSelectionCleared: vi.fn(),
            bringCursorsToFront: vi.fn(),
            onObjectMoving: vi.fn(),
            onObjectScaling: vi.fn(),
            onObjectModified: vi.fn(),
            onContextMenu: vi.fn(),
            init: vi.fn(),
            setTemporaryPan: vi.fn(),
            reset: vi.fn(),
            setDiagramInfo: vi.fn(),
            setCurrentDrawingMode: vi.fn(),
            upsertCursors: vi.fn(),
            recolorAll: vi.fn(),
            uploadImage: vi.fn(),
        },
        mockAutoSaveService: {
            setDiagramId: vi.fn(),
            triggerAutoSave: vi.fn(),
        },
        mockCoordinatesManager: {
            setCanvas: vi.fn(),
            update: vi.fn(),
        },
        mockViewportManager: {
            setCanvas: vi.fn(),
        },
        mockTextEditorManager: {
            setCanvas: vi.fn(),
            finishEditing: vi.fn(),
            isEditing: false,
        },
        mockCommentBadgeManager: {
            setCanvas: vi.fn(),
        },
        mockExporterManager: {
            setCanvas: vi.fn(),
        },
        mockGroupActionManager: {
            deleteObject: vi.fn().mockResolvedValue(undefined),
        },
        mockHistoryManager: {
            undo: vi.fn(),
            redo: vi.fn(),
        },
        mockTutorialService: {
            stop: vi.fn(),
            maybeStart: vi.fn(),
        },
        MockFabricCanvas: CanvasStub,
        MockFabricObject: FabricObjectStub,
        MockFabricActiveSelection: ActiveSelectionStub,
    };
});

vi.mock('fabric/es', () => ({
    Canvas: MockFabricCanvas,
    FabricObject: MockFabricObject,
    ActiveSelection: MockFabricActiveSelection,
    Group: class {},
}));

vi.mock('../services/CanvasManager', () => ({ canvasManager: mockCanvasManager }));
vi.mock('../services/AutoSaveService', () => ({ autoSaveService: mockAutoSaveService }));
vi.mock('../services/CoordinatesManager', () => ({ coordinatesManager: mockCoordinatesManager }));
vi.mock('../services/ViewportManager', () => ({ viewportManager: mockViewportManager }));
vi.mock('../services/TextEditorManager', () => ({ textEditorManager: mockTextEditorManager }));
vi.mock('../services/CommentBadgeManager', () => ({ commentBadgeManager: mockCommentBadgeManager }));
vi.mock('../services/ExporterManager', () => ({ exporterManager: mockExporterManager }));
vi.mock('../services/GroupActionManager', () => ({ groupActionManager: mockGroupActionManager }));
vi.mock('../services/HistoryManager', () => ({ historyManager: mockHistoryManager }));
vi.mock('../services/TutorialService', () => ({ tutorialService: mockTutorialService }));

// Дочерние компоненты не нужны для проверки подписок — заменяем пустыми.
vi.mock('./Title.svelte', () => ({ default: vi.fn() }));
vi.mock('./Toolbar.svelte', () => ({ default: vi.fn() }));
vi.mock('./StatusBar.svelte', () => ({ default: vi.fn() }));
vi.mock('./Tools.svelte', () => ({ default: vi.fn() }));
vi.mock('./Comments.svelte', () => ({ default: vi.fn() }));
vi.mock('./DebugPanel.svelte', () => ({ default: vi.fn() }));
vi.mock('./GroupPanel.svelte', () => ({ default: vi.fn() }));
vi.mock('./ContextMenu.svelte', () => ({ default: vi.fn() }));
vi.mock('./ImageViewer.svelte', () => ({ default: vi.fn() }));

import Canvas from './Canvas.svelte';
import { connections, cursors, drawingMode, selectedObject, shapes } from '../stores';
import { themeStore } from '../stores/theme';

const mounted: { component: ReturnType<typeof mount>; target: HTMLElement }[] = [];

type CanvasInstance = InstanceType<typeof MockFabricCanvas>;

function lastCanvas(): CanvasInstance {
    const instances = (MockFabricCanvas as unknown as { instances: CanvasInstance[] }).instances;
    return instances[instances.length - 1];
}

function mountCanvas(
    diagramInfo: { id: string; title: string; permission: string } | null = {
        id: 'd1',
        title: 't',
        permission: 'EDIT',
    },
) {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(Canvas, {
        target,
        props: { currentDiagramId: 'd1', diagramInfo: diagramInfo as never },
    });
    mounted.push({ component, target });
    flushSync();
    return { component, target };
}

beforeEach(() => {
    vi.clearAllMocks();
    mockTextEditorManager.isEditing = false;
    themeStore.set('light');
    document.documentElement.style.setProperty('--diagram-bg', '');
});

afterEach(() => {
    for (const { component, target } of mounted.splice(0)) {
        unmount(component);
        target.remove();
    }
    document.body.innerHTML = '';
    shapes.set([]);
    connections.set([]);
    cursors.set([]);
    selectedObject.set(null);
    drawingMode.set('select');
    themeStore.set('system');
    vi.restoreAllMocks();
});

describe('Canvas.svelte', () => {
    it('снимает подписки на сторы при уничтожении', async () => {
        const { component, target } = mountCanvas(null);
        await tick();

        const autoSaveCalls = mockAutoSaveService.triggerAutoSave.mock.calls.length;
        const modeCalls = mockCanvasManager.setCurrentDrawingMode.mock.calls.length;
        const cursorCalls = mockCanvasManager.upsertCursors.mock.calls.length;

        unmount(component);
        mounted.splice(0, 1);
        target.remove();
        flushSync();

        // После уничтожения компонента изменения сторов не должны доходить до его обработчиков
        shapes.set([]);
        connections.set([]);
        cursors.set([]);
        drawingMode.set('select');
        await tick();

        expect(mockAutoSaveService.triggerAutoSave).toHaveBeenCalledTimes(autoSaveCalls);
        expect(mockCanvasManager.setCurrentDrawingMode).toHaveBeenCalledTimes(modeCalls);
        expect(mockCanvasManager.upsertCursors).toHaveBeenCalledTimes(cursorCalls);
        expect(mockCanvasManager.setTemporaryPan).toHaveBeenLastCalledWith(false);
    });

    it('инициализирует canvas с selection/stateful и настройками прототипов', () => {
        mountCanvas();

        const proto = MockFabricObject as unknown as { prototype: Record<string, unknown> };
        expect(proto.prototype.lockRotation).toBe(true);
        expect(proto.prototype.originX).toBe('center');
        expect(proto.prototype.originY).toBe('center');

        const selection = MockFabricActiveSelection as unknown as { ownDefaults: Record<string, unknown> };
        expect(selection.ownDefaults.hasControls).toBe(false);
        expect(selection.ownDefaults.hasBorders).toBe(true);

        expect(lastCanvas().options).toMatchObject({ selection: true, stateful: true });
    });

    it('использует CSS-переменную --diagram-bg и fallback #ffffff', () => {
        mountCanvas();
        expect(lastCanvas().backgroundColor).toBe('#ffffff');

        document.documentElement.style.setProperty('--diagram-bg', '#123456');
        themeStore.set('dark');
        flushSync();
        expect(lastCanvas().backgroundColor).toBe('#123456');
    });

    it('перекрашивает объекты под выбранную тему', () => {
        mountCanvas();
        mockCanvasManager.recolorAll.mockClear();

        themeStore.set('dark');
        flushSync();
        expect(mockCanvasManager.recolorAll).toHaveBeenLastCalledWith(true);

        themeStore.set('light');
        flushSync();
        expect(mockCanvasManager.recolorAll).toHaveBeenLastCalledWith(false);
    });

    it('Ctrl+Z вызывает undo, Shift+Z и Ctrl+Y — redo', () => {
        mountCanvas();

        window.dispatchEvent(new KeyboardEvent('keydown', { code: 'KeyZ', ctrlKey: true, cancelable: true }));
        expect(mockHistoryManager.undo).toHaveBeenCalledTimes(1);

        window.dispatchEvent(new KeyboardEvent('keydown', { code: 'KeyZ', ctrlKey: true, shiftKey: true }));
        expect(mockHistoryManager.redo).toHaveBeenCalledTimes(1);

        window.dispatchEvent(new KeyboardEvent('keydown', { code: 'KeyY', metaKey: true }));
        expect(mockHistoryManager.redo).toHaveBeenCalledTimes(2);
    });

    it('обрабатывает undo, когда у события keydown target=null', () => {
        const addSpy = vi.spyOn(window, 'addEventListener');
        mountCanvas();

        const keydown = addSpy.mock.calls.find(([type]) => type === 'keydown')?.[1] as (event: KeyboardEvent) => void;
        expect(keydown).toBeDefined();
        const event = {
            code: 'KeyZ',
            ctrlKey: true,
            target: null,
            preventDefault: vi.fn(),
        } as unknown as KeyboardEvent;

        keydown(event);

        expect(mockHistoryManager.undo).toHaveBeenCalledTimes(1);
        expect(event.preventDefault).toHaveBeenCalled();
    });
    it('не реагирует на undo для чужих клавиш, с Alt и без прав', () => {
        mountCanvas();

        window.dispatchEvent(new KeyboardEvent('keydown', { code: 'KeyX', ctrlKey: true }));
        window.dispatchEvent(new KeyboardEvent('keydown', { code: 'KeyZ', ctrlKey: true, altKey: true }));
        expect(mockHistoryManager.undo).not.toHaveBeenCalled();

        unmountAll();
        mountCanvas({ id: 'd1', title: 't', permission: 'VIEW' });
        window.dispatchEvent(new KeyboardEvent('keydown', { code: 'KeyZ', ctrlKey: true }));
        expect(mockHistoryManager.undo).not.toHaveBeenCalled();
    });

    it('не реагирует на undo при редактировании текста или editable-цели', () => {
        mountCanvas();

        const input = document.createElement('input');
        document.body.appendChild(input);
        input.dispatchEvent(new KeyboardEvent('keydown', { code: 'KeyZ', ctrlKey: true, bubbles: true }));
        const textarea = document.createElement('textarea');
        document.body.appendChild(textarea);
        textarea.dispatchEvent(new KeyboardEvent('keydown', { code: 'KeyZ', ctrlKey: true, bubbles: true }));
        const select = document.createElement('select');
        document.body.appendChild(select);
        select.dispatchEvent(new KeyboardEvent('keydown', { code: 'KeyZ', ctrlKey: true, bubbles: true }));
        const editable = document.createElement('div');
        Object.defineProperty(editable, 'isContentEditable', { value: true });
        document.body.appendChild(editable);
        editable.dispatchEvent(new KeyboardEvent('keydown', { code: 'KeyZ', ctrlKey: true, bubbles: true }));
        expect(mockHistoryManager.undo).not.toHaveBeenCalled();

        mockTextEditorManager.isEditing = true;
        window.dispatchEvent(new KeyboardEvent('keydown', { code: 'KeyZ', ctrlKey: true }));
        expect(mockHistoryManager.undo).not.toHaveBeenCalled();
    });

    it('Delete удаляет выбранный объект с учётом прав и редактирования', () => {
        mountCanvas();
        const group = { type: 'group', name: 'shape-1' };
        selectedObject.set({ name: 'shape-1', object: group } as never);

        window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Delete' }));
        expect(mockGroupActionManager.deleteObject).toHaveBeenCalledWith(group);

        // Нет выбранного объекта / повтор / редактирование текста / editable-цель — игнор.
        mockGroupActionManager.deleteObject.mockClear();
        selectedObject.set(null);
        window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Delete' }));
        selectedObject.set({ name: 'shape-1', object: group } as never);
        window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Delete', repeat: true }));
        mockTextEditorManager.isEditing = true;
        window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Delete' }));
        mockTextEditorManager.isEditing = false;
        const input = document.createElement('input');
        document.body.appendChild(input);
        input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Delete', bubbles: true }));
        expect(mockGroupActionManager.deleteObject).not.toHaveBeenCalled();

        // VIEW не может удалять.
        unmountAll();
        mountCanvas({ id: 'd1', title: 't', permission: 'VIEW' });
        selectedObject.set({ name: 'shape-1', object: group } as never);
        window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Delete' }));
        expect(mockGroupActionManager.deleteObject).not.toHaveBeenCalled();
    });

    it('Space при наведении на canvas включает временный pan, keyup/blur выключают', () => {
        mountCanvas();
        const upperCanvas = lastCanvas().upperCanvasEl;
        vi.spyOn(upperCanvas, 'matches').mockReturnValue(true);

        const down = new KeyboardEvent('keydown', { code: 'Space', bubbles: true, cancelable: true });
        window.dispatchEvent(down);
        expect(mockCanvasManager.setTemporaryPan).toHaveBeenCalledWith(true);
        expect(down.defaultPrevented).toBe(true);

        window.dispatchEvent(new KeyboardEvent('keyup', { code: 'Space' }));
        expect(mockCanvasManager.setTemporaryPan).toHaveBeenLastCalledWith(false);

        mockCanvasManager.setTemporaryPan.mockClear();
        window.dispatchEvent(new KeyboardEvent('keyup', { code: 'KeyA' }));
        expect(mockCanvasManager.setTemporaryPan).not.toHaveBeenCalled();

        window.dispatchEvent(new Event('blur'));
        expect(mockCanvasManager.setTemporaryPan).toHaveBeenLastCalledWith(false);
    });

    it('Space не включает pan без hover, при repeat и для других клавиш', () => {
        mountCanvas();
        const upperCanvas = lastCanvas().upperCanvasEl;
        const matches = vi.spyOn(upperCanvas, 'matches').mockReturnValue(true);

        window.dispatchEvent(new KeyboardEvent('keydown', { code: 'KeyA' }));
        window.dispatchEvent(new KeyboardEvent('keydown', { code: 'Space', repeat: true }));
        expect(mockCanvasManager.setTemporaryPan).not.toHaveBeenCalled();

        matches.mockReturnValue(false);
        window.dispatchEvent(new KeyboardEvent('keydown', { code: 'Space' }));
        expect(mockCanvasManager.setTemporaryPan).not.toHaveBeenCalled();
    });

    it('drag&drop загружает файл в точку курсора и учитывает права', () => {
        const { target } = mountCanvas();
        const container = target.querySelector<HTMLElement>('#canvas-container')!;
        const file = new File(['x'], 'a.png', { type: 'image/png' });

        const dragOver = new Event('dragover', { bubbles: true, cancelable: true });
        container.dispatchEvent(dragOver);
        expect(dragOver.defaultPrevented).toBe(true);

        const drop = new Event('drop', { bubbles: true, cancelable: true });
        Object.defineProperty(drop, 'dataTransfer', { value: { files: [file] } });
        container.dispatchEvent(drop);
        expect(drop.defaultPrevented).toBe(true);
        expect(mockCanvasManager.uploadImage).toHaveBeenCalledWith(file, { x: 10, y: 20 });

        mockCanvasManager.uploadImage.mockClear();
        const emptyDrop = new Event('drop', { bubbles: true, cancelable: true });
        Object.defineProperty(emptyDrop, 'dataTransfer', { value: { files: [] } });
        container.dispatchEvent(emptyDrop);
        expect(mockCanvasManager.uploadImage).not.toHaveBeenCalled();

        unmountAll();
        const view = mountCanvas({ id: 'd1', title: 't', permission: 'VIEW' });
        const viewContainer = view.target.querySelector<HTMLElement>('#canvas-container')!;
        const deniedDrop = new Event('drop', { bubbles: true, cancelable: true });
        Object.defineProperty(deniedDrop, 'dataTransfer', { value: { files: [file] } });
        viewContainer.dispatchEvent(deniedDrop);
        expect(mockCanvasManager.uploadImage).not.toHaveBeenCalled();
    });
});

function unmountAll() {
    for (const { component, target } of mounted.splice(0)) {
        unmount(component);
        target.remove();
    }
    document.body.innerHTML = '';
    flushSync();
}
