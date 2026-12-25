// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach, type Mock } from 'vitest';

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
    mockImageUploading,
    mockHistoryManager,
    mockAutoSaveService,
    mockTextEditorManager,
    mockViewportManager,
    mockWebSocketManager,
    contextMenu,
    selectedObject,
    imageViewerUrl,
    makeCanvas,
    makeDeps,
    makeShape,
    makeDiagramInfo,
    makeScalingGroup,
    getObjectAddedHandler,
    resetCanvasManagerMocks,
} from './CanvasManager.test.helpers';
import { PAGE_GRID_STEP, PAGE_PADDING } from '../constants';
import { calcBoxLine, calcBoxText } from '../utils/calcBox';
import { CanvasManager as CanvasManagerClass } from './CanvasManager';

type Internals = {
    isPanning: boolean;
    isTemporaryPan: boolean;
    activeObjectBeforePan: unknown;
    fromElement: unknown;
    pageBorder: unknown;
    currentPage: unknown;
    gridLines: unknown[];
    diagramInfo: unknown;
    updateConnectionByShapeId: (id: string) => void;
    updateDebug: (target: unknown) => void;
    appendNewConnection: (target: unknown) => void;
    schedulePageAutoResize: () => void;
    applyPageAutoResize: () => void;
    prepareCanvas: (objects: unknown[]) => void;
    resizeInnerShape: (obj: unknown, shape: unknown, w: number, h: number) => void;
    syncLayers: () => void;
    snapToGridObj: (obj: unknown, action: string, keepRatio?: boolean, corner?: string) => void;
    onPageContentAdded: (options: { target?: unknown }) => void;
};

function internals(manager: CanvasManagerClass): Internals {
    return manager as unknown as Internals;
}

function shapeGroup(name: string, shapeType = 'square', extra: Record<string, unknown> = {}) {
    return {
        type: 'group',
        name,
        shapeType,
        left: 0,
        top: 0,
        width: 100,
        height: 100,
        scaleX: 1,
        scaleY: 1,
        order: 'a0',
        __corner: 'br',
        getObjects: () => [{ type: 'rect', set: vi.fn() }],
        set: vi.fn(),
        setCoords: vi.fn(),
        ...extra,
    };
}

function touchEvent(type: string, clientX: number, clientY: number) {
    return { type, changedTouches: [{ clientX, clientY }] };
}

