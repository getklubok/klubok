// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { FabricImage, Group, IText, Polyline } from 'fabric/es';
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
});
