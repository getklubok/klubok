// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

vi.mock('./FabricManager', async () => ({
    fabricManager: (await import('./CanvasManager.test.helpers')).mockFabricManager,
}));
vi.mock('./ShapeStoreManager', async () => ({
    shapeStoreManager: (await import('./CanvasManager.test.helpers')).mockShapeStoreManager,
}));
vi.mock('./ConnectionStoreManager', async () => ({
    connectionStoreManager: (await import('./CanvasManager.test.helpers')).mockConnectionStoreManager,
}));
vi.mock('./CommentBadgeManager', async () => ({
    commentBadgeManager: (await import('./CanvasManager.test.helpers')).mockCommentBadgeManager,
}));
vi.mock('./ControlsManager', async () => ({
    controlsManager: (await import('./CanvasManager.test.helpers')).mockControlsManager,
}));
vi.mock('./WebSocketManager', async () => ({
    webSocketManager: (await import('./CanvasManager.test.helpers')).mockWebSocketManager,
}));
vi.mock('./AutoSaveService', async () => ({
    autoSaveService: (await import('./CanvasManager.test.helpers')).mockAutoSaveService,
}));
vi.mock('./CoordinatesManager', async () => ({
    coordinatesManager: (await import('./CanvasManager.test.helpers')).mockCoordinatesManager,
}));
vi.mock('./ViewportManager', async () => ({
    viewportManager: (await import('./CanvasManager.test.helpers')).mockViewportManager,
}));
vi.mock('./HistoryManager', async () => ({
    historyManager: (await import('./CanvasManager.test.helpers')).mockHistoryManager,
}));
vi.mock('./TextEditorManager', async () => ({
    textEditorManager: (await import('./CanvasManager.test.helpers')).mockTextEditorManager,
}));
vi.mock('../stores', async () => ({ ...(await import('./CanvasManager.test.helpers')).mockStores }));

import { mockFabricManager, makeCanvas, makeDeps, resetCanvasManagerMocks } from './CanvasManager.test.helpers';
import { CanvasManager as CanvasManagerClass } from './CanvasManager';

describe('CanvasManager', () => {
    beforeEach(() => {
        resetCanvasManagerMocks();
    });

    afterEach(() => {
        vi.restoreAllMocks();
    });

    describe('recolorAll', () => {
        it('ничего не делает если canvas не задан', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);

            manager.recolorAll(true);

            expect(mockFabricManager.applyThemeColor).not.toHaveBeenCalled();
        });

        it('применяет тёмные canvas-контролы выделения в тёмной теме', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.recolorAll(true);

            expect(canvas.selectionColor).toBe('rgba(255,255,255,0.2)');
            expect(canvas.selectionBorderColor).toBe('#fff');
        });

        it('применяет светлые canvas-контролы выделения в светлой теме', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.recolorAll(false);

            expect(canvas.selectionColor).toBe('rgba(0,0,0,0.1)');
            expect(canvas.selectionBorderColor).toBe('#333');
        });

        it('применяет тему к рамке активного мультивыделения', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const selection = { type: 'activeselection' };
            canvas.getActiveObject = vi.fn().mockReturnValue(selection);

            manager.recolorAll(true);

            expect(mockFabricManager.applySelectionControlsTheme).toHaveBeenCalledWith(selection, true);
        });

        it('перекрашивает children групп-коннекций', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const line = { type: 'polyline', stroke: '#000' };
            const arrowHead = { type: 'triangle', fill: '#000' };
            const conn = {
                type: 'group',
                isConnection: true,
                forEachObject: (fn: (o: unknown) => void) => {
                    fn(line);
                    fn(arrowHead);
                },
            };
            canvas.getObjects = vi.fn().mockReturnValue([conn]);

            manager.recolorAll(true);

            expect(mockFabricManager.applyThemeColor).toHaveBeenCalledTimes(2);
            expect(mockFabricManager.applyThemeColor).toHaveBeenCalledWith(line, true);
            expect(mockFabricManager.applyThemeColor).toHaveBeenCalledWith(arrowHead, true);
            expect(mockFabricManager.applySelectionControlsTheme).toHaveBeenCalledWith(conn, true);
            expect(canvas.requestRenderAll).toHaveBeenCalled();
        });

        it('перекрашивает children обычных групп', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const shape = { type: 'rect', fill: '#fff', stroke: '#000' };
            const text = { type: 'i-text', fill: '#000' };
            const group = {
                type: 'group',
                isConnection: false,
                forEachObject: (fn: (o: unknown) => void) => {
                    fn(shape);
                    fn(text);
                },
            };
            canvas.getObjects = vi.fn().mockReturnValue([group]);

            manager.recolorAll(false);

            expect(mockFabricManager.applyThemeColor).toHaveBeenCalledTimes(2);
            expect(mockFabricManager.applyThemeColor).toHaveBeenCalledWith(shape, false);
            expect(mockFabricManager.applyThemeColor).toHaveBeenCalledWith(text, false);
            expect(mockFabricManager.applySelectionControlsTheme).toHaveBeenCalledWith(group, false);
        });

        it('перекрашивает одиночные объекты и children групп', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const badgeCircle = { type: 'circle', fill: '#333', stroke: '#fff' };
            const badgeText = { type: 'text', fill: '#fff' };
            const badge = {
                type: 'group',
                isConnection: false,
                forEachObject: (fn: (o: unknown) => void) => {
                    fn(badgeCircle);
                    fn(badgeText);
                },
            };
            const single = { type: 'circle', fill: '#333', stroke: '#fff' };
            canvas.getObjects = vi.fn().mockReturnValue([badge, single]);

            manager.recolorAll(true);

            expect(mockFabricManager.applyThemeColor).toHaveBeenCalledTimes(3);
            expect(mockFabricManager.applyThemeColor).toHaveBeenCalledWith(badgeCircle, true);
            expect(mockFabricManager.applyThemeColor).toHaveBeenCalledWith(badgeText, true);
            expect(mockFabricManager.applyThemeColor).toHaveBeenCalledWith(single, true);
            expect(mockFabricManager.applySelectionControlsTheme).toHaveBeenCalledWith(badge, true);
        });
    });
});
