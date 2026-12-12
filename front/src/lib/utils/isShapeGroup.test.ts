import { describe, expect, it } from 'vitest';
import { isShapeGroup } from './isShapeGroup';

describe('isShapeGroup', () => {
    it.each<{
        name: string;
        target: unknown;
        expected: boolean;
    }>([
        { name: 'группа с именем', target: { type: 'group', name: 'square-1' }, expected: true },
        { name: 'группа без имени', target: { type: 'group', name: '' }, expected: false },
        { name: 'группа с null-именем', target: { type: 'group', name: null }, expected: false },
        { name: 'группа без поля name', target: { type: 'group' }, expected: false },
        { name: 'не группа с именем', target: { type: 'path', name: 'arrow-1' }, expected: false },
        { name: 'undefined', target: undefined, expected: false },
        { name: 'null', target: null, expected: false },
    ])('$name', ({ target, expected }) => {
        expect(isShapeGroup(target)).toBe(expected);
    });
});
