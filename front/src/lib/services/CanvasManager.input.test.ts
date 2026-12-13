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
    mockWebSocketManager,
    mockCoordinatesManager,
    mockTextEditorManager,
    contextMenu,
    selectedObject,
    imageViewerUrl,
    makeCanvas,
    makeDeps,
    makeShape,
    makeDiagramInfo,
    resetCanvasManagerMocks,
} from './CanvasManager.test.helpers';
import { getImageUrl } from '../Api';
import { CanvasManager as CanvasManagerClass } from './CanvasManager';

describe('CanvasManager', () => {
    beforeEach(() => {
        resetCanvasManagerMocks();
    });

    afterEach(() => {
        vi.restoreAllMocks();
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

        it.each([
            [
                'палец сдвинулся',
                (manager: CanvasManagerClass) =>
                    manager.onMouseMove({ e: { type: 'touchmove', changedTouches: [{ clientX: 120, clientY: 200 }] } }),
            ],
            ['палец отпущен раньше', (manager: CanvasManagerClass) => manager.onMouseUp()],
        ])('не открывает меню, если %s', (_name, act) => {
            const manager = new CanvasManagerClass(makeDeps());
            manager.init(makeCanvas());

            manager.onMouseDown(touchStart(100, 200));
            act(manager);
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

    describe('onContextMenu', () => {
        const target = {
            type: 'group',
            name: 's1',
            shapeType: 'box',
            order: 'a0',
            left: 10,
            top: 20,
            width: 100,
            height: 60,
            scaleX: 1,
            scaleY: 1,
            getObjects: () => [{ type: 'rect', left: 0, top: 0, width: 100, height: 60, scaleX: 1, scaleY: 1 }],
        };

        it('игнорирует не-фигуру', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.onContextMenu({ target: { type: 'rect' }, e: { clientX: 1, clientY: 2 } });

            expect(contextMenu.set).not.toHaveBeenCalled();
            expect(canvas.setActiveObject).not.toHaveBeenCalled();
            expect(selectedObject.set).not.toHaveBeenCalled();
        });

        it('открывает меню, выделяет фигуру и обновляет debug', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.onContextMenu({ target, e: { clientX: 150, clientY: 250 } });

            expect(canvas.setActiveObject).toHaveBeenCalledWith(target);
            expect(contextMenu.set).toHaveBeenCalledWith({ visible: true, x: 150, y: 250, target });
            expect(canvas.requestRenderAll).toHaveBeenCalled();
            expect(selectedObject.set).toHaveBeenCalledWith({
                name: 's1',
                type: 'box',
                order: 'a0',
                object: target,
                group: { left: 10, top: 20, width: 100, height: 60, scaleX: 1, scaleY: 1 },
                shape: {
                    left: 0,
                    top: 0,
                    width: 100,
                    height: 60,
                    scaleX: 1,
                    scaleY: 1,
                    rx: null,
                    ry: null,
                },
            });
        });
    });

    describe('onSelectionCleared', () => {
        it('очищает выбранный объект', () => {
            const manager = new CanvasManagerClass(makeDeps());

            manager.onSelectionCleared({});

            expect(selectedObject.set).toHaveBeenCalledWith(null);
        });
    });

    describe('updateDebug через onSelectionCreated', () => {
        it('для не-фигуры очищает selectedObject', () => {
            const manager = new CanvasManagerClass(makeDeps());

            manager.onSelectionCreated({ selected: [{ type: 'rect' }] });

            expect(selectedObject.set).toHaveBeenCalledTimes(1);
            expect(selectedObject.set).toHaveBeenCalledWith(null);
        });

        it('для группы без внутренней фигуры не записывает объект в selectedObject', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const group = { type: 'group', name: 's1', getObjects: () => [] };

            manager.onSelectionCreated({ selected: [group] });

            expect(selectedObject.set).toHaveBeenCalledTimes(1);
            expect(selectedObject.set).toHaveBeenCalledWith(null);
        });

        it('для ellipse передаёт rx/ry внутренней фигуры', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const group = {
                type: 'group',
                name: 's1',
                shapeType: 'ellipse',
                order: 'a0',
                left: 10,
                top: 20,
                width: 100,
                height: 60,
                scaleX: 1,
                scaleY: 1,
                getObjects: () => [
                    {
                        type: 'ellipse',
                        rx: 50,
                        ry: 30,
                        left: 1,
                        top: 2,
                        width: 100,
                        height: 60,
                        scaleX: 1,
                        scaleY: 1,
                    },
                ],
            };

            manager.onSelectionCreated({ selected: [group] });

            expect(selectedObject.set).toHaveBeenLastCalledWith(
                expect.objectContaining({
                    name: 's1',
                    type: 'ellipse',
                    shape: expect.objectContaining({ rx: 50, ry: 30 }),
                }),
            );
        });
    });

    describe('onDoubleClick', () => {
        const imageGroup = { type: 'group', name: 'img-1', shapeType: 'image' };
        const textGroup = { type: 'group', name: 's1', shapeType: 'text' };
        const imageUrl = getImageUrl('d1', 'file-1', 'full');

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

        function tap(manager: CanvasManagerClass, x = 100, y = 200, target: unknown = imageGroup) {
            manager.onMouseDown(touch('touchstart', x, y, target));
            manager.onMouseUp(touch('touchend', x, y, target));
        }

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

    describe('sendCursorPosition (onMouseMove)', () => {
        it('отправляет позицию курсора и троттлит 50ms', () => {
            vi.useFakeTimers();
            vi.setSystemTime(new Date('2026-01-01T00:00:00Z'));
            try {
                const manager = new CanvasManagerClass(makeDeps());
                const canvas = makeCanvas();
                canvas.getScenePoint = vi.fn().mockReturnValueOnce({ x: 1, y: 2 }).mockReturnValue({ x: 3, y: 4 });
                manager.init(canvas);
                manager.setDiagramInfo(makeDiagramInfo());

                const firstEvent = { clientX: 10, clientY: 20 };
                manager.onMouseMove({ e: firstEvent });

                expect(canvas.getScenePoint).toHaveBeenCalledWith(firstEvent);
                expect(mockWebSocketManager.sendCursorMove).toHaveBeenCalledTimes(1);
                expect(mockWebSocketManager.sendCursorMove).toHaveBeenCalledWith('d1', {
                    userId: '',
                    username: '',
                    x: 1,
                    y: 2,
                });

                vi.advanceTimersByTime(49);
                manager.onMouseMove({ e: { clientX: 11, clientY: 21 } });
                expect(mockWebSocketManager.sendCursorMove).toHaveBeenCalledTimes(1);

                vi.advanceTimersByTime(1);
                const secondEvent = { clientX: 12, clientY: 22 };
                manager.onMouseMove({ e: secondEvent });

                expect(canvas.getScenePoint).toHaveBeenLastCalledWith(secondEvent);
                expect(mockWebSocketManager.sendCursorMove).toHaveBeenCalledTimes(2);
                expect(mockWebSocketManager.sendCursorMove).toHaveBeenLastCalledWith('d1', {
                    userId: '',
                    username: '',
                    x: 3,
                    y: 4,
                });
            } finally {
                vi.useRealTimers();
            }
        });
    });

    describe('onMouseWheel', () => {
        it('масштабирует и обновляет координаты', () => {
            const manager = new CanvasManagerClass(makeDeps());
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
            const manager = new CanvasManagerClass(makeDeps());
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

            zoomMock.mockReturnValue(0.05);
            wheel(100);
            expect(zoomToPoint.mock.calls[0][1]).toBe(0.1);

            zoomMock.mockReturnValue(4.99);
            wheel(-100);
            expect(zoomToPoint.mock.calls[1][1]).toBe(5);
        });
    });

    describe('onSelectionCreated (мультивыделение)', () => {
        it('убирает стрелки из выделения и применяет тему к рамке', () => {
            const manager = new CanvasManagerClass(makeDeps());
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
            const manager = new CanvasManagerClass(makeDeps());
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
});
