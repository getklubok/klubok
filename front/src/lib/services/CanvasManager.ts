import {
    Canvas as FabricCanvas,
    Rect as FabricRect,
    Group as FabricGroup,
    Point as FabricPoint,
    Polyline as FabricPolyline,
    FabricObject,
    IText as FabricIText,
    type ActiveSelection as FabricActiveSelection,
    type Image as FabricImage,
} from 'fabric/es';
import { ulid } from 'ulid';

import {
    type ShapeElement,
    type IImageElement,
    type ConnectionElement,
    type CursorData,
    type DrawingMode,
    type TextAlign,
    clearState,
    coordinates,
    selectedObject,
    contextMenu,
    imageViewerUrl,
    imageUploading,
} from '../stores';
import {
    PAGE_GRID_STEP,
    PAGE_INIT_HEIGHT,
    PAGE_INIT_WIDTH,
    PAGE_AUTO_RESIZE_DEBOUNCE_MS,
    PAGE_PADDING,
    DEFAULT_RADIUS,
    DEFAULT_SCALE,
    DEFAULT_SIZE,
    DEFAULT_STROKE_WIDTH,
    PAGE_EXPAND_STEP,
    DEFAULT_FILL,
    DEFAULT_STROKE_SQUARE,
    DEFAULT_STROKE_ELLIPSE,
    DEFAULT_STROKE_DIAMOND,
    DEFAULT_STROKE_BOX,
    IMAGE_INSERT_SIZE,
    IMAGE_TEXT,
    SELECTION_BORDER_DARK,
    SELECTION_BORDER_LIGHT,
} from '../constants';
import { calculateOrderKey, sortByOrderKey } from '../utils/orderKey';

import logger from './logger';
import hasPermission from './hasPermission';
import { mapConnectionFromApi, mapShapeFromApi } from './mapper';

import { fabricManager } from './FabricManager';
import { coordinatesManager } from './CoordinatesManager';
import { viewportManager } from './ViewportManager';
import { shapeStoreManager } from './ShapeStoreManager';
import { connectionStoreManager } from './ConnectionStoreManager';
import { commentBadgeManager } from './CommentBadgeManager';
import { controlsManager } from './ControlsManager';
import { webSocketManager } from './WebSocketManager';
import { autoSaveService } from './AutoSaveService';
import { historyManager } from './HistoryManager';
import { textEditorManager } from './TextEditorManager';
import { DoubleTapRecognizer } from './DoubleTapRecognizer';

import type {
    DiagramCollaboratorPermissionEnum,
    DiagramInfo,
    DiagramShapeCommentStats,
    ImageUploadResponse,
    OnlineUser,
} from '../ApiSpec';
import { getBoundingBox } from '../utils/getBoundingBox';
import { isShapeGroup } from '../utils/isShapeGroup';
import { calcBoxLine, calcBoxText } from '../utils/calcBox';
import { calcImageCover } from '../utils/calcImageCover';
import { applyTextHorizontalAlign } from '../utils/textAlign';
import { alert as showAlert } from '../utils/alert';
import { api, getImageUrl } from '../Api';

type UserID = string;

type RemoteCursor = {
    user: OnlineUser;
    x: number;
    y: number;
    fabricObj: FabricGroup;
};

type PageSize = {
    width: number;
    height: number;
    offsetX: number;
    offsetY: number;
};

export interface CanvasManagerDependencies {
    createId: () => string;
    hasPermission: (permission: DiagramCollaboratorPermissionEnum | null | undefined) => boolean;
    clearState: () => void;
    setCoordinates: (x: number, y: number, zoom: number) => void;
    mapShapeFromApi: (shape: import('../ApiSpec').DiagramShape) => ShapeElement;
    mapConnectionFromApi: (conn: import('../ApiSpec').DiagramConnection) => ConnectionElement;
    imageUpload: (diagramId: string, data: { file: File }) => Promise<ImageUploadResponse>;
}

const LONG_PRESS_MS = 500;
const LONG_PRESS_MOVE_TOLERANCE = 10;

// Имена контролов Fabric: стороны масштабируют одну ось, углы — обе.
const CORNER_CONTROLS = ['tl', 'tr', 'bl', 'br'];
const HORIZONTAL_SIDE_CONTROLS = ['ml', 'mr'];
const VERTICAL_SIDE_CONTROLS = ['mt', 'mb'];
const LEFT_EDGE_CONTROLS = ['tl', 'ml', 'bl'];
const TOP_EDGE_CONTROLS = ['tl', 'mt', 'tr'];

type ClientPoint = { x: number; y: number };

function isTouchEvent(event: MouseEvent | TouchEvent): boolean {
    return event.type?.startsWith('touch') || (event as PointerEvent).pointerType === 'touch';
}

function getClientPoint(event: MouseEvent | TouchEvent): ClientPoint {
    const touch = 'changedTouches' in event ? event.changedTouches[0] : event;
    return { x: touch?.clientX ?? 0, y: touch?.clientY ?? 0 };
}

const defaultDeps: CanvasManagerDependencies = {
    createId: () => ulid().toString(),
    hasPermission,
    clearState: () => clearState(),
    setCoordinates: (x, y, zoom) => coordinatesManager.set(x, y, zoom),
    mapShapeFromApi,
    mapConnectionFromApi,
    imageUpload: (diagramId, data) => api.diagramService.imageUpload(diagramId, data),
};

export class CanvasManager {
    private canvas: FabricCanvas | null = null;
    private diagramInfo: DiagramInfo | null = null;

    // Текущий режим рисования
    private currentDrawingMode: DrawingMode = 'select';

    // Переменные для панорамирования
    private isPanning: boolean = false;
    private lastPosX: number = 0;
    private lastPosY: number = 0;
    private isTemporaryPan: boolean = false;
    private activeObjectBeforePan: FabricObject | null = null;

    // Переменные для отслеживания курсора
    private lastCursorSendTime: number = 0;
    private cursorThrottleMs: number = 50; // отправлять не чаще 50ms TODO: подобрать оптимальное значение

    // Переменные для режима рисования стрелок
    private fromElement: FabricGroup | null = null;

    // Таймер долгого нажатия (touch) для открытия контекстного меню
    private longPressTimer: ReturnType<typeof setTimeout> | null = null;
    private longPressStartPoint: ClientPoint | null = null;

    // Даблтап (touch): браузер не синтезирует dblclick по канвасу, жест распознаём сами
    private readonly doubleTap = new DoubleTapRecognizer();

    private remoteCursors: Record<UserID, RemoteCursor> = {};

    private pageBorder: FabricObject | null = null;
    private gridLines: FabricPolyline[] = [];

    // Текущий размер страницы (в координатах сцены). Обновляется в drawPage,
    // используется авторазмером и expandPage.
    private currentPage: PageSize | null = null;

    // Таймер отложенной подгонки страницы под содержимое (авторазмер)
    private pageResizeTimer: ReturnType<typeof setTimeout> | null = null;

    // Текущая тема (true — тёмная). Обновляется в recolorAll, используется при
    // создании фона/сетки, чтобы они сразу рендерились под нужную тему.
    private isDark: boolean = false;

    private readonly deps: CanvasManagerDependencies;

    constructor(deps: CanvasManagerDependencies = defaultDeps) {
        this.deps = deps;
    }

    public init(canvas: FabricCanvas) {
        logger.log('CanvasManager init');
        this.canvas = canvas;

        // Авторазмер страницы: рост при добавлении контента (в т.ч. чужого по WS)
        canvas.on('object:added', this.onPageContentAdded);
    }

    public reset() {
        if (!this.canvas) return;

        this.cancelPageAutoResize();
        this.canvas = null;
        this.diagramInfo = null;
        this.currentDrawingMode = 'select';
        this.isPanning = false;
        this.isTemporaryPan = false;
        this.activeObjectBeforePan = null;
        this.remoteCursors = {};
        this.pageBorder = null;
        this.gridLines = [];
        this.currentPage = null;
        this.cancelLongPress();
        this.doubleTap.reset();
        historyManager.reset();
        imageUploading.set(0);

        contextMenu.set({
            visible: false,
            x: 0,
            y: 0,
            target: null,
        });
    }

    /**
     * Текущая тема канваса (true — тёмная). Обновляется в recolorAll(), поэтому
     * всегда отражает фактически отрисованную тему — и в основном приложении, и
     * в embed (где тема локальная и в resolvedThemeStore не пишется). Используется
     * при экспорте, чтобы восстановить тему после временной перекраски в светлую.
     */
    public get isDarkTheme(): boolean {
        return this.isDark;
    }

