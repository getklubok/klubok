// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { FabricImage, Group, IText, Point, Polyline, Triangle, util, type FabricObject } from 'fabric/es';
import type { ShapeElement } from '../stores';
import { themeStore } from '../stores/theme';
import { darkenColor, lightenColor } from '../utils/color';
import { calcBoxLine, calcBoxText } from '../utils/calcBox';
import { fabricManager } from './FabricManager';

// jsdom без нативного canvas: Fabric измеряет текст через 2d-контекст.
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
        id: 's1',
        type: 'square',
        left: 100,
        top: 200,
        width: 120,
        height: 80,
        fill: '#fff',
        stroke: '#000',
        strokeWidth: 0,
        scaleX: 1,
        scaleY: 1,
        text: 'Привет',
        order: '',
        ...overrides,
    };
}

function makeRealImage(width: number, height: number): FabricImage {
    const element = document.createElement('img');
    const image = new FabricImage(element, { width, height });
    vi.spyOn(image, 'getOriginalSize').mockReturnValue({ width, height });
    return image;
}

function makeCursor(overrides: { id?: string; userName?: string; x?: number; y?: number } = {}) {
    return {
        user: { id: overrides.id ?? 'user-1', userName: overrides.userName ?? 'alice' } as never,
        x: overrides.x ?? 300,
        y: overrides.y ?? 200,
    };
}

function firstTextOf(group: Group): IText {
    return group.getObjects().find((obj) => obj.type === 'i-text') as IText;
}

