// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

const { mocks } = vi.hoisted(() => ({
    mocks: {
        autoSaveService: {
            applyRemoteUpdate: vi.fn((fn: () => void) => fn()),
            markShapeSaved: vi.fn(),
            markShapeDeleted: vi.fn(),
            markConnectionSaved: vi.fn(),
            markConnectionDeleted: vi.fn(),
        },
        canvasManager: {
            upsertShape: vi.fn(),
            removeShape: vi.fn(),
            upsertConnection: vi.fn(),
            removeConnection: vi.fn(),
        },
        commentBadgeManager: { increment: vi.fn() },
        historyManager: { invalidateEntities: vi.fn() },
        onlineUserStoreManager: { add: vi.fn(), remove: vi.fn() },
        shapeStoreManager: { getById: vi.fn() },
        cursors: { update: vi.fn() },
    },
}));

vi.mock('./AutoSaveService', () => ({ autoSaveService: mocks.autoSaveService }));
vi.mock('./CanvasManager', () => ({ canvasManager: mocks.canvasManager }));
vi.mock('./CommentBadgeManager', () => ({ commentBadgeManager: mocks.commentBadgeManager }));
vi.mock('./HistoryManager', () => ({ historyManager: mocks.historyManager }));
vi.mock('./OnlineUserStoreManager', () => ({ onlineUserStoreManager: mocks.onlineUserStoreManager }));
vi.mock('./ShapeStoreManager', () => ({ shapeStoreManager: mocks.shapeStoreManager }));
vi.mock('../stores', () => ({ cursors: mocks.cursors }));
vi.mock('./mapper', () => ({
    mapShapeFromApi: vi.fn((s: { id: string }) => ({ id: `mapped-${s.id}` })),
    mapConnectionFromApi: vi.fn((c: { fid: string; tid: string }) => ({
        fromShapeId: c.fid,
        toShapeId: c.tid,
    })),
}));
vi.mock('./logger', () => ({
    default: { info: vi.fn(), log: vi.fn(), error: vi.fn(), warn: vi.fn() },
}));

import { WebSocketManager } from './WebSocketManager';

class MockWebSocket {
    static CONNECTING = 0;
    static OPEN = 1;
    static CLOSING = 2;
    static CLOSED = 3;
    static instances: MockWebSocket[] = [];

    readyState = MockWebSocket.OPEN;
    sent: string[] = [];
    onopen: ((ev: Event) => void) | null = null;
    onclose: ((ev: CloseEvent) => void) | null = null;
    onmessage: ((ev: MessageEvent) => void) | null = null;
    close = vi.fn();

    constructor(public url: string) {
        MockWebSocket.instances.push(this);
    }

    send(data: string) {
        this.sent.push(data);
    }
}

function message(type: string, data: unknown = null, diagramId = 'd1') {
    return { data: JSON.stringify({ type, diagramId, timestamp: 1, data }) } as MessageEvent;
}

describe('WebSocketManager defaultDeps', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        MockWebSocket.instances = [];
        vi.useFakeTimers();
        vi.stubGlobal('WebSocket', MockWebSocket);
        vi.stubEnv('VITE_WEBSOCKET_BASE_URL', 'ws://test');
        mocks.shapeStoreManager.getById.mockReturnValue({ fabricGroup: 'group-1' });
    });

    afterEach(() => {
        vi.useRealTimers();
        vi.unstubAllGlobals();
        vi.unstubAllEnvs();
    });

    it('создаёт сокет и применяет все события через production-зависимости', () => {
        const manager = new WebSocketManager();

        manager.connect('d1');

        expect(MockWebSocket.instances).toHaveLength(1);
        const ws = MockWebSocket.instances[0];
        expect(ws.url).toContain('?diagramID=d1');

        ws.onopen!(new Event('open'));

        ws.onmessage!(message('ws:connected'));
        ws.onmessage!(message('ws:ping'));
        ws.onmessage!(message('ws:pong'));
        ws.onmessage!(message('shape:upserted', { id: 's1' }));
        ws.onmessage!(message('shape:deleted', 's1'));
        ws.onmessage!(message('connection:upserted', { fid: 'a', tid: 'b' }));
        ws.onmessage!(message('connection:deleted', { fid: 'a', tid: 'b' }));
        ws.onmessage!(message('comment:added', 's1'));
        ws.onmessage!(message('cursor:move', { userId: 'u1', username: 'alice', x: 1, y: 2 }));
        ws.onmessage!(message('user:connected', { id: 'u1', username: 'alice' }));
        ws.onmessage!(message('user:disconnected', { id: 'u1', username: 'alice' }));

        expect(JSON.parse(ws.sent[0])).toMatchObject({ type: 'ws:pong', diagramId: 'd1' });
        expect(mocks.canvasManager.upsertShape).toHaveBeenCalledWith({ id: 'mapped-s1' });
        expect(mocks.canvasManager.removeShape).toHaveBeenCalledWith('group-1');
        expect(mocks.canvasManager.upsertConnection).toHaveBeenCalledWith({ fromShapeId: 'a', toShapeId: 'b' });
        expect(mocks.canvasManager.removeConnection).toHaveBeenCalledWith({ fromShapeId: 'a', toShapeId: 'b' });
        expect(mocks.autoSaveService.applyRemoteUpdate).toHaveBeenCalled();
        expect(mocks.autoSaveService.markShapeSaved).toHaveBeenCalledWith('mapped-s1');
        expect(mocks.autoSaveService.markShapeDeleted).toHaveBeenCalledWith('s1');
        expect(mocks.autoSaveService.markConnectionSaved).toHaveBeenCalledWith({
            fromShapeId: 'a',
            toShapeId: 'b',
        });
        expect(mocks.autoSaveService.markConnectionDeleted).toHaveBeenCalledWith({
            fromShapeId: 'a',
            toShapeId: 'b',
        });
        expect(mocks.historyManager.invalidateEntities).toHaveBeenCalledWith(['mapped-s1'], []);
        expect(mocks.commentBadgeManager.increment).toHaveBeenCalledWith('group-1', true);
        expect(mocks.cursors.update).toHaveBeenCalled();
        expect(mocks.onlineUserStoreManager.add).toHaveBeenCalledWith({ id: 'u1', userName: 'alice' });
        expect(mocks.onlineUserStoreManager.remove).toHaveBeenCalledWith('u1');
    });

    it('getBaseUrl в production возвращает wss-адрес текущего хоста', () => {
        vi.stubEnv('DEV', false);

        const manager = new WebSocketManager();
        manager.connect('d2');

        expect(MockWebSocket.instances[0].url).toBe(`wss://${location.host}/ws?diagramID=d2`);
    });
});