    /**
     * Перекрашивает все объекты канваса под заданную тему, не пересоздавая их.
     * Цвета берутся из сохранённых светлых исходников (sourceFill/sourceStroke),
     * поэтому операция обратима и идемпотентна. Собственно конвертацию выполняет
     * FabricManager.applyThemeColor. Также перекрашивает контролы выделения
     * (рамку и corner-контролы), чтобы они были видны на фоне темы.
     */
    public recolorAll(isDark: boolean): void {
        if (!this.canvas) return;

        this.isDark = isDark;

        this.applySelectionControlsTheme(this.canvas, isDark);
        this.applyActiveSelectionTheme();

        this.canvas.getObjects().forEach((obj) => {
            // Группы-коннекции — перекрашиваем children (line.stroke, arrowHead.fill)
            if (obj.isConnection) {
                (obj as FabricGroup).forEachObject((child) => fabricManager.applyThemeColor(child, isDark));
                // Рамка выделения соединения рисуется активным объектом — группой,
                // поэтому красив её тоже
                fabricManager.applySelectionControlsTheme(obj, isDark);
            }
            // Обычные группы (фигура + текст + разделитель) — перекрашиваем children
            else if (obj.type === 'group') {
                (obj as FabricGroup).forEachObject((child) => fabricManager.applyThemeColor(child, isDark));
                fabricManager.applySelectionControlsTheme(obj, isDark);
            }
            // Одиночные объекты (commentBadge, remoteCursor и т.д.)
            else {
                fabricManager.applyThemeColor(obj, isDark);
            }
        });

        this.canvas.requestRenderAll();
    }

    /**
     * Перекрашивает canvas-уровневые контролы выделения под текущую тему
     * (заливка области выделения и её рамка). Corner-контролы и рамка вокруг
     * объекта — per-object, их перекрашивает FabricManager.applySelectionControlsTheme
     * в цикле по объектам ниже.
     */
    private applySelectionControlsTheme(canvas: FabricCanvas, isDark: boolean): void {
        canvas.selectionColor = isDark ? 'rgba(255,255,255,0.2)' : 'rgba(0,0,0,0.1)';
        canvas.selectionBorderColor = isDark ? SELECTION_BORDER_LIGHT : SELECTION_BORDER_DARK;
    }

    public setDiagramInfo(diagramInfo: DiagramInfo) {
        logger.log('CanvasManager setDiagramInfo');

        this.diagramInfo = diagramInfo;
        this.currentDrawingMode = 'select';
        this.remoteCursors = {};

        this.applyPanState();
        this.updateCanvasCursor();
        this.restoreState();
    }

    public setCurrentDrawingMode(mode: DrawingMode) {
        this.currentDrawingMode = mode;
        this.cancelLongPress();
        this.doubleTap.reset();
        this.applyPanState();
        this.updateCanvasCursor();
    }

    /** Временное панорамирование, пока зажата клавиша (Space). */
    public setTemporaryPan(active: boolean) {
        this.isTemporaryPan = active;
        this.applyPanState();
        this.updateCanvasCursor();
    }

    /** В pan-режиме Fabric не должен искать объекты под курсором. */
    private applyPanState() {
        if (!this.canvas) return;

        const isPan = this.isPanActive();
        this.canvas.skipTargetFind = isPan;
        this.canvas.selection = !isPan && this.currentDrawingMode === 'select';
        // Shift+ЛКМ добавляет/снимает объект из выделения — только редакторам.
        this.canvas.selectionKey = this.deps.hasPermission(this.diagramInfo?.permission) ? 'shiftKey' : null;
    }

    private isPanActive(): boolean {
        return this.isTemporaryPan || this.currentDrawingMode === 'pan';
    }

    /** Запоминаем выделение до панорамирования, чтобы не сбрасывать его. */
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    public onMouseDownBefore = (options: any) => {
        if (!this.canvas) return;

        this.activeObjectBeforePan =
            this.isPanActive() && !options.e.button ? (this.canvas.getActiveObject() ?? null) : null;
    };

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    public onMouseDown = (options: any) => {
        if (!this.canvas) return;
        const event = options.e;

        // Панорамируем и создаём объекты только левой кнопкой мыши
        if (event.button) return;

        // Панорамирование: инструмент «Рука» или зажатый Space.
        if (this.isPanActive()) {
            this.isPanning = true;
            this.lastPosX = event.clientX;
            this.lastPosY = event.clientY;
            this.canvas.defaultCursor = 'grab';
            this.canvas.hoverCursor = 'grab';
            return;
        }

        switch (this.currentDrawingMode) {
            case 'select': {
                if (isTouchEvent(event)) {
                    const point = getClientPoint(event);
                    this.doubleTap.down(options.target, point);

                    // На тач-устройствах правой кнопки нет — открываем то же меню долгим нажатием
                    if (isShapeGroup(options.target) && this.deps.hasPermission(this.diagramInfo?.permission)) {
                        this.startLongPress(options.target as FabricGroup, point);
                    }
                }
                break;
            }

            case 'arrow': {
                if (!this.deps.hasPermission(this.diagramInfo?.permission)) return;

                // Режим рисования стрелок
                const target = options.target;
                if (!target) return;

                // Проверяем, что кликнули на блок (группу с формой и текстом)
                if (!isShapeGroup(target)) return;

                this.appendNewConnection(target as FabricGroup);
                break;
            }

            default: {
                if (!this.deps.hasPermission(this.diagramInfo?.permission)) return;

                // Получаем координаты клика относительно канваса
                const pointer = this.canvas.getScenePoint(event);

                this.appendNewShape(pointer.x, pointer.y);
                break;
            }
        }
    };

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    public onMouseMove = (options: any) => {
        if (!this.canvas) return;

        const event = options.e;

        // Сдвиг пальца больше допуска — перетаскивание, а не тап
        if (isTouchEvent(event)) {
            this.doubleTap.move(getClientPoint(event));
        }

        if (this.longPressStartPoint) {
            const point = getClientPoint(event);
            const dx = point.x - this.longPressStartPoint.x;
            const dy = point.y - this.longPressStartPoint.y;
            if (Math.hypot(dx, dy) > LONG_PRESS_MOVE_TOLERANCE) {
                this.cancelLongPress();
            }
        }

        if (this.isPanning) {
            const deltaX = event.clientX - this.lastPosX;
            const deltaY = event.clientY - this.lastPosY;

            const vpt = this.canvas.viewportTransform;
            if (!vpt) return;

            vpt[4] += deltaX;
            vpt[5] += deltaY;

            this.canvas.requestRenderAll();

            this.lastPosX = event.clientX;
            this.lastPosY = event.clientY;

            coordinatesManager.update();
        } else {
            // Отправка позиции курсора
            this.sendCursorPosition(event);
        }
    };

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    public onMouseUp = (options?: any) => {
        if (!this.canvas) return;

        this.cancelLongPress();
        this.isPanning = false;

        // Панорамирование не должно сбрасывать выделение
        if (this.activeObjectBeforePan && this.canvas.getObjects().includes(this.activeObjectBeforePan)) {
            this.canvas.setActiveObject(this.activeObjectBeforePan);
        }
        this.activeObjectBeforePan = null;

        // Восстанавливаем выделение с учётом pan-режима
        this.applyPanState();

        // Обновляем курсоры в зависимости от режима
        this.updateCanvasCursor();

        this.recognizeDoubleTap(options);
    };

