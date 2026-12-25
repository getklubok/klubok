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

import {
    mockShapeStoreManager,
    mockConnectionStoreManager,
    mockCommentBadgeManager,
    mockHistoryManager,
    makeCanvas,
    makeDeps,
    makeShape,
    makeDiagramInfo,
    makeScalingGroup,
    snapScaling,
    resetCanvasManagerMocks,
} from './CanvasManager.test.helpers';
import { CanvasManager as CanvasManagerClass } from './CanvasManager';

describe('CanvasManager', () => {
    beforeEach(() => {
        resetCanvasManagerMocks();
    });

    afterEach(() => {
        vi.restoreAllMocks();
    });

    describe('onObjectMoving (мультивыделение)', () => {
        it('привязывает выделение к сетке и обновляет связи фигур', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const child = { type: 'group', name: 's1' };
            const selection = {
                type: 'activeselection',
                left: 13,
                top: 7,
                width: 100,
                height: 100,
                scaleX: 1,
                scaleY: 1,
                getObjects: vi.fn().mockReturnValue([child]),
            };

            manager.onObjectMoving({ target: selection });

            expect(selection.left).toBe(10);
            expect(selection.top).toBe(10);
            expect(mockConnectionStoreManager.getByShapeId).toHaveBeenCalledWith('s1');
            expect(mockCommentBadgeManager.updatePosition).toHaveBeenCalledWith(child);
        });
    });

    describe('onObjectModified (одиночная фигура)', () => {
        it('сохраняет геометрию фигуры в store, включая нулевые координаты', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const shape = makeShape({
                id: 's1',
                left: 100,
                top: 100,
                width: 100,
                height: 100,
                scaleX: 1,
                scaleY: 1,
            });
            mockShapeStoreManager.getById.mockReturnValue(shape);
            const obj = {
                type: 'group',
                name: 's1',
                shapeType: 'square',
                left: 0,
                top: 0,
                width: 200,
                height: 150,
                scaleX: 2,
                scaleY: 3,
                getObjects: () => [{ type: 'square', left: 0, top: 0, width: 200, height: 150, scaleX: 1, scaleY: 1 }],
            };

            manager.onObjectModified({ target: obj });

            expect(mockHistoryManager.run).toHaveBeenCalledWith('update-shape', expect.any(Function));
            expect(mockShapeStoreManager.update).toHaveBeenCalledWith(
                expect.objectContaining({
                    id: 's1',
                    left: 0,
                    top: 0,
                    width: 200,
                    height: 150,
                    scaleX: 2,
                    scaleY: 3,
                }),
            );
        });

        it('сохраняет прежние поля shape если у fabric-объекта они undefined', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);

            const shape = makeShape({
                id: 's1',
                left: 11,
                top: 22,
                width: 33,
                height: 44,
                scaleX: 5,
                scaleY: 6,
            });
            mockShapeStoreManager.getById.mockReturnValue(shape);
            const obj = {
                type: 'group',
                name: 's1',
                shapeType: 'square',
                left: undefined,
                top: undefined,
                width: undefined,
                height: undefined,
                scaleX: undefined,
                scaleY: undefined,
                getObjects: () => [{ type: 'square', left: 0, top: 0, width: 10, height: 10, scaleX: 1, scaleY: 1 }],
            };

            manager.onObjectModified({ target: obj });

            expect(mockShapeStoreManager.update).toHaveBeenCalledWith(
                expect.objectContaining({
                    id: 's1',
                    left: 11,
                    top: 22,
                    width: 33,
                    height: 44,
                    scaleX: 5,
                    scaleY: 6,
                }),
            );
        });

        it('не обновляет store если shape не найдена', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            mockShapeStoreManager.getById.mockReturnValue(undefined);
            const obj = {
                type: 'group',
                name: 'missing',
                shapeType: 'square',
                left: 1,
                top: 2,
                width: 3,
                height: 4,
                scaleX: 1,
                scaleY: 1,
                getObjects: () => [{ type: 'square', left: 0, top: 0, width: 3, height: 4, scaleX: 1, scaleY: 1 }],
            };

            manager.onObjectModified({ target: obj });

            expect(mockShapeStoreManager.getById).toHaveBeenCalledWith('missing');
            expect(mockHistoryManager.run).not.toHaveBeenCalled();
            expect(mockShapeStoreManager.update).not.toHaveBeenCalled();
            expect(mockCommentBadgeManager.updatePosition).toHaveBeenCalledWith(obj);
        });

        it('игнорирует не-фигуру', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.onObjectModified({ target: { type: 'rect', left: 1, top: 1 } });

            expect(mockShapeStoreManager.getById).not.toHaveBeenCalled();
            expect(mockHistoryManager.run).not.toHaveBeenCalled();
        });
    });

    describe('onObjectModified (мультивыделение)', () => {
        it('сохраняет абсолютные координаты всех фигур выделения', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const childA = { type: 'group', name: 's1', getXY: () => ({ x: 40, y: 60 }) };
            const childB = { type: 'group', name: 's2', getXY: () => ({ x: 80, y: 100 }) };
            const selection = {
                type: 'activeselection',
                getObjects: vi.fn().mockReturnValue([childA, childB]),
            };
            mockShapeStoreManager.getById.mockImplementation((id: string) => makeShape({ id: id, left: 0, top: 0 }));

            manager.onObjectModified({ target: selection });

            expect(mockShapeStoreManager.update).toHaveBeenCalledWith(
                expect.objectContaining({ id: 's1', left: 40, top: 60 }),
            );
            expect(mockShapeStoreManager.update).toHaveBeenCalledWith(
                expect.objectContaining({ id: 's2', left: 80, top: 100 }),
            );
            expect(mockConnectionStoreManager.getByShapeId).toHaveBeenCalledWith('s1');
            expect(mockConnectionStoreManager.getByShapeId).toHaveBeenCalledWith('s2');
        });

        it('игнорирует элементы выделения, не являющиеся фигурами', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const connection = { type: 'group', isConnection: true };
            const selection = {
                type: 'activeselection',
                getObjects: vi.fn().mockReturnValue([connection]),
            };

            manager.onObjectModified({ target: selection });

            expect(mockShapeStoreManager.update).not.toHaveBeenCalled();
        });
    });

    describe('ручки изменения размера', () => {
        it('у изображения оставляет углы и запрещает отражение', () => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());
            manager.setDiagramInfo(makeDiagramInfo());

            const group = manager.upsertShape(makeShape({ type: 'image' }));

            expect(Object.keys(group?.controls ?? {}).sort()).toEqual(['bl', 'br', 'mb', 'ml', 'mr', 'mt', 'tl', 'tr']);
            expect(group?.lockScalingFlip).toBe(true);
            expect(group?.noScaleCache).toBe(false);
        });

        it('у остальных фигур оставляет только стороны', () => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());
            manager.setDiagramInfo(makeDiagramInfo());

            const group = manager.upsertShape(makeShape({ type: 'square' }));

            expect(Object.keys(group?.controls ?? {}).sort()).toEqual(['mb', 'ml', 'mr', 'mt']);
        });

        it('без прав на редактирование убирает все ручки', () => {
            const manager = new CanvasManagerClass(makeDeps({ hasPermission: vi.fn().mockReturnValue(false) }));
            manager.init(makeCanvas());
            manager.setDiagramInfo(makeDiagramInfo());

            const group = manager.upsertShape(makeShape({ type: 'image' }));

            expect(group?.controls).toEqual({});
            expect(group?.lockMovementX).toBe(true);
            expect(group?.lockMovementY).toBe(true);
        });
    });

    describe('snapToGridObj (image)', () => {
        it('подгоняет рамку и preview под новый размер группы', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            manager.init(makeCanvas());

            const frame = { type: 'rect', width: 320, height: 180, set: vi.fn() };
            const text = { type: 'i-text', width: 10, scaleX: 1, set: vi.fn() };
            const preview = {
                type: 'image',
                width: 1600,
                height: 900,
                getOriginalSize: () => ({ width: 1600, height: 900 }),
                set: vi.fn(),
            };
            const group = {
                type: 'group',
                name: 'img-1',
                shapeType: 'image',
                left: 200,
                top: 200,
                width: 320,
                height: 180,
                scaleX: 2,
                scaleY: 2,
                __corner: 'br',
                item: vi.fn((index: number) => [frame, text, preview][index]),
                getObjects: vi.fn().mockReturnValue([frame, text, preview]),
                set: vi.fn(),
                setCoords: vi.fn(),
            };
            mockShapeStoreManager.getById.mockReturnValue(makeShape({ id: 'img-1', width: 320, height: 180 }));

            snapScaling(manager, group, true);

            // realW=640, realH=360 — уже кратны сетке.
            expect(group.set).toHaveBeenCalledWith({
                width: 640,
                height: 360,
                scaleX: 1,
                scaleY: 1,
                left: 200,
                top: 200,
            });
            expect(frame.set).toHaveBeenCalledWith({ width: 640, height: 360 });
            // cover 16:9 в 640×360: пропорции совпадают, кропа нет, масштаб 0.4.
            expect(preview.set).toHaveBeenCalledWith({
                cropX: 0,
                cropY: 0,
                width: 1600,
                height: 900,
                scaleX: 0.4,
                scaleY: 0.4,
            });
        });

        it('обрезает preview при несовпадении пропорций', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            manager.init(makeCanvas());

            const frame = { type: 'rect', width: 320, height: 240, set: vi.fn() };
            const text = { type: 'i-text', width: 10, scaleX: 1, set: vi.fn() };
            const preview = {
                type: 'image',
                width: 1600,
                height: 900,
                getOriginalSize: () => ({ width: 1600, height: 900 }),
                set: vi.fn(),
            };
            const group = {
                type: 'group',
                name: 'img-1',
                shapeType: 'image',
                left: 200,
                top: 200,
                width: 320,
                height: 240,
                scaleX: 2,
                scaleY: 2,
                __corner: 'br',
                item: vi.fn((index: number) => [frame, text, preview][index]),
                getObjects: vi.fn().mockReturnValue([frame, text, preview]),
                set: vi.fn(),
                setCoords: vi.fn(),
            };
            mockShapeStoreManager.getById.mockReturnValue(makeShape({ id: 'img-1', width: 320, height: 240 }));

            snapScaling(manager, group, true);

            expect(frame.set).toHaveBeenCalledWith({ width: 640, height: 480 });
            // 16:9 в 4:3: режем бока до 1200×900, масштаб 640/1200.
            expect(preview.set).toHaveBeenCalledWith({
                cropX: 200,
                cropY: 0,
                width: 1200,
                height: 900,
                scaleX: 640 / 1200,
                scaleY: 640 / 1200,
            });
        });

        it.each([
            { corner: 'tl', left: -143.3, top: -37.7, expectedLeft: -140, expectedTop: -35 },
            { corner: 'tr', left: 343.3, top: -37.7, expectedLeft: 340, expectedTop: -35 },
            { corner: 'bl', left: -143.3, top: 237.7, expectedLeft: -140, expectedTop: 235 },
            { corner: 'br', left: 343.3, top: 237.7, expectedLeft: 340, expectedTop: 235 },
        ])(
            'угол $corner сохраняет пропорции и фиксирует противоположный угол',
            ({ corner, left, top, expectedLeft, expectedTop }) => {
                const manager = new CanvasManagerClass(makeDeps());
                manager.init(makeCanvas());
                const { group } = makeScalingGroup({
                    shapeType: 'image',
                    corner,
                    left,
                    top,
                    width: 320,
                    height: 180,
                    scaleX: 1.5,
                    scaleY: 1.5,
                });

                snapScaling(manager, group, true);

                expect(group.set).toHaveBeenCalledWith({
                    width: 480,
                    height: 270,
                    scaleX: 1,
                    scaleY: 1,
                    left: expectedLeft,
                    top: expectedTop,
                });
            },
        );

        it('выводит вторую сторону из отношения рамки, а не из сетки', () => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());
            const { group } = makeScalingGroup({
                shapeType: 'image',
                corner: 'br',
                left: 300,
                top: 233.125,
                width: 320,
                height: 213,
                scaleX: 1.25,
                scaleY: 1.25,
            });

            snapScaling(manager, group, true);

            // 320×213 (3:2) → 400×266, а не 400×260 по сетке.
            expect(group.set).toHaveBeenCalledWith({
                width: 400,
                height: 266,
                scaleX: 1,
                scaleY: 1,
                left: 300,
                top: 233,
            });
        });

        it.each([
            {
                name: 'берёт отношение из store при off-grid realW',
                shape: makeShape({ id: 's1', width: 300, height: 100 }),
                options: { width: 320, height: 213, scaleX: 1.3, scaleY: 1.25 },
                expected: { width: 420, height: 140 },
            },
            {
                name: 'выводит ширину при realH > realW и отношении ширины',
                shape: makeShape({ id: 's1', width: 300, height: 100 }),
                options: { width: 180, height: 320, scaleX: 1, scaleY: 1 },
                expected: { width: 960, height: 320 },
            },
            {
                name: 'клэмпит вторую сторону минимум до 1',
                shape: makeShape({ id: 's1', width: 1000, height: 1 }),
                options: { width: 300, height: 160, scaleX: 1.4, scaleY: 1 },
                expected: { width: 420, height: 1 },
            },
            {
                name: 'не применяет отношение при нулевой стороне',
                shape: makeShape({ id: 's1', width: 300, height: 100 }),
                options: { width: 320, height: 213, scaleX: 0, scaleY: 1.25 },
                expected: { width: 0, height: 260 },
            },
            {
                name: 'берёт отношение из realW/realH если у shape нулевая ширина',
                shape: makeShape({ id: 's1', width: 0, height: 100 }),
                options: { width: 320, height: 213, scaleX: 1.25, scaleY: 1.25 },
                expected: { width: 400, height: 266 },
            },
            {
                name: 'берёт отношение из realW/realH если у shape нулевая высота',
                shape: makeShape({ id: 's1', width: 100, height: 0 }),
                options: { width: 320, height: 213, scaleX: 1.25, scaleY: 1.25 },
                expected: { width: 400, height: 266 },
            },
            {
                name: 'клэмпит ширину минимум до 1 при очень маленьком отношении',
                shape: makeShape({ id: 's1', width: 1, height: 1000 }),
                options: { width: 100, height: 400, scaleX: 1, scaleY: 1 },
                expected: { width: 1, height: 400 },
            },
        ])('$name', ({ shape, options, expected }) => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());
            mockShapeStoreManager.getById.mockReturnValue(shape);
            const { group } = makeScalingGroup({ shapeType: 'image', corner: 'br', left: 300, top: 200, ...options });

            snapScaling(manager, group, true);

            expect(group.set).toHaveBeenCalledWith(expect.objectContaining(expected));
        });

        it('без сохранения пропорций (Shift) привязывает обе стороны к сетке', () => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());
            const { group } = makeScalingGroup({
                shapeType: 'image',
                corner: 'br',
                left: 300,
                top: 233.125,
                width: 320,
                height: 213,
                scaleX: 1.25,
                scaleY: 1.25,
            });

            snapScaling(manager, group, false);

            expect(group.set).toHaveBeenCalledWith({
                width: 400,
                height: 260,
                scaleX: 1,
                scaleY: 1,
                left: 300,
                top: 230,
            });
        });

        it('при угловом ресайзе 16:9 не меняет кроп preview', () => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());
            const { group, preview } = makeScalingGroup({
                shapeType: 'image',
                corner: 'br',
                left: 340,
                top: 235,
                width: 320,
                height: 180,
                scaleX: 1.5,
                scaleY: 1.5,
            });

            snapScaling(manager, group, true);

            expect(preview.set).toHaveBeenCalledWith({
                cropX: 0,
                cropY: 0,
                width: 1600,
                height: 900,
                scaleX: 0.3,
                scaleY: 0.3,
            });
        });
    });

    describe('snapToGridObj (боковые ручки)', () => {
        it('горизонтальная ручка не меняет высоту и вертикальную позицию', () => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());
            const { group } = makeScalingGroup({
                shapeType: 'square',
                corner: 'mr',
                left: 200,
                top: 200,
                width: 320,
                height: 213,
                scaleX: 1.1,
            });

            snapScaling(manager, group, false);

            expect(group.set).toHaveBeenCalledWith({
                width: 360,
                height: 213,
                scaleX: 1,
                scaleY: 1,
                left: 200,
                top: 200,
            });
        });

        it('вертикальная ручка не меняет ширину и горизонтальную позицию', () => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());
            const { group } = makeScalingGroup({
                shapeType: 'square',
                corner: 'mt',
                left: 200,
                top: 200,
                width: 320,
                height: 213,
                scaleY: 1.5,
            });

            snapScaling(manager, group, false);

            expect(group.set).toHaveBeenCalledWith({
                width: 320,
                height: 320,
                scaleX: 1,
                scaleY: 1,
                left: 200,
                top: 200,
            });
        });
    });

    describe('onObjectScaling', () => {
        it('включает сохранение пропорций для угла без Shift', () => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());
            mockShapeStoreManager.getById.mockReturnValue(makeShape({ id: 's1', width: 100, height: 100 }));
            const { group } = makeScalingGroup({
                shapeType: 'image',
                corner: 'br',
                left: 0,
                top: 0,
                width: 320,
                height: 180,
            });
            // Fabric сбрасывает __corner при движении курсора — угол берём из transform.
            group.__corner = '';

            manager.onObjectScaling({ target: group, transform: { corner: 'br' }, e: { shiftKey: false } });
            expect(group.set).toHaveBeenLastCalledWith(expect.objectContaining({ width: 320, height: 320 }));

            manager.onObjectScaling({ target: group, transform: { corner: 'br' }, e: { shiftKey: true } });
            expect(group.set).toHaveBeenLastCalledWith(expect.objectContaining({ width: 320, height: 180 }));
        });

        it('не сохраняет пропорции для боковой ручки', () => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());
            mockShapeStoreManager.getById.mockReturnValue(makeShape({ id: 's1', width: 100, height: 100 }));
            const { group } = makeScalingGroup({
                shapeType: 'image',
                corner: 'mr',
                left: 0,
                top: 0,
                width: 320,
                height: 180,
            });
            group.__corner = '';

            manager.onObjectScaling({ target: group, transform: { corner: 'mr' }, e: { shiftKey: false } });

            expect(group.set).toHaveBeenLastCalledWith(expect.objectContaining({ width: 320, height: 180 }));
        });
    });
});
