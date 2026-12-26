import {
    Group as FabricGroup,
    Point as FabricPoint,
    Circle as FabricCircle,
    Ellipse as FabricEllipse,
    Rect as FabricRect,
    Polygon as FabricPolygon,
    Triangle as FabricTriangle,
    Polyline as FabricPolyline,
    FabricObject,
    type TMat2D,
    FabricImage,
    FabricText,
    IText as FabricIText,
    util as fabricUtil,
} from 'fabric/es';

import { get } from 'svelte/store';

import avatarColor from './avatarColor';

import { getAvatarUrl } from '../Api';
import type { CursorData, IEllipseElement, IImageElement, ShapeElement } from '../stores';
import { resolvedThemeStore } from '../stores/theme';

import {
    DEFAULT_SCALE,
    DEFAULT_STROKE_WIDTH,
    SELECTION_BORDER_DARK,
    SELECTION_BORDER_LIGHT,
    SELECTION_CORNER_COLOR_DARK,
    SELECTION_CORNER_COLOR_LIGHT,
    SELECTION_CORNER_STROKE_DARK,
    SELECTION_CORNER_STROKE_LIGHT,
} from '../constants';

import { calcBoxLine, calcBoxText } from '../utils/calcBox';
import { calcImageCover } from '../utils/calcImageCover';
import { resolveColor } from '../utils/color';
import { applyTextHorizontalAlign } from '../utils/textAlign';

function calculateConnectionPoints(
    fromElement: FabricGroup,
    toElement: FabricGroup,
): {
    startPoint: FabricPoint;
    endPoint: FabricPoint;
} {
    // Оба конца лежат на одной прямой между опорными точками фигур: у box это
    // центр заголовка, у остальных — центр фигуры
    const fromAnchor = connectionAnchor(fromElement);
    const toAnchor = connectionAnchor(toElement);

    // Находим точки пересечения с границами объектов
    const startPoint = findIntersectionPoint(fromElement, fromAnchor, toAnchor);
    const endPoint = findIntersectionPoint(toElement, toAnchor, fromAnchor);

    return { startPoint, endPoint };
}

/** Точка, из которой выходит связь: центр заголовка у box, центр фигуры у остальных. */
function connectionAnchor(element: FabricGroup): XY {
    const corners = element.shapeType === 'box' ? boxHeaderCorners(element) : null;
    if (!corners) return element.getCenterPoint();

    return {
        x: (corners[0].x + corners[1].x + corners[2].x + corners[3].x) / 4,
        y: (corners[0].y + corners[1].y + corners[2].y + corners[3].y) / 4,
    };
}

function findIntersectionPoint(element: FabricGroup, center: XY, otherCenter: XY): FabricPoint {
    if (element.shapeType === 'box') {
        const corners = boxHeaderCorners(element);
        if (corners) {
            return closestSideIntersection(center, otherCenter, corners) || midpoint(center, otherCenter);
        }
    }

    const firstObjectType = element.getObjects()[0].type;
    switch (firstObjectType) {
        case 'ellipse': // Круг
            return findIntersectionPointWithEllipse(element, center, otherCenter);
        case 'polygon': // Ромб
            return findIntersectionPointWithPolygon(element, center, otherCenter);
        default: // Квадрат или text (оба rect)
            return findIntersectionPointWithRect(element, center, otherCenter);
    }
}

/**
 * Углы прямоугольника заголовка box в координатах канваса — область над
 * линией-разделителем: стрелка привязывается к нему, а не к box целиком.
 */