    /** Отпущенное касание: второй тап жеста — тот же даблклик, что и мышью. */
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    private recognizeDoubleTap(options: any) {
        const event = options?.e;
        if (!event || !isTouchEvent(event)) return;

        const target = this.doubleTap.up(getClientPoint(event));
        if (target) {
            this.onDoubleClick({ target });
        }
    }

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    public onMouseWheel = (options: any) => {
        if (!this.canvas) return;

        const event = options.e;
        let zoom = this.canvas.getZoom();

        // Определяем шаг масштабирования (10%)
        const zoomStep = 0.1;

        // Определяем направление: положительный delta - уменьшение, отрицательный - увеличение
        if (event.deltaY > 0) {
            zoom -= zoomStep;
        } else {
            zoom += zoomStep;
        }

        // Ограничиваем zoom в разумных пределах
        zoom = Math.max(0.1, Math.min(5, zoom));

        // Масштабируем относительно позиции курсора
        const point = new FabricPoint(event.offsetX, event.offsetY);
        this.canvas.zoomToPoint(point, zoom);

        // Обновляем координаты после масштабирования
        coordinatesManager.update();

        // Предотвращаем прокрутку страницы
        event.preventDefault();
        event.stopPropagation();
    };

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    public onObjectMoving = (options: any) => {
        if (!this.canvas) return;

        if (options.target?.type === 'activeselection') {
            const selection = options.target as FabricActiveSelection;
            this.snapToGridObj(selection, 'moving');
            this.updateSelectionLinks(selection);
            return;
        }

        if (!isShapeGroup(options.target)) return;

        const obj = options.target as FabricGroup;
        this.snapToGridObj(obj, 'moving');
        this.updateDebug(obj);
        this.updateConnectionByShapeId(obj.name || '');
        commentBadgeManager.updatePosition(obj);
    };

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    public onObjectScaling = (options: any) => {
        if (!this.canvas) return;
        if (!isShapeGroup(options.target)) return;

        const obj = options.target as FabricGroup;
        // target.__corner сбрасывается Fabric на каждом mousemove, когда курсор
        // уходит с ручки, поэтому угол берём из transform текущего жеста.
        const corner = options.transform?.corner ?? obj.__corner ?? '';
        const isCorner = CORNER_CONTROLS.includes(corner);
        // Fabric при угловом драге масштабирует пропорционально (Shift — свободно).
        const keepRatio = isCorner && this.canvas.uniformScaling && !options.e?.shiftKey;

        this.snapToGridObj(obj, 'scaling', keepRatio, corner);
        this.updateDebug(obj);
        this.updateConnectionByShapeId(obj.name || '');
        commentBadgeManager.updatePosition(obj);
    };

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    public onObjectModified = (options: any) => {
        if (!this.canvas) return;

        // Конец жеста (перетаскивание/ресайз) — подгоняем страницу под содержимое
        this.schedulePageAutoResize();

        if (options.target?.type === 'activeselection') {
            this.persistSelection(options.target as FabricActiveSelection);
            return;
        }

        if (!isShapeGroup(options.target)) return;

        const obj = options.target as FabricGroup;
        this.updateDebug(obj);
        this.updateConnectionByShapeId(obj.name || '');
        commentBadgeManager.updatePosition(obj);
        this.syncLayers();

        // Обновляем данные в store
        const shape = shapeStoreManager.getById(obj.name || '');
        if (shape) {
            historyManager.run('update-shape', () => {
                shapeStoreManager.update({
                    ...shape,
                    left: obj.left ?? shape.left,
                    top: obj.top ?? shape.top,
                    width: obj.width ?? shape.width,
                    height: obj.height ?? shape.height,
                    scaleX: obj.scaleX ?? shape.scaleX,
                    scaleY: obj.scaleY ?? shape.scaleY,
                });
            });
        }
    };

    /** Обновляет связи и бейджи выбранных фигур после сдвига всего выделения. */
    private updateSelectionLinks(selection: FabricActiveSelection) {
        selection.getObjects().forEach((obj) => {
            if (!isShapeGroup(obj)) return;

            const shapeObj = obj as FabricGroup;
            this.updateConnectionByShapeId(shapeObj.name || '');
            commentBadgeManager.updatePosition(shapeObj);
        });
    }

    /** Сохраняет абсолютные координаты всех фигур из мультивыделения (запускает автосохранение). */
    private persistSelection(selection: FabricActiveSelection) {
        // Весь сдвиг мультивыделения — одна запись истории.
        historyManager.run('move-selection', () => {
            selection.getObjects().forEach((obj) => {
                if (!isShapeGroup(obj)) return;

                const shapeObj = obj as FabricGroup;
                const shape = shapeStoreManager.getById(shapeObj.name || '');
                if (!shape) return;

                // В ActiveSelection left/top фигуры относительны выделения, поэтому берём абсолютный центр.
                const center = shapeObj.getXY();
                shapeStoreManager.update({ ...shape, left: center.x, top: center.y });

                this.updateConnectionByShapeId(shapeObj.name || '');
                commentBadgeManager.updatePosition(shapeObj);
            });
        });

        this.syncLayers();
    }

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    public onContextMenu = (options: any) => {
        if (!this.canvas) return;
        if (!isShapeGroup(options.target)) return;

        const event = options.e as MouseEvent;
        this.openContextMenu(options.target as FabricGroup, event.clientX, event.clientY);
    };

    /**
     * Двойной клик/тап по фигуре: изображение открывается на весь экран (без прав
     * на редактирование тоже), у остальных фигур запускается редактор текста.
     */
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    public onDoubleClick = (options: any) => {
        const target = options.target as FabricGroup;
        if (!isShapeGroup(target)) return;

        if (this.openImageViewer(target)) return;

        if (!this.deps.hasPermission(this.diagramInfo?.permission)) return;
        textEditorManager.startEditing(target);
    };

    /** Открывает Image-шейп на весь экран — то же, что «На весь экран» в меню фигуры. */
    private openImageViewer(group: FabricGroup): boolean {
        const shape = shapeStoreManager.getById(group.name || '');
        if (!this.diagramInfo || group.shapeType !== 'image' || !shape || !('img' in shape)) return false;

        imageViewerUrl.set(getImageUrl(this.diagramInfo.id, shape.img, 'full'));
        return true;
    }

    private startLongPress(target: FabricGroup, point: ClientPoint) {
        this.cancelLongPress();
        this.longPressStartPoint = point;
        this.longPressTimer = setTimeout(() => {
            this.longPressTimer = null;
            this.longPressStartPoint = null;
            // Удержание до меню — не тап, даблтап из него не складывается
            this.doubleTap.reset();
            this.openContextMenu(target, point.x, point.y);
        }, LONG_PRESS_MS);
    }

    private cancelLongPress() {
        if (this.longPressTimer) {
            clearTimeout(this.longPressTimer);
        }
        this.longPressTimer = null;
        this.longPressStartPoint = null;
    }

    private openContextMenu(target: FabricGroup, x: number, y: number) {
        if (!this.canvas) return;

        this.updateDebug(target);
        this.canvas.setActiveObject(target);
        contextMenu.set({
            visible: true,
            x,
            y,
            target,
        });

        this.canvas.requestRenderAll();
    }

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    public onSelectionCreated = (options: any) => {
        this.onSelectionChanged(options);
    };

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    public onSelectionUpdated = (options: any) => {
        this.onSelectionChanged(options);
    };

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    private onSelectionChanged(options: any) {
        const filtered = this.excludeConnectionsFromSelection();
        this.applyActiveSelectionTheme();

        selectedObject.set(null);
        const target = filtered ? this.canvas?.getActiveObject() : options.selected?.[0];
        if (!isShapeGroup(target)) return;
        this.updateDebug(target);
    }

    /**
     * Убирает стрелки из мультивыделения: они не перемещаются, а перерисовываются
     * при движении связанных фигур. Возвращает true, если выделение изменилось.
     */
    private excludeConnectionsFromSelection(): boolean {
        if (!this.canvas) return false;

        const active = this.canvas.getActiveObject();
        if (active?.type !== 'activeselection') return false;

        const selection = active as FabricActiveSelection;
        const connections = selection.getObjects().filter((obj) => obj.isConnection);
        if (connections.length === 0) return false;

        connections.forEach((conn) => selection.remove(conn));

        if (selection.size() === 0) {
            this.canvas.discardActiveObject();
        } else if (selection.size() === 1) {
            this.canvas.setActiveObject(selection.getObjects()[0]);
        }

        this.canvas.requestRenderAll();
        return true;
    }

    /** Применяет тему к рамке мультивыделения: она не входит в canvas.getObjects(). */
    private applyActiveSelectionTheme() {
        const active = this.canvas?.getActiveObject();
        if (active?.type !== 'activeselection') return;

        fabricManager.applySelectionControlsTheme(active, this.isDark);
    }

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    public onSelectionCleared = (_options: any) => {
        selectedObject.set(null);
    };

