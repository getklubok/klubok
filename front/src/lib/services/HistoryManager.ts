import { get } from 'svelte/store';
import { type ConnectionElement, type ShapeElement, canRedo, canUndo, connections, shapes } from '../stores';
import { HISTORY_LIMIT } from '../constants';

import logger from './logger';
import { canvasManager } from './CanvasManager';
import { shapeStoreManager } from './ShapeStoreManager';

/**
 * Undo/Redo истории локальных действий пользователя (фаза 1 — только в памяти вкладки).
 *
 * Запись — дифф-обёртка run(): снапшот сторов до и после действия, в историю
 * попадают только изменившиеся сущности с полными снимками данных (без fabricGroup).
 * Применение — через существующие примитивы CanvasManager, которые обновляют
 * и сторы, и Fabric-объекты. Записи сериализуемы — задел на серверную историю
 * и selective undo при многопользовательской работе.
 */

// Снимок фигуры: shape=null означает «фигуры нет» (для undo создания).
export type ShapeSnapshot = {
    id: string;
    shape: ShapeElement | null;
};

// Снимок связи: conn=null означает «связи нет». Пара from/to — ключ связи.
export type ConnectionSnapshot = {
    fromShapeId: string;
    toShapeId: string;
    conn: ConnectionElement | null;
};

export type HistorySide = {
    shapes: ShapeSnapshot[];
    connections: ConnectionSnapshot[];
};

export type HistoryEntry = {
    name: string;
    before: HistorySide;
    after: HistorySide;
};

export interface HistoryManagerDependencies {
    getShapes: () => ShapeElement[];
    getConnections: () => ConnectionElement[];
    upsertShape: (shape: ShapeElement) => void;
    removeShapeById: (shapeId: string) => void;
    upsertConnection: (conn: ConnectionElement) => void;
    removeConnection: (conn: ConnectionElement) => void;
    discardActiveObject: () => void;
}

const defaultDeps: HistoryManagerDependencies = {
    getShapes: () => get(shapes),
    getConnections: () =>
        get(connections)
            .map((c) => ({ fromShapeId: c.fromElement.name || '', toShapeId: c.toElement.name || '' }))
            .filter((c) => c.fromShapeId !== '' && c.toShapeId !== ''),
    upsertShape: (shape) => canvasManager.upsertShape(shape),
    removeShapeById: (shapeId) => {
        const shape = shapeStoreManager.getById(shapeId);
        if (shape?.fabricGroup) {
            canvasManager.removeShape(shape.fabricGroup);
        }
    },
    upsertConnection: (conn) => canvasManager.upsertConnection(conn),
    removeConnection: (conn) => canvasManager.removeConnection(conn),
    discardActiveObject: () => canvasManager.discardActiveObject(),
};

// Чистая копия данных фигуры без fabricGroup: fabric-объекты нельзя ни клонировать
// (structuredClone падает на классах), ни проксировать реактивностью.
function cloneShape(shape: ShapeElement): ShapeElement {
    const { fabricGroup: _fabricGroup, ...rest } = shape;
    return structuredClone(rest) as ShapeElement;
}

function connKey(conn: { fromShapeId: string; toShapeId: string }): string {
    return `${conn.fromShapeId}-${conn.toShapeId}`;
}

type StateSnapshot = {
    shapes: Map<string, ShapeElement>;
    connections: Map<string, Map<string, ConnectionElement>>; // fromShapeId -> toShapeId -> связь
};

export class HistoryManager {
    private entries: HistoryEntry[] = [];

    // pointer — сколько записей применено; entries[pointer - 1] отменяется следующей,
    // entries[pointer] — повторяется следующей.
    private pointer = 0;

    // isApplying — применение undo/redo: изменения сторов внутри не записываются в историю.
    private isApplying = false;

    // Image-шейпы, удалённые безвозвратно: бэк удаляет строку images и блоб сразу
    // при удалении шейпа, поэтому восстановить их undo/redo не может.
    private deadShapeIds = new Set<string>();

    // Очередь async-действий (например, uploadImage), чтобы снимки до/после
    // не перемешивались у параллельных операций.
    private tail: Promise<void> = Promise.resolve();

    private readonly deps: HistoryManagerDependencies;

    constructor(deps: HistoryManagerDependencies = defaultDeps) {
        this.deps = deps;
    }

    /**
     * Записывает синхронное действие в историю: состояние сторов до и после fn
     * диффируется, в историю попадает одна запись с изменившимися сущностями.
     */
    public run<T>(name: string, fn: () => T): T {
        if (this.isApplying) {
            return fn();
        }

        const before = this.captureState();
        const result = fn();
        this.pushEntry(name, before, this.captureState());

        return result;
    }

