// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { WebSocketManager, type WebSocketManagerDependencies } from './WebSocketManager';
import type { CursorData } from '../stores';
import logger from './logger';

type MockWs = {
    send: ReturnType<typeof vi.fn>;
    close: ReturnType<typeof vi.fn>;
    readyState: number;
    onopen: ((ev: Event) => void) | null;
    onclose: ((ev: CloseEvent) => void) | null;
    onmessage: ((ev: MessageEvent) => void) | null;
};

function makeWs(): MockWs {
    return {
        send: vi.fn(),
        close: vi.fn(),
        readyState: WebSocket.OPEN,
        onopen: null,
        onclose: null,
        onmessage: null,
    };
}

function makeDeps(overrides: Partial<WebSocketManagerDependencies> = {}) {
    const ws = makeWs();
    const sockets: MockWs[] = [ws];
    let callIndex = 0;
    const wsFactory = vi.fn(() => {
        if (callIndex < sockets.length) {
            return sockets[callIndex++];
        }
        const next = makeWs();
        sockets.push(next);
        callIndex++;
        return next;
    });
    return {
        ws: ws,
        sockets,
        wsFactory,
        deps: {
            wsFactory,
            getBaseUrl: () => 'ws://localhost',
            // Мок обязан исполнять колбэк: иначе применяемые внутри него
            // зависимости (upsertShape и др.) не вызвались бы вовсе
            applyRemoteUpdate: vi.fn((apply: () => void) => apply()),
            markShapeSaved: vi.fn(),
            markShapeDeleted: vi.fn(),
            markConnectionSaved: vi.fn(),
            markConnectionDeleted: vi.fn(),
            invalidateHistory: vi.fn(),
            upsertShape: vi.fn(),
            removeShape: vi.fn(),
            upsertConnection: vi.fn(),
            removeConnection: vi.fn(),
            addOnlineUser: vi.fn(),
            removeOnlineUser: vi.fn(),
            getShapeById: vi.fn(),
            mapShapeFromApi: vi.fn().mockReturnValue({ id: 'mapped' }),
            mapConnectionFromApi: vi.fn().mockReturnValue({ fromShapeId: 'a', toShapeId: 'b' }),
            updateCursors: vi.fn(),
            commentBadgeIncrement: vi.fn(),
            ...overrides,
        } as WebSocketManagerDependencies,
    };
}

function msg(type: string, data: unknown = null, diagramId = 'd1') {
    return JSON.stringify({ type, diagramId, timestamp: Date.now(), data });
}

