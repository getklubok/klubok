// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach, type Mock } from 'vitest';
import type { Group as FabricGroup } from 'fabric/es';
import type { ShapeElement, ConnectionElement } from '../stores';
import type { DiagramInfo, DiagramShape, DiagramConnection } from '../ApiSpec';

const {
    mockFabricManager,
    mockShapeStoreManager,
    mockConnectionStoreManager,
    mockCommentBadgeManager,
    mockControlsManager,
    mockWebSocketManager,
    mockAutoSaveService,
    mockCoordinatesManager,
    mockViewportManager,
    mockHistoryManager,
    mockTextEditorManager,
    mockImageUploading,
} = vi.hoisted(() => ({
    mockFabricManager: {
        createShape: vi.fn().mockReturnValue({
            controls: {
                mtr: {},
                ml: {},
                mr: {},
                mb: {},
                mt: {},
                tl: {},
                tr: {},
                bl: {},
                br: {},
            },
            set: vi.fn(),
            getObjects: vi.fn().mockReturnValue([{}, { set: vi.fn() }]),
            lockMovementX: false,
            lockMovementY: false,
            getBoundingRect: vi.fn().mockReturnValue({ left: 0, top: 0, width: 100, height: 100 }),
        }),
        createConnection: vi.fn().mockReturnValue({
            controls: {
                mtr: {},
                ml: {},
                mr: {},
                mb: {},
                mt: {},
                tl: {},
                tr: {},
                bl: {},
                br: {},
            },
            set: vi.fn(),
            lockMovementX: false,
            lockMovementY: false,
        }),
        createRemoteCursor: vi.fn().mockReturnValue({ set: vi.fn(), left: 0, top: 0 }),
        applyThemeColor: vi.fn(),
        applySelectionControlsTheme: vi.fn(),
    },
    mockShapeStoreManager: {
        add: vi.fn(),
        getById: vi.fn(),
        update: vi.fn(),
        remove: vi.fn(),
        getMaxOrderKey: vi.fn().mockReturnValue(null),
        countByType: vi.fn().mockReturnValue(0),
    },
    mockConnectionStoreManager: {
        add: vi.fn(),
        getByShapeIds: vi.fn(),
        getByShapeId: vi.fn().mockReturnValue([]),
        removeByShapeId: vi.fn(),
        removeByShapeIds: vi.fn(),
    },
    mockCommentBadgeManager: {
        set: vi.fn(),
        increment: vi.fn(),
        updatePosition: vi.fn(),
        remove: vi.fn(),
    },
    mockControlsManager: {
        setConnectionBaseControl: vi.fn(),
        addConnectionDeleteControl: vi.fn(),
    },
    mockWebSocketManager: {
        sendCursorMove: vi.fn(),
    },
    mockAutoSaveService: {
        setInitialState: vi.fn(),
    },
    mockCoordinatesManager: {
        update: vi.fn(),
        set: vi.fn(),
    },
    mockViewportManager: {
        centerView: vi.fn(),
        ensurePointVisible: vi.fn(),
    },
    // Обёртки истории обязаны исполнять колбэк: иначе обёрнутые мутации
    // (создание фигуры, обновление стора и т.д.) не выполнялись бы вовсе
    mockHistoryManager: {
        run: vi.fn((_name: string, fn: () => unknown) => fn()),
        runAsync: vi.fn((_name: string, fn: () => Promise<unknown>) => fn()),
        undo: vi.fn(),
        redo: vi.fn(),
        reset: vi.fn(),
        invalidateEntities: vi.fn(),
    },
    mockTextEditorManager: {
        startEditing: vi.fn(),
    },
    mockImageUploading: {
        update: vi.fn(),
        set: vi.fn(),
    },
}));

vi.mock('./FabricManager', () => ({ fabricManager: mockFabricManager }));
vi.mock('./ShapeStoreManager', () => ({ shapeStoreManager: mockShapeStoreManager }));
vi.mock('./ConnectionStoreManager', () => ({
    connectionStoreManager: mockConnectionStoreManager,
}));
vi.mock('./CommentBadgeManager', () => ({ commentBadgeManager: mockCommentBadgeManager }));
vi.mock('./ControlsManager', () => ({ controlsManager: mockControlsManager }));
vi.mock('./WebSocketManager', () => ({ webSocketManager: mockWebSocketManager }));
vi.mock('./AutoSaveService', () => ({ autoSaveService: mockAutoSaveService }));
vi.mock('./CoordinatesManager', () => ({ coordinatesManager: mockCoordinatesManager }));
vi.mock('./ViewportManager', () => ({ viewportManager: mockViewportManager }));
vi.mock('./HistoryManager', () => ({ historyManager: mockHistoryManager }));
vi.mock('./TextEditorManager', () => ({ textEditorManager: mockTextEditorManager }));

vi.mock('../stores', () => ({
    clearState: vi.fn(),
    coordinates: { set: vi.fn() },
    contextMenu: { set: vi.fn() },
    selectedObject: { set: vi.fn(), update: vi.fn() },
    imageViewerUrl: { set: vi.fn() },
    imageUploading: mockImageUploading,
}));

import { contextMenu, imageViewerUrl } from '../stores';
import { getImageUrl } from '../Api';

import { CanvasManager as CanvasManagerClass, type CanvasManagerDependencies } from './CanvasManager';

function makeCanvas() {
    return {
        clear: vi.fn(),
        add: vi.fn(),
        remove: vi.fn(),
        requestRenderAll: vi.fn(),
        getObjects: vi.fn().mockReturnValue([]),
        setActiveObject: vi.fn(),
        getScenePoint: vi.fn().mockReturnValue({ x: 0, y: 0 }),
        getZoom: vi.fn().mockReturnValue(1),
        getWidth: vi.fn().mockReturnValue(800),
        getHeight: vi.fn().mockReturnValue(600),
        zoomToPoint: vi.fn(),
        sendObjectToBack: vi.fn(),
        bringObjectToFront: vi.fn(),
        bringObjectForward: vi.fn(),
        sendObjectBackwards: vi.fn(),
        on: vi.fn(),
        selection: true,
        uniformScaling: true,
        skipTargetFind: false,
        getActiveObject: vi.fn().mockReturnValue(undefined),
        discardActiveObject: vi.fn(),
        defaultCursor: 'default',
        hoverCursor: 'default',
        viewportTransform: [1, 0, 0, 1, 0, 0],
        selectionColor: '',
        selectionBorderColor: '',
    } as unknown as import('fabric/es').Canvas;
}

