import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { AutoSaveService, type AutoSaveDependencies } from './AutoSaveService';
import type { ShapeElement, ConnectionElement, Connection } from '../stores';

function makeShape(overrides: Partial<ShapeElement> = {}): ShapeElement {
    return {
        id: 'shape-1',
        type: 'square',
        left: 0,
        top: 0,
        width: 100,
        height: 100,
        fill: '#fff',
        stroke: '#000',
        strokeWidth: 1,
        scaleX: 1,
        scaleY: 1,
        text: '',
        order: '',
        ...overrides,
    };
}

function makeDeps(overrides: Partial<AutoSaveDependencies> = {}): AutoSaveDependencies {
    return {
        getShapes: () => [],
        getConnections: () => [],
        getPermission: () => 'OWNER',
        setSyncStatus: vi.fn(),
        updateSyncStatus: vi.fn(),
        hasPermission: () => true,
        mapShapeToApi: (s) => ({
            id: s.id,
            tp: 'S',
            l: s.left,
            t: s.top,
            w: s.width,
            h: s.height,
            sx: s.scaleX,
            sy: s.scaleY,
            fc: s.fill,
            sc: s.stroke,
            txt: s.text,
            o: s.order,
        }),
        mapConnectionToApi: (c) => ({ fid: c.fromShapeId, tid: c.toShapeId }),
        shapeUpsert: vi.fn().mockResolvedValue(undefined),
        shapeDelete: vi.fn().mockResolvedValue(undefined),
        shapeBatchUpsert: vi.fn().mockResolvedValue(undefined),
        connectionUpsert: vi.fn().mockResolvedValue(undefined),
        connectionDelete: vi.fn().mockResolvedValue(undefined),
        connectionBatchUpsert: vi.fn().mockResolvedValue(undefined),
        ...overrides,
    };
}

