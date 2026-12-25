import { describe, expect, it, vi } from 'vitest';
import { calculateOrderKey, sortByOrderKey } from './orderKey';

describe('calculateOrderKey', () => {
    it.each<{
        name: string;
        before: string | null;
        after: string | null;
        expected?: string;
    }>([
        { name: 'пустой список', before: null, after: null, expected: 'a0' },
        { name: 'в начало списка', before: null, after: 'a0' },
        { name: 'в конец списка', before: 'a0', after: null },
        { name: 'между соседями', before: 'a0', after: 'a1' },
    ])('$name: ключ строго между соседями', ({ before, after, expected }) => {
        const key = calculateOrderKey(before, after);

        expect(typeof key).toBe('string');
        if (expected !== undefined) expect(key).toBe(expected);
        if (before !== null) expect(key > before).toBe(true);
        if (after !== null) expect(key < after).toBe(true);
    });

    it('последовательная генерация даёт строго возрастающие уникальные ключи', () => {
        const keys: string[] = [];
        let prev: string | null = null;
        for (let i = 0; i < 50; i++) {
            prev = calculateOrderKey(prev, null);
            keys.push(prev);
        }

        expect(keys).toEqual([...keys].sort());
        expect(new Set(keys).size).toBe(keys.length);
    });
});

describe('sortByOrderKey', () => {
    it.each<{
        name: string;
        orders: string[];
        expected: string[];
    }>([
        { name: 'уже отсортировано', orders: ['a0', 'a1', 'a2'], expected: ['a0', 'a1', 'a2'] },
        { name: 'в обратном порядке', orders: ['a2', 'a1', 'a0'], expected: ['a0', 'a1', 'a2'] },
        { name: 'перемешано', orders: ['a1', 'a2', 'a0'], expected: ['a0', 'a1', 'a2'] },
        { name: 'пустой список', orders: [], expected: [] },
    ])('$name', ({ orders, expected }) => {
        const items = orders.map((order) => ({ order }));

        expect(sortByOrderKey(items).map((item) => item.order)).toEqual(expected);
        // Исходный массив не мутируется
        expect(items.map((item) => item.order)).toEqual(orders);
    });

    it('сохраняет исходный порядок элементов с одинаковым order', () => {
        const items = [
            { order: 'a0', id: 1 },
            { order: 'a0', id: 2 },
            { order: 'a0', id: 3 },
        ];

        expect(sortByOrderKey(items).map((item) => item.id)).toEqual([1, 2, 3]);
    });

    it('компаратор считает элементы с одинаковым order равными', () => {
        const sortSpy = vi.spyOn(Array.prototype, 'sort');
        sortByOrderKey([{ order: 'a0' }, { order: 'a0' }]);
        const comparator = sortSpy.mock.calls[0]?.[0] as (a: { order: string }, b: { order: string }) => number;
        sortSpy.mockRestore();

        expect(comparator({ order: 'a0' }, { order: 'a0' })).toBe(0);
    });
});
