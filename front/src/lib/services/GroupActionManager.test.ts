// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest';
import type { ShapeElement } from '../stores';

vi.mock('../services/CanvasManager', () => ({
    canvasManager: {
        upsertShape: vi.fn(),
        removeShape: vi.fn(),
        bringCursorsToFront: vi.fn(),
    },
}));
vi.mock('../services/TextEditorManager', () => ({ textEditorManager: { startEditing: vi.fn() } }));
vi.mock('../services/ShapeStoreManager', () => ({ shapeStoreManager: { getById: vi.fn() } }));
vi.mock('../utils/confirm', () => ({ confirm: vi.fn().mockResolvedValue(true) }));
vi.mock('./HistoryManager', () => ({ historyManager: { run: vi.fn((_name: string, fn: () => unknown) => fn()) } }));

vi.mock('../stores', () => ({
    commentsSelectedGroup: { set: vi.fn() },
    commentsShow: { set: vi.fn() },
    selectedObject: { update: vi.fn() },
}));

import { GroupActionManager, type GroupActionManagerDependencies } from './GroupActionManager';
import { commentsSelectedGroup, commentsShow, selectedObject } from '../stores';
import { canvasManager } from '../services/CanvasManager';
import { textEditorManager } from '../services/TextEditorManager';
import { shapeStoreManager } from '../services/ShapeStoreManager';
import { historyManager } from './HistoryManager';
import { confirm as confirmMock } from '../utils/confirm';

function makeFabricGroup(overrides: Record<string, unknown> = {}): import('fabric/es').Group {
    return {
        type: 'group',
        name: 'shape-1',
        ...overrides,
    } as import('fabric/es').Group;
}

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
        order: 'old-order',
        ...overrides,
    };
}

function makeDeps(overrides: Partial<GroupActionManagerDependencies> = {}): GroupActionManagerDependencies {
    return {
        upsertShape: vi.fn(),
        removeShape: vi.fn(),
        startEditing: vi.fn(),
        getShapeById: vi.fn(),
        createId: () => 'new-id',
        calculateOrderKey: vi.fn().mockReturnValue('new-order-key'),
        isShapeGroup: vi.fn((obj: import('fabric/es').Group) => {
            return Boolean(obj && obj.type === 'group' && obj.name);
        }),
        confirm: vi.fn().mockResolvedValue(true),
        bringCursorsToFront: vi.fn(),
        runHistory: vi.fn((_name: string, fn: () => unknown) =>
            fn(),
        ) as unknown as GroupActionManagerDependencies['runHistory'],
        ...overrides,
    };
}