    public upsertShape(upsertedShape: ShapeElement): FabricGroup | null {
        const existShape = shapeStoreManager.getById(upsertedShape.id);
        if (existShape) {
            const fabricObj = existShape.fabricGroup as FabricGroup;

            const geometryChanged =
                existShape.width !== upsertedShape.width || existShape.height !== upsertedShape.height;

            fabricObj.set({
                order: upsertedShape.order,
                left: upsertedShape.left,
                top: upsertedShape.top,
                width: upsertedShape.width,
                height: upsertedShape.height,
                scaleX: upsertedShape.scaleX,
                scaleY: upsertedShape.scaleY,
                fill: upsertedShape.fill,
                stroke: upsertedShape.stroke,
                strokeWidth: DEFAULT_STROKE_WIDTH,
            });

            // При изменившихся размерах (undo ресайза/правки текста) подгоняем
            // внутреннюю геометрию группы под новые width/height.
            if (geometryChanged) {
                this.resizeInnerShape(fabricObj, fabricObj.item(0), upsertedShape.width, upsertedShape.height);
                fabricObj.setCoords();
            }

            const textObj = fabricObj.getObjects()[1] as FabricIText;
            textObj.set({
                text: upsertedShape.text,
                scaleX: DEFAULT_SCALE / (fabricObj.scaleX || DEFAULT_SCALE),
                scaleY: DEFAULT_SCALE / (fabricObj.scaleY || DEFAULT_SCALE),
            });
            applyTextHorizontalAlign(
                textObj,
                upsertedShape.width,
                upsertedShape.textAlign ?? 'center',
                upsertedShape.type,
            );

            this.updateConnectionByShapeId(existShape.id);
            commentBadgeManager.updatePosition(fabricObj);

            // WS-обновления и undo/redo не порождают fabric-событий — подгоняем
            // страницу под содержимое явно
            this.schedulePageAutoResize();

            shapeStoreManager.update({
                ...existShape,
                order: upsertedShape.order,
                left: upsertedShape.left,
                top: upsertedShape.top,
                width: upsertedShape.width,
                height: upsertedShape.height,
                scaleX: upsertedShape.scaleX,
                scaleY: upsertedShape.scaleY,
                fill: upsertedShape.fill,
                stroke: upsertedShape.stroke,
                text: upsertedShape.text,
                textAlign: upsertedShape.textAlign ?? 'center',
            });

            // Remote-правки и undo/redo не порождают fabric-событий: DebugPanel
            // выбранного шейпа иначе показывал бы устаревшую позицию.
            if (this.canvas?.getActiveObject() === fabricObj) this.updateDebug(fabricObj);

            return fabricObj;
        }

        return this.addShape(upsertedShape);
    }

    /**
     * Загружает изображение и вставляет Image-шейп в точку (по умолчанию — центр видимой
     * области) с длинной стороной IMAGE_INSERT_SIZE px и пропорциями оригинала.
     * При ошибке загрузки шейп не создаётся.
     */
    public async uploadImage(file: File, point?: ClientPoint): Promise<void> {
        if (!this.canvas || !this.diagramInfo) return;
        if (!this.deps.hasPermission(this.diagramInfo.permission)) return;

        const maxImages = this.diagramInfo.maxImages;
        if (maxImages && shapeStoreManager.countByType('image') >= maxImages) {
            logger.mustWarn('Image limit reached:', maxImages);
            showAlert({ message: 'Достигнут лимит изображений в диаграмме', type: 'danger' });
            return;
        }

        let uploaded: ImageUploadResponse;
        imageUploading.update((count) => count + 1);
        try {
            uploaded = await this.deps.imageUpload(this.diagramInfo.id, { file });
        } catch (error) {
            logger.mustError('Image upload failed:', error);
            showAlert({ message: 'Не удалось загрузить изображение', type: 'danger' });
            return;
        } finally {
            imageUploading.update((count) => Math.max(0, count - 1));
        }

        const center = point ?? this.getViewportCenter();
        const isLandscape = uploaded.width >= uploaded.height;
        const ratio = uploaded.width / uploaded.height;
        const element: IImageElement = {
            id: this.deps.createId(),
            type: 'image',
            left: center.x,
            top: center.y,
            width: isLandscape ? IMAGE_INSERT_SIZE : Math.round(IMAGE_INSERT_SIZE * ratio),
            height: isLandscape ? Math.round(IMAGE_INSERT_SIZE / ratio) : IMAGE_INSERT_SIZE,
            fill: 'transparent',
            stroke: 'transparent',
            strokeWidth: DEFAULT_STROKE_WIDTH,
            scaleX: DEFAULT_SCALE,
            scaleY: DEFAULT_SCALE,
            text: IMAGE_TEXT,
            order: '',
            img: uploaded.id,
            pv: uploaded.pv,
        };

        historyManager.run('create-image', () => {
            this.addShape(element);
            this.canvas?.requestRenderAll();
        });
    }

    private getViewportCenter(): ClientPoint {
        const canvas = this.canvas as FabricCanvas;
        const vpt = canvas.viewportTransform ?? [1, 0, 0, 1, 0, 0];
        const zoom = canvas.getZoom();

        return {
            x: (canvas.getWidth() / 2 - vpt[4]) / zoom,
            y: (canvas.getHeight() / 2 - vpt[5]) / zoom,
        };
    }
    public setTextAlign(shapeId: string, textAlign: TextAlign) {
        const shape = shapeStoreManager.getById(shapeId);
        if (!shape || (shape.type !== 'box' && shape.type !== 'text')) return;

        const fabricObj = shape.fabricGroup;
        if (!fabricObj) return;

        applyTextHorizontalAlign(fabricObj.getObjects()[1] as FabricIText, shape.width, textAlign, shape.type);
        fabricObj.set('dirty', true);
        this.canvas?.requestRenderAll();

        historyManager.run('text-align', () => {
            shapeStoreManager.update({ ...shape, textAlign });
        });
    }

    public removeShape(shape: FabricGroup): boolean {
        if (!this.canvas) return false;

        commentBadgeManager.remove(shape);
        shapeStoreManager.remove(shape);
        this.removeConnectionByShapeId(shape.name || '');
        this.canvas.remove(shape);
        this.canvas.requestRenderAll();

        return true;
    }

    public upsertConnection(conn: ConnectionElement) {
        const existConn = connectionStoreManager.getByShapeIds(conn.fromShapeId, conn.toShapeId);
        if (existConn) {
            // Connection уже есть, обновлять нечего
            return;
        }

        const fromShape = shapeStoreManager.getById(conn.fromShapeId);
        const toShape = shapeStoreManager.getById(conn.toShapeId);
        if (fromShape?.fabricGroup && toShape?.fabricGroup) {
            this.addConnection(fromShape.fabricGroup, toShape.fabricGroup);
        }
    }

    public removeConnection(conn: ConnectionElement) {
        if (!this.canvas) return;

        const targetConn = connectionStoreManager.getByShapeIds(conn.fromShapeId, conn.toShapeId);
        if (targetConn) {
            this.canvas.remove(targetConn.connectionObject);
            connectionStoreManager.removeByShapeIds(conn.fromShapeId, conn.toShapeId);
            this.canvas.requestRenderAll();
        }
    }

    public removeConnectionByObject(connectionObject: FabricGroup): boolean {
        if (!this.canvas) return false;

        const targetConn = connectionStoreManager.getByConnectionObject(connectionObject);
        if (!targetConn) return false;

        historyManager.run('delete-connection', () => {
            this.canvas?.remove(connectionObject);
            connectionStoreManager.removeByConnectionObject(connectionObject);
        });
        this.canvas.discardActiveObject();
        this.canvas.requestRenderAll();

        return true;
    }

    /** Сбрасывает выделение: используется перед применением undo/redo. */
    public discardActiveObject() {
        if (!this.canvas) return;

        this.canvas.discardActiveObject();
        this.canvas.requestRenderAll();
    }

    /**
     * Поднимает курсоры других участников на передний план,
     * чтобы они не скрывались под шейпами и соединениями.
     * Стрелка — метод передаётся напрямую в canvas.on('object:added') в Canvas.svelte
     * и fabric вызывает его без привязки к менеджеру.
     */
    public bringCursorsToFront = () => {
        if (!this.canvas) return;

        Object.values(this.remoteCursors).forEach((cursor) => {
            this.canvas?.bringObjectToFront(cursor.fabricObj);
        });
    };

    public upsertCursors(cursors: CursorData[]) {
        if (!this.canvas) return;

        cursors.forEach((cursor) => {
            if (!this.canvas) return;

            const existCursor = this.remoteCursors[cursor.user.id];
            if (existCursor) {
                const fabricObj = existCursor.fabricObj;
                if (fabricObj.left !== cursor.x || fabricObj.top !== cursor.y) {
                    fabricObj.set({
                        left: cursor.x,
                        top: cursor.y,
                    });
                }
            } else {
                const fabricObj = fabricManager.createRemoteCursor(cursor);

                this.remoteCursors[cursor.user.id] = {
                    user: cursor.user,
                    x: cursor.x,
                    y: cursor.y,
                    fabricObj: fabricObj,
                };

                this.canvas.add(fabricObj);
            }
        });

        // Список — полный набор видимых курсоров: чьего курсора в нём нет
        // (участник ушёл с диаграммы), тот убирается с canvas.
        const visibleIds = new Set(cursors.map((cursor) => cursor.user.id));
        for (const [id, cursor] of Object.entries(this.remoteCursors)) {
            if (visibleIds.has(id)) continue;

            this.canvas.remove(cursor.fabricObj);
            delete this.remoteCursors[id];
        }

        this.bringCursorsToFront();
        this.canvas.requestRenderAll();
    }