describe('FabricManager (реальный fabric/es)', () => {
    beforeEach(() => {
        themeStore.set('light');
        stubCanvas2dContext();
    });

    afterEach(() => {
        themeStore.set('light');
        vi.restoreAllMocks();
    });

    it('создаёт группу-фигуру с текстом и реальной геометрией', () => {
        const group = fabricManager.createShape(makeShape());

        expect(group).toBeInstanceOf(Group);
        expect(group.name).toBe('s1');
        expect(group.shapeType).toBe('square');
        expect(group.getObjects()).toHaveLength(2);

        const text = firstTextOf(group);
        expect(text).toBeInstanceOf(IText);
        expect(text.text).toBe('Привет');
        text.set('text', 'Другое');
        expect(text.text).toBe('Другое');

        const bounds = group.getBoundingRect();
        expect(bounds).toMatchObject({ left: 40, top: 160, width: 120, height: 80 });
    });

    it('масштабирование группы меняет её реальные габариты', () => {
        const group = fabricManager.createShape(makeShape());

        group.set({ scaleX: 2, scaleY: 2 });

        const bounds = group.getBoundingRect();
        expect(bounds.left).toBeCloseTo(-20);
        expect(bounds.top).toBeCloseTo(120);
        expect(bounds.width).toBeCloseTo(240);
        expect(bounds.height).toBeCloseTo(160);
    });

    it.each<ShapeElement['type']>(['square', 'ellipse', 'diamond', 'box', 'text', 'image'])(
        'создаёт фигуру типа %s с реальными детьми и геометрией',
        (type) => {
            const element = makeShape({
                type,
                ...(type === 'ellipse' ? { rx: 60, ry: 40 } : {}),
                ...(type === 'image' ? { img: '01IMAGE' } : {}),
            } as ShapeElement);
            const group = fabricManager.createShape(element);

            expect(group).toBeInstanceOf(Group);
            expect(group.getObjects()).toHaveLength(type === 'box' ? 3 : 2);
            expect(group.shapeType).toBe(type);
            expect(group.getBoundingRect().width).toBeGreaterThan(0);
            expect(group.getBoundingRect().height).toBeGreaterThan(0);
            if (type !== 'box') {
                expect(group.getBoundingRect().width).toBeCloseTo(120);
                expect(group.getBoundingRect().height).toBeCloseTo(80);
            }
        },
    );

    it('box: реальный разделитель, текст и тёмная тема', () => {
        themeStore.set('dark');
        const element = makeShape({
            type: 'box',
            width: 200,
            height: 120,
            text: 'line1\nline2',
            stroke: '#27ae60',
        });
        const group = fabricManager.createShape(element);
        const [shape, text, separator] = group.getObjects();

        expect(shape.type).toBe('rect');
        expect(shape.fill).toBe('transparent');
        expect(shape.stroke).toBe(lightenColor('#27ae60'));
        expect(text).toBeInstanceOf(IText);
        expect(text.fill).toBe(darkenColor('#000'));
        expect(text.top).toBe(calcBoxText(120, (text as IText).height));
        expect(separator).toBeInstanceOf(Polyline);
        expect((separator as Polyline).points).toEqual(calcBoxLine(200, 120, 'line1\nline2'));
        expect(separator.stroke).toBe(lightenColor('#27ae60'));
        expect(group.cornerColor).toBe('#fff');
        expect(group.borderColor).toBe('#fff');
    });

    it('image: preview по принципу cover добавляется в реальную группу', async () => {
        vi.spyOn(FabricImage, 'fromURL').mockResolvedValue(makeRealImage(1600, 900));
        const element = makeShape({
            type: 'image',
            width: 320,
            height: 320,
            img: '01IMAGE',
            pv: 'data:image/jpeg;base64,AAAA',
        }) as ShapeElement;
        const group = fabricManager.createShape(element);
        await vi.waitFor(() => expect(group.getObjects()).toHaveLength(3));

        const image = group.getObjects().find((obj) => obj.type === 'image') as FabricImage;
        expect(FabricImage.fromURL).toHaveBeenCalledWith('data:image/jpeg;base64,AAAA');
        expect(image.width).toBeCloseTo(900);
        expect(image.height).toBeCloseTo(900);
        expect(image.cropX).toBeCloseTo(350);
        expect(image.cropY).toBeCloseTo(0);
        expect(image.scaleX).toBeCloseTo(320 / 900);
        expect(image.scaleY).toBeCloseTo(320 / 900);
    });

    it('image: placeholder остаётся при ошибке загрузки preview', async () => {
        vi.spyOn(FabricImage, 'fromURL').mockRejectedValue(new Error('network'));
        const group = fabricManager.createShape(
            makeShape({ type: 'image', img: '01IMAGE', pv: 'data:image/jpeg;base64,AAAA' }) as ShapeElement,
        );
        await Promise.resolve();
        await Promise.resolve();

        expect(group.getObjects()).toHaveLength(2);
    });

    it('image: без pv не запускает загрузку и оставляет placeholder', () => {
        const fromURL = vi.spyOn(FabricImage, 'fromURL');
        const group = fabricManager.createShape(makeShape({ type: 'image', img: '01IMAGE' }) as ShapeElement);

        expect(fromURL).not.toHaveBeenCalled();
        expect(group.getObjects()).toHaveLength(2);
        expect(group.getObjects()[1].visible).toBe(false);
    });

    it('выбрасывает ошибку для неизвестного типа элемента', () => {
        expect(() => fabricManager.createShape(makeShape({ type: 'unknown' as ShapeElement['type'] }))).toThrow(
            'Неизвестный тип элемента',
        );
    });

    it.each<ShapeElement['type']>(['square', 'ellipse', 'diamond', 'box', 'text'])(
        'создаёт реальную связь между фигурами типа %s',
        (type) => {
            const from = fabricManager.createShape(
                makeShape({
                    id: 'a',
                    type,
                    left: 0,
                    top: 0,
                    text: 'A',
                    ...(type === 'ellipse' ? { rx: 60, ry: 40 } : {}),
                } as ShapeElement),
            );
            const to = fabricManager.createShape(
                makeShape({
                    id: 'b',
                    type,
                    left: 400,
                    top: 0,
                    text: 'B',
                    ...(type === 'ellipse' ? { rx: 60, ry: 40 } : {}),
                } as ShapeElement),
            );

            const connection = fabricManager.createConnection(from, to);

            expect(connection).toBeInstanceOf(Group);
            expect(connection.isConnection).toBe(true);
            expect(connection.getObjects()).toHaveLength(2);

            const [line, arrow] = connection.getObjects();
            expect(line).toBeInstanceOf(Polyline);
            expect(arrow).toBeInstanceOf(Triangle);
            const points = (line as Polyline).points;
            expect(points[0].x).toBeCloseTo(60);
            // У box связь привязана к заголовку: луч идёт из его центра (y = -20)
            expect(points[0].y).toBeCloseTo(type === 'box' ? -20 : 0);
            expect(points[1].x).toBeCloseTo(335);
            expect(points[1].y).toBeCloseTo(type === 'box' ? -20 : 0);
            const arrowCenter = util.transformPoint(new Point(0, 0), arrow.calcTransformMatrix());
            expect(arrowCenter.x).toBeCloseTo(335);
            expect(arrowCenter.y).toBeCloseTo(type === 'box' ? -20 : 0);
            expect(arrow.angle).toBeCloseTo(90);
        },
    );

    it('createConnection применяет тёмную тему к линии, стрелке и контролам', () => {
        themeStore.set('dark');
        const from = fabricManager.createShape(makeShape({ id: 'a', left: 0, top: 0 }));
        const to = fabricManager.createShape(makeShape({ id: 'b', left: 400, top: 0 }));

        const connection = fabricManager.createConnection(from, to);
        const [line, arrow] = connection.getObjects();

        expect(line.stroke).toBe(lightenColor('#000'));
        expect(arrow.fill).toBe(darkenColor('#000'));
        expect(connection.cornerColor).toBe('#fff');
        expect(connection.borderColor).toBe('#fff');
    });

    it('createRemoteCursor создаёт реальный курсор с буквой и элементами', () => {
        const group = fabricManager.createRemoteCursor(makeCursor({ userName: 'bob', x: 150, y: 250 }));

        expect(group).toBeInstanceOf(Group);
        expect(group.left).toBe(150);
        expect(group.top).toBe(250);
        expect(group.originX).toBe('left');
        expect(group.originY).toBe('top');
        expect(group.selectable).toBe(false);
        expect(group.evented).toBe(false);
        expect(group.getObjects()).toHaveLength(3);

        const text = group.getObjects().find((obj) => obj.type === 'text') as { text?: string };
        expect(text.text).toBe('B');
    });

    it('createRemoteCursor с пустым именем показывает ?', () => {
        const group = fabricManager.createRemoteCursor(makeCursor({ userName: '' }));
        const text = group.getObjects().find((obj) => obj.type === 'text') as { text?: string };
        expect(text.text).toBe('?');
    });

    it('createRemoteCursor подставляет реальную аватарку с обрезкой по кругу', async () => {
        const fromURL = vi.spyOn(FabricImage, 'fromURL').mockResolvedValue(makeRealImage(100, 100));
        const group = fabricManager.createRemoteCursor(makeCursor({ x: 300, y: 200 }));
        await vi.waitFor(() => expect(group.getObjects()).toHaveLength(4));

        expect(fromURL).toHaveBeenCalledWith(expect.stringMatching(/\/users\/user-1\/avatar$/), {
            crossOrigin: 'use-credentials',
        });
        const image = group.getObjects().find((obj) => obj.type === 'image') as FabricImage;
        expect(image.scaleX).toBeCloseTo(0.22);
        expect(image.scaleY).toBeCloseTo(0.22);
        expect((image.clipPath as unknown as { radius: number }).radius).toBeCloseTo(50);
        expect(image.width).toBe(100);
    });

    it('createRemoteCursor оставляет букву, если аватарка не загрузилась', async () => {
        vi.spyOn(FabricImage, 'fromURL').mockRejectedValue(new Error('404'));
        const group = fabricManager.createRemoteCursor(makeCursor());
        await Promise.resolve();
        await Promise.resolve();

        expect(group.getObjects()).toHaveLength(3);
    });

    it('applyThemeColor на реальном объекте сохраняет исходник, обратим и задаёт контролы', () => {
        const obj = fabricManager.createShape(makeShape({ fill: '#3498db', stroke: '#2980b9' })).getObjects()[0];

        const lightFill = obj.fill;
        const lightStroke = obj.stroke;
        fabricManager.applyThemeColor(obj, true);

        expect(obj.fill).toBe(darkenColor('#3498db'));
        expect(obj.stroke).toBe(lightenColor('#2980b9'));
        expect(obj.sourceFill).toBe('#3498db');
        expect(obj.sourceStroke).toBe('#2980b9');
        expect(obj.cornerColor).toBe('#fff');
        expect(obj.borderColor).toBe('#fff');

        fabricManager.applyThemeColor(obj, false);
        expect(obj.fill).toBe(lightFill);
        expect(obj.stroke).toBe(lightStroke);
        expect(obj.cornerColor).toBe('#333');
        expect(obj.borderColor).toBe('#333');
    });

    it('applySelectionControlsTheme применяет контролы к реальной группе и детям и поднимает dirty', () => {
        const group = fabricManager.createShape(makeShape());
        const children = group.getObjects();
        group.dirty = false;
        children.forEach((child) => {
            child.dirty = false;
        });

        fabricManager.applySelectionControlsTheme(group, true);

        expect(group.cornerColor).toBe('#fff');
        expect(group.dirty).toBe(true);
        for (const child of children as FabricObject[]) {
            expect(child.cornerColor).toBe('#fff');
            expect(child.dirty).toBe(true);
        }
    });
});