function boxHeaderCorners(element: FabricGroup): XY[] | null {
    const [rect, , separator] = element.getObjects() as [FabricRect, FabricObject, FabricPolyline | undefined];
    if (!rect) return null;

    const matrix = element.calcTransformMatrix();
    const [headerTopLeft, headerTopRight, rectBottomRight, rectBottomLeft] = rectLocalCorners(rect).map((corner) =>
        toCanvas(corner, matrix),
    );

    // Низ заголовка — разделитель. Если он оказался ниже низа box (много строк
    // в маленьком box), заголовок считается до низа box.
    let bottomLeft = rectBottomLeft;
    let bottomRight = rectBottomRight;
    if (separator?.points?.length === 2) {
        // Точки полилинии рисуются относительно pathOffset
        const [left, right] = separator.points.map((point) =>
            toCanvas(
                { x: point.x - separator.pathOffset.x, y: point.y - separator.pathOffset.y },
                separator.calcTransformMatrix(),
            ),
        );
        bottomLeft = { x: left.x, y: Math.min(left.y, rectBottomLeft.y) };
        bottomRight = { x: right.x, y: Math.min(right.y, rectBottomRight.y) };
    }

    return [headerTopLeft, headerTopRight, bottomRight, bottomLeft];
}

function midpoint(a: XY, b: XY): FabricPoint {
    return new FabricPoint(a.x + (b.x - a.x) * 0.5, a.y + (b.y - a.y) * 0.5);
}

type XY = { x: number; y: number };

function rectLocalCorners(rect: FabricRect): XY[] {
    const width = rect.width || 0;
    const height = rect.height || 0;
    const left = rect.left || 0;
    const top = rect.top || 0;

    // Локальные координаты углов прямоугольника (originX/originY = 'center')
    return [
        { x: left - width / 2, y: top - height / 2 },
        { x: left + width / 2, y: top - height / 2 },
        { x: left + width / 2, y: top + height / 2 },
        { x: left - width / 2, y: top + height / 2 },
    ];
}

function toCanvas(point: XY, matrix: TMat2D): XY {
    return fabricUtil.transformPoint(new FabricPoint(point.x, point.y), matrix);
}

/** Ближайшая к началу луча точка пересечения с контуром из четырёх углов. */
function closestSideIntersection(rayStart: XY, rayEnd: XY, corners: XY[]): FabricPoint | null {
    const sides = [
        { start: corners[0], end: corners[1] }, // верх-право
        { start: corners[1], end: corners[2] }, // право-низ
        { start: corners[2], end: corners[3] }, // низ-лево
        { start: corners[3], end: corners[0] }, // лево-верх
    ];

    let closestIntersection: FabricPoint | null = null;
    let minDistance = Infinity;

    for (const side of sides) {
        const intersection = lineIntersection(rayStart, rayEnd, side.start, side.end);

        if (intersection) {
            const dx = intersection.x - rayStart.x;
            const dy = intersection.y - rayStart.y;
            const distance = Math.sqrt(dx * dx + dy * dy);
            if (distance < minDistance) {
                minDistance = distance;
                closestIntersection = intersection;
            }
        }
    }

    return closestIntersection;
}

function findIntersectionPointWithEllipse(element: FabricGroup, center: XY, otherCenter: XY): FabricPoint {
    const ellipseElement = element.getObjects()[0] as FabricEllipse;

    // Получаем эффективные радиусы с учетом масштаба.
    // Если rx/ry не заданы, используем половину размеров эллипса, чтобы
    // не получить деление на ноль и NaN в расчёте пересечения.
    const rx = (ellipseElement.rx || (ellipseElement.width || 0) / 2) * (element.scaleX || DEFAULT_SCALE);
    const ry = (ellipseElement.ry || (ellipseElement.height || 0) / 2) * (element.scaleY || DEFAULT_SCALE);

    // Направляющий вектор от центра эллипса к другому объекту
    const dx = otherCenter.x - center.x;
    const dy = otherCenter.y - center.y;

    // Находим пересечение луча с эллипсом
    // Параметрическое уравнение эллипса: (x/rx)² + (y/ry)² = 1
    // Луч: x = cx + t*dx, y = cy + t*dy
    // Подставляем: (t*dx/rx)² + (t*dy/ry)² = 1
    // t² * ((dx/rx)² + (dy/ry)²) = 1
    // t = 1 / sqrt((dx/rx)² + (dy/ry)²)
    const t = 1 / Math.sqrt((dx * dx) / (rx * rx) + (dy * dy) / (ry * ry));

    return new FabricPoint(center.x + t * dx, center.y + t * dy);
}

