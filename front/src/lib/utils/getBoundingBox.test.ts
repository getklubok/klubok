import { describe, expect, it } from 'vitest';
import type { FabricObject } from 'fabric/es';
import { getBoundingBox } from './getBoundingBox';

function object(left: number, top: number, width: number, height: number): FabricObject {
    return { getBoundingRect: () => ({ left, top, width, height }) } as unknown as FabricObject;
}

// Детерминированный PRNG — seeded fuzz воспроизводим.
function mulberry32(seed: number): () => number {
    let state = seed;
    return () => {
        state = (state + 0x6d2b79f5) | 0;
        let t = Math.imul(state ^ (state >>> 15), 1 | state);
        t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
        return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
}

describe('getBoundingBox', () => {
    it.each<{
        name: string;
        rects: Array<[left: number, top: number, width: number, height: number]>;
        expected: { left: number; top: number; width: number; height: number };
    }>([
        {
            name: 'один объект',
            rects: [[10, 20, 100, 50]],
            expected: { left: 10, top: 20, width: 100, height: 50 },
        },
        {
            name: 'разные объекты — объединение',
            rects: [
                [10, 10, 20, 20],
                [50, 40, 30, 10],
            ],
            expected: { left: 10, top: 10, width: 70, height: 40 },
        },
        {
            name: 'объект внутри другого',
            rects: [
                [10, 10, 100, 100],
                [40, 40, 10, 10],
            ],
            expected: { left: 10, top: 10, width: 100, height: 100 },
        },
        {
            name: 'отрицательные координаты',
            rects: [
                [-30, -10, 10, 10],
                [0, 0, 10, 10],
            ],
            expected: { left: -30, top: -10, width: 40, height: 20 },
        },
        {
            name: 'пустой массив — нулевая рамка',
            rects: [],
            expected: { left: 0, top: 0, width: 0, height: 0 },
        },
    ])('$name', ({ rects, expected }) => {
        expect(getBoundingBox(rects.map(([l, t, w, h]) => object(l, t, w, h)))).toEqual(expected);
    });

    it('fuzz: рамка содержит все объекты и плотно к ним прилегает', () => {
        const rand = mulberry32(20261212);

        for (let i = 0; i < 1000; i++) {
            const count = 1 + Math.floor(rand() * 6);
            const rects = Array.from({ length: count }, () => [
                Math.floor(rand() * 200) - 100,
                Math.floor(rand() * 200) - 100,
                Math.floor(rand() * 100) + 1,
                Math.floor(rand() * 100) + 1,
            ]);
            const box = getBoundingBox(rects.map(([l, t, w, h]) => object(l, t, w, h)));

            expect(box.left).toBe(Math.min(...rects.map(([l]) => l)));
            expect(box.top).toBe(Math.min(...rects.map(([, t]) => t)));
            expect(box.left + box.width).toBe(Math.max(...rects.map(([l, , w]) => l + w)));
            expect(box.top + box.height).toBe(Math.max(...rects.map(([, t, , h]) => t + h)));
        }
    });
});