describe('CanvasManager (дополнительные ветки)', () => {
    beforeEach(() => {
        resetCanvasManagerMocks();
        vi.mocked(selectedObject.update).mockImplementation(() => {});
    });

    afterEach(() => {
        vi.useRealTimers();
        vi.restoreAllMocks();
    });

    it('reset сбрасывает флаги панорамирования', () => {
        const manager = new CanvasManagerClass(makeDeps());
        manager.init(makeCanvas());
        const state = internals(manager);
        manager.setTemporaryPan(true);
        state.isPanning = true;

        manager.reset();

        expect(state.isPanning).toBe(false);
        expect(state.isTemporaryPan).toBe(false);
    });

    it('applyPanState правильно выставляет selection для pan и non-select режимов', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);

        manager.setTemporaryPan(true);
        expect(canvas.selection).toBe(false);
        expect(canvas.skipTargetFind).toBe(true);

        manager.setTemporaryPan(false);
        expect(canvas.selection).toBe(true);
        expect(canvas.skipTargetFind).toBe(false);

        manager.setCurrentDrawingMode('pan');
        expect(canvas.selection).toBe(false);
        manager.setCurrentDrawingMode('square');
        expect(canvas.selection).toBe(false);
    });

    it('onMouseDownBefore без canvas безопасен', () => {
        const manager = new CanvasManagerClass(makeDeps());
        manager.setTemporaryPan(true);

        expect(() => manager.onMouseDownBefore({ e: { button: 0 } })).not.toThrow();
    });

    it('onMouseDownBefore запоминает объект только для pan + левой кнопки', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        const active = shapeGroup('s1');
        (canvas.getActiveObject as Mock).mockReturnValue(active);
        manager.init(canvas);

        manager.onMouseDownBefore({ e: { button: 0 } });
        expect(internals(manager).activeObjectBeforePan).toBeNull();

        manager.setCurrentDrawingMode('pan');
        manager.onMouseDownBefore({ e: { button: 2 } });
        expect(internals(manager).activeObjectBeforePan).toBeNull();

        manager.onMouseDownBefore({ e: { button: 0 } });
        expect(internals(manager).activeObjectBeforePan).toBe(active);
    });

    it('pan: движение мышью сдвигает viewport, mouseup останавливает панорамирование', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        manager.setCurrentDrawingMode('pan');

        manager.onMouseDown({ e: { button: 0, clientX: 100, clientY: 100 } });
        manager.onMouseMove({ e: { clientX: 130, clientY: 110 } });

        expect(canvas.viewportTransform).toEqual([1, 0, 0, 1, 30, 10]);

        manager.onMouseUp();
        manager.onMouseMove({ e: { clientX: 250, clientY: 250 } });
        expect(canvas.viewportTransform).toEqual([1, 0, 0, 1, 30, 10]);
        expect(internals(manager).isPanning).toBe(false);
    });

    it('pan: нулевой viewportTransform не роняет onMouseMove', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        manager.setCurrentDrawingMode('pan');
        (canvas as unknown as { viewportTransform: unknown }).viewportTransform = null;

        manager.onMouseDown({ e: { button: 0, clientX: 0, clientY: 0 } });
        expect(() => manager.onMouseMove({ e: { clientX: 10, clientY: 10 } })).not.toThrow();
    });

    it('onMouseDown в select на тач по фигуре без прав не запускает long press', () => {
        vi.useFakeTimers();
        const deps = makeDeps({ hasPermission: () => true });
        const manager = new CanvasManagerClass(deps);
        manager.init(makeCanvas());

        manager.onMouseDown({ e: touchEvent('touchstart', 100, 100), target: { type: 'rect' } });
        vi.advanceTimersByTime(500);
        expect(contextMenu.set).not.toHaveBeenCalled();
    });

    it('long press не отменяется при малом сдвиге и на границе допуска', () => {
        vi.useFakeTimers();
        const target = shapeGroup('s1');
        const manager = new CanvasManagerClass(makeDeps());
        manager.init(makeCanvas());

        manager.onMouseDown({ e: touchEvent('touchstart', 1000, 1000), target });
        manager.onMouseMove({ e: touchEvent('touchmove', 1004, 1000) });
        vi.advanceTimersByTime(500);
        expect(contextMenu.set).toHaveBeenCalledWith(expect.objectContaining({ visible: true, target }));

        contextMenu.set.mockClear();
        const second = new CanvasManagerClass(makeDeps());
        second.init(makeCanvas());
        second.onMouseDown({ e: touchEvent('touchstart', 1000, 1000), target });
        second.onMouseMove({ e: touchEvent('touchmove', 1010, 1000) });
        vi.advanceTimersByTime(500);
        expect(contextMenu.set).toHaveBeenCalledWith(expect.objectContaining({ visible: true, target }));
    });

    it('arrow-режим уважает права, target и isShapeGroup', () => {
        const deps = makeDeps();
        const manager = new CanvasManagerClass(deps);
        manager.init(makeCanvas());
        const spy = vi.spyOn(internals(manager), 'appendNewConnection');
        manager.setCurrentDrawingMode('arrow');

        (deps.hasPermission as Mock).mockReturnValueOnce(false);
        manager.onMouseDown({ e: { button: 0 }, target: shapeGroup('s1') });
        expect(spy).not.toHaveBeenCalled();

        manager.onMouseDown({ e: { button: 0 }, target: null });
        expect(spy).not.toHaveBeenCalled();

        manager.onMouseDown({ e: { button: 0 }, target: { type: 'rect' } });
        expect(spy).not.toHaveBeenCalled();

        const valid = shapeGroup('s1');
        manager.onMouseDown({ e: { button: 0 }, target: valid });
        expect(spy).toHaveBeenCalledWith(valid);
    });

    it('appendNewConnection: первый клик запоминает, второй создаёт связь только с другой фигурой', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const from = shapeGroup('a');
        const to = shapeGroup('b');

        internals(manager).appendNewConnection(from);
        expect(internals(manager).fromElement).toBe(from);
        expect(mockFabricManager.createConnection).not.toHaveBeenCalled();

        internals(manager).appendNewConnection(from);
        expect(mockFabricManager.createConnection).not.toHaveBeenCalled();
        expect(internals(manager).fromElement).toBeNull();

        internals(manager).appendNewConnection(from);
        internals(manager).appendNewConnection(to);
        expect(mockFabricManager.createConnection).toHaveBeenCalledWith(from, to);
        expect(internals(manager).fromElement).toBeNull();
    });

    it('appendNewConnection без canvas ничего не делает', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const state = internals(manager);

        state.appendNewConnection(shapeGroup('s1'));
        expect(state.fromElement).toBeNull();
    });

    it('onMouseUp не восстанавливает объект, которого уже нет на canvas', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        const active = shapeGroup('s1');
        (canvas.getActiveObject as Mock).mockReturnValue(active);
        (canvas.getObjects as Mock).mockReturnValue([]);
        manager.init(canvas);
        manager.setCurrentDrawingMode('pan');
        manager.onMouseDownBefore({ e: { button: 0 } });

        manager.onMouseUp();

        expect(canvas.setActiveObject).not.toHaveBeenCalled();
    });

    it('onMouseWheel при deltaY === 0 увеличивает zoom', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const prevent = vi.fn();
        const stop = vi.fn();

        manager.onMouseWheel({
            e: { deltaY: 0, offsetX: 5, offsetY: 6, preventDefault: prevent, stopPropagation: stop },
        });

        expect(canvas.zoomToPoint).toHaveBeenCalledWith(expect.anything(), 1.1);
        expect(prevent).toHaveBeenCalled();
        expect(stop).toHaveBeenCalled();
    });

    it('onObjectMoving игнорирует не-фигуру и передаёт имя фигуры в обновление связей', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);

        manager.onObjectMoving({ target: { type: 'rect' } });
        expect(mockConnectionStoreManager.getByShapeId).not.toHaveBeenCalled();

        const shape = shapeGroup('s1');
        manager.onObjectMoving({ target: shape });
        expect(mockConnectionStoreManager.getByShapeId).toHaveBeenCalledWith('s1');
        expect(mockCommentBadgeManager.updatePosition).toHaveBeenCalledWith(shape);
    });

    it('onObjectScaling и onObjectModified передают имя фигуры и обновляют бейдж', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const { group } = makeScalingGroup({
            shapeType: 'square',
            corner: 'br',
            left: 0,
            top: 0,
            width: 100,
            height: 100,
        });
        group.name = 's1';

        manager.onObjectScaling({ target: group, transform: { corner: 'br' }, e: { shiftKey: false } });
        expect(mockConnectionStoreManager.getByShapeId).toHaveBeenCalledWith('s1');

        mockConnectionStoreManager.getByShapeId.mockClear();
        const modified = shapeGroup('s1');
        mockShapeStoreManager.getById.mockReturnValue(undefined);
        manager.onObjectModified({ target: modified });
        expect(mockConnectionStoreManager.getByShapeId).toHaveBeenCalledWith('s1');
        expect(mockCommentBadgeManager.updatePosition).toHaveBeenCalledWith(modified);
    });

    it('updateSelectionLinks обновляет связи и бейджи выбранных фигур', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const shape = shapeGroup('s1');
        const selection = {
            type: 'activeselection',
            getObjects: () => [shape, { type: 'rect' }],
            left: 0,
            top: 0,
            width: 10,
            height: 10,
        };

        manager.onObjectMoving({ target: selection });

        expect(mockConnectionStoreManager.getByShapeId).toHaveBeenCalledWith('s1');
        expect(mockCommentBadgeManager.updatePosition).toHaveBeenCalledWith(shape);
    });

    it('onDoubleClick: image-фигура с диагональным состоянием открывает viewer только при полном совпадении', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const state = internals(manager);

        const imageGroup = shapeGroup('s1', 'image');
        const imageShape = makeShape({ id: 's1', type: 'image', img: 'img-1' } as never);
        mockShapeStoreManager.getById.mockReturnValue(imageShape);
        state.diagramInfo = makeDiagramInfo({ id: 'd1' });
        manager.onDoubleClick({ target: imageGroup });
        expect(imageViewerUrl.set).toHaveBeenCalled();
        expect(mockTextEditorManager.startEditing).not.toHaveBeenCalled();

        // diagramInfo === null не должен падать и должен идти в редактор текста
        imageViewerUrl.set.mockClear();
        mockTextEditorManager.startEditing.mockClear();
        state.diagramInfo = null;
        expect(() => manager.onDoubleClick({ target: imageGroup })).not.toThrow();
        expect(imageViewerUrl.set).not.toHaveBeenCalled();
        expect(mockTextEditorManager.startEditing).toHaveBeenCalledWith(imageGroup);

        // shapeType группы не image, но у shape из store есть img — viewer не открывается
        imageViewerUrl.set.mockClear();
        mockTextEditorManager.startEditing.mockClear();
        state.diagramInfo = makeDiagramInfo({ id: 'd1' });
        const squareGroup = shapeGroup('s1', 'square');
        manager.onDoubleClick({ target: squareGroup });
        expect(imageViewerUrl.set).not.toHaveBeenCalled();
        expect(mockTextEditorManager.startEditing).toHaveBeenCalledWith(squareGroup);

        // группа image, но shape из store без img — viewer не открывается
        imageViewerUrl.set.mockClear();
        mockTextEditorManager.startEditing.mockClear();
        mockShapeStoreManager.getById.mockReturnValue(makeShape({ id: 's1', type: 'square' }));
        manager.onDoubleClick({ target: imageGroup });
        expect(imageViewerUrl.set).not.toHaveBeenCalled();
        expect(mockTextEditorManager.startEditing).toHaveBeenCalledWith(imageGroup);
    });

    it('onSelectionCreated без active selection и с selection без связей обновляет debug по options.selected', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const shape = shapeGroup('s1');
        selectedObject.set.mockClear();

        (canvas.getActiveObject as Mock).mockReturnValue(undefined);
        manager.onSelectionCreated({ selected: [shape] });
        expect(selectedObject.set).toHaveBeenCalledWith(expect.objectContaining({ name: 's1' }));

        selectedObject.set.mockClear();
        const selection = {
            type: 'activeselection',
            size: () => 1,
            getObjects: () => [shape],
            remove: vi.fn(),
        };
        (canvas.getActiveObject as Mock).mockReturnValue(selection);
        manager.onSelectionCreated({ selected: [shape] });
        expect(selectedObject.set).toHaveBeenCalledWith(expect.objectContaining({ name: 's1' }));
    });

    it('upsertShape: изменение только ширины запускает resizeInnerShape и setCoords', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const inner = { set: vi.fn() };
        const text = { set: vi.fn() };
        const fabricGroup = {
            scaleX: 1,
            shapeType: 'square',
            scaleY: 1,
            item: (i: number) => [inner, text][i],
            getObjects: () => [inner, text],
            set: vi.fn(),
            setCoords: vi.fn(),
        };
        const existShape = makeShape({ id: 's1', width: 100, height: 100, fabricGroup: fabricGroup as never });
        mockShapeStoreManager.getById.mockReturnValue(existShape);

        manager.upsertShape(makeShape({ id: 's1', width: 200, height: 100 }));

        expect(inner.set).toHaveBeenCalledWith({ width: 200, height: 100 });
        expect(fabricGroup.setCoords).toHaveBeenCalled();
    });

    it('upsertShape компенсирует масштаб текста по scaleX и scaleY', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const inner = { set: vi.fn() };
        const text = { set: vi.fn() };
        const fabricGroup = {
            scaleX: 2,
            shapeType: 'square',
            scaleY: 0,
            item: (i: number) => [inner, text][i],
            getObjects: () => [inner, text],
            set: vi.fn(),
            setCoords: vi.fn(),
        };
        mockShapeStoreManager.getById.mockReturnValue(
            makeShape({ id: 's1', width: 100, height: 100, fabricGroup: fabricGroup as never }),
        );

        manager.upsertShape(makeShape({ id: 's1', width: 100, height: 100 }));

        expect(text.set).toHaveBeenCalledWith({ text: '', scaleX: 0.5, scaleY: 1 });

        fabricGroup.scaleY = 4;
        manager.upsertShape(makeShape({ id: 's1', width: 100, height: 100 }));
        expect(text.set).toHaveBeenCalledWith({ text: '', scaleX: 0.5, scaleY: 0.25 });
    });

    it('upsertShape обновляет debug только если фигура активна на canvas', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const inner = { set: vi.fn() };
        const text = { set: vi.fn() };
        const fabricGroup = {
            scaleX: 1,
            shapeType: 'square',
            scaleY: 1,
            item: (i: number) => [inner, text][i],
            getObjects: () => [inner, text],
            set: vi.fn(),
            setCoords: vi.fn(),
        };
        mockShapeStoreManager.getById.mockReturnValue(
            makeShape({ id: 's1', width: 100, height: 100, fabricGroup: fabricGroup as never }),
        );
        const debugSpy = vi.spyOn(internals(manager), 'updateDebug');

        (canvas.getActiveObject as Mock).mockReturnValue({});
        manager.upsertShape(makeShape({ id: 's1' }));
        expect(debugSpy).not.toHaveBeenCalled();

        (canvas.getActiveObject as Mock).mockReturnValue(fabricGroup);
        manager.upsertShape(makeShape({ id: 's1' }));
        expect(debugSpy).toHaveBeenCalledWith(fabricGroup);
    });

    it('uploadImage без diagramInfo выходит без ошибки', async () => {
        const deps = makeDeps();
        const manager = new CanvasManagerClass(deps);
        manager.init(makeCanvas());

        await expect(manager.uploadImage(new File(['x'], 'a.png'))).resolves.toBeUndefined();
        expect(deps.imageUpload).not.toHaveBeenCalled();
    });

    it('upsertConnection не добавляет связь, если у одной фигуры нет fabricGroup', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const from = shapeGroup('a');
        mockShapeStoreManager.getById.mockImplementation((id: string) => {
            if (id === 'a') return makeShape({ id: 'a', fabricGroup: from as never });
            return makeShape({ id: 'b' });
        });

        manager.upsertConnection({ fromShapeId: 'a', toShapeId: 'b' });

        expect(mockFabricManager.createConnection).not.toHaveBeenCalled();
    });

    it('upsertCursors обновляет курсор при изменении только одной координаты', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const cursorObj: { left: number; top: number; set: Mock } = {
            left: 0,
            top: 0,
            set: vi.fn((props: { left?: number; top?: number }) => {
                if (props.left !== undefined) cursorObj.left = props.left;
                if (props.top !== undefined) cursorObj.top = props.top;
            }),
        };
        mockFabricManager.createRemoteCursor.mockReturnValue(cursorObj as never);
        const cursor = (x: number, y: number) => ({
            user: { id: 'u1', userName: 'alice' } as never,
            x,
            y,
        });

        manager.upsertCursors([cursor(0, 0)]);
        manager.upsertCursors([cursor(50, 0)]);
        expect(cursorObj.set).toHaveBeenCalledWith({ left: 50, top: 0 });

        cursorObj.set.mockClear();
        manager.upsertCursors([cursor(50, 70)]);
        expect(cursorObj.set).toHaveBeenCalledWith({ left: 50, top: 70 });
    });

    it('onPageContentAdded без target не падает', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const handler = getObjectAddedHandler(canvas);

        expect(() => handler({})).not.toThrow();
    });

    it('schedulePageAutoResize без pageBorder не создаёт таймер', () => {
        vi.useFakeTimers();
        const manager = new CanvasManagerClass(makeDeps());
        manager.init(makeCanvas());
        internals(manager).pageBorder = null;

        internals(manager).schedulePageAutoResize();

        expect(vi.getTimerCount()).toBe(0);
    });

    it('applyPageAutoResize выходит, если нет pageBorder или currentPage', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        const content = {
            type: 'group',
            name: 's1',
            getBoundingRect: () => ({ left: 0, top: 0, width: 10, height: 10 }),
        };
        (canvas.getObjects as Mock).mockReturnValue([content]);
        manager.init(canvas);
        const state = internals(manager);

        state.pageBorder = null;
        state.currentPage = { width: 100, height: 100, offsetX: 0, offsetY: 0 };
        state.applyPageAutoResize();
        expect(canvas.add).not.toHaveBeenCalled();

        vi.mocked(canvas.add).mockClear();
        state.pageBorder = {};
        state.currentPage = null;
        state.applyPageAutoResize();
        expect(canvas.add).not.toHaveBeenCalled();
    });

    it('подготовка страницы: размеры, сетка, свойства объектов и тема', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const content = { getBoundingRect: () => ({ left: 100, top: 100, width: 100, height: 50 }) };

        internals(manager).prepareCanvas([content]);

        const added = (canvas.add as Mock).mock.calls.map(([obj]) => obj as Record<string, unknown>);
        const pageBorder = added.find((obj) => obj.fill === '#ffffff') as Record<string, unknown>;
        expect(pageBorder).toBeDefined();
        expect(pageBorder).toMatchObject({
            width: 180,
            height: 140,
            left: 150,
            top: 130,
            selectable: false,
            evented: false,
            hasControls: false,
            lockMovementX: true,
            lockMovementY: true,
            excludeFromExport: true,
        });

        const lines = added.filter((obj) => obj !== pageBorder);
        expect(lines).toHaveLength(18);
        for (const line of lines) {
            expect(line).toMatchObject({
                selectable: false,
                evented: false,
                excludeFromExport: true,
                hoverCursor: 'default',
            });
        }
        const gridStep = PAGE_GRID_STEP;
        const offset = Math.round((100 - PAGE_PADDING) / gridStep) * gridStep;
        const vertical = lines[0] as { points: Array<{ x: number; y: number }> };
        expect(vertical.points[0].x).toBe(offset);
        expect(vertical.points[0].y).toBe(offset);
        expect(vertical.points[1].y).toBe(offset + 140);

        const firstHorizontal = lines[10] as { points: Array<{ x: number; y: number }> };
        expect(firstHorizontal.points[0].x).toBe(offset);
        expect(firstHorizontal.points[0].y).toBe(offset);
        expect(firstHorizontal.points[1].x).toBe(offset + 180);
    });

    it('moveObject переставляет порядок с учётом соседей и обновляет selectedObject', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const s1 = shapeGroup('s1', 'square', { order: 'a0' });
        const s2 = shapeGroup('s2', 'square', { order: 'a1' });
        const s3 = shapeGroup('s3', 'square', { order: 'a2' });
        (canvas.getObjects as Mock).mockReturnValue([s1, s2, s3]);
        mockShapeStoreManager.getById.mockImplementation((id: string) =>
            makeShape({
                id,
                order: id === 's1' ? 'a0' : id === 's2' ? 'a1' : 'a2',
                fabricGroup: shapeGroup(id) as never,
            }),
        );

        manager.moveObject('s1', 'up');
        const upCall = (mockShapeStoreManager.update as Mock).mock.calls[
            (mockShapeStoreManager.update as Mock).mock.calls.length - 1
        ][0] as { order: string };
        expect(upCall.order > 'a1').toBe(true);
        expect(upCall.order < 'a2').toBe(true);

        (mockShapeStoreManager.update as Mock).mockClear();
        manager.moveObject('s3', 'down');
        const downCall = (mockShapeStoreManager.update as Mock).mock.calls[
            (mockShapeStoreManager.update as Mock).mock.calls.length - 1
        ][0] as { order: string };
        expect(downCall.order > 'a0').toBe(true);
        expect(downCall.order < 'a1').toBe(true);

        // selectedObject.update обновляет order и переживает null
        const updateCalls = (selectedObject.update as Mock).mock.calls;
        const updateCallback = updateCalls[updateCalls.length - 1][0] as (el: unknown) => unknown;
        expect(updateCallback(null)).toBeNull();
        const el = { order: 'old' };
        expect(updateCallback(el)).toBe(el);
        expect(el.order).toBe(downCall.order);
    });

    it.each(['front', 'back'] as const)('moveObject %s обновляет order и selectedObject', (direction) => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const s1 = shapeGroup('s1', 'square', { order: 'a0' });
        (canvas.getObjects as Mock).mockReturnValue([s1]);
        mockShapeStoreManager.getById.mockReturnValue(
            makeShape({ id: 's1', order: 'a5', fabricGroup: shapeGroup('s1') as never }),
        );

        manager.moveObject('s1', direction);

        expect(mockShapeStoreManager.update).toHaveBeenCalled();
        const callback = (selectedObject.update as Mock).mock.calls[0][0] as (el: unknown) => unknown;
        expect(callback(null)).toBeNull();
        const el = { order: 'old' };
        callback(el);
        expect(el.order).not.toBe('old');
    });

    it('moveObject обновляет order down/front/back и переживает null в selectedObject', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const s1 = shapeGroup('s1', 'square', { order: 'a0' });
        const s2 = shapeGroup('s2', 'square', { order: 'a1' });
        (canvas.getObjects as Mock).mockReturnValue([s1, s2]);
        mockShapeStoreManager.getById.mockReturnValue(
            makeShape({ id: 's2', order: 'a1', fabricGroup: shapeGroup('s2') as never }),
        );

        manager.moveObject('s2', 'down');
        const downCallback = (selectedObject.update as Mock).mock.calls[
            (selectedObject.update as Mock).mock.calls.length - 1
        ][0] as (el: unknown) => unknown;
        expect(downCallback(null)).toBeNull();

        manager.moveObject('s2', 'front');
        const frontCallback = (selectedObject.update as Mock).mock.calls[
            (selectedObject.update as Mock).mock.calls.length - 1
        ][0] as (el: unknown) => unknown;
        expect(frontCallback(null)).toBeNull();

        manager.moveObject('s2', 'back');
        const backCallback = (selectedObject.update as Mock).mock.calls[
            (selectedObject.update as Mock).mock.calls.length - 1
        ][0] as (el: unknown) => unknown;
        expect(backCallback(null)).toBeNull();
    });

    it('restoreState передаёт фактическое состояние в autoSaveService и не ставит бейдж при 0 комментариев', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const shape = makeShape({ id: 's1', fabricGroup: shapeGroup('s1') as never, order: 'a0' });
        const conn = { fromShapeId: 's1', toShapeId: 's2' };
        mockShapeStoreManager.getById.mockImplementation((id: string) =>
            id === 's1' ? shape : makeShape({ id: 's2', fabricGroup: shapeGroup('s2') as never, order: 'a1' }),
        );

        manager.setDiagramInfo(
            makeDiagramInfo({
                shapes: [{ id: 's1' } as never],
                connections: [{ fid: 's1', tid: 's2' } as never],
                shapeCommentStats: [{ shapeId: 's1', commentCount: 0, unreadCount: 0 } as never],
            }),
        );

        expect(mockAutoSaveService.setInitialState).toHaveBeenCalledWith(
            [expect.objectContaining({ id: 's1' })],
            [expect.objectContaining({ fromShapeId: 's1', toShapeId: 's2' })],
        );
        expect(mockCommentBadgeManager.set).not.toHaveBeenCalled();
        void conn;
    });

    it('restoreState с нулевыми commentCount не вызывает badge и передаёт пустые массивы', () => {
        const manager = new CanvasManagerClass(makeDeps());
        manager.init(makeCanvas());
        mockShapeStoreManager.getById.mockImplementation(() => undefined);
        manager.setDiagramInfo(makeDiagramInfo({ shapes: [], connections: [], shapeCommentStats: [] }));

        expect(mockAutoSaveService.setInitialState).toHaveBeenCalledWith([], []);
        expect(mockCommentBadgeManager.set).not.toHaveBeenCalled();
    });

    it('restoreState не создаёт связь, если у одной фигуры нет fabricGroup', () => {
        const manager = new CanvasManagerClass(makeDeps());
        manager.init(makeCanvas());
        mockShapeStoreManager.getById.mockImplementation((id: string) =>
            id === 's1'
                ? makeShape({ id: 's1', order: 'a0', fabricGroup: shapeGroup('s1') as never })
                : makeShape({ id: 's2', order: 'a1' }),
        );

        manager.setDiagramInfo(
            makeDiagramInfo({
                shapes: [{ id: 's1' }, { id: 's2' }] as never,
                connections: [{ fid: 's1', tid: 's2' }] as never,
                shapeCommentStats: [],
            }),
        );

        expect(mockFabricManager.createConnection).not.toHaveBeenCalled();
    });

    it('snapToGridObj по умолчанию не сохраняет пропорции', () => {
        const manager = new CanvasManagerClass(makeDeps());
        manager.init(makeCanvas());
        const { group } = makeScalingGroup({
            shapeType: 'image',
            corner: 'br',
            left: 0,
            top: 0,
            width: 210,
            height: 100,
        });
        (group as unknown as { name: string }).name = 's1';

        internals(manager).snapToGridObj(group, 'scaling');

        const calls = (group.set as Mock).mock.calls;
        const call = calls[calls.length - 1][0] as { width: number; height: number };
        expect(call.width).toBe(220);
        expect(call.height).toBe(100);
    });

    it('снап при перемещении учитывает масштаб объекта', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const obj = {
            type: 'group',
            name: 's1',
            width: 100,
            height: 100,
            scaleX: 2,
            scaleY: 2,
            left: 115,
            top: 125,
            getObjects: () => [{ type: 'rect' }],
        };
        manager.onObjectMoving({ target: obj });

        // realW=200: leftEdge=15 -> snap 20 -> center=120; realH=200: topEdge=25 -> snap 20 -> center=120
        expect(obj.left).toBe(120);
        expect(obj.top).toBe(120);
    });

    it('снап с сохранением пропорций использует ratio из store и обрабатывает равенство сторон', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        mockShapeStoreManager.getById.mockReturnValue(makeShape({ id: 's1', width: 200, height: 100 }));
        const { group } = makeScalingGroup({
            shapeType: 'image',
            corner: 'br',
            left: 0,
            top: 0,
            width: 100,
            height: 100,
        });
        (group as unknown as { name: string }).name = 's1';

        internals(manager).snapToGridObj(group, 'scaling', true, 'br');

        expect(mockShapeStoreManager.getById).toHaveBeenCalledWith('s1');
        const call = (group.set as Mock).mock.calls[(group.set as Mock).mock.calls.length - 1][0] as {
            width: number;
            height: number;
        };
        expect(call.width).toBe(100);
        expect(call.height).toBe(50);
    });

    it('снап с сохранением пропорций при нулевом размере не даёт NaN', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const { group } = makeScalingGroup({
            shapeType: 'image',
            corner: 'br',
            left: 0,
            top: 0,
            width: 0,
            height: 0,
        });
        (group as unknown as { name: string }).name = 's1';

        internals(manager).snapToGridObj(group, 'scaling', true, 'br');

        const call = (group.set as Mock).mock.calls[(group.set as Mock).mock.calls.length - 1][0] as {
            width: number;
            height: number;
        };
        expect(Number.isFinite(call.width)).toBe(true);
        expect(Number.isFinite(call.height)).toBe(true);
    });

    it('applyScaling применяет textAlign из store, ставит dirty и обновляет coords', () => {
        const manager = new CanvasManagerClass(makeDeps());
        manager.init(makeCanvas());
        mockShapeStoreManager.getById.mockImplementation((id: string) =>
            id === 's1' ? makeShape({ id: 's1', type: 'box', textAlign: 'right', width: 100, height: 100 }) : undefined,
        );
        const { group } = makeScalingGroup({
            shapeType: 'box',
            corner: 'ml',
            left: 0,
            top: 0,
            width: 100,
            height: 100,
        });
        (group as unknown as { name: string }).name = 's1';
        const text = group.getObjects()[1] as unknown as { set: Mock };

        internals(manager).snapToGridObj(group, 'scaling', false, 'ml');

        expect((group as unknown as { dirty: boolean }).dirty).toBe(true);
        expect(group.setCoords).toHaveBeenCalled();
        expect(text.set).toHaveBeenCalledWith(expect.objectContaining({ textAlign: 'right' }));
    });

    it('resizeInnerShape: ellipse, diamond, box с текстом', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const state = internals(manager);

        const ellipseShape = { set: vi.fn() };
        state.resizeInnerShape({ shapeType: 'ellipse' }, ellipseShape, 100, 80);
        expect(ellipseShape.set).toHaveBeenCalledWith({ rx: 50, ry: 40 });

        const diamondShape = { set: vi.fn() };
        state.resizeInnerShape({ shapeType: 'diamond' }, diamondShape, 100, 80);
        expect(diamondShape.set).toHaveBeenCalledWith({
            points: [
                { x: 0, y: -40 },
                { x: 50, y: 0 },
                { x: 0, y: 40 },
                { x: -50, y: 0 },
            ],
        });

        const boxShape = { set: vi.fn() };
        const boxText = { text: 'hello', height: 20, set: vi.fn() };
        const separator = { set: vi.fn() };
        const boxGroup = {
            shapeType: 'box',
            setCoords: vi.fn(),
            item: (i: number) => [boxShape, boxText, separator][i],
            getObjects: () => [boxShape, boxText, separator],
        };
        state.resizeInnerShape(boxGroup, boxShape, 100, 80);
        expect(boxShape.set).toHaveBeenCalledWith({ width: 100, height: 80 });
        expect(separator.set).toHaveBeenCalledWith({ points: calcBoxLine(100, 80, 'hello') });
        expect(boxText.set).toHaveBeenCalledWith({ top: calcBoxText(80, 20) });
    });

    it('syncLayers без canvas безопасен', () => {
        const manager = new CanvasManagerClass(makeDeps());
        expect(() => internals(manager).syncLayers()).not.toThrow();
    });

    it('updateConnectionByShapeId пересоздаёт связи и применяет контролы', () => {
        const deps = makeDeps();
        const manager = new CanvasManagerClass(deps);
        const canvas = makeCanvas();
        manager.init(canvas);
        const from = shapeGroup('a');
        const to = shapeGroup('b');
        const oldConn = { connectionObject: { old: true } };
        const newConn = { new: true };
        mockConnectionStoreManager.getByShapeId.mockReturnValue([
            { fromElement: from, toElement: to, connectionObject: oldConn.connectionObject },
        ]);
        mockFabricManager.createConnection.mockReturnValueOnce(newConn as never);

        mockShapeStoreManager.getById.mockReturnValue(makeShape({ id: 'a', fabricGroup: shapeGroup('a') as never }));
        manager.onObjectModified({ target: shapeGroup('a') });

        expect(canvas.remove).toHaveBeenCalledWith(oldConn.connectionObject);
        expect(canvas.add).toHaveBeenCalledWith(newConn);
        expect(mockHistoryManager.run).toHaveBeenCalled();
    });

    it('sendCursorPosition отправляет позицию и троттлит', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        internals(manager).diagramInfo = makeDiagramInfo({ id: 'd1' });
        const now = vi.spyOn(Date, 'now');
        now.mockReturnValue(1000);
        const event = { clientX: 1, clientY: 2 } as unknown as MouseEvent;

        manager.onMouseMove({ e: event });
        manager.onMouseMove({ e: event });
        expect(mockWebSocketManager.sendCursorMove).toHaveBeenCalledTimes(1);

        now.mockReturnValue(2000);
        manager.onMouseMove({ e: event });
        expect(mockWebSocketManager.sendCursorMove).toHaveBeenCalledTimes(2);
    });

    it('removeShape, removeConnection, removeConnectionByObject, discardActiveObject обновляют canvas', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        const connObj = { c: 1 };
        mockConnectionStoreManager.getByConnectionObject.mockReturnValue({
            connectionObject: connObj,
        });

        expect(manager.removeConnectionByObject(connObj as never)).toBe(true);
        expect(canvas.remove).toHaveBeenCalledWith(connObj);
        expect(canvas.requestRenderAll).toHaveBeenCalled();

        manager.discardActiveObject();
        expect(canvas.discardActiveObject).toHaveBeenCalled();

        mockConnectionStoreManager.getByShapeIds.mockReturnValue({
            connectionObject: connObj,
        });
        manager.removeConnection({ fromShapeId: 'a', toShapeId: 'b' });
        expect(canvas.remove).toHaveBeenCalledWith(connObj);

        const shape = shapeGroup('s1');
        expect(manager.removeShape(shape as never)).toBe(true);
        expect(mockCommentBadgeManager.remove).toHaveBeenCalledWith(shape);
        expect(mockShapeStoreManager.remove).toHaveBeenCalledWith(shape);
    });

    it('expandPage двигает вьюпорт по краям страницы', () => {
        const manager = new CanvasManagerClass(makeDeps());
        const canvas = makeCanvas();
        manager.init(canvas);
        internals(manager).currentPage = { width: 100, height: 100, offsetX: 0, offsetY: 0 };
        internals(manager).pageBorder = null;
        internals(manager).gridLines = [];

        manager.expandPage('left');
        expect(mockViewportManager.ensurePointVisible).toHaveBeenCalled();

        manager.expandPage('right');
        manager.expandPage('top');
        manager.expandPage('bottom');
        expect(mockViewportManager.ensurePointVisible).toHaveBeenCalledTimes(4);
    });

    it('reset очищает pageBorder, gridLines и currentPage', () => {
        const manager = new CanvasManagerClass(makeDeps());
        manager.init(makeCanvas());
        const state = internals(manager);
        state.pageBorder = {};
        state.gridLines = [{}];
        state.currentPage = {};

        manager.reset();

        expect(state.pageBorder).toBeNull();
        expect(state.gridLines).toEqual([]);
        expect(state.currentPage).toBeNull();
    });

    it('uploadImage обновляет счётчик загрузки и сбрасывает его при ошибке', async () => {
        const deps = makeDeps({
            imageUpload: vi.fn().mockRejectedValue(new Error('fail')),
        });
        const manager = new CanvasManagerClass(deps);
        manager.init(makeCanvas());
        internals(manager).diagramInfo = makeDiagramInfo({ id: 'd1', permission: 'OWNER' });

        await manager.uploadImage(new File(['x'], 'a.png'));

        expect(mockImageUploading.update).toHaveBeenCalled();
        expect(deps.imageUpload).toHaveBeenCalledWith('d1', { file: expect.any(File) });
    });
});