    public expandPage(direction: 'left' | 'right' | 'top' | 'bottom') {
        if (!this.canvas) return;
        if (!this.currentPage) return;

        const next: PageSize = { ...this.currentPage };

        switch (direction) {
            case 'left':
                next.offsetX -= PAGE_EXPAND_STEP;
                next.width += PAGE_EXPAND_STEP;
                break;
            case 'right':
                next.width += PAGE_EXPAND_STEP;
                break;
            case 'top':
                next.offsetY -= PAGE_EXPAND_STEP;
                next.height += PAGE_EXPAND_STEP;
                break;
            case 'bottom':
                next.height += PAGE_EXPAND_STEP;
                break;
        }

        this.redrawPage(next);

        // Мягкая подстройка вьюпорта: зум не трогаем, камеру сдвигаем, только
        // если новый край страницы оказался за пределами экрана.
        const centerX = next.offsetX + next.width / 2;
        const centerY = next.offsetY + next.height / 2;
        switch (direction) {
            case 'left':
                viewportManager.ensurePointVisible(next.offsetX, centerY);
                break;
            case 'right':
                viewportManager.ensurePointVisible(next.offsetX + next.width, centerY);
                break;
            case 'top':
                viewportManager.ensurePointVisible(centerX, next.offsetY);
                break;
            case 'bottom':
                viewportManager.ensurePointVisible(centerX, next.offsetY + next.height);
                break;
        }
    }

    /**
     * Авторазмер страницы: страница следует за содержимым. Рост — только
     * расширение: границы страницы объединяются с границами контента (с отступом
     * PAGE_PADDING и привязкой к сетке) и при живом редактировании не сжимаются —
     * сжатие происходит лениво при перезагрузке (restoreState пересчитывает
     * границы с нуля). Вьюпорт при подгонке не трогается, чтобы не дёргать
     * пользователя за камеру.
     */
    private onPageContentAdded = (options: { target?: FabricObject }) => {
        // Служебные объекты (сетка, рамка страницы и т.п.) подгонку не запускают —
        // иначе redrawPage, добавляющий сетку, вызвал бы бесконечный цикл.
        if (options.target && this.isPageContent(options.target)) {
            this.schedulePageAutoResize();
        }
    };

    private schedulePageAutoResize() {
        if (!this.canvas || !this.pageBorder) return;

        if (this.pageResizeTimer) {
            clearTimeout(this.pageResizeTimer);
        }

        this.pageResizeTimer = setTimeout(() => {
            this.pageResizeTimer = null;
            this.applyPageAutoResize();
        }, PAGE_AUTO_RESIZE_DEBOUNCE_MS);
    }

    private cancelPageAutoResize() {
        if (this.pageResizeTimer) {
            clearTimeout(this.pageResizeTimer);
        }
        this.pageResizeTimer = null;
    }

    /**
     * Пользовательский контент, по которому вычисляются границы страницы: фигуры
     * (группа с именем) и связи. Служебные объекты (рамка страницы, сетка, курсоры,
     * бейджи комментариев) в границы не попадают.
     */
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    private isPageContent(obj: any): boolean {
        return isShapeGroup(obj) || obj.isConnection === true;
    }

    private applyPageAutoResize() {
        if (!this.canvas || !this.pageBorder || !this.currentPage) return;

        const content = this.canvas.getObjects().filter((obj) => this.isPageContent(obj));
        if (content.length === 0) return;

        const bbox = getBoundingBox(content);
        const cur = this.currentPage;

        // Границы контента с отступом, выровненные по сетке «наружу»
        const contentLeft = Math.floor((bbox.left - PAGE_PADDING) / PAGE_GRID_STEP) * PAGE_GRID_STEP;
        const contentTop = Math.floor((bbox.top - PAGE_PADDING) / PAGE_GRID_STEP) * PAGE_GRID_STEP;
        const contentRight = Math.ceil((bbox.left + bbox.width + PAGE_PADDING) / PAGE_GRID_STEP) * PAGE_GRID_STEP;
        const contentBottom = Math.ceil((bbox.top + bbox.height + PAGE_PADDING) / PAGE_GRID_STEP) * PAGE_GRID_STEP;

        // Рост-только: объединяем текущие границы страницы с границами контента
        const left = Math.min(cur.offsetX, contentLeft);
        const top = Math.min(cur.offsetY, contentTop);
        const right = Math.max(cur.offsetX + cur.width, contentRight);
        const bottom = Math.max(cur.offsetY + cur.height, contentBottom);

        const next: PageSize = {
            width: right - left,
            height: bottom - top,
            offsetX: left,
            offsetY: top,
        };

        if (
            next.width === cur.width &&
            next.height === cur.height &&
            next.offsetX === cur.offsetX &&
            next.offsetY === cur.offsetY
        ) {
            return;
        }

        this.redrawPage(next);
    }

    public moveObject(name: string, direction: 'up' | 'down' | 'front' | 'back') {
        if (!this.canvas) return;

        // Смена z-порядка — одна запись истории (дифф по store увидит изменение order).
        historyManager.run(
            'z-order',
            // eslint-disable-next-line complexity
            () => {
                const userObjects = this.canvas?.getObjects().filter((o) => isShapeGroup(o)) ?? [];

                const currentIndex = userObjects.findIndex((o) => o.name === name);
                if (currentIndex === -1) return;

                const shape = shapeStoreManager.getById(name);
                if (!shape) return;

                const fabricObj = shape.fabricGroup as FabricGroup;

                switch (direction) {
                    // Переместить вперёд
                    case 'up': {
                        if (currentIndex < userObjects.length - 1) {
                            const beforeIndex = currentIndex + 1;
                            const afterIndex = currentIndex + 2 < userObjects.length ? currentIndex + 2 : -1;

                            const beforeObj = userObjects[beforeIndex] as FabricGroup;
                            const afterObj = afterIndex >= 0 ? (userObjects[afterIndex] as FabricGroup) : null;

                            const before = beforeObj.order || null;
                            const after = afterObj?.order || null;

                            const newOrder = calculateOrderKey(before, after);

                            shapeStoreManager.update({
                                ...shape,
                                order: newOrder,
                            });
                            fabricObj.order = newOrder;
                            selectedObject.update((el) => {
                                if (!el) return el;
                                el.order = newOrder;
                                return el;
                            });

                            this.canvas?.bringObjectForward(fabricObj);
                            this.syncLayers();
                        }
                        break;
                    }

                    // Переместить назад
                    case 'down': {
                        if (currentIndex > 0) {
                            const afterIndex = currentIndex - 1;
                            const beforeIndex = currentIndex - 2 >= 0 ? currentIndex - 2 : -1;

                            const afterObj = userObjects[afterIndex] as FabricGroup;
                            const beforeObj = beforeIndex >= 0 ? (userObjects[beforeIndex] as FabricGroup) : null;

                            const before = beforeObj?.order || null;
                            const after = afterObj.order || null;

                            const newOrder = calculateOrderKey(before, after);

                            shapeStoreManager.update({
                                ...shape,
                                order: newOrder,
                            });
                            fabricObj.order = newOrder;
                            selectedObject.update((el) => {
                                if (!el) return el;
                                el.order = newOrder;
                                return el;
                            });

                            this.canvas?.sendObjectBackwards(fabricObj);
                            this.syncLayers();
                        }
                        break;
                    }

                    // На передний план
                    case 'front': {
                        const afterObj = userObjects[userObjects.length - 1] as FabricGroup;
                        const before = afterObj.order || null;

                        const newOrder = calculateOrderKey(before, null);

                        shapeStoreManager.update({
                            ...shape,
                            order: newOrder,
                        });
                        fabricObj.order = newOrder;
                        selectedObject.update((el) => {
                            if (!el) return el;
                            el.order = newOrder;
                            return el;
                        });

                        this.canvas?.bringObjectToFront(fabricObj);
                        this.syncLayers();
                        break;
                    }

                    // На задний план
                    case 'back': {
                        const beforeObj = userObjects[0] as FabricGroup;
                        const after = beforeObj.order || null;

                        const newOrder = calculateOrderKey(null, after);

                        shapeStoreManager.update({
                            ...shape,
                            order: newOrder,
                        });
                        fabricObj.order = newOrder;
                        selectedObject.update((el) => {
                            if (!el) return el;
                            el.order = newOrder;
                            return el;
                        });

                        this.canvas?.sendObjectToBack(fabricObj);
                        this.syncLayers();
                        break;
                    }
                }
            },
        );
    }