function makeDeps(overrides: Partial<CanvasManagerDependencies> = {}): CanvasManagerDependencies {
    return {
        createId: vi.fn().mockReturnValue('test-id'),
        hasPermission: vi.fn().mockReturnValue(true),
        clearState: vi.fn(),
        setCoordinates: vi.fn(),
        mapShapeFromApi: vi.fn().mockImplementation((s: DiagramShape) => ({ id: s.id, order: 's' }) as ShapeElement),
        mapConnectionFromApi: vi.fn().mockImplementation(
            (c: DiagramConnection) =>
                ({
                    fromShapeId: c.fid,
                    toShapeId: c.tid,
                }) as ConnectionElement,
        ),
        imageUpload: vi.fn(),
        ...overrides,
    };
}

function makeShape(overrides: Partial<ShapeElement> = {}): ShapeElement {
    return {
        id: 's1',
        type: 'square',
        left: 0,
        top: 0,
        width: 100,
        height: 100,
        fill: '#fff',
        stroke: '#000',
        strokeWidth: 1,
        scaleX: 1,
        scaleY: 1,
        text: '',
        order: '',
        ...overrides,
    };
}

function makeDiagramInfo(overrides: Partial<DiagramInfo> = {}): DiagramInfo {
    return {
        id: 'd1',
        name: 'Test',
        shapes: [],
        connections: [],
        shapeCommentStats: [],
        permission: 'OWNER',
        ...overrides,
    } as DiagramInfo;
}

function makeScalingGroup(options: {
    shapeType: ShapeElement['type'];
    corner: string;
    left: number;
    top: number;
    width: number;
    height: number;
    scaleX?: number;
    scaleY?: number;
}) {
    const frame = { type: 'rect', width: 0, height: 0, set: vi.fn() };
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
        name: 's1',
        shapeType: options.shapeType,
        left: options.left,
        top: options.top,
        width: options.width,
        height: options.height,
        scaleX: options.scaleX ?? 1,
        scaleY: options.scaleY ?? 1,
        __corner: options.corner,
        item: vi.fn((index: number) => [frame, text, preview][index]),
        getObjects: vi.fn().mockReturnValue([frame, text, preview]),
        set: vi.fn(),
        setCoords: vi.fn(),
    };

    return { group, frame, preview };
}

function snapScaling(manager: CanvasManagerClass, group: unknown, keepRatio: boolean) {
    (
        manager as unknown as {
            snapToGridObj(obj: unknown, action: 'scaling', keepRatio?: boolean): void;
        }
    ).snapToGridObj(group, 'scaling', keepRatio);
}