describe('GroupActionManager', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        vi.mocked(selectedObject.update).mockImplementation((fn) => fn(null) as never);
    });

    describe('startEditing', () => {
        it('вызывает deps.startEditing если объект валиден', () => {
            const startEditing = vi.fn();
            const deps = makeDeps({ startEditing });
            const manager = new GroupActionManager(deps);
            const group = makeFabricGroup();

            manager.startEditing(group);

            expect(startEditing).toHaveBeenCalledWith(group);
        });

        it('не делает ничего если isShapeGroup возвращает false', () => {
            const startEditing = vi.fn();
            const deps = makeDeps({ startEditing, isShapeGroup: vi.fn().mockReturnValue(false) });
            const manager = new GroupActionManager(deps);

            manager.startEditing(makeFabricGroup());

            expect(startEditing).not.toHaveBeenCalled();
        });
    });

    describe('showComments', () => {
        it('устанавливает commentsSelectedGroup и показывает комментарии', () => {
            const deps = makeDeps();
            const manager = new GroupActionManager(deps);
            const group = makeFabricGroup();

            manager.showComments(group);

            expect(commentsSelectedGroup.set).toHaveBeenCalledWith(group);
            expect(commentsShow.set).toHaveBeenCalledWith(true);
        });

        it('не делает ничего если объект невалиден', () => {
            const deps = makeDeps({ isShapeGroup: vi.fn().mockReturnValue(false) });
            const manager = new GroupActionManager(deps);

            manager.showComments({} as import('fabric/es').Group);

            expect(commentsSelectedGroup.set).not.toHaveBeenCalled();
            expect(commentsShow.set).not.toHaveBeenCalled();
        });
    });

    describe('cloneObject', () => {
        it('клонирует объект со смещением от координат shape, а не группы', async () => {
            const confirm = vi.fn().mockResolvedValue(true);
            const calculateOrderKey = vi.fn().mockReturnValue('new-order-key');
            const clonedGroup = makeFabricGroup({ name: 'cloned-id' });
            const upsertShape = vi.fn().mockReturnValue(clonedGroup);
            const bringCursorsToFront = vi.fn();
            const deps = makeDeps({
                createId: () => 'cloned-id',
                confirm,
                calculateOrderKey,
                upsertShape,
                bringCursorsToFront,
            });
            const manager = new GroupActionManager(deps);
            const selectedEl = { order: 'original-order' } as { order: string };
            vi.mocked(selectedObject.update).mockImplementation((fn) => fn(selectedEl as never) as never);

            const originalGroup = makeFabricGroup({ name: 'shape-1', left: 10, top: 20 });
            const shape = makeShape({
                id: 'shape-1',
                left: 100,
                top: 200,
                order: 'original-order',
            });
            vi.mocked(deps.getShapeById).mockReturnValue(shape);

            const mockCanvas = {
                getObjects: vi.fn().mockReturnValue([makeFabricGroup({ name: 'other', order: 'a0' })]),
                bringObjectToFront: vi.fn(),
                setActiveObject: vi.fn(),
                requestRenderAll: vi.fn(),
            };
            originalGroup.canvas = mockCanvas as unknown as import('fabric/es').Canvas;

            await manager.cloneObject(originalGroup);

            expect(confirm).toHaveBeenCalledWith({ message: 'Клонировать объект?' });
            expect(calculateOrderKey).toHaveBeenCalledWith('a0', null);
            expect(deps.runHistory).toHaveBeenCalledWith('clone-shape', expect.any(Function));
            expect(upsertShape).toHaveBeenCalledWith(
                expect.objectContaining({
                    id: 'cloned-id',
                    left: 120,
                    top: 220,
                    order: 'new-order-key',
                }),
            );
            expect(clonedGroup.order).toBe('new-order-key');
            expect(selectedObject.update).toHaveBeenCalledWith(expect.any(Function));
            expect(selectedEl.order).toBe('new-order-key');
            expect(mockCanvas.bringObjectToFront).toHaveBeenCalledWith(clonedGroup);
            expect(mockCanvas.setActiveObject).toHaveBeenCalledWith(clonedGroup);
            expect(mockCanvas.requestRenderAll).toHaveBeenCalled();
            expect(bringCursorsToFront).toHaveBeenCalled();
        });

        it('после клонирования поднимает курсоры других участников наверх', async () => {
            const bringCursorsToFront = vi.fn();
            const deps = makeDeps({
                createId: () => 'cloned-id',
                upsertShape: vi.fn().mockReturnValue(makeFabricGroup({ name: 'cloned-id' })),
                bringCursorsToFront,
            });
            const manager = new GroupActionManager(deps);

            const originalGroup = makeFabricGroup({ name: 'shape-1', left: 10, top: 20 });
            vi.mocked(deps.getShapeById).mockReturnValue(
                makeShape({ id: 'shape-1', left: 10, top: 20, order: 'original-order' }),
            );

            const mockCanvas = {
                getObjects: vi.fn().mockReturnValue([makeFabricGroup({ name: 'other' })]),
                bringObjectToFront: vi.fn(),
                setActiveObject: vi.fn(),
                requestRenderAll: vi.fn(),
            };
            originalGroup.canvas = mockCanvas as unknown as import('fabric/es').Canvas;

            await manager.cloneObject(originalGroup);

            expect(bringCursorsToFront).toHaveBeenCalled();
        });

        it('не клонирует если пользователь отменил', async () => {
            const confirm = vi.fn().mockResolvedValue(false);
            const deps = makeDeps({ confirm });
            const manager = new GroupActionManager(deps);
            const group = makeFabricGroup();

            await manager.cloneObject(group);

            expect(confirm).toHaveBeenCalled();
            expect(deps.upsertShape).not.toHaveBeenCalled();
        });

        it('ничего не делает если объект невалиден', async () => {
            const confirm = vi.fn();
            const deps = makeDeps({ confirm, isShapeGroup: vi.fn().mockReturnValue(false) });
            const manager = new GroupActionManager(deps);

            await manager.cloneObject({} as import('fabric/es').Group);

            expect(confirm).not.toHaveBeenCalled();
        });

        it('ничего не делает если shape не найден в store', async () => {
            const deps = makeDeps();
            const manager = new GroupActionManager(deps);
            const group = makeFabricGroup({ name: 'missing' });
            group.canvas = {
                getObjects: vi.fn().mockReturnValue([]),
            } as unknown as import('fabric/es').Canvas;

            vi.mocked(deps.getShapeById).mockReturnValue(undefined);

            await manager.cloneObject(group);

            expect(deps.confirm).toHaveBeenCalled();
            expect(deps.upsertShape).not.toHaveBeenCalled();
        });

        it('клонирует при пустом списке объектов canvas', async () => {
            const calculateOrderKey = vi.fn().mockReturnValue('new-order-key');
            const upsertShape = vi.fn().mockReturnValue(makeFabricGroup({ name: 'cloned-id' }));
            const deps = makeDeps({ createId: () => 'cloned-id', calculateOrderKey, upsertShape });
            const manager = new GroupActionManager(deps);
            vi.mocked(deps.getShapeById).mockReturnValue(makeShape({ id: 'shape-1', left: 10, top: 20 }));

            const originalGroup = makeFabricGroup({ name: 'shape-1', left: 10, top: 20 });
            const mockCanvas = {
                getObjects: vi.fn().mockReturnValue([]),
                bringObjectToFront: vi.fn(),
                setActiveObject: vi.fn(),
                requestRenderAll: vi.fn(),
            };
            originalGroup.canvas = mockCanvas as unknown as import('fabric/es').Canvas;

            await manager.cloneObject(originalGroup);

            expect(calculateOrderKey).toHaveBeenCalledWith(null, null);
            expect(upsertShape).toHaveBeenCalledWith(
                expect.objectContaining({ id: 'cloned-id', order: 'new-order-key' }),
            );
            expect(mockCanvas.setActiveObject).toHaveBeenCalled();
        });

        it('не делает ничего если upsertShape вернул null', async () => {
            const upsertShape = vi.fn().mockReturnValue(null);
            const deps = makeDeps({ upsertShape });
            const manager = new GroupActionManager(deps);

            const group = makeFabricGroup({ name: 'shape-1' });
            vi.mocked(deps.getShapeById).mockReturnValue(makeShape());

            const mockCanvas = {
                getObjects: vi.fn().mockReturnValue([makeFabricGroup()]),
                bringObjectToFront: vi.fn(),
                setActiveObject: vi.fn(),
                requestRenderAll: vi.fn(),
            };
            group.canvas = mockCanvas as unknown as import('fabric/es').Canvas;

            await manager.cloneObject(group);

            expect(upsertShape).toHaveBeenCalled();
            expect(mockCanvas.bringObjectToFront).not.toHaveBeenCalled();
            expect(mockCanvas.setActiveObject).not.toHaveBeenCalled();
            expect(mockCanvas.requestRenderAll).not.toHaveBeenCalled();
        });

        it('не падает и ничего не клонирует если у объекта нет canvas', async () => {
            const deps = makeDeps();
            const manager = new GroupActionManager(deps);
            const group = makeFabricGroup({ name: 'shape-1' });
            vi.mocked(deps.getShapeById).mockReturnValue(makeShape());

            await expect(manager.cloneObject(group)).resolves.toBeUndefined();

            expect(deps.getShapeById).toHaveBeenCalledWith('shape-1');
            expect(deps.upsertShape).not.toHaveBeenCalled();
            expect(deps.bringCursorsToFront).not.toHaveBeenCalled();
        });
    });

    describe('deleteObject', () => {
        it('удаляет объект после подтверждения', async () => {
            const confirm = vi.fn().mockResolvedValue(true);
            const deps = makeDeps({ confirm });
            const manager = new GroupActionManager(deps);
            const group = makeFabricGroup();

            await manager.deleteObject(group);

            expect(confirm).toHaveBeenCalledWith({
                message: 'Вы уверены, что хотите удалить объект?',
            });
            expect(deps.runHistory).toHaveBeenCalledWith('delete-shape', expect.any(Function));
            expect(deps.removeShape).toHaveBeenCalledWith(group);
        });

        it('не удаляет если пользователь отменил', async () => {
            const confirm = vi.fn().mockResolvedValue(false);
            const deps = makeDeps({ confirm });
            const manager = new GroupActionManager(deps);
            const group = makeFabricGroup();

            await manager.deleteObject(group);

            expect(deps.removeShape).not.toHaveBeenCalled();
            expect(deps.runHistory).not.toHaveBeenCalled();
        });

        it('ничего не делает если объект невалиден', async () => {
            const deps = makeDeps({ isShapeGroup: vi.fn().mockReturnValue(false) });
            const manager = new GroupActionManager(deps);

            await manager.deleteObject({} as import('fabric/es').Group);

            expect(deps.confirm).not.toHaveBeenCalled();
            expect(deps.removeShape).not.toHaveBeenCalled();
            expect(deps.runHistory).not.toHaveBeenCalled();
        });
    });
    describe('defaultDeps', () => {
        it('smoke: публичные методы работают через production-зависимости', async () => {
            vi.mocked(confirmMock).mockResolvedValue(true);
            const manager = new GroupActionManager();
            const group = makeFabricGroup({ name: 'shape-1', left: 10, top: 20 });
            const shape = makeShape({ id: 'shape-1', left: 100, top: 200, order: 'old-order' });
            const cloned = makeFabricGroup({ name: 'cloned-id' });
            const canvas = {
                getObjects: vi.fn().mockReturnValue([makeFabricGroup({ name: 'other', order: 'a0' })]),
                bringObjectToFront: vi.fn(),
                setActiveObject: vi.fn(),
                requestRenderAll: vi.fn(),
            };
            group.canvas = canvas as unknown as import('fabric/es').Canvas;
            vi.mocked(shapeStoreManager.getById).mockReturnValue(shape);
            vi.mocked(canvasManager.upsertShape).mockReturnValue(cloned);

            manager.startEditing(group);
            expect(textEditorManager.startEditing).toHaveBeenCalledWith(group);

            manager.showComments(group);
            expect(commentsSelectedGroup.set).toHaveBeenCalledWith(group);
            expect(commentsShow.set).toHaveBeenCalledWith(true);

            await manager.cloneObject(group);
            expect(canvasManager.upsertShape).toHaveBeenCalledWith(
                expect.objectContaining({ id: expect.any(String), left: 120, top: 220 }),
            );
            expect(historyManager.run).toHaveBeenCalledWith('clone-shape', expect.any(Function));
            expect(canvasManager.bringCursorsToFront).toHaveBeenCalled();

            await manager.deleteObject(group);
            expect(canvasManager.removeShape).toHaveBeenCalledWith(group);
            expect(historyManager.run).toHaveBeenCalledWith('delete-shape', expect.any(Function));
        });
    });

    it('cloneObject передаёт пустое имя, если у группы нет name', async () => {
        const getShapeById = vi.fn().mockReturnValue(undefined);
        const deps = makeDeps({
            getShapeById,
            isShapeGroup: vi.fn().mockReturnValue(true),
        });
        const manager = new GroupActionManager(deps);

        await manager.cloneObject(makeFabricGroup({ name: '' }));

        expect(getShapeById).toHaveBeenCalledWith('');
    });
});