    private restoreState() {
        if (!this.canvas) return;
        if (!this.diagramInfo) return;

        logger.log('CanvasManager restoreState');

        this.deps.clearState();
        historyManager.reset();
        this.canvas.clear();

        let shapesData: ShapeElement[] = [];
        let connectionsData: ConnectionElement[] = [];
        const coordinatesData: { x: number; y: number; zoom: number } = { x: 0, y: 0, zoom: 1 };

        // Маппинг shapes из API
        if (this.diagramInfo.shapes) {
            shapesData = this.diagramInfo.shapes.map((shape) => this.deps.mapShapeFromApi(shape));
        }

        // Маппинг connections
        if (this.diagramInfo.connections) {
            connectionsData = this.diagramInfo.connections.map((conn) => this.deps.mapConnectionFromApi(conn));
        }

        const shapeCommentStats: Record<string, DiagramShapeCommentStats> = this.diagramInfo.shapeCommentStats.reduce(
            (items, v) => {
                items[v.shapeId] = v;
                return items;
            },
            {} as Record<string, DiagramShapeCommentStats>,
        );

        // Подготавливаем canvas: размеры, сетка, рамка
        const objects = shapesData.map((shape) => fabricManager.createShape(shape));
        this.prepareCanvas(objects);

        // Сортируем пользовательские объекты по order
        const orderedShapesData = sortByOrderKey(shapesData);

        // Загружаем shapes
        orderedShapesData.forEach((shape: ShapeElement) => {
            const commentStats = shapeCommentStats[shape.id];
            logger.log(shape.id, commentStats);
            this.addShape(shape, commentStats);
        });

        // Загружаем connections
        connectionsData.forEach((conn: ConnectionElement) => {
            const fromShape = shapeStoreManager.getById(conn.fromShapeId);
            const toShape = shapeStoreManager.getById(conn.toShapeId);
            if (fromShape?.fabricGroup && toShape?.fabricGroup) {
                this.addConnection(fromShape.fabricGroup, toShape.fabricGroup);
            }
        });

        // Загружаем coordinates
        coordinates.set(coordinatesData);

        this.deps.setCoordinates(coordinatesData.x, coordinatesData.y, coordinatesData.zoom);

        this.canvas.requestRenderAll();
        viewportManager.centerView();

        // Устанавливаем начальное состояние для AutoSave
        autoSaveService.setInitialState(shapesData || [], connectionsData || []);
    }

    // eslint-disable-next-line max-lines-per-function
    private appendNewShape(left: number, top: number) {
        if (!this.canvas) return;

        // Создаем элемент в зависимости от режима
        let newElement: ShapeElement;

        switch (this.currentDrawingMode) {
            case 'square': {
                newElement = {
                    id: this.deps.createId(),
                    type: 'square',
                    left: left,
                    top: top,
                    width: DEFAULT_SIZE,
                    height: DEFAULT_SIZE,
                    fill: DEFAULT_FILL,
                    stroke: DEFAULT_STROKE_SQUARE,
                    strokeWidth: DEFAULT_STROKE_WIDTH,
                    scaleX: DEFAULT_SCALE,
                    scaleY: DEFAULT_SCALE,
                    text: 'Квадрат',
                    order: '',
                };
                break;
            }

            case 'ellipse': {
                newElement = {
                    id: this.deps.createId(),
                    type: 'ellipse',
                    left: left,
                    top: top,
                    width: DEFAULT_SIZE,
                    height: DEFAULT_SIZE,
                    rx: DEFAULT_RADIUS,
                    ry: DEFAULT_RADIUS,
                    fill: DEFAULT_FILL,
                    stroke: DEFAULT_STROKE_ELLIPSE,
                    strokeWidth: DEFAULT_STROKE_WIDTH,
                    scaleX: DEFAULT_SCALE,
                    scaleY: DEFAULT_SCALE,
                    text: 'Круг',
                    order: '',
                };
                break;
            }

            case 'diamond': {
                newElement = {
                    id: this.deps.createId(),
                    type: 'diamond',
                    left: left,
                    top: top,
                    width: DEFAULT_SIZE,
                    height: DEFAULT_SIZE,
                    fill: DEFAULT_FILL,
                    stroke: DEFAULT_STROKE_DIAMOND,
                    strokeWidth: DEFAULT_STROKE_WIDTH,
                    scaleX: DEFAULT_SCALE,
                    scaleY: DEFAULT_SCALE,
                    text: 'Ромб',
                    order: '',
                };
                break;
            }

            case 'box': {
                newElement = {
                    id: this.deps.createId(),
                    type: 'box',
                    left: left,
                    top: top,
                    width: DEFAULT_SIZE,
                    height: DEFAULT_SIZE,
                    fill: 'transparent',
                    stroke: DEFAULT_STROKE_BOX,
                    strokeWidth: DEFAULT_STROKE_WIDTH,
                    scaleX: DEFAULT_SCALE,
                    scaleY: DEFAULT_SCALE,
                    text: 'Контейнер',
                    textAlign: 'center',
                    order: '',
                };
                break;
            }

            case 'text': {
                newElement = {
                    id: this.deps.createId(),
                    type: 'text',
                    left: left,
                    top: top,
                    width: DEFAULT_SIZE,
                    height: DEFAULT_SIZE,
                    fill: 'transparent',
                    stroke: 'transparent',
                    strokeWidth: DEFAULT_STROKE_WIDTH,
                    scaleX: DEFAULT_SCALE,
                    scaleY: DEFAULT_SCALE,
                    text: 'Текст',
                    textAlign: 'center',
                    order: '',
                };
                break;
            }

            default:
                return;
        }

        // Размещаем элемент на сетке
        const snapped = this.snapPositionToGrid(newElement.left, newElement.top, newElement.width, newElement.height);
        newElement.left = snapped.left;
        newElement.top = snapped.top;

        historyManager.run('create-shape', () => {
            this.addShape(newElement);
        });
        this.canvas.requestRenderAll();
    }

    private addShape(element: ShapeElement, commentStats?: DiagramShapeCommentStats): FabricGroup | null {
        if (!this.canvas) return null;
        if (!this.diagramInfo) return null;

        if (element.order === '') {
            const before = shapeStoreManager.getMaxOrderKey();
            element.order = calculateOrderKey(before, null);
        }

        const shape = fabricManager.createShape(element);
        const canEdit = this.deps.hasPermission(this.diagramInfo.permission);

        // Поворот
        delete shape.controls.mtr;

        // Отражение не поддерживается: отрицательный масштаб ломает привязку к сетке
        shape.lockScalingFlip = true;

        // Кэш группы должен пересчитываться под новый размер прямо во время
        // ресайза, иначе внутренние объекты обрезаются по старой рамке до отпускания мыши.
        shape.noScaleCache = false;

        // Углы — только у изображений: угловой ресайз сохраняет пропорции кадра
        if (element.type !== 'image' || !canEdit) {
            delete shape.controls.tl; // top-left scaling
            delete shape.controls.tr; // top-right scaling
            delete shape.controls.bl; // bottom-left scaling
            delete shape.controls.br; // bottom-right scaling
        }

        if (!canEdit) {
            // Центры сторон
            delete shape.controls.ml; // top-left scalingXOrSkewingY
            delete shape.controls.mr; // top-right scalingXOrSkewingY
            delete shape.controls.mb; // bottom-left scalingXOrSkewingY
            delete shape.controls.mt; // bottom-right scalingXOrSkewingY

            shape.lockMovementX = true;
            shape.lockMovementY = true;
        }

        element.fabricGroup = shape;
        shapeStoreManager.add(element);

        if (commentStats && commentStats.commentCount > 0) {
            commentBadgeManager.set(shape, commentStats.commentCount, commentStats.unreadCount > 0);
        }

        this.canvas.add(shape);

        return shape;
    }