    /**
     * Асинхронный вариант run: снимок «после» берётся после завершения промиса.
     * Параллельные async-действия выстраиваются в очередь.
     */
    public runAsync<T>(name: string, fn: () => Promise<T>): Promise<T> {
        if (this.isApplying) {
            return fn();
        }

        const task = this.tail.then(async () => {
            const before = this.captureState();
            const result = await fn();
            this.pushEntry(name, before, this.captureState());
            return result;
        });
        this.tail = task.then(
            () => {},
            () => {},
        );

        return task;
    }

    public undo(): void {
        if (this.pointer === 0) return;

        // Пропускаем записи, которые нельзя применить (например, восстановление
        // удалённого Image-шейпа): указатель двигается, состояние не меняется.
        while (this.pointer > 0 && !this.canApplySide(this.entries[this.pointer - 1].before)) {
            logger.log('HistoryManager undo skip:', this.entries[this.pointer - 1].name);
            this.pointer--;
        }

        if (this.pointer === 0) {
            this.updateAvailability();
            return;
        }

        const entry = this.entries[this.pointer - 1];
        this.pointer--;
        this.applySide(entry, 'before');
    }

    public redo(): void {
        if (this.pointer >= this.entries.length) return;

        while (this.pointer < this.entries.length && !this.canApplySide(this.entries[this.pointer].after)) {
            logger.log('HistoryManager redo skip:', this.entries[this.pointer].name);
            this.pointer++;
        }

        if (this.pointer >= this.entries.length) {
            this.updateAvailability();
            return;
        }

        const entry = this.entries[this.pointer];
        this.pointer++;
        this.applySide(entry, 'after');
    }

    /**
     * Точечная инвалидация при чужих правках (WS): из истории удаляются записи,
     * затрагивающие перечисленные фигуры (в том числе их связи) и связи по ключам.
     */
    public invalidateEntities(shapeIds: string[], connectionKeys: string[]): void {
        if (this.entries.length === 0) return;

        const shapeSet = new Set(shapeIds);
        const connSet = new Set(connectionKeys);

        const kept: HistoryEntry[] = [];
        let keptApplied = 0;

        for (let i = 0; i < this.entries.length; i++) {
            const entry = this.entries[i];
            if (this.entryReferences(entry, shapeSet, connSet)) {
                continue;
            }

            kept.push(entry);
            if (i < this.pointer) {
                keptApplied++;
            }
        }

        if (kept.length === this.entries.length) return;

        logger.log(`HistoryManager invalidated ${this.entries.length - kept.length} entries`, shapeIds, connectionKeys);
        this.entries = kept;
        this.pointer = keptApplied;
        this.updateAvailability();
    }

    public reset(): void {
        this.entries = [];
        this.pointer = 0;
        this.isApplying = false;
        this.deadShapeIds.clear();
        this.updateAvailability();
    }

    private captureState(): StateSnapshot {
        const shapeMap = new Map<string, ShapeElement>();
        for (const shape of this.deps.getShapes()) {
            shapeMap.set(shape.id, cloneShape(shape));
        }

        const connectionMap = new Map<string, Map<string, ConnectionElement>>();
        for (const conn of this.deps.getConnections()) {
            let byTo = connectionMap.get(conn.fromShapeId);
            if (!byTo) {
                byTo = new Map();
                connectionMap.set(conn.fromShapeId, byTo);
            }
            byTo.set(conn.toShapeId, { ...conn });
        }

        return { shapes: shapeMap, connections: connectionMap };
    }

    private pushEntry(name: string, before: StateSnapshot, after: StateSnapshot): void {
        const entry = this.diffState(name, before, after);
        if (!entry) return;

        // Удаляем «будущее» — redo после нового действия невозможен.
        this.entries = this.entries.slice(0, this.pointer);
        this.entries.push(entry);

        // Отмечаем безвозвратно пропавшие Image-шейпы (см. deadShapeIds).
        for (const snapshot of entry.after.shapes) {
            if (snapshot.shape === null) {
                const gone = before.shapes.get(snapshot.id);
                if (gone?.type === 'image') {
                    this.deadShapeIds.add(snapshot.id);
                }
            }
        }

        if (this.entries.length > HISTORY_LIMIT) {
            this.entries = this.entries.slice(this.entries.length - HISTORY_LIMIT);
        }

        this.pointer = this.entries.length;
        this.updateAvailability();
    }