function findIntersectionPointWithPolygon(element: FabricGroup, center: XY, otherCenter: XY): FabricPoint {
    const diamondElement = element.getObjects()[0] as FabricPolygon;

    // Предполагаем, что points ромба заданы в порядке: верх, правый, низ, левый
    const points = diamondElement.points || [
        { x: 0, y: -50 }, // верхняя точка
        { x: 50, y: 0 }, // правая точка
        { x: 0, y: 50 }, // нижняя точка
        { x: -50, y: 0 }, // левая точка
    ];

    // Преобразуем точки в глобальные координаты
    const globalPoints = points.map((point) => {
        const transformed = fabricUtil.transformPoint(new FabricPoint(point.x, point.y), element.calcTransformMatrix());
        return new FabricPoint(transformed.x, transformed.y);
    });

    // Создаем стороны ромба
    const sides = [
        { start: globalPoints[0], end: globalPoints[1] }, // верх-правый
        { start: globalPoints[1], end: globalPoints[2] }, // правый-низ
        { start: globalPoints[2], end: globalPoints[3] }, // низ-левый
        { start: globalPoints[3], end: globalPoints[0] }, // левый-верх
    ];

    // Луч от центра ромба к другому объекту
    const rayStart = center;
    const rayEnd = otherCenter;

    // Ищем пересечение с ближайшей стороной
    let closestIntersection: FabricPoint | null = null;
    let minDistance = Infinity;

    for (const side of sides) {
        const intersection = lineIntersection(rayStart, rayEnd, side.start, side.end);

        if (intersection) {
            const dx = intersection.x - rayStart.x;
            const dy = intersection.y - rayStart.y;
            const distance = Math.sqrt(dx * dx + dy * dy);
            if (distance < minDistance) {
                minDistance = distance;
                closestIntersection = intersection;
            }
        }
    }

    // Если нашли пересечение, возвращаем его, иначе используем fallback
    return (
        closestIntersection ||
        new FabricPoint(center.x + (otherCenter.x - center.x) * 0.5, center.y + (otherCenter.y - center.y) * 0.5)
    );
}

// Вспомогательная функция для нахождения пересечения двух отрезков
function lineIntersection(p1: XY, p2: XY, p3: XY, p4: XY): FabricPoint | null {
    const denominator = (p4.y - p3.y) * (p2.x - p1.x) - (p4.x - p3.x) * (p2.y - p1.y);

    if (denominator === 0) return null; // Параллельные линии

    const ua = ((p4.x - p3.x) * (p1.y - p3.y) - (p4.y - p3.y) * (p1.x - p3.x)) / denominator;
    const ub = ((p2.x - p1.x) * (p1.y - p3.y) - (p2.y - p1.y) * (p1.x - p3.x)) / denominator;

    if (ua >= 0 && ua <= 1 && ub >= 0 && ub <= 1) {
        return new FabricPoint(p1.x + ua * (p2.x - p1.x), p1.y + ua * (p2.y - p1.y));
    }

    return null;
}

function findIntersectionPointWithRect(element: FabricGroup, center: XY, otherCenter: XY): FabricPoint {
    // Луч от центра прямоугольника к другому объекту
    const globalPoints = rectLocalCorners(element.getObjects()[0] as FabricRect).map((corner) =>
        toCanvas(corner, element.calcTransformMatrix()),
    );

    // Если нашли пересечение, возвращаем его, иначе используем fallback
    return closestSideIntersection(center, otherCenter, globalPoints) || midpoint(center, otherCenter);
}