    private appendNewConnection(target: FabricGroup) {
        if (!this.canvas) return;

        // Первый клик - запоминаем элемент
        if (!this.fromElement) {
            this.fromElement = target;
            return;
        }

        // Второй клик - создаем связь
        if (this.fromElement !== target) {
            historyManager.run('create-connection', () => {
                this.addConnection(this.fromElement as FabricGroup, target);
            });
            this.canvas.requestRenderAll();
        }

        // Сбрасываем fromElement
        this.fromElement = null;
    }

    private addConnection(from: FabricGroup, target: FabricGroup) {
        if (!this.canvas) return;

        const connection = fabricManager.createConnection(from, target);
        connectionStoreManager.add(from, target, connection);
        controlsManager.setConnectionBaseControl(connection);
        if (this.deps.hasPermission(this.diagramInfo?.permission)) {
            controlsManager.addConnectionDeleteControl(connection);
        }
        this.canvas.add(connection);
        this.syncLayers();
    }

    private updateConnectionByShapeId(shapeId: string) {
        if (!this.canvas) return;

        connectionStoreManager.getByShapeId(shapeId).forEach((conn) => {
            this.canvas?.remove(conn.connectionObject);
            const newConn = fabricManager.createConnection(conn.fromElement, conn.toElement);
            controlsManager.setConnectionBaseControl(newConn);
            if (this.deps.hasPermission(this.diagramInfo?.permission)) {
                controlsManager.addConnectionDeleteControl(newConn);
            }
            conn.connectionObject = newConn;
            this.canvas?.add(newConn);
        });

        this.canvas.requestRenderAll();
    }

    private removeConnectionByShapeId(shapeId: string) {
        if (!this.canvas) return;

        connectionStoreManager.getByShapeId(shapeId).forEach((conn) => {
            this.canvas?.remove(conn.connectionObject);
        });

        connectionStoreManager.removeByShapeId(shapeId);

        this.canvas.requestRenderAll();
    }

    private updateCanvasCursor() {
        if (!this.canvas) return;

        if (this.isPanActive()) {
            this.canvas.defaultCursor = 'grab';
            this.canvas.hoverCursor = 'grab';
            return;
        }

        switch (this.currentDrawingMode) {
            case 'select': {
                this.canvas.defaultCursor = 'default';
                if (this.deps.hasPermission(this.diagramInfo?.permission)) {
                    this.canvas.hoverCursor = 'move';
                } else {
                    this.canvas.hoverCursor = 'default';
                }
                break;
            }

            case 'square':
            case 'ellipse':
            case 'diamond':
            case 'box':
            case 'text': {
                this.canvas.defaultCursor = 'crosshair';
                this.canvas.hoverCursor = 'crosshair';
                break;
            }

            case 'arrow': {
                this.canvas.defaultCursor = 'default';
                this.canvas.hoverCursor = 'pointer';
                break;
            }
        }
    }

    private sendCursorPosition(event: MouseEvent) {
        if (!this.canvas) return;
        if (!this.diagramInfo) return;

        const now = Date.now();
        if (now - this.lastCursorSendTime < this.cursorThrottleMs) return;
        this.lastCursorSendTime = now;

        const position = this.canvas.getScenePoint(event);

        webSocketManager.sendCursorMove(this.diagramInfo.id, {
            userId: '', // Будет заполнено на сервере
            username: '', // Будет заполнено на сервере
            x: position.x,
            y: position.y,
        });
    }

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    private updateDebug(target: any) {
        if (!isShapeGroup(target)) {
            selectedObject.set(null);
            return;
        }

        const shape = target.getObjects()[0];
        if (!shape) return;

        let rx: number | null = null;
        let ry: number | null = null;
        if (shape.type === 'ellipse') {
            rx = shape.rx;
            ry = shape.ry;
        }

        selectedObject.set({
            name: target.name,
            type: target.shapeType,
            order: target.order,
            object: target,
            group: {
                left: target.left,
                top: target.top,
                width: target.width,
                height: target.height,
                scaleX: target.scaleX,
                scaleY: target.scaleY,
            },
            shape: {
                left: shape.left,
                top: shape.top,
                width: shape.width,
                height: shape.height,
                scaleX: shape.scaleX,
                scaleY: shape.scaleY,
                rx: rx,
                ry: ry,
            },
        });
    }

    private prepareCanvas(objects: FabricObject[]) {
        const pageBounds = this.calculatePageBounds(objects);
        this.redrawPage(pageBounds);
    }

    /** Перерисовывает страницу и сетку под заданный размер (старые объекты удаляются). */
    private redrawPage(size: PageSize) {
        if (!this.canvas) return;

        if (this.pageBorder) {
            this.canvas.remove(this.pageBorder);
        }
        this.gridLines.forEach((line) => this.canvas?.remove(line));
        this.gridLines = [];

        this.drawPage(size);
        this.drawGrid(size);
    }

    /**
     * Привязка значения к сетке
     */
    private snapValue(value: number): number {
        return Math.round(value / PAGE_GRID_STEP) * PAGE_GRID_STEP;
    }

    /**
     * Привязка позиций краёв объекта к сетке.
     * Работает корректно при originX/Y = 'center'/'center'.
     * Возвращает новые left/top для центра объекта.
     */
    private snapPositionToGrid(
        left: number,
        top: number,
        width: number,
        height: number,
    ): { left: number; top: number } {
        // Вычисляем позиции краёв
        const leftEdge = left - width / 2;
        const topEdge = top - height / 2;

        // Привязываем края к сетке
        const snappedLeftEdge = this.snapValue(leftEdge);
        const snappedTopEdge = this.snapValue(topEdge);

        // Возвращаем координаты центра из привязанных краёв
        return {
            left: snappedLeftEdge + width / 2,
            top: snappedTopEdge + height / 2,
        };
    }

    private calculatePageBounds(objects: FabricObject[]): PageSize {
        if (objects.length === 0) {
            return {
                width: PAGE_INIT_WIDTH,
                height: PAGE_INIT_HEIGHT,
                offsetX: 0,
                offsetY: 0,
            };
        }

        const bbox = getBoundingBox(objects);

        // Добавляем отступы со всех сторон
        const tmpWidth = bbox.width + PAGE_PADDING * 2;
        const tmpHeight = bbox.height + PAGE_PADDING * 2;

        // Привязываемся к сетке
        const gridWidth = Math.ceil(tmpWidth / PAGE_GRID_STEP) * PAGE_GRID_STEP;
        const gridHeight = Math.ceil(tmpHeight / PAGE_GRID_STEP) * PAGE_GRID_STEP;

        const pageSize = {
            width: gridWidth,
            height: gridHeight,
            offsetX: this.snapValue(bbox.left - PAGE_PADDING),
            offsetY: this.snapValue(bbox.top - PAGE_PADDING),
        };

        return pageSize;
    }

    private drawPage(size: PageSize) {
        if (!this.canvas) return;

        this.currentPage = size;

        this.pageBorder = new FabricRect({
            left: size.width / 2 + size.offsetX,
            top: size.height / 2 + size.offsetY,
            width: size.width,
            height: size.height,
            fill: '#ffffff',
            stroke: '#cccccc',
            strokeWidth: 1,
            selectable: false,
            evented: false,
            hasControls: false,
            lockMovementX: true,
            lockMovementY: true,
            excludeFromExport: true, // Исключаем из экспорта
        });

        // Сохраняем светлые исходники и применяем текущую тему сразу при создании
        this.pageBorder.sourceFill = '#ffffff';
        this.pageBorder.sourceStroke = '#cccccc';
        fabricManager.applyThemeColor(this.pageBorder, this.isDark);

        this.canvas.add(this.pageBorder);
        this.canvas.requestRenderAll();
    }

    private drawGrid(size: PageSize) {
        if (!this.canvas) return;

        // Удаляем старые линии
        this.gridLines.forEach((line) => this.canvas?.remove(line));
        this.gridLines = [];

        const color = '#e0e0e0';

        // Вертикальные линии
        for (let i = 0; i <= size.width; i += PAGE_GRID_STEP) {
            const line = new FabricPolyline(
                [
                    { x: i + size.offsetX, y: 0 + size.offsetY },
                    { x: i + size.offsetX, y: size.height + size.offsetY },
                ],
                {
                    stroke: color,
                    selectable: false,
                    evented: false,
                    hoverCursor: 'default',
                    excludeFromExport: true,
                },
            );
            this.gridLines.push(line);
            this.applyGridLineTheme(line);
            this.canvas.add(line);
        }

        // Горизонтальные линии
        for (let i = 0; i <= size.height; i += PAGE_GRID_STEP) {
            const line = new FabricPolyline(
                [
                    { x: 0 + size.offsetX, y: i + size.offsetY },
                    { x: size.width + size.offsetX, y: i + size.offsetY },
                ],
                {
                    stroke: color,
                    selectable: false,
                    evented: false,
                    hoverCursor: 'default',
                    excludeFromExport: true,
                },
            );
            this.gridLines.push(line);
            this.applyGridLineTheme(line);
            this.canvas.add(line);
        }

        // Отправляем сетку на задний план
        this.gridLines.forEach((line) => this.canvas?.sendObjectToBack(line));

        // Отправляем фон на задний план
        if (this.pageBorder) {
            this.canvas.sendObjectToBack(this.pageBorder);
        }

        this.canvas.requestRenderAll();
    }

