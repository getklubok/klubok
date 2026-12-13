import { vi } from 'vitest';
import type { ShapeElement, ConnectionElement } from '../stores';
import type { DiagramInfo, DiagramShape, DiagramConnection } from '../ApiSpec';
import type { CanvasManager as CanvasManagerClass, CanvasManagerDependencies } from './CanvasManager';

export const mockFabricManager = {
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
};

export const mockShapeStoreManager = {
    add: vi.fn(),
    getById: vi.fn(),
    update: vi.fn(),
    remove: vi.fn(),
    getMaxOrderKey: vi.fn().mockReturnValue(null),
    countByType: vi.fn().mockReturnValue(0),
};

export const mockConnectionStoreManager = {
    add: vi.fn(),
    getByShapeIds: vi.fn(),
    getByShapeId: vi.fn().mockReturnValue([]),
    removeByShapeId: vi.fn(),
    removeByShapeIds: vi.fn(),
    getByConnectionObject: vi.fn(),
    removeByConnectionObject: vi.fn(),
};

export const mockCommentBadgeManager = {
    set: vi.fn(),
    increment: vi.fn(),
    updatePosition: vi.fn(),
    remove: vi.fn(),
};

export const mockControlsManager = {
    setConnectionBaseControl: vi.fn(),
    addConnectionDeleteControl: vi.fn(),
};

export const mockWebSocketManager = {
    sendCursorMove: vi.fn(),
};

export const mockAutoSaveService = {
    setInitialState: vi.fn(),
};

export const mockCoordinatesManager = {
    update: vi.fn(),
    set: vi.fn(),
};

export const mockViewportManager = {
    centerView: vi.fn(),
    ensurePointVisible: vi.fn(),
};

// Обёртки истории обязаны исполнять колбэк: иначе обёрнутые мутации
// (создание фигуры, обновление стора и т.д.) не выполнялись бы вовсе
export const mockHistoryManager = {
    run: vi.fn((_name: string, fn: () => unknown) => fn()),
    runAsync: vi.fn((_name: string, fn: () => Promise<unknown>) => fn()),
    undo: vi.fn(),
    redo: vi.fn(),
    reset: vi.fn(),
    invalidateEntities: vi.fn(),
};

export const mockTextEditorManager = {
    startEditing: vi.fn(),
};

export const mockImageUploading = {
    update: vi.fn(),
    set: vi.fn(),
};

export const clearStateMock = vi.fn();
export const coordinatesMock = { set: vi.fn() };
export const contextMenu = { set: vi.fn() };
export const selectedObject = { set: vi.fn(), update: vi.fn() };
export const imageViewerUrl = { set: vi.fn() };

export const mockStores = {
    clearState: clearStateMock,
    coordinates: coordinatesMock,
    contextMenu,
    selectedObject,
    imageViewerUrl,
    imageUploading: mockImageUploading,
};

export function makeCanvas() {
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
        getActiveObject: vi.fn(),
        discardActiveObject: vi.fn(),
        defaultCursor: 'default',
        hoverCursor: 'default',
        viewportTransform: [1, 0, 0, 1, 0, 0],
        selectionColor: '',
        selectionBorderColor: '',
    } as unknown as import('fabric/es').Canvas;
}

export function makeDeps(overrides: Partial<CanvasManagerDependencies> = {}): CanvasManagerDependencies {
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

export function makeShape(overrides: Partial<ShapeElement> = {}): ShapeElement {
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

export function makeDiagramInfo(overrides: Partial<DiagramInfo> = {}): DiagramInfo {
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

export function makeScalingGroup(options: {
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

export function snapScaling(manager: CanvasManagerClass, group: { __corner?: string }, keepRatio: boolean) {
    manager.onObjectScaling({
        target: group,
        transform: { corner: group.__corner },
        e: { shiftKey: !keepRatio },
    });
}

export function getObjectAddedHandler(canvas: ReturnType<typeof makeCanvas>) {
    // canvas типизирован как fabric.Canvas — снимаем типизацию, чтобы добраться
    // до mock-вызовов vi.fn()
    const calls = (canvas.on as unknown as { mock: { calls: unknown[][] } }).mock.calls;
    const call = calls.find(([event]) => event === 'object:added');
    if (!call) throw new Error('object:added handler не подписан в init');
    return call[1] as (options: { target?: unknown }) => void;
}

export function resetCanvasManagerMocks() {
    vi.clearAllMocks();
    vi.spyOn(console, 'log').mockImplementation(() => {});
    vi.spyOn(console, 'error').mockImplementation(() => {});

    // Восстанавливаем значения по умолчанию, изменённые внутри отдельных тестов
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
    mockConnectionStoreManager.getByShapeIds.mockImplementation(() => {});
    mockConnectionStoreManager.getByConnectionObject.mockImplementation(() => {});
    mockShapeStoreManager.getById.mockImplementation(() => {});
    mockShapeStoreManager.getMaxOrderKey.mockReturnValue(null);
    mockShapeStoreManager.countByType.mockReturnValue(0);
}
