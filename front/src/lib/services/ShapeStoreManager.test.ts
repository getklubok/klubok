import { describe, it, expect } from 'vitest';
import type { Group as FabricGroup } from 'fabric/es';
import { ShapeStoreManager } from './ShapeStoreManager';
import type { ShapeElement } from '../stores';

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
        order: 'a0',
        ...overrides,
    };
}

function makeGroup(name?: string): FabricGroup {
    return { name } as unknown as FabricGroup;
}

function makeHarness(initial: ShapeElement[] = []) {
    let stored = [...initial];
    const manager = new ShapeStoreManager({
        updateShapes: (fn) => {
            stored = fn(stored);
        },
        getShapes: () => stored,
    });
    return { manager, shapes: () => stored };
}

describe('ShapeStoreManager', () => {
    it('add дописывает элемент к существующим', () => {
        const first = makeShape({ id: 's1' });
        const second = makeShape({ id: 's2' });
        const { manager, shapes } = makeHarness([first]);

        manager.add(second);

        expect(shapes()).toEqual([first, second]);
    });

    it.each<{ name: string; initial: ShapeElement[]; id: string; expected: ShapeElement | undefined }>([
        {
            name: 'находит элемент по id',
            initial: [makeShape({ id: 's1' })],
            id: 's1',
            expected: makeShape({ id: 's1' }),
        },
        {
            name: 'возвращает undefined для отсутствующего id',
            initial: [makeShape({ id: 's1' })],
            id: 'nope',
            expected: undefined,
        },
        { name: 'возвращает undefined для пустого store', initial: [], id: 's1', expected: undefined },
    ])('getById: $name', ({ initial, id, expected }) => {
        const { manager } = makeHarness(initial);

        expect(manager.getById(id)).toEqual(expected);
    });

    it('countByType считает только элементы указанного типа', () => {
        const { manager } = makeHarness([
            makeShape({ id: 's1', type: 'image' }),
            makeShape({ id: 's2', type: 'image' }),
            makeShape({ id: 's3', type: 'square' }),
        ]);

        expect(manager.countByType('image')).toBe(2);
        expect(manager.countByType('square')).toBe(1);
        expect(manager.countByType('box')).toBe(0);
    });

    it('update заменяет элемент по id и не трогает остальные', () => {
        const first = makeShape({ id: 's1', text: 'old' });
        const second = makeShape({ id: 's2' });
        const { manager, shapes } = makeHarness([first, second]);
        const updated = makeShape({ id: 's1', text: 'new' });

        manager.update(updated);

        expect(shapes()).toEqual([updated, second]);
        expect(shapes()[1]).toBe(second);
    });

    it('update ничего не делает для отсутствующего id', () => {
        const original = makeShape({ id: 's1' });
        const { manager, shapes } = makeHarness([original]);

        manager.update(makeShape({ id: 'missing' }));

        expect(shapes()).toEqual([original]);
    });

    it.each<{
        name: string;
        shapeGroupName: string | undefined;
        removedGroupName: string | undefined;
        expectedIds: string[];
    }>([
        {
            name: 'удаляет элемент с совпадающим именем fabricGroup',
            shapeGroupName: 'grp-1',
            removedGroupName: 'grp-1',
            expectedIds: [],
        },
        {
            name: 'не удаляет элемент с другим именем',
            shapeGroupName: 'grp-1',
            removedGroupName: 'grp-other',
            expectedIds: ['s1'],
        },
        {
            name: 'не удаляет неименованную группу при удалении именованной',
            shapeGroupName: undefined,
            removedGroupName: 'grp-1',
            expectedIds: ['s1'],
        },
        {
            name: 'не удаляет неименованную группу при удалении неименованной',
            shapeGroupName: undefined,
            removedGroupName: undefined,
            expectedIds: ['s1'],
        },
    ])('remove: $name', ({ shapeGroupName, removedGroupName, expectedIds }) => {
        const shape =
            shapeGroupName === undefined
                ? makeShape({ id: 's1', fabricGroup: undefined })
                : makeShape({ id: 's1', fabricGroup: makeGroup(shapeGroupName) });
        const { manager, shapes } = makeHarness([shape]);

        manager.remove(makeGroup(removedGroupName));

        expect(shapes().map((s) => s.id)).toEqual(expectedIds);
    });

    it.each<{ name: string; orders: string[]; expected: string | null }>([
        { name: 'пустой store — null', orders: [], expected: null },
        { name: 'один элемент — его order', orders: ['a0'], expected: 'a0' },
        { name: 'несколько элементов — максимальный order', orders: ['a2', 'a0', 'a1'], expected: 'a2' },
    ])('getMaxOrderKey: $name', ({ orders, expected }) => {
        const { manager } = makeHarness(orders.map((order, index) => makeShape({ id: `s${index}`, order })));

        expect(manager.getMaxOrderKey()).toBe(expected);
    });
});