describe('CanvasManager', () => {
    beforeEach(() => {
        vi.resetAllMocks();
        vi.spyOn(console, 'log').mockImplementation(() => {});
        vi.spyOn(console, 'error').mockImplementation(() => {});

        // Re-setup mock defaults after reset
        mockFabricManager.createShape.mockReturnValue({
            controls: {
                mtr: {},
                ml: {},
                mr: {},
                mb: {},
                mt: {},
                tl: {},
                tr: {},
                bl: {},
                br: {},
            },
            set: vi.fn(),
            getObjects: vi.fn().mockReturnValue([{}, { set: vi.fn() }]),
            lockMovementX: false,
            lockMovementY: false,
            getBoundingRect: vi.fn().mockReturnValue({ left: 0, top: 0, width: 100, height: 100 }),
        });
        mockFabricManager.createConnection.mockReturnValue({
            controls: {
                mtr: {},
                ml: {},
                mr: {},
                mb: {},
                mt: {},
                tl: {},
                tr: {},
                bl: {},
                br: {},
            },
            set: vi.fn(),
            lockMovementX: false,
            lockMovementY: false,
        });
        mockFabricManager.createRemoteCursor.mockReturnValue({ set: vi.fn(), left: 0, top: 0 });
        mockConnectionStoreManager.getByShapeId.mockReturnValue([]);
        mockConnectionStoreManager.getByShapeIds.mockReturnValue(undefined);
        mockShapeStoreManager.getById.mockReturnValue(undefined);
        mockShapeStoreManager.countByType.mockReturnValue(0);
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

            manager.reset();

            // Сброс закрывает контекстное меню
            expect(contextMenu.set).toHaveBeenCalledWith({ visible: false, x: 0, y: 0, target: null });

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

        it('text → appendNewShape создаёт элемент на канвасе', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            manager.setCurrentDrawingMode('text');
            manager.onMouseDown({ e: {} });

            expect(mockFabricManager.createShape).toHaveBeenCalled();
            expect(mockShapeStoreManager.add).toHaveBeenCalled();
            expect(canvas.add).toHaveBeenCalled();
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

    describe('upsertCursors', () => {
        it('ничего не делает если canvas не задан', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);

            manager.upsertCursors([]);

            expect(mockFabricManager.createRemoteCursor).not.toHaveBeenCalled();
        });

        it('добавляет новый курсор на canvas', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const cursor = {
                user: { id: 'u1', userName: 'alice' },
                x: 10,
                y: 20,
            };
            manager.upsertCursors([cursor]);

            expect(mockFabricManager.createRemoteCursor).toHaveBeenCalledWith(cursor);
            expect(canvas.add).toHaveBeenCalled();
            expect(canvas.requestRenderAll).toHaveBeenCalled();
        });

        it('обновляет позицию существующего курсора', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const fabricObj = { set: vi.fn(), left: 0, top: 0 };
            mockFabricManager.createRemoteCursor.mockReturnValue(fabricObj);

            const cursor = {
                user: { id: 'u1', userName: 'alice' },
                x: 10,
                y: 20,
            };

            manager.upsertCursors([cursor]);
            vi.clearAllMocks();

            // Второй раз — обновление
            manager.upsertCursors([{ ...cursor, x: 50, y: 60 }]);

            expect(fabricObj.set).toHaveBeenCalledWith({ left: 50, top: 60 });
            expect(mockFabricManager.createRemoteCursor).not.toHaveBeenCalled();
        });

        it('не обновляет если позиция не изменилась', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const fabricObj = { set: vi.fn(), left: 10, top: 20 };
            mockFabricManager.createRemoteCursor.mockReturnValue(fabricObj);

            manager.upsertCursors([{ user: { id: 'u1', userName: 'alice' }, x: 10, y: 20 }]);
            vi.clearAllMocks();

            manager.upsertCursors([{ user: { id: 'u1', userName: 'alice' }, x: 10, y: 20 }]);

            expect(fabricObj.set).not.toHaveBeenCalled();
        });

        it('убирает с canvas курсор, которого нет в списке', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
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

            // Alice ушла с диаграммы — в списке остался только Bob.
            manager.upsertCursors([{ user: { id: 'u2', userName: 'bob' }, x: 30, y: 40 }]);

            expect(canvas.remove).toHaveBeenCalledExactlyOnceWith(alice);
            expect(canvas.remove).not.toHaveBeenCalledWith(bob);
            expect(canvas.requestRenderAll).toHaveBeenCalled();

            // Повторная синхронизация тем же списком уже ничего не убирает.
            vi.clearAllMocks();
            manager.upsertCursors([{ user: { id: 'u2', userName: 'bob' }, x: 30, y: 40 }]);
            expect(canvas.remove).not.toHaveBeenCalled();
        });

        it('поднимает новый курсор на передний план', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const fabricObj = { set: vi.fn(), left: 0, top: 0 };
            mockFabricManager.createRemoteCursor.mockReturnValue(fabricObj);

            manager.upsertCursors([{ user: { id: 'u1', userName: 'alice' }, x: 10, y: 20 }]);

            expect(canvas.bringObjectToFront).toHaveBeenCalledWith(fabricObj);
        });

        it('поднимает существующий курсор на передний план при обновлении позиции', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const fabricObj = { set: vi.fn(), left: 0, top: 0 };
            mockFabricManager.createRemoteCursor.mockReturnValue(fabricObj);

            manager.upsertCursors([{ user: { id: 'u1', userName: 'alice' }, x: 10, y: 20 }]);
            vi.clearAllMocks();

            manager.upsertCursors([{ user: { id: 'u1', userName: 'alice' }, x: 50, y: 60 }]);

            expect(canvas.bringObjectToFront).toHaveBeenCalledWith(fabricObj);
        });

        it('поднимает курсоры при добавлении новых объектов на canvas (object:added)', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const fabricObj = { set: vi.fn(), left: 0, top: 0 };
            mockFabricManager.createRemoteCursor.mockReturnValue(fabricObj);

            manager.upsertCursors([{ user: { id: 'u1', userName: 'alice' }, x: 10, y: 20 }]);
            vi.clearAllMocks();

            // Подписка делается в Canvas.svelte: canvas.on('object:added', manager.bringCursorsToFront).
            // fabric вызывает обработчик без привязки к manager — проверяем, что this не теряется
            // и курсоры поднимаются при добавлении нового объекта
            const handler = manager.bringCursorsToFront as () => void;
            handler();

            expect(canvas.bringObjectToFront).toHaveBeenCalledWith(fabricObj);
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

    describe('onMouseDown (panning)', () => {
        it('панорамирует в режиме «Рука»', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setCurrentDrawingMode('pan');

            manager.onMouseDown({
                e: { clientX: 100, clientY: 200 },
            });

            expect(canvas.defaultCursor).toBe('grab');
            expect(canvas.hoverCursor).toBe('grab');
        });

        it('панорамирует по Space в режиме выбора', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setTemporaryPan(true);

            manager.onMouseDown({ e: { clientX: 100, clientY: 200 } });

            expect(canvas.defaultCursor).toBe('grab');
        });

        it('не сбрасывает выделение при панорамировании', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            const active = { type: 'group', name: 's1' };
            canvas.getActiveObject = vi.fn().mockReturnValue(active);
            canvas.getObjects = vi.fn().mockReturnValue([active]);

            manager.setTemporaryPan(true);
            manager.onMouseDownBefore({ e: {} });
            manager.onMouseDown({ e: { clientX: 0, clientY: 0 } });
            manager.onMouseUp();

            expect(canvas.setActiveObject).toHaveBeenCalledWith(active);
        });

        it('не панорамирует по ЛКМ в режиме выбора', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.onMouseDown({ e: { clientX: 100, clientY: 200 } });
            manager.onMouseMove({ e: { clientX: 150, clientY: 220 } });

            expect(canvas.viewportTransform[4]).toBe(0);
            expect(canvas.viewportTransform[5]).toBe(0);
        });

        it('не панорамирует правой кнопкой', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setCurrentDrawingMode('pan');

            manager.onMouseDown({ e: { button: 2, clientX: 0, clientY: 0 } });
            manager.onMouseMove({ e: { clientX: 50, clientY: 50 } });

            expect(canvas.viewportTransform[4]).toBe(0);
            expect(canvas.viewportTransform[5]).toBe(0);
        });

        it('ничего не делает если canvas не задан', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();

            manager.setTemporaryPan(true);
            manager.onMouseDown({ e: {} });

            // Панорамирование не началось: после подключения канваса
            // движение мыши не двигает viewport
            manager.init(canvas);
            manager.onMouseMove({ e: { clientX: 50, clientY: 50 } });

            expect(canvas.viewportTransform[4]).toBe(0);
            expect(canvas.viewportTransform[5]).toBe(0);
        });
    });

    describe('setTemporaryPan', () => {
        it('включает pan-состояние и курсор grab', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.setTemporaryPan(true);

            expect(canvas.skipTargetFind).toBe(true);
            expect(canvas.selection).toBe(false);
            expect(canvas.defaultCursor).toBe('grab');
        });

        it('выключает pan-состояние и возвращает выделение в select', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.setTemporaryPan(true);
            manager.setTemporaryPan(false);

            expect(canvas.skipTargetFind).toBe(false);
            expect(canvas.selection).toBe(true);
        });

        it('ничего не делает если canvas не задан', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();

            // Без канваса переключение pan-режима не падает
            expect(() => {
                manager.setTemporaryPan(true);
                manager.setTemporaryPan(false);
            }).not.toThrow();

            // Состояние не «застряло»: после подключения канваса select-режим доступен
            manager.init(canvas);
            manager.setTemporaryPan(false);
            expect(canvas.skipTargetFind).toBe(false);
            expect(canvas.selection).toBe(true);
        });
    });

    describe('onMouseDown (long press)', () => {
        const target = {
            type: 'group',
            name: 's1',
            getObjects: () => [{ type: 'rect' }],
        };

        function touchStart(x: number, y: number) {
            return { e: { type: 'touchstart', changedTouches: [{ clientX: x, clientY: y }] }, target };
        }

        beforeEach(() => {
            vi.useFakeTimers();
        });

        afterEach(() => {
            vi.useRealTimers();
        });

        it('открывает контекстное меню после 500 мс удержания', () => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());

            manager.onMouseDown(touchStart(100, 200));
            expect(contextMenu.set).not.toHaveBeenCalled();

            vi.advanceTimersByTime(500);

            expect(contextMenu.set).toHaveBeenCalledWith({
                visible: true,
                x: 100,
                y: 200,
                target,
            });
        });

        it('не открывает меню, если палец сдвинулся', () => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());

            manager.onMouseDown(touchStart(100, 200));
            manager.onMouseMove({ e: { type: 'touchmove', changedTouches: [{ clientX: 120, clientY: 200 }] } });

            vi.advanceTimersByTime(500);

            expect(contextMenu.set).not.toHaveBeenCalled();
        });

        it('не открывает меню, если палец отпущен раньше', () => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());

            manager.onMouseDown(touchStart(100, 200));
            manager.onMouseUp();

            vi.advanceTimersByTime(500);

            expect(contextMenu.set).not.toHaveBeenCalled();
        });

        it('не открывает меню для обычного клика мышью', () => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());

            manager.onMouseDown({ e: { type: 'mousedown', clientX: 100, clientY: 200 }, target });
            vi.advanceTimersByTime(500);

            expect(contextMenu.set).not.toHaveBeenCalled();
        });
    });

    describe('onDoubleClick', () => {
        const imageGroup = { type: 'group', name: 'img-1', shapeType: 'image' };
        const textGroup = { type: 'group', name: 's1', shapeType: 'text' };
        const imageUrl = getImageUrl('d1', 'file-1', 'full');

        /** Ожидает ровно один вызов с заданными аргументами либо ни одного вызова. */
        function expectCall(fn: unknown, expectedArgs: unknown[] | null) {
            expect((fn as Mock).mock.calls).toEqual(expectedArgs ? [expectedArgs] : []);
        }

        beforeEach(() => {
            mockShapeStoreManager.getById.mockImplementation((id: string) =>
                id === 'img-1' ? makeShape({ id, type: 'image', img: 'file-1' }) : makeShape({ id }),
            );
        });

        it.each([
            {
                name: 'изображение с правами открывает просмотр, а не редактор',
                target: imageGroup,
                permission: true,
                opensViewer: true,
                startsEditing: false,
            },
            {
                name: 'изображение без прав на редактирование открывает просмотр',
                target: imageGroup,
                permission: false,
                opensViewer: true,
                startsEditing: false,
            },
            {
                name: 'текстовую фигуру с правами отправляет в редактор',
                target: textGroup,
                permission: true,
                opensViewer: false,
                startsEditing: true,
            },
            {
                name: 'текстовую фигуру без прав не редактирует',
                target: textGroup,
                permission: false,
                opensViewer: false,
                startsEditing: false,
            },
            {
                name: 'пустое место канваса игнорирует',
                target: undefined,
                permission: true,
                opensViewer: false,
                startsEditing: false,
            },
        ])('$name', ({ target, permission, opensViewer, startsEditing }) => {
            const manager = new CanvasManagerClass(makeDeps({ hasPermission: vi.fn().mockReturnValue(permission) }));
            manager.init(makeCanvas());
            manager.setDiagramInfo(makeDiagramInfo());

            manager.onDoubleClick({ target });

            expectCall(imageViewerUrl.set, opensViewer ? [imageUrl] : null);
            expectCall(mockTextEditorManager.startEditing, startsEditing ? [target] : null);
        });
    });

    describe('даблтап (touch)', () => {
        const imageGroup = { type: 'group', name: 'img-1', shapeType: 'image', getObjects: () => [{ type: 'rect' }] };
        const textGroup = { type: 'group', name: 's1', shapeType: 'text', getObjects: () => [{ type: 'rect' }] };
        const imageUrl = getImageUrl('d1', 'file-1', 'full');

        function touch(type: string, x: number, y: number, target: unknown = imageGroup) {
            return { e: { type, changedTouches: [{ clientX: x, clientY: y }] }, target };
        }

        /** Тап: касание и отпускание в одной точке. */
        function tap(manager: CanvasManagerClass, x = 100, y = 200, target: unknown = imageGroup) {
            manager.onMouseDown(touch('touchstart', x, y, target));
            manager.onMouseUp(touch('touchend', x, y, target));
        }

        /** Два тапа подряд: второй на 100 мс позже первого. */
        function doubleTap(manager: CanvasManagerClass) {
            tap(manager);
            vi.advanceTimersByTime(100);
            tap(manager);
        }

        function createManager() {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());
            manager.setDiagramInfo(makeDiagramInfo());
            return manager;
        }

        beforeEach(() => {
            vi.useFakeTimers();
            mockShapeStoreManager.getById.mockImplementation((id: string) =>
                id === 'img-1' ? makeShape({ id, type: 'image', img: 'file-1' }) : makeShape({ id }),
            );
        });

        afterEach(() => {
            vi.useRealTimers();
        });

        it('два тапа по изображению открывают просмотр', () => {
            const manager = createManager();

            doubleTap(manager);

            expect(imageViewerUrl.set).toHaveBeenCalledWith(imageUrl);
            expect(mockTextEditorManager.startEditing).not.toHaveBeenCalled();
        });

        it('второй тап с небольшим сдвигом пальца тоже открывает просмотр', () => {
            const manager = createManager();

            tap(manager);
            vi.advanceTimersByTime(100);
            tap(manager, 104, 203);

            expect(imageViewerUrl.set).toHaveBeenCalledWith(imageUrl);
        });

        it('по текстовой фигуре запускает редактор, как двойной клик мышью', () => {
            const manager = createManager();

            tap(manager, 100, 200, textGroup);
            vi.advanceTimersByTime(100);
            tap(manager, 100, 200, textGroup);

            expect(mockTextEditorManager.startEditing).toHaveBeenCalledWith(textGroup);
            expect(imageViewerUrl.set).not.toHaveBeenCalled();
        });

        it.each<[string, (manager: CanvasManagerClass) => void]>([
            ['один тап', (manager) => tap(manager)],
            [
                'палец увели дальше допуска',
                (manager) => {
                    manager.onMouseDown(touch('touchstart', 100, 200));
                    manager.onMouseMove({ e: { type: 'touchmove', changedTouches: [{ clientX: 120, clientY: 200 }] } });
                    manager.onMouseUp(touch('touchend', 120, 200));
                    vi.advanceTimersByTime(100);
                    tap(manager);
                },
            ],
            [
                'включён режим «Рука»',
                (manager) => {
                    manager.setCurrentDrawingMode('pan');
                    doubleTap(manager);
                },
            ],
            [
                'между тапами сменился режим',
                (manager) => {
                    tap(manager);
                    manager.setCurrentDrawingMode('select');
                    tap(manager);
                },
            ],
            [
                'первое касание удержано до контекстного меню',
                (manager) => {
                    manager.onMouseDown(touch('touchstart', 100, 200));
                    vi.advanceTimersByTime(500);
                    manager.onMouseUp(touch('touchend', 100, 200));
                    vi.advanceTimersByTime(100);
                    tap(manager);
                },
            ],
            [
                'двойной клик мышью',
                (manager) => {
                    for (let click = 0; click < 2; click++) {
                        manager.onMouseDown({
                            e: { type: 'mousedown', clientX: 100, clientY: 200 },
                            target: imageGroup,
                        });
                        manager.onMouseUp({ e: { type: 'mouseup', clientX: 100, clientY: 200 }, target: imageGroup });
                        vi.advanceTimersByTime(100);
                    }
                },
            ],
        ])('не открывает просмотр: %s', (_name, gesture) => {
            const manager = createManager();

            gesture(manager);

            expect(imageViewerUrl.set).not.toHaveBeenCalled();
        });
    });

    describe('onMouseUp', () => {
        it('ничего не делает если canvas не задан', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();

            // Без канваса обработчик не падает
            expect(() => manager.onMouseUp()).not.toThrow();

            // И не оставляет «застрявшего» состояния: pan-режим после подключения работает
            manager.init(canvas);
            manager.setCurrentDrawingMode('pan');
            manager.onMouseDown({ e: { clientX: 0, clientY: 0 } });
            manager.onMouseUp();

            expect(canvas.defaultCursor).toBe('grab');
        });

        it('сбрасывает isPanning и восстанавливает курсор', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setCurrentDrawingMode('pan');

            // Включаем панорамирование и отпускаем кнопку
            manager.onMouseDown({ e: { clientX: 0, clientY: 0 } });
            manager.onMouseUp();

            // Дальнейшее движение мыши не двигает viewport
            manager.onMouseMove({ e: { clientX: 50, clientY: 50 } });

            expect(canvas.viewportTransform[4]).toBe(0);
            expect(canvas.viewportTransform[5]).toBe(0);
            expect(canvas.defaultCursor).toBe('grab');
        });
    });

    describe('onMouseMove (panning)', () => {
        it('перемещает viewport при isPanning', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            // Начинаем панорамирование
            manager.setTemporaryPan(true);
            manager.onMouseDown({ e: { clientX: 100, clientY: 100 } });

            // Двигаем мышь
            manager.onMouseMove({ e: { clientX: 150, clientY: 120 } });

            expect(canvas.viewportTransform[4]).toBe(50); // deltaX = 150-100
            expect(canvas.viewportTransform[5]).toBe(20); // deltaY = 120-100
            expect(mockCoordinatesManager.update).toHaveBeenCalled();
        });

        it('ничего не делает если canvas не задан', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();

            // Без канваса обработчик не падает
            expect(() => manager.onMouseMove({ e: { clientX: 10, clientY: 10 } })).not.toThrow();

            // После подключения канваса перемещение мыши без панорамирования
            // не двигает viewport
            manager.init(canvas);
            manager.onMouseMove({ e: { clientX: 50, clientY: 50 } });

            expect(canvas.viewportTransform[4]).toBe(0);
            expect(canvas.viewportTransform[5]).toBe(0);
        });
    });

    describe('onMouseWheel', () => {
        it('ничего не делает если canvas не задан', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);

            manager.onMouseWheel({ e: { deltaY: -100 } });

            // Ни масштабирования, ни обновления координат
            expect(mockCoordinatesManager.update).not.toHaveBeenCalled();
        });

        it('масштабирует и обновляет координаты', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const preventDefault = vi.fn();
            const stopPropagation = vi.fn();

            manager.onMouseWheel({
                e: {
                    deltaY: -100,
                    offsetX: 400,
                    offsetY: 300,
                    preventDefault,
                    stopPropagation,
                },
            });

            expect(canvas.zoomToPoint).toHaveBeenCalled();
            expect(mockCoordinatesManager.update).toHaveBeenCalled();
            expect(preventDefault).toHaveBeenCalled();
            expect(stopPropagation).toHaveBeenCalled();
        });

        it('ограничивает zoom в пределах 0.1–5', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const zoomMock = canvas.getZoom as ReturnType<typeof vi.fn>;
            const zoomToPoint = canvas.zoomToPoint as ReturnType<typeof vi.fn>;
            const wheel = (deltaY: number) =>
                manager.onMouseWheel({
                    e: {
                        deltaY,
                        offsetX: 0,
                        offsetY: 0,
                        preventDefault: vi.fn(),
                        stopPropagation: vi.fn(),
                    },
                });

            // Уменьшение ниже нижней границы: 0.05 - 0.1 → клэмп в 0.1
            zoomMock.mockReturnValue(0.05);
            wheel(100);
            expect(zoomToPoint.mock.calls[0][1]).toBe(0.1);

            // Увеличение выше верхней границы: 4.99 + 0.1 → клэмп в 5
            zoomMock.mockReturnValue(4.99);
            wheel(-100);
            expect(zoomToPoint.mock.calls[1][1]).toBe(5);
        });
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

    describe('onSelectionCreated (мультивыделение)', () => {
        it('убирает стрелки из выделения и применяет тему к рамке', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const shapeA = { type: 'group', name: 's1' };
            const shapeB = { type: 'group', name: 's2' };
            const connection = { type: 'group', isConnection: true };
            let objects = [shapeA, shapeB, connection];
            const selection = {
                type: 'activeselection',
                getObjects: vi.fn().mockImplementation(() => objects),
                remove: vi.fn().mockImplementation((obj: unknown) => {
                    objects = objects.filter((o) => o !== obj);
                }),
                size: vi.fn().mockImplementation(() => objects.length),
            };
            canvas.getActiveObject = vi.fn().mockReturnValue(selection);

            manager.onSelectionCreated({ selected: [shapeA, connection] });

            expect(selection.remove).toHaveBeenCalledWith(connection);
            expect(canvas.setActiveObject).not.toHaveBeenCalled();
            expect(canvas.discardActiveObject).not.toHaveBeenCalled();
            expect(mockFabricManager.applySelectionControlsTheme).toHaveBeenCalledWith(selection, false);
            expect(canvas.requestRenderAll).toHaveBeenCalled();
        });

        it('переключает выделение на оставшуюся фигуру', () => {
            const deps = makeDeps();
            const manager = new CanvasManagerClass(deps);
            const canvas = makeCanvas();
            manager.init(canvas);

            const shape = { type: 'group', name: 's1' };
            const connection = { type: 'group', isConnection: true };
            let objects = [shape, connection];
            const selection = {
                type: 'activeselection',
                getObjects: vi.fn().mockImplementation(() => objects),
                remove: vi.fn().mockImplementation((obj: unknown) => {
                    objects = objects.filter((o) => o !== obj);
                }),
                size: vi.fn().mockImplementation(() => objects.length),
            };
            canvas.getActiveObject = vi.fn().mockReturnValue(selection);

            manager.onSelectionUpdated({ selected: [connection] });

            expect(selection.remove).toHaveBeenCalledWith(connection);
            expect(canvas.setActiveObject).toHaveBeenCalledWith(shape);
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

    describe('ручки изменения размера', () => {
        it('у изображения оставляет углы и запрещает отражение', () => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());
            manager.setDiagramInfo(makeDiagramInfo());

            const group = manager.upsertShape(makeShape({ type: 'image' }));

            expect(group?.controls.tl).toBeDefined();
            expect(group?.controls.tr).toBeDefined();
            expect(group?.controls.bl).toBeDefined();
            expect(group?.controls.br).toBeDefined();
            expect(group?.controls.ml).toBeDefined();
            expect(group?.controls.mr).toBeDefined();
            expect(group?.controls.mt).toBeDefined();
            expect(group?.controls.mb).toBeDefined();
            expect(group?.controls.mtr).toBeUndefined();
            expect(group?.lockScalingFlip).toBe(true);
            expect(group?.noScaleCache).toBe(false);
        });

        it('у остальных фигур оставляет только стороны', () => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());
            manager.setDiagramInfo(makeDiagramInfo());

            const group = manager.upsertShape(makeShape({ type: 'square' }));

            expect(group?.controls.tl).toBeUndefined();
            expect(group?.controls.tr).toBeUndefined();
            expect(group?.controls.bl).toBeUndefined();
            expect(group?.controls.br).toBeUndefined();
            expect(group?.controls.ml).toBeDefined();
            expect(group?.controls.mr).toBeDefined();
            expect(group?.controls.mt).toBeDefined();
            expect(group?.controls.mb).toBeDefined();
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
            mockShapeStoreManager.getById.mockReturnValue(makeShape({ id: 'img-1' }));

            (manager as unknown as { snapToGridObj(obj: unknown, action: 'scaling'): void }).snapToGridObj(
                group,
                'scaling',
            );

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
            mockShapeStoreManager.getById.mockReturnValue(makeShape({ id: 'img-1' }));

            (manager as unknown as { snapToGridObj(obj: unknown, action: 'scaling'): void }).snapToGridObj(
                group,
                'scaling',
            );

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
            { corner: 'tl', left: -140, top: -35 },
            { corner: 'tr', left: 340, top: -35 },
            { corner: 'bl', left: -140, top: 235 },
            { corner: 'br', left: 340, top: 235 },
        ])('угол $corner сохраняет пропорции и фиксирует противоположный угол', ({ corner, left, top }) => {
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
                left,
                top,
            });
        });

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
        function spyOnSnap(manager: CanvasManagerClass) {
            return vi
                .spyOn(manager as unknown as { snapToGridObj: (...args: unknown[]) => void }, 'snapToGridObj')
                .mockImplementation(() => undefined);
        }

        it('включает сохранение пропорций для угла без Shift', () => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());
            const snapSpy = spyOnSnap(manager);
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
            expect(snapSpy).toHaveBeenLastCalledWith(group, 'scaling', true, 'br');

            manager.onObjectScaling({ target: group, transform: { corner: 'br' }, e: { shiftKey: true } });
            expect(snapSpy).toHaveBeenLastCalledWith(group, 'scaling', false, 'br');
        });

        it('не сохраняет пропорции для боковой ручки', () => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());
            const snapSpy = spyOnSnap(manager);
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

            expect(snapSpy).toHaveBeenLastCalledWith(group, 'scaling', false, 'mr');
        });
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

    describe('expandPage', () => {
        function makeContentObject(bbox: { left: number; top: number; width: number; height: number }) {
            return {
                type: 'group',
                name: 's1',
                getObjects: () => [{}],
                getBoundingRect: () => bbox,
            };
        }

        /** Находит новый pageBorder среди добавленных Rect'ов после вызова. */
        function findAddedRects(canvas: ReturnType<typeof makeCanvas>) {
            return vi
                .mocked(canvas.add)
                .mock.calls.map(([obj]) => obj)
                .filter(
                    (obj) =>
                        (obj as { fill?: string }).fill === '#ffffff' &&
                        (obj as { width?: number }).width !== undefined,
                ) as { left: number; top: number; width: number; height: number }[];
        }

        beforeEach(() => {
            vi.useFakeTimers();
        });

        afterEach(() => {
            vi.useRealTimers();
        });

        it.each([
            {
                name: 'вправо: width растёт на PAGE_EXPAND_STEP, offsetX не меняется',
                direction: 'right' as const,
                expected: { left: 1000, top: 600, width: 2000, height: 1200 },
            },
            {
                name: 'влево: offsetX уменьшается на PAGE_EXPAND_STEP',
                direction: 'left' as const,
                expected: { left: 500, top: 600, width: 2000, height: 1200 },
            },
            {
                name: 'вниз: height растёт на PAGE_EXPAND_STEP, offsetY не меняется',
                direction: 'bottom' as const,
                expected: { left: 750, top: 850, width: 1500, height: 1700 },
            },
            {
                name: 'вверх: offsetY уменьшается на PAGE_EXPAND_STEP',
                direction: 'top' as const,
                expected: { left: 750, top: 350, width: 1500, height: 1700 },
            },
        ])('$name', ({ direction, expected }) => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            const rectsBefore = findAddedRects(canvas).length; // начальный pageBorder
            manager.expandPage(direction);

            const rects = findAddedRects(canvas);
            expect(rects.length).toBe(rectsBefore + 1); // новый pageBorder, без якорных объектов
            const newRect = rects[rects.length - 1];
            expect(newRect.width).toBe(expected.width);
            expect(newRect.height).toBe(expected.height);
            expect(newRect.left).toBe(expected.left);
            expect(newRect.top).toBe(expected.top);
        });

        it('не сбрасывает вьюпорт: centerView не вызывается, вместо него мягкая подстройка', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            // centerView вызывается при начальной загрузке (restoreState) — считаем
            const centerViewCallsBefore = vi.mocked(mockViewportManager.centerView).mock.calls.length;

            manager.expandPage('right');

            expect(vi.mocked(mockViewportManager.centerView).mock.calls.length).toBe(centerViewCallsBefore);
            // Новый правый край страницы: 2000, центр по вертикали: 600
            expect(mockViewportManager.ensurePointVisible).toHaveBeenCalledWith(2000, 600);
        });

        it('ничего не делает если страница ещё не нарисована', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.expandPage('right');

            expect(canvas.add).not.toHaveBeenCalled();
            expect(mockViewportManager.ensurePointVisible).not.toHaveBeenCalled();
        });

        it('после расширения авторазмер не сжимает страницу обратно', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            manager.expandPage('right');

            // Контент целиком внутри расширенной страницы — подгонка ничего не меняет
            canvas.getObjects = vi
                .fn()
                .mockReturnValue([makeContentObject({ left: 100, top: 100, width: 100, height: 100 })]);
            const removeCallsBefore = vi.mocked(canvas.remove).mock.calls.length;

            vi.advanceTimersByTime(150);

            expect(vi.mocked(canvas.remove).mock.calls.length).toBe(removeCallsBefore);
        });
    });

    describe('авторазмер страницы', () => {
        /**
         * Контент-объект (фигура): группа с именем, как её видит isShapeGroup.
         */
        function makeContentObject(bbox: { left: number; top: number; width: number; height: number }) {
            return {
                type: 'group',
                name: 's1',
                getObjects: () => [{}],
                getBoundingRect: () => bbox,
            };
        }

        function getObjectAddedHandler(canvas: ReturnType<typeof makeCanvas>) {
            // canvas типизирован как fabric.Canvas — снимаем типизацию, чтобы добраться
            // до mock-вызовов vi.fn()
            const calls = (canvas.on as unknown as { mock: { calls: unknown[][] } }).mock.calls;
            const call = calls.find(([event]) => event === 'object:added');
            if (!call) throw new Error('object:added handler не подписан в init');
            return call[1] as (options: { target?: unknown }) => void;
        }

        function findAddedRects(canvas: ReturnType<typeof makeCanvas>) {
            return vi
                .mocked(canvas.add)
                .mock.calls.map(([obj]) => obj)
                .filter(
                    (obj) =>
                        (obj as { fill?: string }).fill === '#ffffff' &&
                        (obj as { width?: number }).width !== undefined,
                ) as { left: number; top: number; width: number; height: number }[];
        }

        beforeEach(() => {
            vi.useFakeTimers();
        });

        afterEach(() => {
            vi.useRealTimers();
        });

        // Страница после setDiagramInfo без фигур: 1500x1200 в точке (0,0).
        // Подгонка: контент с отступом PAGE_PADDING=40, выравнивание по сетке наружу.
        it.each([
            {
                name: 'контент за правым краем — страница растёт вправо',
                bbox: { left: 1700, top: 100, width: 100, height: 100 },
                expected: { left: 920, top: 600, width: 1840, height: 1200 },
            },
            {
                name: 'контент за левым краем — страница растёт влево (offsetX уменьшается)',
                bbox: { left: -300, top: 100, width: 100, height: 100 },
                expected: { left: 580, top: 600, width: 1840, height: 1200 },
            },
            {
                name: 'контент за нижним краем — страница растёт вниз',
                bbox: { left: 100, top: 1300, width: 100, height: 100 },
                expected: { left: 750, top: 720, width: 1500, height: 1440 },
            },
            {
                name: 'контент за верхним краем — страница растёт вверх (offsetY уменьшается)',
                bbox: { left: 100, top: -300, width: 100, height: 100 },
                expected: { left: 750, top: 430, width: 1500, height: 1540 },
            },
        ])('$name', ({ bbox, expected }) => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            canvas.getObjects = vi.fn().mockReturnValue([makeContentObject(bbox)]);
            getObjectAddedHandler(canvas)({ target: makeContentObject(bbox) });

            vi.advanceTimersByTime(150);

            const rects = findAddedRects(canvas);
            expect(rects.length).toBe(2); // начальный pageBorder + подогнанный
            expect(rects[1].width).toBe(expected.width);
            expect(rects[1].height).toBe(expected.height);
            expect(rects[1].left).toBe(expected.left);
            expect(rects[1].top).toBe(expected.top);
        });

        it('контент внутри страницы — подгонка ничего не меняет', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            canvas.getObjects = vi
                .fn()
                .mockReturnValue([makeContentObject({ left: 100, top: 100, width: 100, height: 100 })]);
            getObjectAddedHandler(canvas)({
                target: makeContentObject({ left: 100, top: 100, width: 100, height: 100 }),
            });

            vi.advanceTimersByTime(150);

            expect(findAddedRects(canvas).length).toBe(1); // только начальный pageBorder
        });

        it('подгонка отложена (debounce): без паузы пересчёта нет', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            const bbox = { left: 1700, top: 100, width: 100, height: 100 };
            canvas.getObjects = vi.fn().mockReturnValue([makeContentObject(bbox)]);
            const handler = getObjectAddedHandler(canvas);

            handler({ target: makeContentObject(bbox) });
            vi.advanceTimersByTime(149);

            expect(findAddedRects(canvas).length).toBe(1);

            vi.advanceTimersByTime(1);

            expect(findAddedRects(canvas).length).toBe(2);
        });

        it('несколько событий подряд — одна подгонка', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            const oldPage = findAddedRects(canvas)[0];
            const bbox = { left: 1700, top: 100, width: 100, height: 100 };
            canvas.getObjects = vi.fn().mockReturnValue([makeContentObject(bbox)]);
            const handler = getObjectAddedHandler(canvas);

            handler({ target: makeContentObject(bbox) });
            vi.advanceTimersByTime(100);
            handler({ target: makeContentObject(bbox) });
            vi.advanceTimersByTime(150);

            // Старый pageBorder удалён ровно один раз (линии сетки не считаем)
            const removedOldPage = vi.mocked(canvas.remove).mock.calls.filter(([obj]) => obj === oldPage);
            expect(removedOldPage.length).toBe(1);
        });

        it.each([
            { name: 'линия сетки', target: { type: 'polyline' } },
            { name: 'рамка страницы', target: { type: 'rect' } },
            { name: 'курсор другого пользователя', target: { type: 'group' } },
            { name: 'бейдж комментариев', target: { type: 'group' } },
        ])('$name не запускает подгонку', ({ target }) => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            canvas.getObjects = vi.fn().mockReturnValue([{ type: 'polyline' }, { type: 'rect' }]);
            getObjectAddedHandler(canvas)({ target });

            vi.advanceTimersByTime(150);

            expect(findAddedRects(canvas).length).toBe(1);
            expect(vi.mocked(canvas.remove).mock.calls.length).toBe(0);
        });

        it('контент удалён — страница не сжимается (сжатие ленивое, при перезагрузке)', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            canvas.getObjects = vi.fn().mockReturnValue([]);
            getObjectAddedHandler(canvas)({
                target: makeContentObject({ left: 1700, top: 100, width: 100, height: 100 }),
            });

            vi.advanceTimersByTime(150);

            expect(findAddedRects(canvas).length).toBe(1);
            expect(vi.mocked(canvas.remove).mock.calls.length).toBe(0);
        });

        it('object:modified (конец перетаскивания) запускает подгонку', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            const bbox = { left: 1700, top: 100, width: 100, height: 100 };
            canvas.getObjects = vi.fn().mockReturnValue([makeContentObject(bbox)]);

            manager.onObjectModified({ target: makeContentObject(bbox) });

            vi.advanceTimersByTime(150);

            expect(findAddedRects(canvas).length).toBe(2);
        });

        it('upsertShape (WS-обновление чужой фигуры) запускает подгонку', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            const bbox = { left: 1700, top: 100, width: 100, height: 100 };
            canvas.getObjects = vi.fn().mockReturnValue([makeContentObject(bbox)]);
            mockShapeStoreManager.getById.mockReturnValue({
                ...makeShape(),
                fabricGroup: mockFabricManager.createShape(),
            } as unknown as ShapeElement);

            manager.upsertShape(makeShape({ left: 1750, top: 150 }));

            vi.advanceTimersByTime(150);

            expect(findAddedRects(canvas).length).toBe(2);
        });

        it('reset отменяет отложенную подгонку', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            const bbox = { left: 1700, top: 100, width: 100, height: 100 };
            canvas.getObjects = vi.fn().mockReturnValue([makeContentObject(bbox)]);
            getObjectAddedHandler(canvas)({ target: makeContentObject(bbox) });

            manager.reset();
            vi.advanceTimersByTime(150);

            expect(findAddedRects(canvas).length).toBe(1);
        });
    });
});
