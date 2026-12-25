import { describe, it, expect, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import { type Connection, connections } from '../stores';
import { connectionStoreManager } from './ConnectionStoreManager';
import { Group as FabricGroup } from 'fabric/es';

function group(name?: string): FabricGroup {
    return { name } as unknown as FabricGroup;
}

function connection(from: string, to: string, object: FabricGroup = group(`conn-${from}-${to}`)): Connection {
    return {
        fromElement: group(from),
        toElement: group(to),
        connectionObject: object,
    };
}

function storedPairs(): Array<[string | undefined, string | undefined]> {
    return get(connections).map((c) => [c.fromElement.name, c.toElement.name]);
}

describe('ConnectionStoreManager', () => {
    beforeEach(() => {
        connections.set([]);
    });

    it('add сохраняет связь и объект connectionObject', () => {
        const from = group('A');
        const to = group('B');
        const object = group('conn');

        connectionStoreManager.add(from, to, object);

        expect(get(connections)).toEqual([{ fromElement: from, toElement: to, connectionObject: object }]);
    });

    it.each<{
        name: string;
        initial: Connection[];
        shapeId: string;
        expected: Array<[string, string]>;
    }>([
        {
            name: 'находит по fromElement',
            initial: [connection('A', 'B')],
            shapeId: 'A',
            expected: [['A', 'B']],
        },
        {
            name: 'находит по toElement',
            initial: [connection('A', 'B')],
            shapeId: 'B',
            expected: [['A', 'B']],
        },
        {
            name: 'возвращает все связи фигуры',
            initial: [connection('A', 'B'), connection('A', 'C'), connection('D', 'E')],
            shapeId: 'A',
            expected: [
                ['A', 'B'],
                ['A', 'C'],
            ],
        },
        {
            name: 'возвращает пустой список, если фигуры нет в связях',
            initial: [connection('A', 'B')],
            shapeId: 'Z',
            expected: [],
        },
    ])('getByShapeId: $name', ({ initial, shapeId, expected }) => {
        connections.set(initial);

        expect(connectionStoreManager.getByShapeId(shapeId).map((c) => [c.fromElement.name, c.toElement.name])).toEqual(
            expected,
        );
    });

    it.each<{
        name: string;
        initial: Connection[];
        fromShapeId: string;
        toShapeId: string;
        expected: [string, string] | null;
    }>([
        {
            name: 'находит связь в прямом порядке',
            initial: [connection('A', 'B')],
            fromShapeId: 'A',
            toShapeId: 'B',
            expected: ['A', 'B'],
        },
        {
            name: 'находит связь в обратном порядке',
            initial: [connection('A', 'B')],
            fromShapeId: 'B',
            toShapeId: 'A',
            expected: ['A', 'B'],
        },
        {
            name: 'выбирает нужную пару среди нескольких',
            initial: [connection('A', 'B'), connection('A', 'C')],
            fromShapeId: 'C',
            toShapeId: 'A',
            expected: ['A', 'C'],
        },
        {
            name: 'возвращает null для отсутствующей пары',
            initial: [connection('A', 'B')],
            fromShapeId: 'X',
            toShapeId: 'Y',
            expected: null,
        },
    ])('getByShapeIds: $name', ({ initial, fromShapeId, toShapeId, expected }) => {
        connections.set(initial);

        const result = connectionStoreManager.getByShapeIds(fromShapeId, toShapeId);

        expect(result ? [result.fromElement.name, result.toElement.name] : null).toEqual(expected);
    });

    it('getByConnectionObject находит связь по объекту и возвращает undefined для чужого', () => {
        const object = group('conn-AB');
        const stored = connection('A', 'B', object);
        connections.set([stored]);

        expect(connectionStoreManager.getByConnectionObject(object)).toBe(stored);
        expect(connectionStoreManager.getByConnectionObject(group('other'))).toBeUndefined();
    });

    it.each<{
        name: string;
        initial: Connection[];
        shapeId: string;
        expected: Array<[string, string]>;
    }>([
        {
            name: 'удаляет связи, где фигура является fromElement',
            initial: [connection('A', 'B'), connection('C', 'D')],
            shapeId: 'A',
            expected: [['C', 'D']],
        },
        {
            name: 'удаляет связи, где фигура является toElement',
            initial: [connection('A', 'B'), connection('C', 'D')],
            shapeId: 'B',
            expected: [['C', 'D']],
        },
        {
            name: 'удаляет все связи фигуры',
            initial: [connection('A', 'B'), connection('A', 'C'), connection('D', 'E')],
            shapeId: 'A',
            expected: [['D', 'E']],
        },
        {
            name: 'не трогает связи без этого id',
            initial: [connection('A', 'B')],
            shapeId: 'Z',
            expected: [['A', 'B']],
        },
    ])('removeByShapeId: $name', ({ initial, shapeId, expected }) => {
        connections.set(initial);

        connectionStoreManager.removeByShapeId(shapeId);

        expect(storedPairs()).toEqual(expected);
    });

    it.each<{
        name: string;
        fromShapeId: string;
        toShapeId: string;
        expected: Array<[string, string]>;
    }>([
        {
            name: 'удаляет связь в прямом порядке',
            fromShapeId: 'A',
            toShapeId: 'B',
            expected: [['C', 'D']],
        },
        {
            name: 'удаляет связь в обратном порядке',
            fromShapeId: 'B',
            toShapeId: 'A',
            expected: [['C', 'D']],
        },
        {
            name: 'не удаляет чужую связь между теми же фигурами',
            fromShapeId: 'A',
            toShapeId: 'B',
            expected: [['C', 'D']],
        },
    ])('removeByShapeIds: $name', ({ fromShapeId, toShapeId, expected }) => {
        connections.set([connection('A', 'B'), connection('C', 'D')]);

        connectionStoreManager.removeByShapeIds(fromShapeId, toShapeId);

        expect(storedPairs()).toEqual(expected);
    });

    it('getByShapeIds не находит связь при совпадении только fromElement или только toElement', () => {
        connections.set([connection('A', 'C'), connection('C', 'B')]);

        expect(connectionStoreManager.getByShapeIds('A', 'B')).toBeNull();
    });

    it.each<{
        name: string;
        initial: Connection[];
        fromShapeId: string;
        toShapeId: string;
        expected: Array<[string, string]>;
    }>([
        {
            name: 'не удаляет связь с тем же fromElement, но другим toElement',
            initial: [connection('A', 'C')],
            fromShapeId: 'A',
            toShapeId: 'B',
            expected: [['A', 'C']],
        },
        {
            name: 'не удаляет связь с тем же toElement, но другим fromElement',
            initial: [connection('C', 'B')],
            fromShapeId: 'A',
            toShapeId: 'B',
            expected: [['C', 'B']],
        },
    ])('removeByShapeIds: $name', ({ initial, fromShapeId, toShapeId, expected }) => {
        connections.set(initial);

        connectionStoreManager.removeByShapeIds(fromShapeId, toShapeId);

        expect(storedPairs()).toEqual(expected);
    });

    it('removeByConnectionObject удаляет только указанную связь', () => {
        const object = group('conn-AB');
        connections.set([connection('A', 'B', object), connection('A', 'B', group('other'))]);

        connectionStoreManager.removeByConnectionObject(object);

        expect(get(connections).map((c) => c.connectionObject.name)).toEqual(['other']);
    });
});
