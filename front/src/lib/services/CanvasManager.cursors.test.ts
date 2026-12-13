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

describe('CanvasManager upsertCursors', () => {
    beforeEach(() => {
        resetCanvasManagerMocks();
    });

    afterEach(() => {
        vi.restoreAllMocks();
    });

    it('обновляет позицию существующего курсора без пересоздания и поднимает наверх', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const fabricObj: { set: ReturnType<typeof vi.fn>; left: number; top: number } = {
            set: vi.fn((pos: { left: number; top: number }) => {
                fabricObj.left = pos.left;
                fabricObj.top = pos.top;
            }),
            left: 0,
            top: 0,
        };
        mockFabricManager.createRemoteCursor.mockReturnValue(fabricObj);
        const cursor = { user: { id: 'u1', userName: 'alice' }, x: 10, y: 20 };

        manager.upsertCursors([cursor]);
        vi.clearAllMocks();
        manager.upsertCursors([{ ...cursor, x: 50, y: 60 }]);

        expect(fabricObj.set).toHaveBeenCalledWith({ left: 50, top: 60 });
        expect(mockFabricManager.createRemoteCursor).not.toHaveBeenCalled();
        expect(canvas.bringObjectToFront).toHaveBeenCalledWith(fabricObj);

        vi.clearAllMocks();
        manager.upsertCursors([{ ...cursor, x: 50, y: 60 }]);
        expect(fabricObj.set).not.toHaveBeenCalled();
    });

    it('убирает курсор, которого нет в списке, и не трогает остальные', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const alice = { set: vi.fn(), left: 10, top: 20 };
        const bob = { set: vi.fn(), left: 30, top: 40 };
        mockFabricManager.createRemoteCursor.mockReturnValueOnce(alice).mockReturnValueOnce(bob);

        manager.upsertCursors([
            { user: { id: 'u1', userName: 'alice' }, x: 10, y: 20 },
            { user: { id: 'u2', userName: 'bob' }, x: 30, y: 40 },
        ]);
        vi.clearAllMocks();
        manager.upsertCursors([{ user: { id: 'u2', userName: 'bob' }, x: 30, y: 40 }]);

        expect(canvas.remove).toHaveBeenCalledExactlyOnceWith(alice);
        expect(canvas.remove).not.toHaveBeenCalledWith(bob);
        expect(canvas.requestRenderAll).toHaveBeenCalled();
    });

    it('поднимает новый курсор на передний план и при добавлении объектов', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const fabricObj = { set: vi.fn(), left: 0, top: 0 };
        mockFabricManager.createRemoteCursor.mockReturnValue(fabricObj);

        manager.upsertCursors([{ user: { id: 'u1', userName: 'alice' }, x: 10, y: 20 }]);
        expect(canvas.bringObjectToFront).toHaveBeenCalledWith(fabricObj);

        vi.clearAllMocks();
        const handler = manager.bringCursorsToFront as () => void;
        handler();
        expect(canvas.bringObjectToFront).toHaveBeenCalledWith(fabricObj);
    });
});