class FabricManager {
    /**
     * Запоминает светлый исходный цвет объекта и применяет конвертацию под тему.
     * sourceFill/sourceStroke хранят цвет в светлой теме (как в модели данных),
     * чтобы recolorAll() мог конвертировать его туда-обратно при смене темы.
     * Также задаёт цвета corner-контролов и рамки выделения под тему, чтобы они
     * были различимы на тёмном фоне (canvas-уровневые selectionColor/
     * selectionBorderColor задаёт CanvasManager.recolorAll).
     */
    public applyThemeColor(obj: FabricObject, isDark: boolean): void {
        if (typeof obj.fill === 'string' && obj.fill !== 'transparent') {
            obj.sourceFill = obj.sourceFill ?? obj.fill;
            obj.set('fill', resolveColor(obj.sourceFill, isDark));
        }
        if (typeof obj.stroke === 'string' && obj.stroke !== 'transparent') {
            obj.sourceStroke = obj.sourceStroke ?? obj.stroke;
            obj.set('stroke', resolveColor(obj.sourceStroke, isDark, 'stroke'));
        }
        obj.set({
            cornerColor: isDark ? SELECTION_CORNER_COLOR_LIGHT : SELECTION_CORNER_COLOR_DARK,
            cornerStrokeColor: isDark ? SELECTION_CORNER_STROKE_LIGHT : SELECTION_CORNER_STROKE_DARK,
            borderColor: isDark ? SELECTION_BORDER_LIGHT : SELECTION_BORDER_DARK,
        });
    }

    /**
     * Применяет цвета контролов выделения (corner-контролы, рамка вокруг объекта)
     * к активному объекту и, если это группа, к ней самой — рамка вокруг группы
     * рисуется активным объектом, а не его детьми.
     */
    public applySelectionControlsTheme(obj: FabricObject, isDark: boolean): void {
        this.applySelectionControlsThemeToObject(obj, isDark);
        if (obj.type === 'group') {
            (obj as FabricGroup).forEachObject((child) => this.applySelectionControlsThemeToObject(child, isDark));
        }
    }

    private applySelectionControlsThemeToObject(obj: FabricObject, isDark: boolean): void {
        obj.set({
            cornerColor: isDark ? SELECTION_CORNER_COLOR_LIGHT : SELECTION_CORNER_COLOR_DARK,
            cornerStrokeColor: isDark ? SELECTION_CORNER_STROKE_LIGHT : SELECTION_CORNER_STROKE_DARK,
            borderColor: isDark ? SELECTION_BORDER_LIGHT : SELECTION_BORDER_DARK,
        });
        // cornerColor/borderColor не входят в stateProperties/cacheProperties Fabric,
        // поэтому set() не сбрасывает кэш отрисовки — поднимаем dirty вручную, чтобы
        // контролы гарантированно перерисовались с актуальным цветом при смене темы.
        obj.dirty = true;
    }

    /** Текущая разрешённая тема: true — тёмная. */
    private isDarkTheme(): boolean {
        return get(resolvedThemeStore) === 'dark';
    }

