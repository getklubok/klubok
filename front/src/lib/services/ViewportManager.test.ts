import { describe, it, expect, vi } from 'vitest';
import { ViewportManager, type ViewportManagerDependencies } from './ViewportManager';
import { FabricObject } from 'fabric/es';

function makeDeps(overrides: Partial<ViewportManagerDependencies> = {}): ViewportManagerDependencies {
    return {
        updateCoordinates: vi.fn(),
        ...overrides,
    };
}

function makeCanvas(
    opts: {
        width?: number;
        height?: number;
        objects?: FabricObject[];
        vpt?: number[] | null;
    } = {},
) {
    return {
        getWidth: vi.fn().mockReturnValue(opts.width ?? 800),
        getHeight: vi.fn().mockReturnValue(opts.height ?? 600),
        getObjects: vi.fn().mockReturnValue(opts.objects ?? []),
        setViewportTransform: vi.fn(),
        requestRenderAll: vi.fn(),
        viewportTransform: opts.vpt === undefined ? [1, 0, 0, 1, 0, 0] : opts.vpt,
    } as unknown as import('fabric/es').Canvas;
}

function makeObject(bounds: { left: number; top: number; width: number; height: number }) {
    return {
        visible: true,
        getBoundingRect: () => bounds,
    } as unknown as FabricObject;
}

const defaultPadding = { left: 0, right: 0, top: 0, bottom: 0 };