describe('WebSocketManager', () => {
    beforeEach(() => {
        vi.useFakeTimers();
        vi.spyOn(console, 'info').mockImplementation(() => {});
        vi.spyOn(console, 'log').mockImplementation(() => {});
        vi.spyOn(console, 'error').mockImplementation(() => {});
        vi.spyOn(console, 'warn').mockImplementation(() => {});
        vi.spyOn(Math, 'random').mockReturnValue(0.5);
    });

    afterEach(() => {
        vi.useRealTimers();
        vi.restoreAllMocks();
    });

    describe('connect', () => {
        it('не создаёт WebSocket если diagramID равен null', async () => {
            const { deps } = makeDeps();
            const manager = new WebSocketManager(deps);

            await manager.connect(null);

            expect(deps.wsFactory).not.toHaveBeenCalled();
        });

        it('создаёт WebSocket с правильным URL', async () => {
            const { deps, ws } = makeDeps();
            const manager = new WebSocketManager(deps);

            await manager.connect('d1');

            expect(deps.wsFactory).toHaveBeenCalledWith('ws://localhost?diagramID=d1');
            expect(ws.onopen).not.toBeNull();
            expect(ws.onclose).not.toBeNull();
            expect(ws.onmessage).not.toBeNull();
        });

        it('закрывает предыдущее соединение перед новым', async () => {
            const { deps, wsFactory } = makeDeps();
            const manager = new WebSocketManager(deps);

            await manager.connect('d1');
            const firstWs = wsFactory.mock.results[0].value as MockWs;

            // Создаём новый мок для второго вызова
            const ws2 = makeWs();
            wsFactory.mockReturnValueOnce(ws2);
            await manager.connect('d2');

            expect(firstWs.close).toHaveBeenCalledWith(1000, 'Manual disconnect');
        });

        it('connect(null) при активном соединении закрывает текущий сокет и не создаёт новый', async () => {
            const { deps, ws, wsFactory } = makeDeps();
            const manager = new WebSocketManager(deps);
            await manager.connect('d1');

            manager.connect(null);

            expect(ws.close).toHaveBeenCalledWith(1000, 'Manual disconnect');
            expect(wsFactory).toHaveBeenCalledTimes(1);
        });
    });

    describe('disconnect', () => {
        it('закрывает WebSocket с кодом 1000', async () => {
            const { deps, ws } = makeDeps();
            const manager = new WebSocketManager(deps);

            await manager.connect('d1');
            await manager.disconnect();

            expect(ws.close).toHaveBeenCalledWith(1000, 'Manual disconnect');
        });

        it('ничего не делает если WebSocket не активен', async () => {
            const { deps } = makeDeps();
            const manager = new WebSocketManager(deps);

            await manager.disconnect();

            expect(deps.wsFactory).not.toHaveBeenCalled();
        });

        it('останавливает heartbeat', async () => {
            const { deps, ws } = makeDeps();
            const manager = new WebSocketManager(deps);

            await manager.connect('d1');
            ws.onopen!(new Event('open'));

            await manager.disconnect();

            // stopHeartbeat очистил интервал — пингов больше нет
            vi.advanceTimersByTime(60000);
            expect(ws.send).not.toHaveBeenCalled();
        });
    });

    describe('onopen', () => {
        it('сбрасывает счётчик попыток и ручное закрытие при открытии', async () => {
            const { deps, wsFactory } = makeDeps();
            const manager = new WebSocketManager(deps);

            await manager.connect('d1');
            const first = wsFactory.mock.results[0].value as MockWs;
            first.onopen!(new Event('open'));

            // Неожиданное закрытие планирует reconnect с первой задержкой (1000мс)
            first.onclose!(new CloseEvent('close', { code: 1006 }));
            await vi.advanceTimersByTimeAsync(999);
            expect(wsFactory).toHaveBeenCalledTimes(1);
            await vi.advanceTimersByTimeAsync(1);
            expect(wsFactory).toHaveBeenCalledTimes(2);

            // onopen сбросил счётчик: следующее закрытие снова ждёт первую задержку
            const second = wsFactory.mock.results[1].value as MockWs;
            second.onopen!(new Event('open'));
            second.onclose!(new CloseEvent('close', { code: 1006 }));
            await vi.advanceTimersByTimeAsync(999);
            expect(wsFactory).toHaveBeenCalledTimes(2);
            await vi.advanceTimersByTimeAsync(1);
            expect(wsFactory).toHaveBeenCalledTimes(3);

            // Ручное закрытие: даже неожиданный код не запускает reconnect
            const third = wsFactory.mock.results[2].value as MockWs;
            third.onopen!(new Event('open'));
            await manager.disconnect();
            third.onclose!(new CloseEvent('close', { code: 1006 }));
            await vi.advanceTimersByTimeAsync(60000);
            expect(wsFactory).toHaveBeenCalledTimes(3);
        });

        it('запускает heartbeat', async () => {
            const { deps, ws } = makeDeps();
            const manager = new WebSocketManager(deps);

            await manager.connect('d1');
            ws.onopen!(new Event('open'));

            // Первый пинг запускает ожидание pong
            vi.advanceTimersByTime(60000);
            expect(ws.send).toHaveBeenCalledTimes(1);
            expect(JSON.parse(ws.send.mock.calls[0][0])).toMatchObject({
                type: 'ws:ping',
                diagramId: 'd1',
                data: null,
            });

            // Отвечаем pong чтобы не сработал таймаут
            ws.onmessage!({ data: msg('ws:pong') } as MessageEvent);
            vi.advanceTimersByTime(10000);
            expect(ws.close).not.toHaveBeenCalled();
            expect(deps.wsFactory).toHaveBeenCalledTimes(1);

            // Второй пинг
            vi.advanceTimersByTime(50000);
            expect(ws.send).toHaveBeenCalledTimes(2);
        });
    });

    describe('sendCursorMove', () => {
        it('отправляет сообщение cursor:move через WebSocket', async () => {
            const { deps, ws } = makeDeps();
            const manager = new WebSocketManager(deps);

            await manager.connect('d1');
            ws.onopen!(new Event('open'));

            const position = { userId: 'u1', username: 'user', x: 10, y: 20 };
            manager.sendCursorMove('d1', position);

            const sent = JSON.parse(ws.send.mock.calls[0][0]);
            expect(sent.type).toBe('cursor:move');
            expect(sent.diagramId).toBe('d1');
            expect(sent.data).toEqual(position);
        });

        it.each([
            ['CONNECTING', WebSocket.CONNECTING],
            ['CLOSING', WebSocket.CLOSING],
            ['CLOSED', WebSocket.CLOSED],
        ])('не отправляет если WebSocket в состоянии %s', async (_name, state) => {
            const { deps, ws } = makeDeps();
            const manager = new WebSocketManager(deps);

            await manager.connect('d1');
            ws.readyState = state;

            manager.sendCursorMove('d1', { userId: 'u1', username: 'u', x: 0, y: 0 });

            expect(ws.readyState).toBe(state);
            expect(ws.send).not.toHaveBeenCalled();
        });

        it('не отправляет если нет активного сокета', () => {
            const { deps, ws } = makeDeps();
            const manager = new WebSocketManager(deps);

            manager.sendCursorMove('d1', { userId: 'u1', username: 'u', x: 0, y: 0 });

            expect(deps.wsFactory).not.toHaveBeenCalled();
            expect(ws.send).not.toHaveBeenCalled();
        });

        it('не отправляет после disconnect', async () => {
            const { deps, ws } = makeDeps();
            const manager = new WebSocketManager(deps);
            await manager.connect('d1');
            await manager.disconnect();

            manager.sendCursorMove('d1', { userId: 'u1', username: 'u', x: 0, y: 0 });

            expect(ws.send).not.toHaveBeenCalled();
        });
    });

    describe('pong timeout', () => {
        it('отключается и переподключается по таймауту', async () => {
            const { deps, ws } = makeDeps();
            const manager = new WebSocketManager(deps);

            await manager.connect('d1');
            ws.onopen!(new Event('open'));

            // Отправляем пинг
            vi.advanceTimersByTime(60000);
            expect(ws.send).toHaveBeenCalledWith(expect.stringContaining('ws:ping'));

            // Понг не приходит — через 10s таймаут
            vi.advanceTimersByTime(10000);

            // close + новый connect: pong-таймаут переустанавливает соединение
            expect(ws.close).toHaveBeenCalled();
            expect(deps.wsFactory).toHaveBeenCalledTimes(2);
        });
    });

    describe('reconnect', () => {
        it('переподключается при неожиданном закрытии', async () => {
            const { deps, wsFactory } = makeDeps();
            const manager = new WebSocketManager(deps);
            const infoSpy = vi.spyOn(logger, 'info').mockImplementation(() => {});

            await manager.connect('d1');
            const firstWs = wsFactory.mock.results[0].value as MockWs;
            firstWs.readyState = WebSocket.CLOSED;

            // Неожиданное закрытие (код 1006)
            firstWs.onclose!(new CloseEvent('close', { code: 1006 }));

            // Через backoff создаётся новое соединение
            vi.advanceTimersByTime(2000);

            expect(infoSpy).toHaveBeenCalledWith(expect.stringContaining('in 1s'));
            expect(deps.wsFactory).toHaveBeenCalledTimes(2);
            const secondWs = wsFactory.mock.results[1].value as MockWs;
            expect(secondWs).not.toBe(firstWs);
            expect(secondWs.readyState).toBe(WebSocket.OPEN);
            expect(secondWs.onopen).not.toBeNull();
            expect(secondWs.onclose).not.toBeNull();
            expect(secondWs.onmessage).not.toBeNull();

            // Новые сообщения уходят в новое соединение, а не в закрытое
            manager.sendCursorMove('d1', { userId: 'u1', username: 'u', x: 0, y: 0 });
            expect(secondWs.send).toHaveBeenCalledTimes(1);
            expect(firstWs.send).not.toHaveBeenCalled();
        });

        it.each([
            { random: 0, expectedDelay: 800 },
            { random: 0.999, expectedDelay: 1200 },
        ])('jitter при Math.random()=$random даёт задержку $expectedDelay мс', async ({ random, expectedDelay }) => {
            const { deps, wsFactory } = makeDeps();
            vi.spyOn(Math, 'random').mockReturnValue(random);
            const manager = new WebSocketManager(deps);

            await manager.connect('d1');
            const firstWs = wsFactory.mock.results[0].value as MockWs;
            firstWs.onclose!(new CloseEvent('close', { code: 1006 }));

            await vi.advanceTimersByTimeAsync(expectedDelay - 1);
            expect(wsFactory).toHaveBeenCalledTimes(1);
            await vi.advanceTimersByTimeAsync(1);
            expect(wsFactory).toHaveBeenCalledTimes(2);
        });

        it('на максимальном backoff задержка с jitter не превышает 30000 мс', async () => {
            const { deps, wsFactory } = makeDeps();
            vi.spyOn(Math, 'random').mockReturnValue(0.999);
            const manager = new WebSocketManager(deps);

            await manager.connect('d1');

            for (let attempt = 1; attempt <= 5; attempt++) {
                const current = wsFactory.mock.results[attempt - 1].value as MockWs;
                current.onclose!(new CloseEvent('close', { code: 1006 }));
                await vi.advanceTimersByTimeAsync(20000);
            }
            expect(wsFactory).toHaveBeenCalledTimes(6);

            const current = wsFactory.mock.results[5].value as MockWs;
            current.onclose!(new CloseEvent('close', { code: 1006 }));

            await vi.advanceTimersByTimeAsync(29999);
            expect(wsFactory).toHaveBeenCalledTimes(6);
            await vi.advanceTimersByTimeAsync(1);
            expect(wsFactory).toHaveBeenCalledTimes(7);
        });

        it('не переподключается при ручном закрытии (код 1000)', async () => {
            const { deps, ws } = makeDeps();
            const manager = new WebSocketManager(deps);

            await manager.connect('d1');
            await manager.disconnect();

            // Сервер подтверждает закрытие: даже неожиданный код 1006 не должен
            // вызвать reconnect, т.к. соединение закрыто вручную (isManualClose)
            ws.onclose!(new CloseEvent('close', { code: 1006 }));
            vi.advanceTimersByTime(60000);

            // Не должно быть второго соединения
            expect(deps.wsFactory).toHaveBeenCalledTimes(1);
        });

        it('не переподключается при коде 1001', async () => {
            const { deps, wsFactory } = makeDeps();
            const manager = new WebSocketManager(deps);

            await manager.connect('d1');
            const firstWs = wsFactory.mock.results[0].value as MockWs;
            firstWs.onclose!(new CloseEvent('close', { code: 1001 }));

            vi.advanceTimersByTime(50000);
            expect(deps.wsFactory).toHaveBeenCalledTimes(1);
        });

        it('останавливается после maxAttempts', async () => {
            const { deps, wsFactory } = makeDeps();
            const manager = new WebSocketManager(deps);

            await manager.connect('d1');

            // Симулируем 10 неудачных reconnect
            for (let i = 0; i < 10; i++) {
                const lastWs = wsFactory.mock.results[wsFactory.mock.results.length - 1].value as MockWs;
                lastWs.onclose!(new CloseEvent('close', { code: 1006 }));
                // Даём setTimeout сработать (backoff + jitter ≤ maxDelay=30000)
                await vi.advanceTimersByTimeAsync(30000);
            }

            // 11-й раз — maxAttempts достигнут, reconnect не происходит
            const lastWs = wsFactory.mock.results[wsFactory.mock.results.length - 1].value as MockWs;
            lastWs.onclose!(new CloseEvent('close', { code: 1006 }));
            await vi.advanceTimersByTimeAsync(60000);

            // Всего 11 WebSocket (1 начальный + 10 reconnect)
            expect(deps.wsFactory).toHaveBeenCalledTimes(11);
        });
    });

    describe('message handling', () => {
        async function setup(depsOverride?: Partial<WebSocketManagerDependencies>) {
            const { deps, ws } = makeDeps(depsOverride);
            const manager = new WebSocketManager(deps);
            await manager.connect('d1');
            ws.onopen!(new Event('open'));
            return { deps, ws, manager };
        }

        function send(ws: MockWs, type: string, data: unknown = null, diagramId = 'd1') {
            ws.onmessage!({ data: msg(type, data, diagramId) } as MessageEvent);
        }

        it('игнорирует сообщения с другим diagramId', async () => {
            const { deps, ws } = await setup();

            send(ws, 'shape:upserted', {}, 'other-diagram');

            expect(deps.upsertShape).not.toHaveBeenCalled();
        });

        it('принимает ws:connected без изменения соединения и таймеров', async () => {
            const { deps, ws } = await setup();

            send(ws, 'ws:connected');

            expect(ws.readyState).toBe(WebSocket.OPEN);
            expect(ws.send).not.toHaveBeenCalled();
            expect(ws.close).not.toHaveBeenCalled();
            expect(deps.upsertShape).not.toHaveBeenCalled();

            // Таймеры не сброшены: первый ping приходит по расписанию через 60с
            vi.advanceTimersByTime(59999);
            expect(ws.send).not.toHaveBeenCalled();
            vi.advanceTimersByTime(1);
            expect(ws.send).toHaveBeenCalledTimes(1);
            expect(JSON.parse(ws.send.mock.calls[0][0])).toMatchObject({ type: 'ws:ping', diagramId: 'd1' });
        });

        it('обрабатывает ws:ping → отправляет ws:pong', async () => {
            const { ws } = await setup();

            send(ws, 'ws:ping');

            expect(ws.send).toHaveBeenCalledTimes(1);
            expect(JSON.parse(ws.send.mock.calls[0][0])).toEqual({
                type: 'ws:pong',
                diagramId: 'd1',
                timestamp: expect.any(Number),
                data: null,
            });
        });

        it('обрабатывает ws:pong → сбрасывает таймаут переподключения', async () => {
            const { deps, ws } = await setup();

            // Пинг запускает ожидание pong
            vi.advanceTimersByTime(60000);
            expect(ws.send).toHaveBeenCalledWith(expect.stringContaining('ws:ping'));

            // Понг приходит — таймаут сброшен, reconnect не происходит
            send(ws, 'ws:pong');

            vi.advanceTimersByTime(10000);

            // Не было close, heartbeat продолжает работать
            expect(ws.close).not.toHaveBeenCalled();
            expect(deps.wsFactory).toHaveBeenCalledTimes(1);
            vi.advanceTimersByTime(50000);
            expect(ws.send).toHaveBeenCalledTimes(2);
        });

        it('обрабатывает ws:pong без активного pongTimer', async () => {
            const { deps, ws } = await setup();

            send(ws, 'ws:pong');

            vi.advanceTimersByTime(10000);
            expect(ws.close).not.toHaveBeenCalled();
            expect(deps.wsFactory).toHaveBeenCalledTimes(1);
        });
        it('обрабатывает shape:upserted', async () => {
            const { deps, ws } = await setup();
            deps.mapShapeFromApi = vi.fn().mockReturnValue({ id: 'mapped-shape' });

            send(ws, 'shape:upserted', { id: 's1' });

            expect(deps.mapShapeFromApi).toHaveBeenCalledWith({ id: 's1' });
            expect(deps.applyRemoteUpdate).toHaveBeenCalledTimes(1);
            // upsertShape выполнен внутри applyRemoteUpdate (глушение автосейва)
            expect(deps.upsertShape).toHaveBeenCalledWith({ id: 'mapped-shape' });
            expect(deps.markShapeSaved).toHaveBeenCalledWith('mapped-shape');
            // Чужая правка инвалидирует undo-записи этой фигуры
            expect(deps.invalidateHistory).toHaveBeenCalledWith(['mapped-shape'], []);
        });

        it('shape:upserted: upsert внутри applyRemoteUpdate, затем markShapeSaved и invalidateHistory', async () => {
            const events: string[] = [];
            const { deps, ws } = await setup({
                applyRemoteUpdate: vi.fn((apply: () => void) => {
                    events.push('apply:start');
                    apply();
                    events.push('apply:end');
                }),
                upsertShape: vi.fn(() => {
                    events.push('upsertShape');
                    return null;
                }),
                markShapeSaved: vi.fn(() => {
                    events.push('markShapeSaved');
                }),
                invalidateHistory: vi.fn(() => {
                    events.push('invalidateHistory');
                }),
            });

            send(ws, 'shape:upserted', { id: 's1' });

            expect(events).toEqual(['apply:start', 'upsertShape', 'apply:end', 'markShapeSaved', 'invalidateHistory']);
            expect(deps.invalidateHistory).toHaveBeenCalledWith(['mapped'], []);
        });

        it('обрабатывает shape:deleted → вызывает removeShape', async () => {
            const { deps, ws } = await setup({
                getShapeById: vi.fn().mockReturnValue({ fabricGroup: 'grp' }),
            });

            send(ws, 'shape:deleted', 's1');

            expect(deps.getShapeById).toHaveBeenCalledWith('s1');
            expect(deps.applyRemoteUpdate).toHaveBeenCalledTimes(1);
            expect(deps.removeShape).toHaveBeenCalledWith('grp');
            expect(deps.markShapeDeleted).toHaveBeenCalledWith('s1');
            expect(deps.invalidateHistory).toHaveBeenCalledWith(['s1'], []);
        });

        it('shape:deleted → ничего если shape не найден', async () => {
            const { deps, ws } = await setup({
                getShapeById: vi.fn().mockReturnValue(undefined),
            });

            send(ws, 'shape:deleted', 'missing');

            expect(deps.removeShape).not.toHaveBeenCalled();
            // База сохранённого состояния чистится даже без локального шейпа
            expect(deps.markShapeDeleted).toHaveBeenCalledWith('missing');
        });

        it('обрабатывает connection:upserted', async () => {
            const { deps, ws } = await setup();

            send(ws, 'connection:upserted', { fid: 'a', tid: 'b' });

            expect(deps.mapConnectionFromApi).toHaveBeenCalledWith({ fid: 'a', tid: 'b' });
            expect(deps.upsertConnection).toHaveBeenCalledWith({
                fromShapeId: 'a',
                toShapeId: 'b',
            });
            expect(deps.markConnectionSaved).toHaveBeenCalledWith({
                fromShapeId: 'a',
                toShapeId: 'b',
            });
            expect(deps.invalidateHistory).toHaveBeenCalledWith([], ['a-b']);
        });

        it('connection:upserted: upsert внутри applyRemoteUpdate, затем markConnectionSaved и invalidateHistory', async () => {
            const events: string[] = [];
            const { deps, ws } = await setup({
                applyRemoteUpdate: vi.fn((apply: () => void) => {
                    events.push('apply:start');
                    apply();
                    events.push('apply:end');
                }),
                upsertConnection: vi.fn(() => {
                    events.push('upsertConnection');
                }),
                markConnectionSaved: vi.fn(() => {
                    events.push('markConnectionSaved');
                }),
                invalidateHistory: vi.fn(() => {
                    events.push('invalidateHistory');
                }),
            });

            send(ws, 'connection:upserted', { fid: 'a', tid: 'b' });

            expect(events).toEqual([
                'apply:start',
                'upsertConnection',
                'apply:end',
                'markConnectionSaved',
                'invalidateHistory',
            ]);
            expect(deps.invalidateHistory).toHaveBeenCalledWith([], ['a-b']);
        });

        it('обрабатывает connection:deleted', async () => {
            const events: string[] = [];
            const { deps, ws } = await setup({
                applyRemoteUpdate: vi.fn((apply: () => void) => {
                    events.push('applyRemoteUpdate:start');
                    apply();
                    events.push('applyRemoteUpdate:end');
                }),
                removeConnection: vi.fn(() => {
                    events.push('removeConnection');
                }),
            });

            send(ws, 'connection:deleted', { fid: 'a', tid: 'b' });

            expect(events).toEqual(['applyRemoteUpdate:start', 'removeConnection', 'applyRemoteUpdate:end']);
            expect(deps.removeConnection).toHaveBeenCalledWith({
                fromShapeId: 'a',
                toShapeId: 'b',
            });
            expect(deps.markConnectionDeleted).toHaveBeenCalledWith({
                fromShapeId: 'a',
                toShapeId: 'b',
            });
            expect(deps.invalidateHistory).toHaveBeenCalledWith([], ['a-b']);
        });

        it('не падает и не меняет соединение на невалидный JSON', async () => {
            const { deps, ws } = await setup();

            expect(() => ws.onmessage!({ data: '{invalid' } as MessageEvent)).not.toThrow();
            expect(ws.readyState).toBe(WebSocket.OPEN);
            expect(ws.send).not.toHaveBeenCalled();
            expect(ws.close).not.toHaveBeenCalled();
            expect(deps.upsertShape).not.toHaveBeenCalled();
        });

        it('игнорирует неизвестный тип сообщения', async () => {
            const { deps, ws } = await setup();

            expect(() => send(ws, 'mystery')).not.toThrow();
            expect(ws.readyState).toBe(WebSocket.OPEN);
            expect(ws.send).not.toHaveBeenCalled();
            expect(ws.close).not.toHaveBeenCalled();
            expect(deps.upsertShape).not.toHaveBeenCalled();
        });

        it('обрабатывает comment:added → вызывает commentBadgeIncrement', async () => {
            const { deps, ws } = await setup({
                getShapeById: vi.fn().mockReturnValue({ fabricGroup: 'grp' }),
            });

            send(ws, 'comment:added', 's1');

            expect(deps.getShapeById).toHaveBeenCalledWith('s1');
            expect(deps.commentBadgeIncrement).toHaveBeenCalledWith('grp', true);
        });

        it('comment:added → ничего если shape не найден', async () => {
            const { deps, ws } = await setup({
                getShapeById: vi.fn().mockReturnValue(undefined),
            });

            send(ws, 'comment:added', 'missing');

            expect(deps.commentBadgeIncrement).not.toHaveBeenCalled();
        });

        it('обрабатывает cursor:move', async () => {
            const { deps, ws } = await setup();

            send(ws, 'cursor:move', { userId: 'u1', username: 'alice', x: 100, y: 200 });

            expect(deps.updateCursors).toHaveBeenCalledTimes(1);
            const updater = vi.mocked(deps.updateCursors).mock.calls[0][0];
            const result = updater([]);
            expect(result).toEqual([{ user: { id: 'u1', userName: 'alice' }, x: 100, y: 200 }]);
        });

        it('cursor:move обновляет существующий курсор', async () => {
            const { deps, ws } = await setup();

            send(ws, 'cursor:move', { userId: 'u1', username: 'alice', x: 50, y: 60 });

            const updater = vi.mocked(deps.updateCursors).mock.calls[0][0];
            const existing: CursorData[] = [
                { user: { id: 'u1', userName: 'alice' }, x: 10, y: 20 },
                { user: { id: 'u2', userName: 'bob' }, x: 30, y: 40 },
            ];
            const result = updater(existing);

            expect(result).toHaveLength(2);
            expect(result[0]).toEqual({ user: { id: 'u1', userName: 'alice' }, x: 50, y: 60 });
            expect(result[1]).toEqual({ user: { id: 'u2', userName: 'bob' }, x: 30, y: 40 });
        });

        it('обрабатывает user:connected', async () => {
            const { deps, ws } = await setup();

            send(ws, 'user:connected', { id: 'u1', username: 'alice' });

            expect(deps.addOnlineUser).toHaveBeenCalledWith({ id: 'u1', userName: 'alice' });
        });

        it('обрабатывает user:disconnected', async () => {
            const { deps, ws } = await setup();

            send(ws, 'user:disconnected', { id: 'u1', username: 'alice' });

            expect(deps.removeOnlineUser).toHaveBeenCalledWith('u1');
        });

        it('user:disconnected убирает курсор участника', async () => {
            const { deps, ws } = await setup();
            const existing: CursorData[] = [
                { user: { id: 'u1', userName: 'alice' }, x: 10, y: 20 },
                { user: { id: 'u2', userName: 'bob' }, x: 30, y: 40 },
            ];

            send(ws, 'user:disconnected', { id: 'u1', username: 'alice' });

            const updater = vi.mocked(deps.updateCursors).mock.calls[0][0];
            expect(updater(existing)).toEqual([{ user: { id: 'u2', userName: 'bob' }, x: 30, y: 40 }]);
        });
    });
});