    // eslint-disable-next-line max-lines-per-function
    public createShape(element: ShapeElement): FabricGroup {
        // Создаем фигуру - координаты внутри группы должны быть (0, 0)
        let shape: FabricObject;
        switch (element.type) {
            case 'square': {
                shape = new FabricRect({
                    width: element.width,
                    height: element.height,
                    fill: element.fill,
                    stroke: element.stroke,
                    strokeWidth: element.strokeWidth,
                    originX: 'center',
                    originY: 'center',
                });
                break;
            }

            case 'ellipse': {
                shape = new FabricEllipse({
                    rx: (element as IEllipseElement).rx,
                    ry: (element as IEllipseElement).ry,
                    fill: element.fill,
                    stroke: element.stroke,
                    strokeWidth: element.strokeWidth,
                    originX: 'center',
                    originY: 'center',
                });
                break;
            }

            case 'diamond': {
                // Создаем ромб как полигон для правильного позиционирования controls
                const diamondPoints = [
                    { x: 0, y: -element.height / 2 }, // верхняя точка
                    { x: element.width / 2, y: 0 }, // правая точка
                    { x: 0, y: element.height / 2 }, // нижняя точка
                    { x: -element.width / 2, y: 0 }, // левая точка
                ];
                shape = new FabricPolygon(diamondPoints, {
                    fill: element.fill,
                    stroke: element.stroke,
                    strokeWidth: element.strokeWidth,
                    originX: 'center',
                    originY: 'center',
                });
                break;
            }

            case 'box': {
                shape = new FabricRect({
                    width: element.width,
                    height: element.height,
                    fill: 'transparent',
                    stroke: element.stroke,
                    strokeWidth: element.strokeWidth,
                    originX: 'center',
                    originY: 'center',
                });
                break;
            }

            case 'text': {
                shape = new FabricRect({
                    width: element.width,
                    height: element.height,
                    fill: 'transparent',
                    stroke: 'transparent',
                    strokeWidth: element.strokeWidth,
                    originX: 'center',
                    originY: 'center',
                });
                break;
            }

            case 'image': {
                shape = new FabricRect({
                    width: element.width,
                    height: element.height,
                    fill: 'transparent',
                    stroke: 'transparent',
                    strokeWidth: element.strokeWidth,
                    originX: 'center',
                    originY: 'center',
                });
                break;
            }

            default:
                throw new Error(`Неизвестный тип элемента: ${(element as ShapeElement).type}`);
        }

        // Создаем текст - координаты внутри группы должны быть (0, 0)
        element.text = element.text || 'Текст';
        const text = new FabricIText(element.text, {
            fontFamily: 'PT Sans',
            fontSize: 16,
            fill: '#000',
            originX: 'center',
            originY: 'center',
        });

        // Текст у Image-шейпа обязателен по контракту API, но не отображается.
        if (element.type === 'image') text.set({ visible: false });

        const isBox = element.type === 'box';
        const scaleX = element.scaleX || DEFAULT_SCALE;
        const scaleY = element.scaleY || DEFAULT_SCALE;

        let group: FabricGroup;
        let separatorLine: FabricPolyline | undefined;
        if (isBox) {
            separatorLine = new FabricPolyline(calcBoxLine(element.width, element.height, text.text || ''), {
                stroke: element.stroke,
                strokeWidth: DEFAULT_STROKE_WIDTH,
            });

            group = new FabricGroup([shape, text, separatorLine], {
                shapeType: element.type,
                name: element.id,
                order: element.order,
                left: element.left,
                top: element.top,
                scaleX: element.scaleX,
                scaleY: element.scaleY,
                originX: 'center',
                originY: 'center',
            });

            group.item(1).set({
                top: calcBoxText(element.height, text.height),
                scaleX: DEFAULT_SCALE / scaleX,
                scaleY: DEFAULT_SCALE / scaleY,
            });

            group.item(2).set({
                scaleX: DEFAULT_SCALE / scaleX,
                scaleY: DEFAULT_SCALE / scaleY,
            });
        } else {
            group = new FabricGroup([shape, text], {
                shapeType: element.type,
                name: element.id,
                order: element.order,
                left: element.left,
                top: element.top,
                scaleX: element.scaleX,
                scaleY: element.scaleY,
                originX: 'center',
                originY: 'center',
            });

            group.item(1).set({
                scaleX: DEFAULT_SCALE / scaleX,
                scaleY: DEFAULT_SCALE / scaleY,
            });
        }

        applyTextHorizontalAlign(
            group.item(1) as FabricIText,
            element.width,
            element.textAlign ?? 'center',
            element.type,
        );

        // Конвертируем fill/stroke фигуры, текста и разделителя под текущую тему
        const isDark = this.isDarkTheme();
        this.applyThemeColor(shape, isDark);
        this.applyThemeColor(text, isDark);
        if (separatorLine) {
            this.applyThemeColor(separatorLine, isDark);
        }

        // Сразу задаём цвета контролов выделения самой группе — рамка вокруг
        // объекта и corner-контролы рисуются группой как активным объектом,
        // а не её детьми. Без этого у нового объекта контролы были бы дефолтными
        // до следующего recolorAll (сломано при старте и при добавлении объекта).
        this.applySelectionControlsTheme(group, isDark);

        if (element.type === 'image') {
            this.loadImagePreview(group, element as IImageElement, shape);
        }

        return group;
    }

