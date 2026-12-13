import { describe, it, expect } from 'vitest';
import { calcBoxLine, calcBoxText } from './calcBox';

describe('calcBoxText', () => {
    it.each<{ shapeHeight: number; textHeight: number; expectedTop: number }>([
        { shapeHeight: 100, textHeight: 20, expectedTop: -30 },
        { shapeHeight: 100, textHeight: 40, expectedTop: -20 },
        { shapeHeight: 200, textHeight: 20, expectedTop: -80 },
        { shapeHeight: 60, textHeight: 30, expectedTop: -5 },
    ])(
        'shapeHeight=$shapeHeight, textHeight=$textHeight → top=$expectedTop',
        ({ shapeHeight, textHeight, expectedTop }) => {
            expect(calcBoxText(shapeHeight, textHeight)).toBe(expectedTop);
        },
    );
});

describe('calcBoxLine', () => {
    it.each<{
        shapeWidth: number;
        shapeHeight: number;
        text: string;
        expectedLeft: { x: number; y: number };
        expectedRight: { x: number; y: number };
    }>([
        {
            shapeWidth: 100,
            shapeHeight: 100,
            text: 'одна строка',
            expectedLeft: { x: -50, y: -10 },
            expectedRight: { x: 50, y: -10 },
        },
        {
            shapeWidth: 200,
            shapeHeight: 100,
            text: 'первая\nвторая',
            expectedLeft: { x: -100, y: 10 },
            expectedRight: { x: 100, y: 10 },
        },
        {
            shapeWidth: 80,
            shapeHeight: 200,
            text: 'a\nb\nc',
            expectedLeft: { x: -40, y: -20 },
            expectedRight: { x: 40, y: -20 },
        },
        {
            shapeWidth: 60,
            shapeHeight: 40,
            text: 'x',
            expectedLeft: { x: -30, y: 20 },
            expectedRight: { x: 30, y: 20 },
        },
    ])('$shapeWidth×$shapeHeight, строк: $text', ({ shapeWidth, shapeHeight, text, expectedLeft, expectedRight }) => {
        const [left, right] = calcBoxLine(shapeWidth, shapeHeight, text);

        expect(left).toEqual(expectedLeft);
        expect(right).toEqual(expectedRight);
    });
});
