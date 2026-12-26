// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { FabricImage, Group, IText, Point, Polyline, util as fabricUtil } from 'fabric/es';
import type { ShapeElement } from '../stores';
import { themeStore } from '../stores/theme';
import { darkenColor, lightenColor } from '../utils/color';
import { fabricManager } from './FabricManager';

// Изолированные ветки FabricManager на реальном fabric/es; мокаем только I/O
// (загрузку изображений). Геометрия и сериализация — реальные, см. FabricManager.real.test.ts.

function stubCanvas2dContext() {
    const context = new Proxy(
        {
            font: '',
            textBaseline: '',
            direction: '',
            measureText: (text: string) => ({
                width: text.length * 10,
                actualBoundingBoxAscent: 8,
                actualBoundingBoxDescent: 2,
            }),
        } as Record<string | symbol, unknown>,
        {
            get(target, prop) {
                if (prop in target) return target[prop];
                return () => undefined;
            },
            set(target, prop, value) {
                target[prop] = value;
                return true;
            },
        },
    );

    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(context as unknown as CanvasRenderingContext2D);
}

function makeShape(overrides: Partial<ShapeElement> = {}): ShapeElement {
    return {
        id: 'shape-1',
        type: 'square',
        left: 100,
        top: 100,
        width: 80,
        height: 60,
        fill: '#3498db',
        stroke: '#2980b9',
        strokeWidth: 2,
        scaleX: 1,
        scaleY: 1,
        text: 'Test',
        order: '',
        ...overrides,
    };
}

function textOf(group: Group): IText {
    return group.getObjects().find((obj) => obj.type === 'i-text') as IText;
}