describe('ViewportManager', () => {
    describe('fitView', () => {
        it('ничего не делает если canvas не задан', () => {
            const deps = makeDeps();
            const manager = new ViewportManager(deps);

            manager.fitView({ padding: defaultPadding, maxZoom: 5, minZoom: 0.1 });

            expect(deps.updateCoordinates).not.toHaveBeenCalled();
        });

        it('сбрасывает viewport если нет объектов', () => {
            const deps = makeDeps();
            const manager = new ViewportManager(deps);
            const canvas = makeCanvas({ objects: [] });
            manager.setCanvas(canvas);

            manager.fitView({ padding: defaultPadding, maxZoom: 5, minZoom: 0.1 });

            expect(canvas.setViewportTransform).toHaveBeenCalledWith([1, 0, 0, 1, 0, 0]);
        });

        it('сбрасывает viewport если все объекты невидимы', () => {
            const hidden = {
                visible: false,
                getBoundingRect: () => ({ left: 0, top: 0, width: 10, height: 10 }),
            } as unknown as FabricObject;
            const deps = makeDeps();
            const manager = new ViewportManager(deps);
            const canvas = makeCanvas({ objects: [hidden] });
            manager.setCanvas(canvas);

            manager.fitView({ padding: defaultPadding, maxZoom: 5, minZoom: 0.1 });

            expect(canvas.setViewportTransform).toHaveBeenCalledWith([1, 0, 0, 1, 0, 0]);
        });

        it('считает объект с visible: undefined видимым', () => {
            const obj = {
                visible: undefined,
                getBoundingRect: () => ({ left: 0, top: 0, width: 100, height: 100 }),
            } as unknown as FabricObject;
            const deps = makeDeps();
            const manager = new ViewportManager(deps);
            const canvas = makeCanvas({ width: 200, height: 200, objects: [obj] });
            manager.setCanvas(canvas);

            manager.fitView({ padding: defaultPadding, maxZoom: 5, minZoom: 0.1 });

            expect(canvas.setViewportTransform).toHaveBeenCalledWith([2, 0, 0, 2, 0, 0]);
            expect(deps.updateCoordinates).toHaveBeenCalled();
        });

        it('устанавливает viewportTransform с вычисленным scale', () => {
            const obj = makeObject({ left: 100, top: 100, width: 200, height: 150 });
            const deps = makeDeps();
            const manager = new ViewportManager(deps);
            const canvas = makeCanvas({ width: 800, height: 600, objects: [obj] });
            manager.setCanvas(canvas);

            manager.fitView({ padding: defaultPadding, maxZoom: 5, minZoom: 0.1 });

            // scale = min(800/200, 600/150) = 4, в пределах [0.1, 5]
            // offset = viewportCenter - objectCenter * scale = (400-200*4, 300-175*4) = (-400, -400)
            expect(canvas.setViewportTransform).toHaveBeenCalledWith([4, 0, 0, 4, -400, -400]);
            expect(canvas.requestRenderAll).toHaveBeenCalled();
            expect(deps.updateCoordinates).toHaveBeenCalled();
        });

        it('ограничивает scale maxZoom', () => {
            // Маленький объект на большом canvas — scale будет большим
            const obj = makeObject({ left: 0, top: 0, width: 10, height: 10 });
            const deps = makeDeps();
            const manager = new ViewportManager(deps);
            const canvas = makeCanvas({ width: 1000, height: 1000, objects: [obj] });
            manager.setCanvas(canvas);

            manager.fitView({ padding: defaultPadding, maxZoom: 2, minZoom: 0.1 });

            const vpt = vi.mocked(canvas.setViewportTransform).mock.calls[0][0];
            expect(vpt[0]).toBeLessThanOrEqual(2);
        });

        it('ограничивает scale minZoom', () => {
            // Большой объект на маленьком canvas — scale будет маленьким
            const obj = makeObject({ left: 0, top: 0, width: 10000, height: 10000 });
            const deps = makeDeps();
            const manager = new ViewportManager(deps);
            const canvas = makeCanvas({ width: 100, height: 100, objects: [obj] });
            manager.setCanvas(canvas);

            manager.fitView({ padding: defaultPadding, maxZoom: 5, minZoom: 0.5 });

            const vpt = vi.mocked(canvas.setViewportTransform).mock.calls[0][0];
            expect(vpt[0]).toBeGreaterThanOrEqual(0.5);
        });

        it('учитывает padding при расчёте scale', () => {
            const obj = makeObject({ left: 0, top: 0, width: 100, height: 100 });
            const deps = makeDeps();
            const manager = new ViewportManager(deps);
            const canvas = makeCanvas({ width: 200, height: 200, objects: [obj] });
            manager.setCanvas(canvas);

            manager.fitView({
                padding: { left: 50, right: 50, top: 50, bottom: 50 },
                maxZoom: 5,
                minZoom: 0.1,
            });

            // С padding=50+50: paddedWidth=100+100=200 → scale=200/200=1
            // Без padding: scale=200/100=2
            const vpt = vi.mocked(canvas.setViewportTransform).mock.calls[0][0];
            expect(vpt[0]).toBe(1);
        });

        it('учитывает несимметричный padding по горизонтали в scale и центре', () => {
            const obj = makeObject({ left: 100, top: 100, width: 100, height: 100 });
            const manager = new ViewportManager(makeDeps());
            const canvas = makeCanvas({ width: 400, height: 800, objects: [obj] });
            manager.setCanvas(canvas);

            manager.fitView({
                padding: { left: 20, right: 30, top: 0, bottom: 0 },
                maxZoom: 5,
                minZoom: 0.1,
            });

            const scale = 400 / 150;
            const centerX = 100 + 50 - 10 + 15;
            const centerY = 100 + 50;
            const vpt = vi.mocked(canvas.setViewportTransform).mock.calls[0][0];
            expect(vpt[0]).toBeCloseTo(scale);
            expect(vpt[3]).toBeCloseTo(scale);
            expect(vpt[4]).toBeCloseTo(200 - centerX * scale);
            expect(vpt[5]).toBeCloseTo(400 - centerY * scale);
        });

        it('учитывает несимметричный padding по вертикали в scale и центре', () => {
            const obj = makeObject({ left: 100, top: 100, width: 100, height: 100 });
            const manager = new ViewportManager(makeDeps());
            const canvas = makeCanvas({ width: 800, height: 400, objects: [obj] });
            manager.setCanvas(canvas);

            manager.fitView({
                padding: { left: 0, right: 0, top: 40, bottom: 10 },
                maxZoom: 5,
                minZoom: 0.1,
            });

            const scale = 400 / 150;
            const centerX = 100 + 50;
            const centerY = 100 + 50 - 20 + 5;
            const vpt = vi.mocked(canvas.setViewportTransform).mock.calls[0][0];
            expect(vpt[0]).toBeCloseTo(scale);
            expect(vpt[3]).toBeCloseTo(scale);
            expect(vpt[4]).toBeCloseTo(400 - centerX * scale);
            expect(vpt[5]).toBeCloseTo(200 - centerY * scale);
        });
    });

    describe('centerView', () => {
        it('ничего не делает если canvas не задан', () => {
            const deps = makeDeps();
            const manager = new ViewportManager(deps);

            manager.centerView();

            expect(deps.updateCoordinates).not.toHaveBeenCalled();
        });

        it('сбрасывает viewport если нет объектов', () => {
            const deps = makeDeps();
            const manager = new ViewportManager(deps);
            const canvas = makeCanvas({ objects: [] });
            manager.setCanvas(canvas);

            manager.centerView();

            expect(canvas.setViewportTransform).toHaveBeenCalledWith([1, 0, 0, 1, 0, 0]);
        });

        it('центрирует объекты с zoom=1', () => {
            const obj = makeObject({ left: 100, top: 100, width: 200, height: 150 });
            const deps = makeDeps();
            const manager = new ViewportManager(deps);
            const canvas = makeCanvas({ width: 800, height: 600, objects: [obj] });
            manager.setCanvas(canvas);

            manager.centerView();

            // center объектов: x=100+100=200, y=100+75=175
            // viewport center: 400, 300
            // offset: 400-200=200, 300-175=125
            expect(canvas.setViewportTransform).toHaveBeenCalledWith([1, 0, 0, 1, 200, 125]);
            expect(canvas.requestRenderAll).toHaveBeenCalled();
            expect(deps.updateCoordinates).toHaveBeenCalled();
        });
    });

    describe('ensurePointVisible', () => {
        // Таблица: точка сцены → ожидаемый сдвиг вьюпорта (margin=50, экран 800x600).
        // Экранная позиция точки: screenX = x * zoom + offsetX, screenY = y * zoom + offsetY.
        const cases: {
            name: string;
            vpt: number[];
            point: { x: number; y: number };
            expectedVpt: number[] | null; // null — вьюпорт не меняется
        }[] = [
            {
                name: 'видимая точка — вьюпорт не меняется',
                vpt: [1, 0, 0, 1, 0, 0],
                point: { x: 400, y: 300 },
                expectedVpt: null,
            },
            {
                name: 'точка на краю экрана (в пределах margin) — вьюпорт не меняется',
                vpt: [1, 0, 0, 1, 0, 0],
                point: { x: 750, y: 300 },
                expectedVpt: null,
            },
            {
                name: 'точка левее экрана — камера сдвигается вправо',
                vpt: [1, 0, 0, 1, 0, 0],
                point: { x: -100, y: 300 },
                expectedVpt: [1, 0, 0, 1, 150, 0],
            },
            {
                name: 'точка выше экрана — камера сдвигается вниз',
                vpt: [1, 0, 0, 1, 0, 0],
                point: { x: 400, y: -200 },
                expectedVpt: [1, 0, 0, 1, 0, 250],
            },
            {
                name: 'точка правее экрана — камера сдвигается влево',
                vpt: [1, 0, 0, 1, 0, 0],
                point: { x: 900, y: 300 },
                expectedVpt: [1, 0, 0, 1, -150, 0],
            },
            {
                name: 'точка ниже экрана — камера сдвигается вверх',
                vpt: [1, 0, 0, 1, 0, 0],
                point: { x: 400, y: 700 },
                expectedVpt: [1, 0, 0, 1, 0, -150],
            },
            {
                name: 'зум сохраняется',
                vpt: [2, 0, 0, 2, -100, -50],
                point: { x: 600, y: 400 }, // screen: (1100, 750) — за правым и нижним краями
                expectedVpt: [2, 0, 0, 2, -450, -250],
            },
            {
                name: 'точка на правом краю экрана (screenX === width) — камера сдвигается влево',
                vpt: [1, 0, 0, 1, 0, 0],
                point: { x: 800, y: 300 },
                expectedVpt: [1, 0, 0, 1, -50, 0],
            },
            {
                name: 'точка на нижнем краю экрана (screenY === height) — камера сдвигается вверх',
                vpt: [1, 0, 0, 1, 0, 0],
                point: { x: 400, y: 600 },
                expectedVpt: [1, 0, 0, 1, 0, -50],
            },
        ];

        it.each(cases)('$name', ({ vpt, point, expectedVpt }) => {
            const deps = makeDeps();
            const manager = new ViewportManager(deps);
            const canvas = makeCanvas({ width: 800, height: 600, vpt });
            manager.setCanvas(canvas);

            manager.ensurePointVisible(point.x, point.y);

            if (expectedVpt === null) {
                expect(canvas.setViewportTransform).not.toHaveBeenCalled();
            } else {
                expect(canvas.setViewportTransform).toHaveBeenCalledWith(expectedVpt);
            }
        });

        it('ничего не делает если canvas не задан', () => {
            const deps = makeDeps();
            const manager = new ViewportManager(deps);

            manager.ensurePointVisible(100, 100);

            expect(deps.updateCoordinates).not.toHaveBeenCalled();
        });

        it('ничего не делает если viewportTransform отсутствует', () => {
            const deps = makeDeps();
            const manager = new ViewportManager(deps);
            const canvas = makeCanvas({ vpt: null });
            manager.setCanvas(canvas);

            manager.ensurePointVisible(-100, 300);

            expect(canvas.setViewportTransform).not.toHaveBeenCalled();
            expect(canvas.requestRenderAll).not.toHaveBeenCalled();
            expect(deps.updateCoordinates).not.toHaveBeenCalled();
        });

        it('не обновляет координаты если точка уже видна', () => {
            const deps = makeDeps();
            const manager = new ViewportManager(deps);
            const canvas = makeCanvas({ width: 800, height: 600, vpt: [1, 0, 0, 1, 0, 0] });
            manager.setCanvas(canvas);

            manager.ensurePointVisible(400, 300);

            expect(canvas.setViewportTransform).not.toHaveBeenCalled();
            expect(deps.updateCoordinates).not.toHaveBeenCalled();
        });

        it('сдвигает камеру и обновляет координаты', () => {
            const deps = makeDeps();
            const manager = new ViewportManager(deps);
            const canvas = makeCanvas({ width: 800, height: 600, vpt: [1, 0, 0, 1, 0, 0] });
            manager.setCanvas(canvas);

            manager.ensurePointVisible(-100, 300);

            expect(canvas.requestRenderAll).toHaveBeenCalled();
            expect(deps.updateCoordinates).toHaveBeenCalled();
        });
    });
});