describe('AutoSaveService', () => {
    beforeEach(() => {
        vi.useFakeTimers();
    });

    afterEach(() => {
        vi.useRealTimers();
    });

    describe('generateOperations', () => {
        it('возвращает пустой массив если нет изменений', () => {
            const service = new AutoSaveService(makeDeps());
            const shape = makeShape();
            service.setInitialState([shape], []);

            const ops = service.generateOperations([shape], []);
            expect(ops).toEqual([]);
        });

        it('генерирует shapeUpsert для нового shape', () => {
            const service = new AutoSaveService(makeDeps());
            service.setInitialState([], []);

            const shape = makeShape({ id: 'new-shape' });
            const ops = service.generateOperations([shape], []);

            expect(ops).toEqual([{ type: 'shapeUpsert', shape }]);
        });

        it('генерирует shapeUpsert для изменённого shape', () => {
            const service = new AutoSaveService(makeDeps());
            const original = makeShape({ id: 's1', text: 'old' });
            service.setInitialState([original], []);

            const updated = makeShape({ id: 's1', text: 'new' });
            const ops = service.generateOperations([updated], []);

            expect(ops).toEqual([{ type: 'shapeUpsert', shape: updated }]);
        });

        it('не генерирует shapeUpsert для неизменённого shape', () => {
            const service = new AutoSaveService(makeDeps());
            const shape = makeShape({ id: 's1' });
            service.setInitialState([shape], []);

            const ops = service.generateOperations([shape], []);
            expect(ops).toEqual([]);
        });

        it('генерирует shapeDelete для удалённого shape', () => {
            const service = new AutoSaveService(makeDeps());
            const shape = makeShape({ id: 'deleted' });
            service.setInitialState([shape], []);

            const ops = service.generateOperations([], []);

            expect(ops).toEqual([{ type: 'shapeDelete', shapeId: 'deleted' }]);
        });

        it('генерирует connectionUpsert для новой связи', () => {
            const service = new AutoSaveService(makeDeps());
            service.setInitialState([], []);

            const conn: ConnectionElement = { fromShapeId: 'a', toShapeId: 'b' };
            const ops = service.generateOperations([], [conn]);

            expect(ops).toEqual([{ type: 'connectionUpsert', connection: conn }]);
        });

        it('не генерирует connectionUpsert для существующей связи', () => {
            const service = new AutoSaveService(makeDeps());
            const conn: ConnectionElement = { fromShapeId: 'a', toShapeId: 'b' };
            service.setInitialState([], [conn]);

            const ops = service.generateOperations([], [conn]);
            expect(ops).toEqual([]);
        });

        it('генерирует connectionDelete для удалённой связи', () => {
            const service = new AutoSaveService(makeDeps());
            const conn: ConnectionElement = { fromShapeId: 'a', toShapeId: 'b' };
            service.setInitialState([], [conn]);

            const ops = service.generateOperations([], []);

            expect(ops).toEqual([{ type: 'connectionDelete', fromShapeId: 'a', toShapeId: 'b' }]);
        });

        it('генерирует несколько операций одновременно', () => {
            const service = new AutoSaveService(makeDeps());
            const savedShape = makeShape({ id: 'old' });
            const savedConn: ConnectionElement = { fromShapeId: 'x', toShapeId: 'y' };
            service.setInitialState([savedShape], [savedConn]);

            const newShape = makeShape({ id: 'new' });
            const newConn: ConnectionElement = { fromShapeId: 'a', toShapeId: 'b' };
            const ops = service.generateOperations([newShape], [newConn]);

            expect(ops).toHaveLength(4);
            expect(ops).toContainEqual({ type: 'shapeUpsert', shape: newShape });
            expect(ops).toContainEqual({ type: 'shapeDelete', shapeId: 'old' });
            expect(ops).toContainEqual({ type: 'connectionUpsert', connection: newConn });
            expect(ops).toContainEqual({
                type: 'connectionDelete',
                fromShapeId: 'x',
                toShapeId: 'y',
            });
        });
    });

    describe('triggerAutoSave', () => {
        it('ничего не делает без diagramId', () => {
            const deps = makeDeps();
            const service = new AutoSaveService(deps);

            service.triggerAutoSave();

            expect(deps.updateSyncStatus).not.toHaveBeenCalled();
        });

        it('ничего не делает без прав', () => {
            const deps = makeDeps({ hasPermission: () => false });
            const service = new AutoSaveService(deps);
            service.setDiagramId('d1');

            service.triggerAutoSave();

            expect(deps.updateSyncStatus).not.toHaveBeenCalled();
        });

        it('устанавливает статус saving и запускает таймер', async () => {
            const deps = makeDeps();
            const service = new AutoSaveService(deps);
            service.setDiagramId('d1');

            service.triggerAutoSave();

            // updateSyncStatus получает функцию, переводящую статус в saving
            const updateSyncStatus = deps.updateSyncStatus as ReturnType<typeof vi.fn>;
            expect(updateSyncStatus).toHaveBeenCalledWith(expect.any(Function));
            const statusFn = updateSyncStatus.mock.calls[0][0];
            expect(statusFn('idle')).toBe('saving');
            expect(statusFn('saving')).toBe('saving');

            // Таймер действительно запущен — по истечении debounce выполняется performSave
            await vi.advanceTimersByTimeAsync(2000);
            expect(deps.setSyncStatus).toHaveBeenCalledWith('saved');
        });

        it('сбрасывает предыдущий таймер при повторном вызове', async () => {
            const consoleLog = vi.spyOn(console, 'log').mockImplementation(() => {});
            const deps = makeDeps({
                getShapes: () => [makeShape({ id: 's1' })],
                getConnections: () => [],
            });
            const service = new AutoSaveService(deps);
            service.setDiagramId('d1');
            service.setInitialState([], []);

            service.triggerAutoSave();
            service.triggerAutoSave();

            // updateSyncStatus вызывается дважды (по одному на каждый triggerAutoSave)
            expect(deps.updateSyncStatus).toHaveBeenCalledTimes(2);

            // Оба таймера истекают в один момент: если предыдущий не был сброшен,
            // performSave выполнится дважды и shapeBatchUpsert будет вызван два раза
            await vi.advanceTimersByTimeAsync(2000);
            expect(deps.shapeBatchUpsert).toHaveBeenCalledTimes(1);
            consoleLog.mockRestore();
        });
    });

    describe('performSave (через triggerAutoSave + advanceTimers)', () => {
        it('вызывает API для новых shapes', async () => {
            const consoleLog = vi.spyOn(console, 'log').mockImplementation(() => {});
            const shape = makeShape({ id: 's1' });
            const deps = makeDeps({
                getShapes: () => [shape],
                getConnections: () => [],
            });
            const service = new AutoSaveService(deps);
            service.setDiagramId('d1');
            service.setInitialState([], []);

            service.triggerAutoSave();
            await vi.runAllTimersAsync();

            expect(deps.shapeBatchUpsert).toHaveBeenCalledWith('d1', {
                shapes: [expect.objectContaining({ id: 's1' })],
            });
            expect(deps.setSyncStatus).toHaveBeenCalledWith('saved');
            consoleLog.mockRestore();
        });

        it('вызывает shapeDelete для удалённых shapes', async () => {
            const deps = makeDeps({
                getShapes: () => [],
                getConnections: () => [],
            });
            const service = new AutoSaveService(deps);
            service.setDiagramId('d1');
            service.setInitialState([makeShape({ id: 'deleted' })], []);

            service.triggerAutoSave();
            await vi.advanceTimersByTimeAsync(2000);

            expect(deps.shapeDelete).toHaveBeenCalledWith('d1', 'deleted');
        });

        it('вызывает connectionBatchUpsert для новых связей', async () => {
            const consoleLog = vi.spyOn(console, 'log').mockImplementation(() => {});
            const fabricConn = {
                fromElement: { name: 'a' } as unknown as Connection['fromElement'],
                toElement: { name: 'b' } as unknown as Connection['toElement'],
                connectionObject: {} as Connection['connectionObject'],
            };
            const deps = makeDeps({
                getShapes: () => [],
                getConnections: () => [fabricConn],
            });
            const service = new AutoSaveService(deps);
            service.setDiagramId('d1');
            service.setInitialState([], []);

            service.triggerAutoSave();
            await vi.runAllTimersAsync();

            expect(deps.connectionBatchUpsert).toHaveBeenCalledWith('d1', {
                connections: [{ fid: 'a', tid: 'b' }],
            });
            consoleLog.mockRestore();
        });

        it('вызывает connectionDelete для удалённых связей', async () => {
            const deps = makeDeps({
                getShapes: () => [],
                getConnections: () => [],
            });
            const service = new AutoSaveService(deps);
            service.setDiagramId('d1');
            service.setInitialState([], [{ fromShapeId: 'x', toShapeId: 'y' }]);

            service.triggerAutoSave();
            await vi.advanceTimersByTimeAsync(2000);

            expect(deps.connectionDelete).toHaveBeenCalledWith('d1', 'x', 'y');
        });

        it('не вызывает API если нет изменений', async () => {
            const shape = makeShape({ id: 's1' });
            const deps = makeDeps({
                getShapes: () => [shape],
                getConnections: () => [],
            });
            const service = new AutoSaveService(deps);
            service.setDiagramId('d1');
            service.setInitialState([shape], []);

            service.triggerAutoSave();
            await vi.advanceTimersByTimeAsync(2000);

            expect(deps.shapeBatchUpsert).not.toHaveBeenCalled();
            expect(deps.connectionBatchUpsert).not.toHaveBeenCalled();
            expect(deps.setSyncStatus).toHaveBeenCalledWith('saved');
        });

        it('устанавливает статус error при ошибке API', async () => {
            const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {});
            const deps = makeDeps({
                getShapes: () => [makeShape({ id: 's1' })],
                getConnections: () => [],
                shapeBatchUpsert: vi.fn().mockRejectedValue(new Error('fail')),
            });
            const service = new AutoSaveService(deps);
            service.setDiagramId('d1');
            service.setInitialState([], []);

            service.triggerAutoSave();
            await vi.runAllTimersAsync();

            expect(deps.setSyncStatus).toHaveBeenCalledWith('error');
            consoleError.mockRestore();
        });

        it('игнорирует connections без name у fromElement/toElement', async () => {
            const fabricConn = {
                fromElement: { name: '' } as unknown as Connection['fromElement'],
                toElement: { name: 'b' } as unknown as Connection['toElement'],
                connectionObject: {} as Connection['connectionObject'],
            };
            const deps = makeDeps({
                getShapes: () => [],
                getConnections: () => [fabricConn],
            });
            const service = new AutoSaveService(deps);
            service.setDiagramId('d1');
            service.setInitialState([], []);

            service.triggerAutoSave();
            await vi.advanceTimersByTimeAsync(2000);

            // Нет валидных connections → нет операций → saved без API вызовов
            expect(deps.connectionBatchUpsert).not.toHaveBeenCalled();
            expect(deps.setSyncStatus).toHaveBeenCalledWith('saved');
        });

        it('не дописывает новую диаграмму, если во время сохранения переключились', async () => {
            const consoleLog = vi.spyOn(console, 'log').mockImplementation(() => {});

            // Сохранение shapes зависает — в этот момент пользователь уходит на другую диаграмму
            let resolveShapes!: (value?: unknown) => void;
            const shapeBatchUpsert = vi.fn().mockImplementation(
                () =>
                    new Promise((resolve) => {
                        resolveShapes = resolve;
                    }),
            );
            const fabricConn = {
                fromElement: { name: 'a' } as unknown as Connection['fromElement'],
                toElement: { name: 'b' } as unknown as Connection['toElement'],
                connectionObject: {} as Connection['connectionObject'],
            };
            const deps = makeDeps({
                getShapes: () => [makeShape({ id: 'a' })],
                getConnections: () => [fabricConn],
                shapeBatchUpsert,
            });
            const service = new AutoSaveService(deps);
            service.setDiagramId('A');
            service.setInitialState([], []);

            service.triggerAutoSave();
            await vi.advanceTimersByTimeAsync(2000);
            expect(shapeBatchUpsert).toHaveBeenCalledWith('A', {
                shapes: [expect.objectContaining({ id: 'a' })],
            });

            // Переключились на B и задали базу нового (пустого) документа
            service.setDiagramId('B');
            service.setInitialState([], []);

            resolveShapes();
            await vi.runAllTimersAsync();

            // Связи диаграммы A не должны уйти с идентификатором B
            expect(deps.connectionBatchUpsert).not.toHaveBeenCalledWith('B', expect.anything());
            expect(deps.setSyncStatus).not.toHaveBeenCalledWith('saved');

            // База B не затёрта состоянием A: иначе пустой документ отправил бы удаление a
            expect(service.generateOperations([], [])).toEqual([]);

            consoleLog.mockRestore();
        });
    });

    describe('удалённые изменения (WS)', () => {
        it('не триггерит автосейв для изменений внутри applyRemoteUpdate', async () => {
            const consoleLog = vi.spyOn(console, 'log').mockImplementation(() => {});
            const deps = makeDeps({
                getShapes: () => [makeShape({ id: 's1' })],
                getConnections: () => [],
            });
            const service = new AutoSaveService(deps);
            service.setDiagramId('d1');
            service.setInitialState([], []);

            // Подписка стора срабатывает во время применения удалённого события
            service.applyRemoteUpdate(() => {
                service.triggerAutoSave();
            });

            await vi.advanceTimersByTimeAsync(2000);
            expect(deps.shapeBatchUpsert).not.toHaveBeenCalled();
            expect(deps.updateSyncStatus).not.toHaveBeenCalled();

            // После выхода из applyRemoteUpdate обычный триггер работает
            service.triggerAutoSave();
            await vi.runAllTimersAsync();
            expect(deps.shapeBatchUpsert).toHaveBeenCalledTimes(1);
            consoleLog.mockRestore();
        });

        it('не сохраняет шейп, полученный по WS (markShapeSaved)', async () => {
            const consoleLog = vi.spyOn(console, 'log').mockImplementation(() => {});
            const shapeA = makeShape({ id: 'a', text: 'A' });
            const shapeB = makeShape({ id: 'b' });
            let store = [shapeA, shapeB];
            const deps = makeDeps({ getShapes: () => store });
            const service = new AutoSaveService(deps);
            service.setDiagramId('d1');
            service.setInitialState([shapeA, shapeB], []);

            // Пришло WS-событие: B передвинули на другом клиенте
            const remoteB = makeShape({ id: 'b', left: 500, top: 300 });
            service.applyRemoteUpdate(() => {
                store = [shapeA, remoteB];
            });
            service.markShapeSaved('b');

            service.triggerAutoSave();
            await vi.runAllTimersAsync();
            expect(deps.shapeBatchUpsert).not.toHaveBeenCalled();

            // Локальное изменение A при этом сохраняется как обычно
            const localA = makeShape({ id: 'a', text: 'A2' });
            store = [localA, remoteB];
            service.triggerAutoSave();
            await vi.runAllTimersAsync();

            expect(deps.shapeBatchUpsert).toHaveBeenCalledTimes(1);
            expect(deps.shapeBatchUpsert).toHaveBeenCalledWith('d1', {
                shapes: [expect.objectContaining({ id: 'a' })],
            });
            consoleLog.mockRestore();
        });

        it('не удаляет шейп и его связи, удалённые по WS (markShapeDeleted)', async () => {
            const consoleLog = vi.spyOn(console, 'log').mockImplementation(() => {});
            const shapeA = makeShape({ id: 'a' });
            const shapeB = makeShape({ id: 'b' });
            let store = [shapeA, shapeB];
            let connections: Connection[] = [
                {
                    fromElement: { name: 'a' } as unknown as Connection['fromElement'],
                    toElement: { name: 'b' } as unknown as Connection['toElement'],
                    connectionObject: {} as Connection['connectionObject'],
                },
            ];
            const deps = makeDeps({ getShapes: () => store, getConnections: () => connections });
            const service = new AutoSaveService(deps);
            service.setDiagramId('d1');
            service.setInitialState([shapeA, shapeB], [{ fromShapeId: 'a', toShapeId: 'b' }]);

            // WS: шейп b удалили на другом клиенте, вместе с ним ушла связь a-b
            service.applyRemoteUpdate(() => {
                store = [shapeA];
                connections = [];
            });
            service.markShapeDeleted('b');

            service.triggerAutoSave();
            await vi.runAllTimersAsync();

            expect(deps.shapeDelete).not.toHaveBeenCalled();
            expect(deps.connectionDelete).not.toHaveBeenCalled();
            consoleLog.mockRestore();
        });

        it('markConnectionSaved и markConnectionDeleted синхронизируют базу связей', async () => {
            const consoleLog = vi.spyOn(console, 'log').mockImplementation(() => {});
            const shapeA = makeShape({ id: 'a' });
            const shapeB = makeShape({ id: 'b' });
            const store = [shapeA, shapeB];
            let connections: Connection[] = [];
            const deps = makeDeps({ getShapes: () => store, getConnections: () => connections });
            const service = new AutoSaveService(deps);
            service.setDiagramId('d1');
            service.setInitialState([shapeA, shapeB], []);

            // Пришла связь от другого клиента — она не должна уйти обратно эхо-POST'ом
            service.applyRemoteUpdate(() => {
                connections = [
                    {
                        fromElement: { name: 'a' } as unknown as Connection['fromElement'],
                        toElement: { name: 'b' } as unknown as Connection['toElement'],
                        connectionObject: {} as Connection['connectionObject'],
                    },
                ];
            });
            service.markConnectionSaved({ fromShapeId: 'a', toShapeId: 'b' });

            service.triggerAutoSave();
            await vi.runAllTimersAsync();
            expect(deps.connectionBatchUpsert).not.toHaveBeenCalled();

            // Связь удалили на сервере — клиент не должен удалять её повторно
            service.applyRemoteUpdate(() => {
                connections = [];
            });
            service.markConnectionDeleted({ fromShapeId: 'a', toShapeId: 'b' });

            service.triggerAutoSave();
            await vi.runAllTimersAsync();
            expect(deps.connectionDelete).not.toHaveBeenCalled();
            consoleLog.mockRestore();
        });
    });

    describe('dispose', () => {
        it('очищает таймер', () => {
            const deps = makeDeps();
            const service = new AutoSaveService(deps);
            service.setDiagramId('d1');

            service.triggerAutoSave();
            service.dispose();

            // После dispose таймер не должен сработать
            vi.advanceTimersByTime(2000);
            // setSyncStatus был вызван только в triggerAutoSave (updateSyncStatus), не в performSave
            expect(deps.setSyncStatus).not.toHaveBeenCalled();
        });
    });

    describe('setDiagramId / setInitialState', () => {
        it('setDiagramId позволяет вызывать triggerAutoSave', () => {
            const deps = makeDeps();
            const service = new AutoSaveService(deps);

            // Без diagramId
            service.triggerAutoSave();
            expect(deps.updateSyncStatus).not.toHaveBeenCalled();

            // После setDiagramId
            service.setDiagramId('d1');
            service.triggerAutoSave();
            expect(deps.updateSyncStatus).toHaveBeenCalled();
        });

        it('setInitialState задаёт базу для diff', () => {
            const service = new AutoSaveService(makeDeps());
            const shape = makeShape({ id: 's1' });
            service.setInitialState([shape], []);

            const ops = service.generateOperations([shape], []);
            expect(ops).toEqual([]);
        });
    });
});