describe('FabricManager (изолированные ветки, реальный fabric/es)', () => {
    beforeEach(() => {
        themeStore.set('light');
        stubCanvas2dContext();
    });

    afterEach(() => {
        themeStore.set('light');
        vi.restoreAllMocks();
    });

    it.each([
        { scaleX: 2, scaleY: 1.5, expectedX: 0.5, expectedY: 1 / 1.5 },
        { scaleX: 0, scaleY: 0, expectedX: 1, expectedY: 1 },
        { scaleX: undefined, scaleY: undefined, expectedX: 1, expectedY: 1 },
    ])('компенсирует масштаб текста при scaleX=$scaleX scaleY=$scaleY', ({ scaleX, scaleY, expectedX, expectedY }) => {
        const element = makeShape();
        if (scaleX === undefined) delete (element as Partial<ShapeElement>).scaleX;
        else element.scaleX = scaleX;
        if (scaleY === undefined) delete (element as Partial<ShapeElement>).scaleY;
        else element.scaleY = scaleY;

        const group = fabricManager.createShape(element);
        const text = textOf(group);

        expect(text.scaleX).toBeCloseTo(expectedX);
        expect(text.scaleY).toBeCloseTo(expectedY);
    });

    it('подставляет текст по умолчанию и скрывает его у image-шейпа', () => {
        expect(textOf(fabricManager.createShape(makeShape({ text: '' }))).text).toBe('Текст');

        const imageGroup = fabricManager.createShape(makeShape({ type: 'image', img: '01IMAGE' }) as ShapeElement);
        expect(textOf(imageGroup).visible).toBe(false);
        expect(imageGroup.getObjects()[0].fill).toBe('transparent');
        expect(imageGroup.getObjects()[0].stroke).toBe('transparent');
    });

    it('сохраняет нулевые размеры, отрицательные координаты и большую обводку', () => {
        const group = fabricManager.createShape(
            makeShape({ left: -100, top: -50, width: 0, height: 0, strokeWidth: 10 }),
        );

        expect(group.left).toBe(-100);
        expect(group.top).toBe(-50);
        expect(group.getObjects()[0]).toMatchObject({ width: 0, height: 0, strokeWidth: 10 });
    });

    it('image: высокий preview обрезается по центру по принципу cover', async () => {
        const element = makeShape({
            type: 'image',
            width: 320,
            height: 320,
            img: '01IMAGE',
            pv: 'data:image/jpeg;base64,AAAA',
        }) as ShapeElement;
        const realImage = (() => {
            const img = document.createElement('img');
            const image = new FabricImage(img, { width: 500, height: 1000 });
            vi.spyOn(image, 'getOriginalSize').mockReturnValue({ width: 500, height: 1000 });
            return image;
        })();
        vi.spyOn(FabricImage, 'fromURL').mockResolvedValue(realImage);

        const group = fabricManager.createShape(element);
        await vi.waitFor(() => expect(group.getObjects()).toHaveLength(3));

        const image = group.getObjects().find((obj) => obj.type === 'image') as FabricImage;
        expect(image.cropX).toBeCloseTo(0);
        expect(image.cropY).toBeCloseTo(250);
        expect(image.width).toBeCloseTo(500);
        expect(image.height).toBeCloseTo(500);
        expect(image.scaleX).toBeCloseTo(0.64);
        expect(image.scaleY).toBeCloseTo(0.64);
    });

    it('createConnection использует fallback середины, когда центры совпадают', () => {
        const from = fabricManager.createShape(makeShape({ id: 'a', left: 0, top: 0 }));
        const to = fabricManager.createShape(makeShape({ id: 'b', left: 0, top: 0 }));

        const connection = fabricManager.createConnection(from, to);
        const line = connection.getObjects()[0] as Polyline;

        expect(line.points[0]).toEqual({ x: 0, y: 0 });
        expect(line.points[1].x).toBeCloseTo(-5);
        expect(line.points[1].y).toBeCloseTo(0);
    });

    it('createRemoteCursor в тёмной теме перекрашивает круг, букву и указатель', () => {
        themeStore.set('dark');
        const group = fabricManager.createRemoteCursor({
            user: { id: 'u1', userName: 'alice' } as never,
            x: 10,
            y: 20,
        });
        const circle = group.getObjects().find((obj) => obj.type === 'circle')!;
        const text = group.getObjects().find((obj) => obj.type === 'text')!;
        const pointer = group.getObjects().find((obj) => obj.type === 'polygon')!;

        expect(circle.stroke).toBe(lightenColor('#fff'));
        expect(text.fill).toBe(darkenColor('#fff'));
        expect(pointer.fill).toBe(darkenColor('#000'));
    });

    function fakeGroup(shape: Record<string, unknown>, cx: number, cy: number, scaleX = 1, scaleY = 1): Group {
        return {
            getCenterPoint: () => ({ x: cx, y: cy }),
            getObjects: () => [shape],
            scaleX,
            scaleY,
            calcTransformMatrix: () => [1, 0, 0, 1, cx, cy],
        } as unknown as Group;
    }

    function connectionBetween(from: Group, to: Group) {
        const connection = fabricManager.createConnection(from, to);
        return {
            connection,
            line: connection.getObjects()[0] as Polyline,
            arrow: connection.getObjects()[1],
        };
    }

    /** Начало и конец линии связи в координатах канваса. */
    function connectionPoints(from: Group, to: Group) {
        const line = fabricManager.createConnection(from, to).getObjects()[0] as Polyline;
        const toCanvas = (point: { x: number; y: number }) =>
            fabricUtil.transformPoint(
                new Point(point.x - line.pathOffset.x, point.y - line.pathOffset.y),
                line.calcTransformMatrix(),
            );
        return { start: toCanvas(line.points[0]), end: toCanvas(line.points[1]) };
    }

    it('createConnection считает диагональное пересечение с прямоугольниками', () => {
        const from = fakeGroup({ type: 'rect', width: 100, height: 60, left: 0, top: 0 }, 0, 0);
        const to = fakeGroup({ type: 'rect', width: 60, height: 40, left: 0, top: 0 }, 200, 200);
        const { line, arrow } = connectionBetween(from, to);

        const start = line.points[0];
        const end = line.points[1];
        expect(start.x).toBeCloseTo(30);
        expect(start.y).toBeCloseTo(30);
        expect(end.x).toBeCloseTo(180 - Math.cos(Math.PI / 4) * 5);
        expect(end.y).toBeCloseTo(180 - Math.sin(Math.PI / 4) * 5);
        expect((arrow as { angle: number }).angle).toBeCloseTo(135);
    });

    it('createConnection использует fallback середины при вырожденных прямоугольниках', () => {
        const from = fakeGroup({ type: 'rect', width: 0, height: 0, left: 0, top: 0 }, 10, 20);
        const to = fakeGroup({ type: 'rect', width: 0, height: 0, left: 0, top: 0 }, 110, 120);
        const { line } = connectionBetween(from, to);

        const start = line.points[0];
        const end = line.points[1];
        expect(start.x).toBeCloseTo(60);
        expect(start.y).toBeCloseTo(70);
        expect(end.x).toBeCloseTo(55);
        expect(end.y).toBeCloseTo(70);
    });

    it('createConnection включает пересечение в вершине прямоугольника и на границе луча', () => {
        const cornerFrom = fakeGroup({ type: 'rect', width: 40, height: 40, left: 0, top: 0 }, 0, 0);
        const cornerTo = fakeGroup({ type: 'rect', width: 40, height: 40, left: 0, top: 0 }, 100, 100);
        const corner = connectionBetween(cornerFrom, cornerTo);
        expect(corner.line.points[0].x).toBeCloseTo(20);
        expect(corner.line.points[0].y).toBeCloseTo(20);

        const zeroFrom = fakeGroup({ type: 'rect', width: 0, height: 40, left: 0, top: 0 }, 0, 0);
        const zeroTo = fakeGroup({ type: 'rect', width: 40, height: 40, left: 0, top: 0 }, 100, 0);
        const zero = connectionBetween(zeroFrom, zeroTo);
        expect(zero.line.points[0].x).toBeCloseTo(0);
        expect(zero.line.points[0].y).toBeCloseTo(0);
    });

    it('createConnection считает границы эллипса с разными радиусами и масштабами', () => {
        const ellipse = (shape: Record<string, unknown>, scaleX = 1, scaleY = 1) =>
            fakeGroup({ type: 'ellipse', ...shape }, 0, 0, scaleX, scaleY);
        const rightPoint = fakeGroup({ type: 'rect', width: 0, height: 0 }, 300, 0);
        const downPoint = fakeGroup({ type: 'rect', width: 0, height: 0 }, 0, 300);

        // dx и rx
        const horizontal = connectionBetween(ellipse({ rx: 20, ry: 30, width: 100, height: 80 }), rightPoint);
        expect(horizontal.line.points[0].x).toBeCloseTo(20);
        // fallback по width/2 без rx
        const fallback = connectionBetween(ellipse({ width: 100, height: 80 }), rightPoint);
        expect(fallback.line.points[0].x).toBeCloseTo(50);
        // масштаб по X учитывается
        const scaled = connectionBetween(ellipse({ rx: 20, ry: 30, width: 100, height: 80 }, 2, 1), rightPoint);
        expect(scaled.line.points[0].x).toBeCloseTo(40);
        // нулевой масштаб заменяется DEFAULT_SCALE
        const zeroScale = connectionBetween(ellipse({ width: 100, height: 80 }, 0, 0), rightPoint);
        expect(zeroScale.line.points[0].x).toBeCloseTo(50);

        // dy и ry (вертикальный луч)
        const vertical = connectionBetween(ellipse({ rx: 20, ry: 30, width: 100, height: 80 }), downPoint);
        expect(vertical.line.points[0].y).toBeCloseTo(30);
        const fallbackY = connectionBetween(ellipse({ width: 100, height: 80 }), downPoint);
        expect(fallbackY.line.points[0].y).toBeCloseTo(40);

        // диагональный луч учитывает оба радиуса
        const diagonal = connectionBetween(
            ellipse({ rx: 20, ry: 40 }),
            fakeGroup({ type: 'rect', width: 0, height: 0 }, 100, 100),
        );
        expect(diagonal.line.points[0].x).toBeCloseTo(100 / Math.sqrt(31.25));
        expect(diagonal.line.points[0].y).toBeCloseTo(100 / Math.sqrt(31.25));
    });

    it('createConnection считает границы ромба по точкам и fallback', () => {
        const diamond = fakeGroup({ type: 'polygon', points: undefined }, 0, 0);
        const target = fakeGroup({ type: 'rect', width: 40, height: 20, left: 0, top: 0 }, -100, -100);
        const { line } = connectionBetween(diamond, target);
        expect(line.points[0].x).toBeCloseTo(-25);
        expect(line.points[0].y).toBeCloseTo(-25);

        const degenerate = fakeGroup(
            {
                type: 'polygon',
                points: [
                    { x: 0, y: 0 },
                    { x: 0, y: 0 },
                    { x: 0, y: 0 },
                    { x: 0, y: 0 },
                ],
            },
            10,
            20,
        );
        const other = fakeGroup({ type: 'rect', width: 0, height: 0, left: 0, top: 0 }, 110, 120);
        const fallback = connectionBetween(degenerate, other);
        expect(fallback.line.points[0].x).toBeCloseTo(60);
        expect(fallback.line.points[0].y).toBeCloseTo(70);
    });

    it('box компенсирует масштаб текста и разделителя', () => {
        const group = fabricManager.createShape(
            makeShape({ type: 'box', scaleX: 2, scaleY: 4, width: 200, height: 120 }),
        );
        const text = group.item(1);
        const separator = group.item(2);
        expect(text.scaleX).toBeCloseTo(0.5);
        expect(text.scaleY).toBeCloseTo(0.25);
        expect(separator.scaleX).toBeCloseTo(0.5);
        expect(separator.scaleY).toBeCloseTo(0.25);
    });

    it.each<{
        name: string;
        box: Partial<ShapeElement>;
        target: Partial<ShapeElement>;
        relativeToRect?: boolean;
        expectedStart: { x: number; y: number };
    }>([
        {
            name: 'сбоку — в правую стенку заголовка',
            box: {},
            target: { left: 300, top: 0 },
            expectedStart: { x: 50, y: -25 },
        },
        {
            name: 'сверху — в верхнюю кромку',
            box: { left: 1000, top: 500 },
            target: { left: 0, top: -300 },
            expectedStart: { x: 0, y: -50 },
        },
        {
            name: 'две строки — заголовок глубже',
            box: { text: 'a\nb' },
            target: { left: 300, top: 0 },
            expectedStart: { x: 50, y: -50 / 3 },
        },
        {
            name: 'строки не влезают — заголовок до низа box',
            box: { height: 30, text: 'a\nb\nc\nd' },
            target: { left: 300, top: 0 },
            relativeToRect: true,
            expectedStart: { x: 50, y: 0 },
        },
        {
            name: 'масштаб по Y учтён',
            box: { scaleY: 2 },
            target: { left: 300, top: 0 },
            expectedStart: { x: 50, y: -50 },
        },
    ])('createConnection у box привязан к заголовку: $name', ({ box, target, relativeToRect, expectedStart }) => {
        const from = fabricManager.createShape(
            makeShape({ type: 'box', left: 0, top: 0, text: 'T', width: 100, height: 100, ...box }),
        );
        // Центр луча — центр заголовка (а если он занимает весь box, то центр рамки),
        // поэтому цель задаём относительно этой же точки
        const origin = relativeToRect
            ? fabricUtil.transformPoint(new Point(from.item(0).left, from.item(0).top), from.calcTransformMatrix())
            : from.getCenterPoint();
        const to = fabricManager.createShape(
            makeShape({
                type: 'square',
                ...target,
                left: origin.x + (target.left ?? 0),
                top: origin.y + (target.top ?? 0),
            }),
        );

        const line = fabricManager.createConnection(from, to).getObjects()[0] as Polyline;
        const start = fabricUtil.transformPoint(
            new Point(line.points[0].x - line.pathOffset.x, line.points[0].y - line.pathOffset.y),
            line.calcTransformMatrix(),
        );

        expect(start.x - origin.x).toBeCloseTo(expectedStart.x);
        expect(start.y - origin.y).toBeCloseTo(expectedStart.y);
    });

    it('createConnection: связь box ↔ квадрат идёт по одной прямой между центром заголовка и центром квадрата', () => {
        const box = fabricManager.createShape(
            makeShape({ type: 'box', left: 0, top: 0, text: 'T', width: 100, height: 100 }),
        );
        const square = fabricManager.createShape(
            makeShape({ type: 'square', left: 300, top: 0, width: 100, height: 100 }),
        );

        // Прямая идёт из центра заголовка (0, -30) в центр квадрата (300, 0):
        // у box она пересекает стенку в (50, -25), у квадрата — в (250, -5).
        // Конец линии не доходит до стенки на длину наконечника (5).
        const fromBox = connectionPoints(box, square);
        const fromSquare = connectionPoints(square, box);
        const length = Math.hypot(300, 30);
        const arrowX = (5 * 300) / length;
        const arrowY = (5 * 30) / length;

        expect(fromBox.start.x).toBeCloseTo(50);
        expect(fromBox.start.y).toBeCloseTo(-25);
        expect(fromSquare.end.x).toBeCloseTo(50 + arrowX);
        expect(fromSquare.end.y).toBeCloseTo(-25 + arrowY);

        expect(fromSquare.start.x).toBeCloseTo(250);
        expect(fromSquare.start.y).toBeCloseTo(-5);
        expect(fromBox.end.x).toBeCloseTo(250 - arrowX);
        expect(fromBox.end.y).toBeCloseTo(-5 - arrowY);
    });

    it('image preview и аватарка курсора не перехватывают события', async () => {
        const element = makeShape({
            type: 'image',
            width: 100,
            height: 100,
            img: '01IMAGE',
            pv: 'data:image/jpeg;base64,AAAA',
        }) as ShapeElement;
        const loaded = (() => {
            const img = document.createElement('img');
            const image = new FabricImage(img, { width: 100, height: 100 });
            vi.spyOn(image, 'getOriginalSize').mockReturnValue({ width: 100, height: 100 });
            return image;
        })();
        vi.spyOn(FabricImage, 'fromURL').mockResolvedValueOnce(loaded);
        const group = fabricManager.createShape(element);
        await vi.waitFor(() => expect(group.getObjects()).toHaveLength(3));
        const preview = group.getObjects().find((obj) => obj.type === 'image')!;
        expect(preview.selectable).toBe(false);
        expect(preview.evented).toBe(false);

        const avatar = (() => {
            const img = document.createElement('img');
            const image = new FabricImage(img, { width: 100, height: 100 });
            return image;
        })();
        vi.spyOn(FabricImage, 'fromURL').mockResolvedValueOnce(avatar);
        const cursor = fabricManager.createRemoteCursor({
            user: { id: 'u1', userName: 'alice' } as never,
            x: 10,
            y: 20,
        });
        const text = cursor.getObjects().find((obj) => obj.type === 'text')!;
        expect(text.left).toBeCloseTo(0);
        expect(text.top).toBeCloseTo(0);
        const pointer = cursor.getObjects().find((obj) => obj.type === 'polygon')!;
        const circle = cursor.getObjects().find((obj) => obj.type === 'circle')!;
        for (const child of [text, pointer, circle]) {
            expect(child.selectable).toBe(false);
            expect(child.evented).toBe(false);
        }

        await vi.waitFor(() => expect(cursor.getObjects()).toHaveLength(4));
        const avatarImage = cursor.getObjects().find((obj) => obj.type === 'image')!;
        expect(avatarImage.selectable).toBe(false);
        expect(avatarImage.evented).toBe(false);
    });

    it('applyThemeColor пропускает transparent fill и stroke', () => {
        const obj = fabricManager
            .createShape(makeShape({ fill: 'transparent', stroke: 'transparent' }))
            .getObjects()[0];
        fabricManager.applyThemeColor(obj, true);

        expect(obj.sourceFill).toBeUndefined();
        expect(obj.sourceStroke).toBeUndefined();
    });

    it('createConnection учитывает вертикальный масштаб и ненулевой центр эллипса', () => {
        const ellipse = (shape: Record<string, unknown>, cx: number, cy: number, scaleX = 1, scaleY = 1) =>
            fakeGroup({ type: 'ellipse', ...shape }, cx, cy, scaleX, scaleY);
        const downPoint = fakeGroup({ type: 'rect', width: 0, height: 0 }, 0, 300);

        const scaledY = connectionBetween(ellipse({ rx: 20, ry: 30 }, 0, 0, 1, 2), downPoint);
        expect(scaledY.line.points[0].y).toBeCloseTo(60);

        const zeroScaleY = connectionBetween(ellipse({ width: 100, height: 80 }, 0, 0, 1, 0), downPoint);
        expect(zeroScaleY.line.points[0].y).toBeCloseTo(40);

        const shifted = connectionBetween(
            ellipse({ rx: 20, ry: 30 }, 10, 20),
            fakeGroup({ type: 'rect', width: 0, height: 0 }, 310, 20),
        );
        expect(shifted.line.points[0].x).toBeCloseTo(30);
        expect(shifted.line.points[0].y).toBeCloseTo(20);
    });

    it('createConnection считает все стороны прямоугольника при наклонных лучах', () => {
        const from = fakeGroup({ type: 'rect', width: 100, height: 60, left: 0, top: 0 }, 0, 0);
        const rays: Array<[number, number, number, number]> = [
            [1000, 10, 50, 0.5],
            [1000, -10, 50, -0.5],
            [-1000, 10, -50, 0.5],
            [-1000, -10, -50, -0.5],
        ];
        for (const [x, y, ex, ey] of rays) {
            const to = fakeGroup({ type: 'rect', width: 0, height: 0, left: 0, top: 0 }, x, y);
            const { line } = connectionBetween(from, to);
            expect(line.points[0].x).toBeCloseTo(ex);
            expect(line.points[0].y).toBeCloseTo(ey);
        }
    });

    it('createConnection включает пересечение на конце луча (ua=1)', () => {
        const from = fakeGroup({ type: 'rect', width: 40, height: 40, left: 0, top: 0 }, 0, 0);
        const to = fakeGroup({ type: 'rect', width: 0, height: 0, left: 0, top: 0 }, 20, 0);
        const { line } = connectionBetween(from, to);
        expect(line.points[0].x).toBeCloseTo(20);
        expect(line.points[0].y).toBeCloseTo(0);
    });
});
