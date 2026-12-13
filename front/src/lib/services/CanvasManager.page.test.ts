// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import type { ShapeElement } from '../stores';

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
    mockViewportManager,
    makeCanvas,
    makeDeps,
    makeShape,
    makeDiagramInfo,
    getObjectAddedHandler,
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

        it.each([
            { direction: 'right' as const, point: [2000, 600] },
            { direction: 'left' as const, point: [-500, 600] },
            { direction: 'top' as const, point: [750, -500] },
            { direction: 'bottom' as const, point: [750, 1700] },
        ])(
            '$direction не сбрасывает вьюпорт: centerView не вызывается, вместо него мягкая подстройка',
            ({ direction, point }) => {
                const manager = new CanvasManagerClass(makeDeps());
                const canvas = makeCanvas();
                manager.init(canvas);
                manager.setDiagramInfo(makeDiagramInfo());

                // centerView вызывается при начальной загрузке (restoreState) — считаем
                const centerViewCallsBefore = vi.mocked(mockViewportManager.centerView).mock.calls.length;

                manager.expandPage(direction);

                expect(vi.mocked(mockViewportManager.centerView).mock.calls.length).toBe(centerViewCallsBefore);
                expect(mockViewportManager.ensurePointVisible).toHaveBeenCalledWith(...point);
            },
        );

        it('ничего не делает если страница ещё не нарисована', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);

            manager.expandPage('right');

            expect(canvas.add).not.toHaveBeenCalled();
            expect(mockViewportManager.ensurePointVisible).not.toHaveBeenCalled();
        });

        it('после расширения авторазмер сохраняет расширенную границу и растёт дальше', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            // Страница после расширения влево: offsetX=-500, ширина 2000, правый край 1500.
            manager.expandPage('left');

            const content = makeContentObject({ left: 1700, top: 100, width: 100, height: 100 });
            canvas.getObjects = vi.fn().mockReturnValue([content]);
            const handler = getObjectAddedHandler(canvas);

            handler({ target: content });
            vi.advanceTimersByTime(150);

            const rects = findAddedRects(canvas);
            // Правый край вырос до 1840, левый остался расширенным (-500): ширина 2340.
            expect(rects[rects.length - 1]).toMatchObject({
                left: 670,
                top: 600,
                width: 2340,
                height: 1200,
            });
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

        it('объект связи (isConnection) участвует в авторазмере', () => {
            const manager = new CanvasManagerClass(makeDeps());
            const canvas = makeCanvas();
            manager.init(canvas);
            manager.setDiagramInfo(makeDiagramInfo());

            const bbox = { left: 1700, top: 100, width: 100, height: 100 };
            // Связь — группа без name, но с isConnection: isShapeGroup её не ловит.
            const connection = {
                type: 'group',
                isConnection: true,
                getBoundingRect: () => bbox,
            };
            canvas.getObjects = vi.fn().mockReturnValue([connection]);
            getObjectAddedHandler(canvas)({ target: connection });

            vi.advanceTimersByTime(150);

            const rects = findAddedRects(canvas);
            expect(rects.length).toBe(2);
            expect(rects[1]).toMatchObject({ left: 920, top: 600, width: 1840, height: 1200 });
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