    /**
     * Подставляет preview в Image-шейп по принципу cover: изображение заполняет
     * фигуру целиком, лишнее обрезается по центру. Без pv остаётся placeholder.
     * Размер берём у рамки: её могли изменить, пока preview загружался.
     */
    private loadImagePreview(group: FabricGroup, element: IImageElement, frame: FabricObject): void {
        if (!element.pv) return;

        FabricImage.fromURL(element.pv)
            .then((image) => {
                const original = image.getOriginalSize();
                const cover = calcImageCover(original.width, original.height, frame.width, frame.height);
                // add() пересчитывает координаты из плоскости канваса в плоскость группы,
                // поэтому ставим preview в центр группы — внутри он окажется в (0, 0).
                const center = group.getCenterPoint();
                image.set({
                    left: center.x,
                    top: center.y,
                    originX: 'center',
                    originY: 'center',
                    cropX: cover.cropX,
                    cropY: cover.cropY,
                    width: cover.width,
                    height: cover.height,
                    scaleX: cover.scale,
                    scaleY: cover.scale,
                    selectable: false,
                    evented: false,
                });
                group.add(image);
                group.canvas?.requestRenderAll();
            })
            .catch(() => {
                // Placeholder остаётся: preview не загрузился.
            });
    }

    public createConnection(fromElement: FabricGroup, toElement: FabricGroup): FabricGroup {
        const { startPoint, endPoint } = calculateConnectionPoints(fromElement, toElement);

        const arrowSize = 10; // Размер стрелки
        const arrowLength = arrowSize / 2; // Половина стрелки
        const angle = Math.atan2(endPoint.y - startPoint.y, endPoint.x - startPoint.x);

        // Корректируем конечную точку линии для стрелки
        const lineEndPoint = new FabricPoint(
            endPoint.x - Math.cos(angle) * arrowLength,
            endPoint.y - Math.sin(angle) * arrowLength,
        );

        // Создаем линию между центрами объектов
        const line = new FabricPolyline(
            [
                { x: startPoint.x, y: startPoint.y },
                { x: lineEndPoint.x, y: lineEndPoint.y },
            ],
            {
                stroke: '#000',
                strokeWidth: 2,
            },
        );

        // Создаем наконечник стрелки
        const arrowHead = new FabricTriangle({
            left: lineEndPoint.x,
            top: lineEndPoint.y,
            width: arrowSize,
            height: arrowSize,
            fill: '#000',
            angle: fabricUtil.radiansToDegrees(angle) + 90,
            originX: 'center',
            originY: 'center',
        });

        // Конвертируем линию и наконечник под текущую тему
        const isDark = this.isDarkTheme();
        this.applyThemeColor(line, isDark);
        this.applyThemeColor(arrowHead, isDark);

        // Объединяем линию и наконечник в группу
        const connection = new FabricGroup([line, arrowHead], {
            isConnection: true,
        });

        // Сразу задаём цвета контролов выделения группе соединения
        this.applySelectionControlsTheme(connection, isDark);

        return connection;
    }