    /** Сохраняет светлый цвет линии сетки и применяет текущую тему. */
    private applyGridLineTheme(line: FabricPolyline) {
        line.sourceStroke = '#e0e0e0';
        fabricManager.applyThemeColor(line, this.isDark);
    }

    private snapToGridObj(obj: FabricGroup, action: 'moving' | 'scaling', keepRatio = false, corner?: string) {
        switch (action) {
            case 'moving':
                {
                    const realW = obj.width * obj.scaleX;
                    const realH = obj.height * obj.scaleY;

                    const snapped = this.snapPositionToGrid(obj.left, obj.top, realW, realH);
                    obj.left = snapped.left;
                    obj.top = snapped.top;
                }
                break;
            case 'scaling':
                this.snapScalingObj(obj, keepRatio, corner);
                break;
        }
    }

    private snapScalingObj(obj: FabricGroup, keepRatio: boolean, activeCorner?: string) {
        const corner = activeCorner ?? obj.__corner ?? '';
        const isHorizontalSide = HORIZONTAL_SIDE_CONTROLS.includes(corner);
        const isVerticalSide = VERTICAL_SIDE_CONTROLS.includes(corner);

        const realW = obj.width * obj.scaleX;
        const realH = obj.height * obj.scaleY;

        const { width: snappedW, height: snappedH } = this.snapScalingSize(
            obj,
            corner,
            keepRatio && obj.shapeType === 'image',
        );

        // Вычисляем все четыре края ПЕРЕД изменением размеров
        const leftEdge = obj.left - realW / 2;
        const rightEdge = obj.left + realW / 2;
        const topEdge = obj.top - realH / 2;
        const bottomEdge = obj.top + realH / 2;

        let newLeft: number;
        let newTop: number;

        // ─── Горизонталь ───
        // Если тяним левый край → фиксируем правый край
        if (isVerticalSide) {
            // Вертикальная ручка не двигает объект по горизонтали
            newLeft = obj.left;
        } else if (LEFT_EDGE_CONTROLS.includes(corner)) {
            const snappedRightEdge = this.snapValue(rightEdge);
            newLeft = snappedRightEdge - snappedW / 2;
        } else {
            // Тянем правый край → фиксируем левый край
            const snappedLeftEdge = this.snapValue(leftEdge);
            newLeft = snappedLeftEdge + snappedW / 2;
        }

        // ─── Вертикаль ───
        // Если тяним верхний край → фиксируем нижний край
        if (isHorizontalSide) {
            // Горизонтальная ручка не двигает объект по вертикали
            newTop = obj.top;
        } else if (TOP_EDGE_CONTROLS.includes(corner)) {
            const snappedBottomEdge = this.snapValue(bottomEdge);
            newTop = snappedBottomEdge - snappedH / 2;
        } else {
            // Тянем нижний край → фиксируем верхний край
            const snappedTopEdge = this.snapValue(topEdge);
            newTop = snappedTopEdge + snappedH / 2;
        }

        this.applyScaling(obj, { width: snappedW, height: snappedH }, { left: newLeft, top: newTop });
    }

    /** Размер после ресайза: угол картинки сохраняет отношение сторон рамки. */
    private snapScalingSize(obj: FabricGroup, corner: string, keepRatio: boolean) {
        const realW = obj.width * obj.scaleX;
        const realH = obj.height * obj.scaleY;
        let width = this.snapValue(realW);
        let height = this.snapValue(realH);

        // Длинную сторону привязываем к сетке, вторую выводим из отношения —
        // иначе пропорции уедут от округления. Отношение берём из store: там
        // размеры начала жеста, пока объект не сохранён после ресайза.
        if (keepRatio && CORNER_CONTROLS.includes(corner) && realW > 0 && realH > 0) {
            const shape = shapeStoreManager.getById(obj.name || '');
            const ratio = shape && shape.width > 0 && shape.height > 0 ? shape.width / shape.height : realW / realH;
            if (realW >= realH) {
                height = Math.max(1, Math.round(width / ratio));
            } else {
                width = Math.max(1, Math.round(height * ratio));
            }
        }

        // Боковая ручка меняет только одну ось — вторую не трогаем,
        // иначе её размер прыгает к сетке при каждом ресайзе.
        if (HORIZONTAL_SIDE_CONTROLS.includes(corner)) height = realH;
        if (VERTICAL_SIDE_CONTROLS.includes(corner)) width = realW;

        return { width, height };
    }

    private applyScaling(
        obj: FabricGroup,
        size: { width: number; height: number },
        position: { left: number; top: number },
    ) {
        const { width, height } = size;
        const { left, top } = position;

        // Применяем
        obj.set({
            width,
            height,
            scaleX: DEFAULT_SCALE,
            scaleY: DEFAULT_SCALE,
            left,
            top,
        });

        // Обновляем внутренние объекты: фигуру подгоняем под размер группы, текст сохраняем масштаб
        const shape = obj.item(0);
        const text = obj.item(1) as FabricIText;

        if (text) {
            // Сохраняем постоянный размер текста, компенсируя масштаб группы
            text.set({ scaleX: DEFAULT_SCALE, scaleY: DEFAULT_SCALE });
        }

        obj.setCoords();

        if (shape) {
            this.resizeInnerShape(obj, shape, width, height);
        }

        applyTextHorizontalAlign(
            text,
            width,
            shapeStoreManager.getById(obj.name || '')?.textAlign ?? 'center',
            obj.shapeType,
        );
        obj.dirty = true;
        obj.setCoords();
    }

    /** Подгоняет внутренние объекты группы под новый размер при масштабировании. */
    private resizeInnerShape(obj: FabricGroup, shape: FabricObject, width: number, height: number) {
        switch (obj.shapeType) {
            case 'square':
            case 'text':
                {
                    shape.set({ width, height });
                }
                break;
            case 'ellipse':
                {
                    shape.set({ rx: width / 2, ry: height / 2 });
                }
                break;
            case 'diamond':
                {
                    // diamond: points are based on width/height
                    const points = [
                        { x: 0, y: -height / 2 },
                        { x: width / 2, y: 0 },
                        { x: 0, y: height / 2 },
                        { x: -width / 2, y: 0 },
                    ];
                    shape.set({ points });
                }
                break;
            case 'box':
                {
                    const text = obj.item(1) as FabricIText;
                    shape.set({ width, height });
                    obj.setCoords();
                    obj.item(2).set({ points: calcBoxLine(width, height, text.text || '') });
                    text.set({ top: calcBoxText(height, text.height) });
                }
                break;
            case 'image':
                {
                    shape.set({ width, height });
                    const preview = obj.getObjects().find((child) => child.type === 'image') as FabricImage | undefined;
                    if (preview) {
                        const original = preview.getOriginalSize();
                        const cover = calcImageCover(original.width, original.height, width, height);
                        preview.set({
                            cropX: cover.cropX,
                            cropY: cover.cropY,
                            width: cover.width,
                            height: cover.height,
                            scaleX: cover.scale,
                            scaleY: cover.scale,
                        });
                    }
                }
                break;
            default:
                break;
        }
    }

    private syncLayers() {
        if (!this.canvas) return;

        // Отправляем соединения на задний план (поверх сетки и фона)
        this.canvas
            .getObjects()
            .filter((obj) => obj.isConnection)
            .forEach((conn) => this.canvas?.sendObjectToBack(conn));

        // Отправляем сетку на задний план
        if (this.gridLines.length > 0) {
            this.gridLines.forEach((line) => this.canvas?.sendObjectToBack(line));
        }

        // Отправляем фон на задний план
        if (this.pageBorder) {
            this.canvas.sendObjectToBack(this.pageBorder);
        }

        this.bringCursorsToFront();
    }
}

export const canvasManager = new CanvasManager();