    private diffState(name: string, before: StateSnapshot, after: StateSnapshot): HistoryEntry | null {
        const beforeShapes: ShapeSnapshot[] = [];
        const afterShapes: ShapeSnapshot[] = [];

        const shapeIds = new Set<string>([...before.shapes.keys(), ...after.shapes.keys()]);
        for (const id of shapeIds) {
            const prev = before.shapes.get(id);
            const curr = after.shapes.get(id);

            if (prev === curr) continue;
            if (prev && curr && JSON.stringify(prev) === JSON.stringify(curr)) continue;

            beforeShapes.push({ id, shape: prev ?? null });
            afterShapes.push({ id, shape: curr ?? null });
        }

        const { beforeConnections, afterConnections } = this.diffConnections(before, after);

        if (beforeShapes.length === 0 && beforeConnections.length === 0) return null;

        return {
            name,
            before: { shapes: beforeShapes, connections: beforeConnections },
            after: { shapes: afterShapes, connections: afterConnections },
        };
    }

    private diffConnections(
        before: StateSnapshot,
        after: StateSnapshot,
    ): { beforeConnections: ConnectionSnapshot[]; afterConnections: ConnectionSnapshot[] } {
        const beforeConnections: ConnectionSnapshot[] = [];
        const afterConnections: ConnectionSnapshot[] = [];

        const fromIds = new Set<string>([...before.connections.keys(), ...after.connections.keys()]);
        for (const fromShapeId of fromIds) {
            const beforeByTo = before.connections.get(fromShapeId);
            const afterByTo = after.connections.get(fromShapeId);
            const toIds = new Set<string>([...(beforeByTo?.keys() ?? []), ...(afterByTo?.keys() ?? [])]);

            for (const toShapeId of toIds) {
                const prev = beforeByTo?.get(toShapeId);
                const curr = afterByTo?.get(toShapeId);

                if (prev && curr) continue; // связи неизменяемы: есть только add/remove

                beforeConnections.push({ fromShapeId, toShapeId, conn: prev ?? null });
                afterConnections.push({ fromShapeId, toShapeId, conn: curr ?? null });
            }
        }

        return { beforeConnections, afterConnections };
    }

    private applySide(entry: HistoryEntry, side: 'before' | 'after'): void {
        const target = entry[side];
        const opposite = entry[side === 'before' ? 'after' : 'before'];

        this.isApplying = true;
        this.deps.discardActiveObject();

        try {
            // Сначала фигуры: восстановление связей требует fabric-объектов фигур.
            for (const snapshot of target.shapes) {
                if (snapshot.shape === null) {
                    this.deps.removeShapeById(snapshot.id);

                    // Image-шейп, уходящий в результате этого применения, восстановить нельзя.
                    const gone = opposite.shapes.find((s) => s.id === snapshot.id)?.shape;
                    if (gone?.type === 'image') {
                        this.deadShapeIds.add(snapshot.id);
                    }
                } else {
                    this.deps.upsertShape(snapshot.shape);
                }
            }

            for (const snapshot of target.connections) {
                if (snapshot.conn === null) {
                    this.deps.removeConnection({ fromShapeId: snapshot.fromShapeId, toShapeId: snapshot.toShapeId });
                } else {
                    this.deps.upsertConnection(snapshot.conn);
                }
            }
        } finally {
            this.isApplying = false;
        }

        this.updateAvailability();
    }

    /** side ссылается на безвозвратно удалённый Image-шейп — применять её нельзя. */
    private canApplySide(side: HistorySide): boolean {
        const referencesDead = (snapshot: ShapeSnapshot | ConnectionSnapshot): boolean => {
            if ('shape' in snapshot) {
                return snapshot.shape !== null && this.deadShapeIds.has(snapshot.shape.id);
            }

            return (
                snapshot.conn !== null &&
                (this.deadShapeIds.has(snapshot.fromShapeId) || this.deadShapeIds.has(snapshot.toShapeId))
            );
        };

        return !side.shapes.some(referencesDead) && !side.connections.some(referencesDead);
    }

    private entryReferences(entry: HistoryEntry, shapeSet: Set<string>, connSet: Set<string>): boolean {
        const shapeTouched = (side: HistorySide) =>
            side.shapes.some((s) => shapeSet.has(s.id)) ||
            side.connections.some((c) => shapeSet.has(c.fromShapeId) || shapeSet.has(c.toShapeId));

        const connTouched = (side: HistorySide) => side.connections.some((c) => connSet.has(connKey(c)));

        return (
            shapeTouched(entry.before) ||
            shapeTouched(entry.after) ||
            connTouched(entry.before) ||
            connTouched(entry.after)
        );
    }

    private updateAvailability(): void {
        canUndo.set(this.pointer > 0);
        canRedo.set(this.pointer < this.entries.length);
    }
}

export const historyManager = new HistoryManager();
