// @vitest-environment jsdom
import { describe, it, expect, vi, afterEach } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';

const {
    mockCanvasManager,
    mockAutoSaveService,
    mockCoordinatesManager,
    mockViewportManager,
    mockTextEditorManager,
    mockCommentBadgeManager,
    mockExporterManager,
    mockHistoryManager,
    mockTutorialService,
    MockFabricCanvas,
    MockFabricObject,
    MockFabricActiveSelection,
} = vi.hoisted(() => {
    class CanvasStub {
        upperCanvasEl: HTMLCanvasElement;
        backgroundColor = '';
        on = vi.fn();
        dispose = vi.fn();
        requestRenderAll = vi.fn();

        constructor(element: HTMLCanvasElement) {
            this.upperCanvasEl = element;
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
import { connections, cursors, drawingMode, shapes } from '../stores';

const mounted: { component: ReturnType<typeof mount>; target: HTMLElement }[] = [];

afterEach(() => {
    for (const { component, target } of mounted.splice(0)) {
        unmount(component);
        target.remove();
    }
    document.body.innerHTML = '';
    shapes.set([]);
    connections.set([]);
    cursors.set([]);
    drawingMode.set('select');
});

describe('Canvas.svelte', () => {
    it('снимает подписки на сторы при уничтожении', async () => {
        const target = document.createElement('div');
        document.body.appendChild(target);

        const component = mount(Canvas, {
            target,
            props: { currentDiagramId: 'd1', diagramInfo: null },
        });
        mounted.push({ component, target });
        flushSync();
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
    });
});
