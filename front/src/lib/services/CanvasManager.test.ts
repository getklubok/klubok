// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach, type Mock } from 'vitest';
import type { Group as FabricGroup } from 'fabric/es';
import type { ShapeElement } from '../stores';
import type { DiagramShape, DiagramConnection } from '../ApiSpec';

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
    mockFabricManager,
    mockShapeStoreManager,
    mockConnectionStoreManager,
    mockCommentBadgeManager,
    mockAutoSaveService,
    mockViewportManager,
    mockHistoryManager,
    mockImageUploading,
    contextMenu,
    makeCanvas,
    makeDeps,
    makeShape,
    makeDiagramInfo,
    resetCanvasManagerMocks,
} from './CanvasManager.test.helpers';
import { calculateOrderKey } from '../utils/orderKey';
import { CanvasManager as CanvasManagerClass } from './CanvasManager';
import hasPermission from './hasPermission';

describe('CanvasManager', () => {
    beforeEach(() => {
        resetCanvasManagerMocks();
    });

    afterEach(() => {
        vi.restoreAllMocks();
    });

    describe('init', () => {
        it('сохраняет ссылку на canvas', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();

            manager.init(canvas);

            // Менеджер начинает управлять переданным канвасом — ссылка сохранена
            manager.setTemporaryPan(true);
            expect(canvas.skipTargetFind).toBe(true);
            expect(canvas.defaultCursor).toBe('grab');
        });
    });

    describe('reset', () => {
        it('сбрасывает состояние если canvas задан', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            // Пан-режим переключает курсор канваса на grab
            manager.setTemporaryPan(true);
            expect(canvas.defaultCursor).toBe('grab');

            manager.setCurrentDrawingMode('square');
            const internals = manager as unknown as {
                doubleTap: { reset: () => void };
                pageBorder: unknown;
                gridLines: unknown[];
                currentPage: unknown;
                currentDrawingMode: string;
            };
            internals.pageBorder = {};
            internals.gridLines = [{}];
            internals.currentPage = { width: 100, height: 100, offsetX: 0, offsetY: 0 };
            const doubleTapReset = vi.spyOn(internals.doubleTap, 'reset');

            manager.reset();

            expect(contextMenu.set).toHaveBeenCalledWith({ visible: false, x: 0, y: 0, target: null });
            expect(mockHistoryManager.reset).toHaveBeenCalledTimes(1);
            expect(mockImageUploading.set).toHaveBeenCalledWith(0);
            expect(doubleTapReset).toHaveBeenCalledTimes(1);
            expect(internals.currentDrawingMode).toBe('select');
            expect(internals.pageBorder).toBeNull();
            expect(internals.gridLines).toEqual([]);
            expect(internals.currentPage).toBeNull();

            // canvas отсоединён: setTemporaryPan(false) больше не возвращает курсор
            manager.setTemporaryPan(false);
            expect(canvas.defaultCursor).toBe('grab');
        });

        it('ничего не делает если canvas не задан', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);

            manager.reset();

            // Ранний возврат до закрытия контекстного меню
            expect(contextMenu.set).not.toHaveBeenCalled();
        });
    });

    describe('setCurrentDrawingMode', () => {
        it('устанавливает режим рисования', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.setCurrentDrawingMode('square');

            expect(canvas.defaultCursor).toBe('crosshair');
        });

        it('select → defaultCursor=default', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.setCurrentDrawingMode('select');

            expect(canvas.defaultCursor).toBe('default');
        });

        it('pan → курсор grab, поиск объектов и выделение выключены', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.setCurrentDrawingMode('pan');

            expect(canvas.defaultCursor).toBe('grab');
            expect(canvas.hoverCursor).toBe('grab');
            expect(canvas.skipTargetFind).toBe(true);
            expect(canvas.selection).toBe(false);
        });

        it('возврат из pan в select включает выделение и поиск объектов', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.setCurrentDrawingMode('pan');
            manager.setCurrentDrawingMode('select');

            expect(canvas.skipTargetFind).toBe(false);
            expect(canvas.selection).toBe(true);
        });

        it('arrow → hoverCursor=pointer', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.setCurrentDrawingMode('arrow');

            expect(canvas.hoverCursor).toBe('pointer');
        });

        it('square/ellipse/diamond → crosshair', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.setCurrentDrawingMode('ellipse');

            expect(canvas.defaultCursor).toBe('crosshair');
            expect(canvas.hoverCursor).toBe('crosshair');
        });

        it('text → crosshair', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.setCurrentDrawingMode('text');

            expect(canvas.defaultCursor).toBe('crosshair');
            expect(canvas.hoverCursor).toBe('crosshair');
        });

        it.each<{ mode: 'square' | 'ellipse' | 'diamond' | 'box' | 'text'; expected: Record<string, unknown> }>([
            {
                mode: 'square',
                expected: {
                    type: 'square',
                    width: 100,
                    height: 100,
                    fill: '#ffffff',
                    stroke: '#c0392b',
                    strokeWidth: 1,
                    scaleX: 1,
                    scaleY: 1,
                    text: 'Квадрат',
                },
            },
            {
                mode: 'ellipse',
                expected: {
                    type: 'ellipse',
                    width: 100,
                    height: 100,
                    rx: 50,
                    ry: 50,
                    fill: '#ffffff',
                    stroke: '#2980b9',
                    strokeWidth: 1,
                    scaleX: 1,
                    scaleY: 1,
                    text: 'Круг',
                },
            },
            {
                mode: 'diamond',
                expected: {
                    type: 'diamond',
                    width: 100,
                    height: 100,
                    fill: '#ffffff',
                    stroke: '#e67e22',
                    strokeWidth: 1,
                    scaleX: 1,
                    scaleY: 1,
                    text: 'Ромб',
                },
            },
            {
                mode: 'box',
                expected: {
                    type: 'box',
                    width: 100,
                    height: 100,
                    fill: 'transparent',
                    stroke: '#27ae60',
                    strokeWidth: 1,
                    scaleX: 1,
                    scaleY: 1,
                    text: 'Контейнер',
                    textAlign: 'center',
                },
            },
            {
                mode: 'text',
                expected: {
                    type: 'text',
                    width: 100,
                    height: 100,
                    fill: 'transparent',
                    stroke: 'transparent',
                    strokeWidth: 1,
                    scaleX: 1,
                    scaleY: 1,
                    text: 'Текст',
                    textAlign: 'center',
                },
            },
        ])('$mode → appendNewShape создаёт элемент с ожидаемыми параметрами', ({ mode, expected }) => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            manager.setCurrentDrawingMode(mode);
            manager.onMouseDown({ e: {} });

            expect(mockFabricManager.createShape).toHaveBeenCalledTimes(1);
            const created = mockFabricManager.createShape.mock.calls[0][0] as ShapeElement;
            expect(created).toMatchObject(expected);
            expect(created.id).toBe('test-id');
            expect(mockShapeStoreManager.getMaxOrderKey).toHaveBeenCalled();
            expect(created.order).toBe(calculateOrderKey(null, null));
            expect(mockShapeStoreManager.add).toHaveBeenCalledWith(created);
            expect(canvas.add).toHaveBeenCalledWith(expect.anything());
        });

        it('appendNewShape при пустом order генерирует order после максимального из store', () => {
            mockShapeStoreManager.getMaxOrderKey.mockReturnValue('a5');
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());
            manager.setCurrentDrawingMode('square');

            manager.onMouseDown({ e: {} });

            const created = mockFabricManager.createShape.mock.calls[0][0] as ShapeElement;
            expect(created.order).toBe(calculateOrderKey('a5', null));
        });

        it('addShape не перезаписывает заранее заданный order', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());
            mockShapeStoreManager.getById.mockReturnValue(undefined);

            manager.upsertShape(makeShape({ id: 's1', order: 'given-order' }));

            expect(mockShapeStoreManager.getMaxOrderKey).not.toHaveBeenCalled();
            expect(mockFabricManager.createShape).toHaveBeenCalledWith(
                expect.objectContaining({ order: 'given-order' }),
            );
        });

        it('appendNewShape игнорирует неизвестный режим рисования', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());
            manager.setCurrentDrawingMode('image');

            manager.onMouseDown({ e: {} });

            expect(canvas.getScenePoint).toHaveBeenCalled();
            expect(mockFabricManager.createShape).not.toHaveBeenCalled();
            expect(mockHistoryManager.run).not.toHaveBeenCalled();
        });

        it('addShape возвращает null без diagramInfo', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            mockShapeStoreManager.getById.mockReturnValue(undefined);

            const result = manager.upsertShape(makeShape({ id: 's1' }));

            expect(result).toBeNull();
            expect(mockFabricManager.createShape).not.toHaveBeenCalled();
            expect(mockShapeStoreManager.add).not.toHaveBeenCalled();
            expect(canvas.add).not.toHaveBeenCalled();
        });

        it.each(['square', 'ellipse', 'diamond', 'box', 'text'] as const)('%s без прав не создаёт фигуру', (mode) => {
            const deps = makeDeps({ hasPermission: vi.fn().mockReturnValue(false) });
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            manager.setCurrentDrawingMode(mode);
            manager.onMouseDown({ e: {} });

            expect(canvas.getScenePoint).not.toHaveBeenCalled();
            expect(mockFabricManager.createShape).not.toHaveBeenCalled();
            expect(mockHistoryManager.run).not.toHaveBeenCalledWith('create-shape', expect.any(Function));
            expect(mockShapeStoreManager.add).not.toHaveBeenCalled();
        });

        it('select с правами → hoverCursor=move', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo({ permission: 'OWNER' }));

            manager.setCurrentDrawingMode('select');

            expect(canvas.hoverCursor).toBe('move');
        });

        it('select без прав → hoverCursor=default', () => {
            const deps = makeDeps({ hasPermission: vi.fn().mockReturnValue(false) });
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo({ permission: undefined }));

            manager.setCurrentDrawingMode('select');

            expect(canvas.hoverCursor).toBe('default');
        });
    });

    describe('setTextAlign', () => {
        function makeTextShape(type: ShapeElement['type']) {
            const text = { width: 40, scaleX: 1, set: vi.fn() };
            const fabricGroup = {
                getObjects: vi.fn().mockReturnValue([{}, text]),
                set: vi.fn(),
            };
            const shape = makeShape({
                id: 's1',
                type,
                width: 100,
                fabricGroup: fabricGroup as unknown as FabricGroup,
            });
            return { shape, text, fabricGroup };
        }

        it.each<{ type: ShapeElement['type']; textAlign: 'left' | 'center' | 'right'; expectedLeft: number }>([
            { type: 'box', textAlign: 'left', expectedLeft: -20 },
            { type: 'box', textAlign: 'center', expectedLeft: 0 },
            { type: 'box', textAlign: 'right', expectedLeft: 20 },
            { type: 'text', textAlign: 'left', expectedLeft: -30 },
            { type: 'text', textAlign: 'center', expectedLeft: 0 },
            { type: 'text', textAlign: 'right', expectedLeft: 30 },
        ])(
            '$type $textAlign: применяет выравнивание, помечает dirty и пишет в историю',
            ({ type, textAlign, expectedLeft }) => {
                const deps = makeDeps();
                const manager = new CanvasManagerClass(deps);
                const canvas = makeCanvas();
                manager.init(canvas);
                const { shape, text, fabricGroup } = makeTextShape(type);
                mockShapeStoreManager.getById.mockReturnValue(shape);

                manager.setTextAlign('s1', textAlign);

                expect(text.set).toHaveBeenCalledWith({ textAlign, left: expectedLeft });
                expect(fabricGroup.set).toHaveBeenCalledWith('dirty', true);
                expect(canvas.requestRenderAll).toHaveBeenCalled();
                expect(mockHistoryManager.run).toHaveBeenCalledWith('text-align', expect.any(Function));
                expect(mockShapeStoreManager.update).toHaveBeenCalledWith({ ...shape, textAlign });
            },
        );

        it.each<{ name: string; makeShape: () => ShapeElement | undefined }>([
            { name: 'фигура не найдена', makeShape: () => undefined },
            { name: 'тип не box и не text', makeShape: () => makeShape({ type: 'square' }) },
            { name: 'у фигуры нет fabricGroup', makeShape: () => makeShape({ type: 'box', fabricGroup: undefined }) },
        ])('ничего не делает: $name', ({ makeShape: createShape }) => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            mockShapeStoreManager.getById.mockReturnValue(createShape());

            manager.setTextAlign('s1', 'right');

            expect(canvas.requestRenderAll).not.toHaveBeenCalled();
            expect(mockHistoryManager.run).not.toHaveBeenCalled();
            expect(mockShapeStoreManager.update).not.toHaveBeenCalled();
        });
    });

    describe('upsertShape', () => {
        it('ничего не делает если canvas не задан', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);

            const result = manager.upsertShape(makeShape());

            expect(result).toBeNull();
        });

        it('обновляет существующий shape', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const fabricGroup = {
                set: vi.fn(),
                getObjects: vi.fn().mockReturnValue([{}, { set: vi.fn() }]),
                name: 's1',
            };
            const existing = makeShape({ id: 's1', fabricGroup: fabricGroup as never });
            mockShapeStoreManager.getById.mockReturnValue(existing);

            const result = manager.upsertShape(makeShape({ id: 's1', left: 50, top: 60, text: 'new' }));

            expect(fabricGroup.set).toHaveBeenCalled();
            expect(mockShapeStoreManager.update).toHaveBeenCalled();
            expect(result).toBe(fabricGroup);
        });

        it('обновляет размеры существующего shape во fabric-объекте и в store', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const innerShape = { set: vi.fn() };
            const textObj = { set: vi.fn() };
            const fabricGroup = {
                set: vi.fn(),
                item: vi.fn().mockReturnValue(innerShape),
                getObjects: vi.fn().mockReturnValue([innerShape, textObj]),
                setCoords: vi.fn(),
                shapeType: 'square',
                name: 's1',
            };
            const existing = makeShape({ id: 's1', fabricGroup: fabricGroup as never });
            mockShapeStoreManager.getById.mockReturnValue(existing);

            const result = manager.upsertShape(makeShape({ id: 's1', width: 200, height: 140, left: 10, top: 20 }));

            expect(fabricGroup.set).toHaveBeenCalledWith(
                expect.objectContaining({ width: 200, height: 140, left: 10, top: 20 }),
            );
            // Внутренняя геометрия подогнана под новые размеры
            expect(innerShape.set).toHaveBeenCalledWith({ width: 200, height: 140 });
            expect(fabricGroup.setCoords).toHaveBeenCalled();
            expect(mockShapeStoreManager.update).toHaveBeenCalledWith(
                expect.objectContaining({ id: 's1', width: 200, height: 140 }),
            );
            expect(result).toBe(fabricGroup);
        });

        it('создаёт новый shape если не существует', () => {
            const deps = makeDeps({ createId: vi.fn().mockReturnValue('new-id') });
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            mockShapeStoreManager.getById.mockReturnValue(undefined);

            const result = manager.upsertShape(makeShape({ id: 's1' }));

            expect(mockFabricManager.createShape).toHaveBeenCalled();
            expect(mockShapeStoreManager.add).toHaveBeenCalled();
            expect(canvas.add).toHaveBeenCalled();
            expect(result).not.toBeNull();
        });

        it('создаёт badge с общим числом и признаком непрочитанных в restoreState', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(
                makeDiagramInfo({
                    shapes: [{ id: 's1' } as DiagramShape],
                    shapeCommentStats: [{ shapeId: 's1', commentCount: 3, unreadCount: 2 }],
                }),
            );

            expect(mockCommentBadgeManager.set).toHaveBeenCalledWith(expect.anything(), 3, true);
        });
    });

    describe('removeShape', () => {
        it('ничего не делает если canvas не задан', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);

            expect(manager.removeShape({ name: 's1' } as never)).toBe(false);
        });

        it('удаляет shape со canvas и из store', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const shape = { name: 's1' } as never;
            manager.removeShape(shape);

            expect(mockCommentBadgeManager.remove).toHaveBeenCalledWith(shape);
            expect(mockShapeStoreManager.remove).toHaveBeenCalledWith(shape);
            expect(mockConnectionStoreManager.removeByShapeId).toHaveBeenCalledWith('s1');
            expect(canvas.remove).toHaveBeenCalledWith(shape);
            expect(canvas.requestRenderAll).toHaveBeenCalled();
        });

        it('возвращает true при успехе', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            manager.init(makeCanvas());

            expect(manager.removeShape({ name: '' } as never)).toBe(true);
        });
    });

    describe('upsertConnection', () => {
        it('ничего не делает если connection уже существует', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            manager.init(makeCanvas());

            mockConnectionStoreManager.getByShapeIds.mockReturnValue({});

            manager.upsertConnection({ fromShapeId: 'a', toShapeId: 'b' });

            expect(mockFabricManager.createConnection).not.toHaveBeenCalled();
        });

        it('создаёт connection если оба shape имеют fabricGroup', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            mockConnectionStoreManager.getByShapeIds.mockReturnValue(undefined);
            mockShapeStoreManager.getById.mockImplementation((id: string) =>
                id === 'a' ? { fabricGroup: 'fg-a' } : id === 'b' ? { fabricGroup: 'fg-b' } : undefined,
            );

            manager.upsertConnection({ fromShapeId: 'a', toShapeId: 'b' });

            expect(mockFabricManager.createConnection).toHaveBeenCalledWith('fg-a', 'fg-b');
            expect(mockConnectionStoreManager.add).toHaveBeenCalled();
            expect(canvas.add).toHaveBeenCalled();
        });

        it('ничего не делает если один из shapes не найден', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            manager.init(makeCanvas());

            mockConnectionStoreManager.getByShapeIds.mockReturnValue(undefined);
            mockShapeStoreManager.getById.mockReturnValue(undefined);

            manager.upsertConnection({ fromShapeId: 'a', toShapeId: 'b' });

            expect(mockFabricManager.createConnection).not.toHaveBeenCalled();
        });
    });

    describe('removeConnection', () => {
        beforeEach(() => {
            const mockConnection = {
                fromElement: { name: 'a' },
                toElement: { name: 'b' },
                connectionObject: { remove: vi.fn() },
            };
            mockConnectionStoreManager.getByShapeIds.mockReturnValue(mockConnection);
        });

        it('удаляет конкретную connection между двумя shape', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            canvas.remove = vi.fn();
            manager.init(canvas);

            manager.removeConnection({ fromShapeId: 'a', toShapeId: 'b' });

            expect(mockConnectionStoreManager.getByShapeIds).toHaveBeenCalledWith('a', 'b');
            expect(mockConnectionStoreManager.removeByShapeIds).toHaveBeenCalledWith('a', 'b');
            expect(canvas.remove).toHaveBeenCalled();
        });
    });

    describe('removeConnectionByObject', () => {
        it('возвращает false без canvas', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const connectionObject = { type: 'group', isConnection: true } as unknown as FabricGroup;

            expect(manager.removeConnectionByObject(connectionObject)).toBe(false);
            expect(mockHistoryManager.run).not.toHaveBeenCalled();
        });

        it('возвращает false если связь не найдена', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            const connectionObject = { type: 'group', isConnection: true } as unknown as FabricGroup;

            expect(manager.removeConnectionByObject(connectionObject)).toBe(false);
            expect(canvas.remove).not.toHaveBeenCalled();
            expect(canvas.discardActiveObject).not.toHaveBeenCalled();
            expect(canvas.requestRenderAll).not.toHaveBeenCalled();
        });

        it('удаляет связь через историю и сбрасывает выделение', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            const connectionObject = { type: 'group', isConnection: true } as unknown as FabricGroup;
            mockConnectionStoreManager.getByConnectionObject.mockReturnValue({ connectionObject });

            expect(manager.removeConnectionByObject(connectionObject)).toBe(true);

            expect(mockConnectionStoreManager.getByConnectionObject).toHaveBeenCalledWith(connectionObject);
            expect(mockHistoryManager.run).toHaveBeenCalledWith('delete-connection', expect.any(Function));
            expect(canvas.remove).toHaveBeenCalledWith(connectionObject);
            expect(mockConnectionStoreManager.removeByConnectionObject).toHaveBeenCalledWith(connectionObject);
            expect(canvas.discardActiveObject).toHaveBeenCalled();
            expect(canvas.requestRenderAll).toHaveBeenCalled();
        });
    });

    describe('discardActiveObject', () => {
        it('ничего не делает без canvas', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.reset();
            vi.mocked(canvas.discardActiveObject).mockClear();
            vi.mocked(canvas.requestRenderAll).mockClear();

            expect(() => manager.discardActiveObject()).not.toThrow();

            expect(canvas.discardActiveObject).not.toHaveBeenCalled();
            expect(canvas.requestRenderAll).not.toHaveBeenCalled();
        });

        it('сбрасывает выделение и перерисовывает canvas', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.discardActiveObject();

            expect(canvas.discardActiveObject).toHaveBeenCalled();
            expect(canvas.requestRenderAll).toHaveBeenCalled();
        });
    });

    describe('moveObject', () => {
        const ORDERS = { a: 'a0', b: 'a1', c: 'a2' } as const;

        function makeGroup(name: string, order: string) {
            return { type: 'group', name, order } as unknown as FabricGroup;
        }

        function setupMove() {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);

            const groups = {
                a: makeGroup('a', ORDERS.a),
                b: makeGroup('b', ORDERS.b),
                c: makeGroup('c', ORDERS.c),
            };
            const shapes = [
                makeShape({ id: 'a', order: ORDERS.a, fabricGroup: groups.a }),
                makeShape({ id: 'b', order: ORDERS.b, fabricGroup: groups.b }),
                makeShape({ id: 'c', order: ORDERS.c, fabricGroup: groups.c }),
            ];

            // Служебные объекты (страница, пустая группа, связь) не участвуют в перестановке
            canvas.getObjects = vi
                .fn()
                .mockReturnValue([
                    { type: 'rect', name: 'page' },
                    groups.a,
                    { type: 'group', name: '' },
                    groups.b,
                    { type: 'polyline', name: '' },
                    groups.c,
                ]);
            mockShapeStoreManager.getById.mockImplementation((id: string) => shapes.find((s) => s.id === id));

            return { manager, canvas, groups };
        }

        it.each([
            { direction: 'up', fabricMethod: 'bringObjectForward', lower: 'c', upper: null },
            { direction: 'down', fabricMethod: 'sendObjectBackwards', lower: null, upper: 'a' },
            { direction: 'front', fabricMethod: 'bringObjectToFront', lower: 'c', upper: null },
            { direction: 'back', fabricMethod: 'sendObjectToBack', lower: null, upper: 'a' },
        ] as const)(
            '$direction: переставляет b и сохраняет новый order',
            ({ direction, fabricMethod, lower, upper }) => {
                const { manager, canvas, groups } = setupMove();

                manager.moveObject('b', direction);

                expect(mockHistoryManager.run).toHaveBeenCalledWith('z-order', expect.any(Function));

                const updateCalls = mockShapeStoreManager.update.mock.calls;
                const updated = updateCalls[updateCalls.length - 1]?.[0] as ShapeElement | undefined;
                expect(updated).toMatchObject({ id: 'b', order: expect.any(String) });

                const newOrder = updated!.order;
                if (lower) expect(newOrder > ORDERS[lower]).toBe(true);
                if (upper) expect(newOrder < ORDERS[upper]).toBe(true);
                expect(groups.b.order).toBe(newOrder);

                const fabricCall = (canvas as unknown as Record<string, Mock>)[fabricMethod];
                expect(fabricCall).toHaveBeenCalledWith(groups.b);
            },
        );

        it.each([
            { direction: 'up', name: 'c', title: 'up у верхней границы' },
            { direction: 'down', name: 'a', title: 'down у нижней границы' },
        ] as const)('$title: порядок не меняется', ({ direction, name }) => {
            const { manager, canvas } = setupMove();

            manager.moveObject(name, direction);

            expect(mockShapeStoreManager.update).not.toHaveBeenCalled();
            expect(canvas.bringObjectForward).not.toHaveBeenCalled();
            expect(canvas.sendObjectBackwards).not.toHaveBeenCalled();
        });

        it('ничего не меняет если фигуры нет в store', () => {
            const { manager, canvas } = setupMove();
            mockShapeStoreManager.getById.mockReturnValue(undefined);

            manager.moveObject('b', 'up');

            expect(mockShapeStoreManager.update).not.toHaveBeenCalled();
            expect(canvas.bringObjectForward).not.toHaveBeenCalled();
        });
    });

    describe('restoreState (через setDiagramInfo)', () => {
        it('вызывает clearState и canvas.clear', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.setDiagramInfo(makeDiagramInfo());

            expect(deps.clearState).toHaveBeenCalled();
            expect(canvas.clear).toHaveBeenCalled();
        });

        it.each([
            ['OWNER', 'shiftKey'],
            ['EDIT', 'shiftKey'],
            ['VIEW', null],
        ] as const)('%s → selectionKey=%s (мультивыделение только редакторам)', (permission, expected) => {
            const manager = new CanvasManagerClass(makeDeps({ hasPermission }));
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.setDiagramInfo(makeDiagramInfo({ permission }));

            expect(canvas.selectionKey).toBe(expected);
        });

        it('маппит shapes и connections из API', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.setDiagramInfo(
                makeDiagramInfo({
                    shapes: [{ id: 's1' } as DiagramShape],
                    connections: [{ fid: 'a', tid: 'b' } as DiagramConnection],
                }),
            );

            expect(deps.mapShapeFromApi).toHaveBeenCalledWith({ id: 's1' });
            expect(deps.mapConnectionFromApi).toHaveBeenCalledWith({ fid: 'a', tid: 'b' });
        });

        it('вызывает setCoordinates и centerView', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.setDiagramInfo(makeDiagramInfo());

            expect(deps.setCoordinates).toHaveBeenCalledWith(0, 0, 1);
            expect(mockViewportManager.centerView).toHaveBeenCalled();
        });

        it('вызывает autoSaveService.setInitialState', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.setDiagramInfo(makeDiagramInfo());

            expect(mockAutoSaveService.setInitialState).toHaveBeenCalledWith([], []);
        });

        it('обрабатывает shapes с commentCount и unreadCount', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.setDiagramInfo(
                makeDiagramInfo({
                    shapes: [{ id: 's1' } as DiagramShape, { id: 's2' } as DiagramShape],
                    shapeCommentStats: [{ shapeId: 's1', commentCount: 5, unreadCount: 0 }],
                }),
            );

            // s1 имеет badge с count=5 без подсветки, s2 — нет
            expect(mockCommentBadgeManager.set).toHaveBeenCalledTimes(1);
            expect(mockCommentBadgeManager.set).toHaveBeenCalledWith(expect.anything(), 5, false);
        });

        it('загружает connections если оба shape существуют', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            mockShapeStoreManager.getById.mockImplementation((id: string) => ({
                fabricGroup: `fg-${id}`,
            }));

            manager.setDiagramInfo(
                makeDiagramInfo({
                    connections: [{ fid: 'a', tid: 'b' } as DiagramConnection],
                }),
            );

            expect(mockFabricManager.createConnection).toHaveBeenCalledWith('fg-a', 'fg-b');
        });

        it('очищает remoteCursors', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            // Сначала добавляем курсор
            mockFabricManager.createRemoteCursor.mockReturnValue({ set: vi.fn() });
            manager.upsertCursors([{ user: { id: 'u1', userName: 'a' }, x: 0, y: 0 }]);
            vi.clearAllMocks();

            // setDiagramInfo очищает remoteCursors
            manager.setDiagramInfo(makeDiagramInfo());

            // После setDiagramInfo курсор создаётся заново (не обновляется)
            manager.upsertCursors([{ user: { id: 'u1', userName: 'a' }, x: 0, y: 0 }]);
            expect(mockFabricManager.createRemoteCursor).toHaveBeenCalled();
        });
    });

    describe('uploadImage', () => {
        const uploadedResponse = {
            id: 'img-1',
            originalName: 'photo.png',
            mime: 'image/png',
            width: 1600,
            height: 900,
            pv: 'data:image/jpeg;base64,AAAA',
        };

        it('создаёт шейп с пропорциями оригинала и передаёт img/pv', async () => {
            const imageUpload = vi.fn().mockResolvedValue(uploadedResponse);
            const deps = makeDeps({ imageUpload });
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            await manager.uploadImage({} as File, { x: 50, y: 60 });

            expect(imageUpload).toHaveBeenCalledWith('d1', { file: {} });
            const calls = mockFabricManager.createShape.mock.calls;
            const created = calls[calls.length - 1][0] as ShapeElement;
            expect(created).toMatchObject({
                type: 'image',
                left: 50,
                top: 60,
                img: 'img-1',
                pv: 'data:image/jpeg;base64,AAAA',
                fill: 'transparent',
                stroke: 'transparent',
            });
            // 1600×900 → длинная сторона 320: width 320, height 180.
            expect(created.width).toBe(320);
            expect(created.height).toBe(180);
            expect(created.order).not.toBe('');
            expect(mockShapeStoreManager.add).toHaveBeenCalled();
        });

        it('вставляет по центру видимой области если точка не задана', async () => {
            const imageUpload = vi.fn().mockResolvedValue({ ...uploadedResponse, width: 300, height: 600 });
            const deps = makeDeps({ imageUpload });
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            canvas.viewportTransform = [1, 0, 0, 1, -100, -50];
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            await manager.uploadImage({} as File);

            const calls = mockFabricManager.createShape.mock.calls;
            const created = calls[calls.length - 1][0] as ShapeElement;
            // центр экрана 800×600 → сцена (400+100, 300+50)
            expect(created.left).toBe(500);
            expect(created.top).toBe(350);
            // 300×600 → длинная сторона по высоте 320, ширина 160.
            expect(created.width).toBe(160);
            expect(created.height).toBe(320);
        });

        it('учитывает зум при вычислении центра видимой области', async () => {
            const imageUpload = vi.fn().mockResolvedValue(uploadedResponse);
            const deps = makeDeps({ imageUpload });
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            canvas.viewportTransform = [2, 0, 0, 2, -100, -50];
            vi.mocked(canvas.getZoom).mockReturnValue(2);
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            await manager.uploadImage({} as File);

            const calls = mockFabricManager.createShape.mock.calls;
            const created = calls[calls.length - 1][0] as ShapeElement;
            // (400 - (-100)) / 2 = 250, (300 - (-50)) / 2 = 175
            expect(created.left).toBe(250);
            expect(created.top).toBe(175);
        });

        it('при отсутствии viewportTransform считает центр от начала координат', async () => {
            const imageUpload = vi.fn().mockResolvedValue(uploadedResponse);
            const deps = makeDeps({ imageUpload });
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            Object.defineProperty(canvas, 'viewportTransform', { value: undefined, configurable: true });
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            await manager.uploadImage({} as File);

            const calls = mockFabricManager.createShape.mock.calls;
            const created = calls[calls.length - 1][0] as ShapeElement;
            expect(created.left).toBe(400);
            expect(created.top).toBe(300);
        });

        it('показывает прелоадер на время загрузки', async () => {
            let resolveUpload!: (value: typeof uploadedResponse) => void;
            const imageUpload = vi.fn().mockReturnValue(
                new Promise((resolve) => {
                    resolveUpload = resolve;
                }),
            );
            const deps = makeDeps({ imageUpload });
            const manager = new CanvasManagerClass(deps);
            manager.init(makeCanvas());
            manager.setDiagramInfo(makeDiagramInfo());

            const upload = manager.uploadImage({} as File, { x: 10, y: 10 });

            expect(mockImageUploading.update).toHaveBeenCalledTimes(1);
            const increment = mockImageUploading.update.mock.calls[0][0] as (count: number) => number;
            expect(increment(0)).toBe(1);

            resolveUpload(uploadedResponse);
            await upload;

            expect(mockImageUploading.update).toHaveBeenCalledTimes(2);
            const decrement = mockImageUploading.update.mock.calls[1][0] as (count: number) => number;
            expect(decrement(1)).toBe(0);
        });

        it('не создаёт шейп при ошибке загрузки', async () => {
            const imageUpload = vi.fn().mockRejectedValue(new Error('413'));
            const deps = makeDeps({ imageUpload });
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            await manager.uploadImage({} as File, { x: 10, y: 10 });

            expect(mockShapeStoreManager.add).not.toHaveBeenCalled();
            expect(mockImageUploading.update).toHaveBeenCalledTimes(2);
        });

        it('не отправляет запрос при праве VIEW', async () => {
            const imageUpload = vi.fn();
            const deps = makeDeps({ imageUpload, hasPermission: vi.fn().mockReturnValue(false) });
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo({ permission: 'VIEW' }));

            await manager.uploadImage({} as File, { x: 10, y: 10 });

            expect(imageUpload).not.toHaveBeenCalled();
        });

        it('не загружает файл при достижении лимита изображений', async () => {
            const imageUpload = vi.fn();
            const deps = makeDeps({ imageUpload });
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo({ maxImages: 3 }));
            mockShapeStoreManager.countByType.mockReturnValue(3);

            await manager.uploadImage({} as File, { x: 10, y: 10 });

            expect(imageUpload).not.toHaveBeenCalled();
            expect(mockShapeStoreManager.add).not.toHaveBeenCalled();
        });

        it('загружает файл когда количество изображений ещё не достигло лимита', async () => {
            const imageUpload = vi.fn().mockResolvedValue(uploadedResponse);
            const deps = makeDeps({ imageUpload });
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo({ maxImages: 3 }));
            mockShapeStoreManager.countByType.mockReturnValue(2);

            await manager.uploadImage({} as File, { x: 10, y: 10 });

            expect(imageUpload).toHaveBeenCalledWith('d1', { file: {} });
            expect(mockShapeStoreManager.add).toHaveBeenCalled();
        });
    });
});