    public createRemoteCursor(cursor: CursorData) {
        const userName = cursor.user.userName || '?';
        const color = avatarColor(userName);

        const radius = 12; // Радиус круга
        const strokeWidth = 2; // Толщина линии круга
        const pointerSize = 6; // Размер "уголка"

        // 1. Создаем указатель (треугольник в левом верхнем углу)
        // Точки: (0,0) - кончик, (pointerSize, 0) - право, (0, pointerSize) - низ
        const pointer = new FabricPolygon(
            [
                { x: 0, y: 0 },
                { x: pointerSize, y: 0 },
                { x: 0, y: pointerSize },
            ],
            {
                fill: '#000',
                left: 0,
                top: 0,
                originX: 'left',
                originY: 'top',
                selectable: false,
                evented: false,
            },
        );

        // 2. Создаем круг
        // Смещаем circle немного вправо-вниз, чтобы он перекрывал основание указателя,
        // но оставлял кончик (0,0) свободным.
        const circle = new FabricCircle({
            radius: radius,
            fill: color,
            stroke: '#fff',
            strokeWidth: strokeWidth,
            left: 0, // Круг начинается там же, где группа (но визуально сдвинут центром)
            top: 0,
            originX: 'left',
            originY: 'top',
            selectable: false,
            evented: false,
        });

        // 3. Создаем текст (первая буква)
        const text = new FabricText(userName.charAt(0).toUpperCase(), {
            fill: '#fff',
            fontSize: 14,
            fontFamily: 'Arial',
            left: pointerSize / 2 + radius - strokeWidth, // Центр по горизонтали
            top: pointerSize / 2 + radius - strokeWidth, // Центр по вертикали
            originX: 'center',
            originY: 'center',
            selectable: false,
            evented: false,
        });

        // 4. Конвертируем цвета под текущую тему
        const isDark = this.isDarkTheme();
        this.applyThemeColor(circle, isDark);
        this.applyThemeColor(text, isDark);
        this.applyThemeColor(pointer, isDark);

        // 5. Объединяем в группу
        const cursorGroup = new FabricGroup([circle, text, pointer], {
            left: cursor.x,
            top: cursor.y,
            originX: 'left', // Важно: левый верхний угол группы = точка (0,0) указателя
            originY: 'top',
            selectable: false, // Группу нельзя выделять
            evented: false, // Группа не перехватывает события
        });

        // 6. Аватарка грузится отдельно и ложится поверх буквы-заглушки
        this.loadCursorAvatar(cursorGroup, cursor.user.id, radius * 2 - strokeWidth);

        return cursorGroup;
    }

    /**
     * Подставляет аватарку участника в круг курсора: картинка обрезается по кругу
     * и закрывает букву-заглушку. Аватарки нет (404) — остаётся буква.
     */
    private loadCursorAvatar(cursorGroup: FabricGroup, userId: string, diameter: number): void {
        // use-credentials: аватарка закрыта сессией, а без crossOrigin картинка
        // «пачкает» канвас и ломает экспорт.
        FabricImage.fromURL(getAvatarUrl(userId), { crossOrigin: 'use-credentials' })
            .then((image) => {
                // add() пересчитывает канвасные координаты в локальные, поэтому центр
                // круга задаём точкой группы в плоскости канваса.
                const center = cursorGroup.getCenterPoint();
                // Масштабируем, а не меняем width/height: у Image они задают область
                // исходника, и в круг попадал бы только левый верхний угол аватарки.
                const scale = diameter / Math.max(image.width, image.height);
                image.set({
                    left: center.x,
                    top: center.y,
                    originX: 'center',
                    originY: 'center',
                    scaleX: scale,
                    scaleY: scale,
                    clipPath: new FabricCircle({
                        // clipPath живёт в локальных координатах до масштаба объекта.
                        radius: diameter / 2 / scale,
                        originX: 'center',
                        originY: 'center',
                    }),
                    selectable: false,
                    evented: false,
                });
                cursorGroup.add(image);
                cursorGroup.canvas?.requestRenderAll();
            })
            .catch(() => {
                // Аватарки нет — остаётся цветной круг с первой буквой.
            });
    }
}

export const fabricManager = new FabricManager();
