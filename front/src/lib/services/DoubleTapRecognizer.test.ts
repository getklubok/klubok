import { describe, expect, it } from 'vitest';
import { DoubleTapRecognizer } from './DoubleTapRecognizer';

type Point = { x: number; y: number };

describe('DoubleTapRecognizer', () => {
    const target = { id: 'image' };
    const otherTarget = { id: 'square' };

    // Момент первого отпускания: второй тап происходит на gap мс позже
    const firstUpAt = 1000;

    /** Тап по цели: нажатие и отпускание в одной точке. Возвращает результат отпускания. */
    function tap(recognizer: DoubleTapRecognizer, tapTarget: unknown, point: Point, now: number): unknown {
        recognizer.down(tapTarget, point);
        return recognizer.up(point, now);
    }

    describe('два тапа подряд', () => {
        interface TwoTapsCase {
            name: string;
            first: Point;
            second: Point;
            secondTarget: unknown;
            gap: number;
            expected: unknown;
        }

        it.each<TwoTapsCase>([
            {
                name: 'по одной цели распознаются',
                first: { x: 100, y: 200 },
                second: { x: 103, y: 197 },
                secondTarget: target,
                gap: 150,
                expected: target,
            },
            {
                name: 'распознаются на границе интервала (300 мс)',
                first: { x: 100, y: 200 },
                second: { x: 100, y: 200 },
                secondTarget: target,
                gap: 300,
                expected: target,
            },
            {
                name: 'распознаются, когда второй тап на границе допуска сдвига (10px)',
                first: { x: 100, y: 200 },
                second: { x: 106, y: 208 },
                secondTarget: target,
                gap: 100,
                expected: target,
            },
            {
                name: 'не распознаются медленнее интервала',
                first: { x: 100, y: 200 },
                second: { x: 100, y: 200 },
                secondTarget: target,
                gap: 301,
                expected: null,
            },
            {
                name: 'не распознаются, когда второй тап за пределами допуска сдвига (11px)',
                first: { x: 100, y: 200 },
                second: { x: 100, y: 211 },
                secondTarget: target,
                gap: 100,
                expected: null,
            },
            {
                name: 'не распознаются по разным целям',
                first: { x: 100, y: 200 },
                second: { x: 100, y: 200 },
                secondTarget: otherTarget,
                gap: 100,
                expected: null,
            },
        ])('$name', ({ first, second, secondTarget, gap, expected }) => {
            const recognizer = new DoubleTapRecognizer();

            tap(recognizer, target, first, firstUpAt);
            const result = tap(recognizer, secondTarget, second, firstUpAt + gap);

            expect(result).toBe(expected);
        });
    });

    it('первый тап сам по себе ничего не значит', () => {
        const recognizer = new DoubleTapRecognizer();

        expect(tap(recognizer, target, { x: 100, y: 200 }, firstUpAt)).toBeNull();
    });

    it('сдвиг пальца в пределах допуска не мешает тапу', () => {
        const recognizer = new DoubleTapRecognizer();
        tap(recognizer, target, { x: 100, y: 200 }, firstUpAt);

        recognizer.down(target, { x: 100, y: 200 });
        recognizer.move({ x: 105, y: 203 });
        recognizer.move({ x: 97, y: 202 });

        expect(recognizer.up({ x: 104, y: 204 }, firstUpAt + 100)).toBe(target);
    });

    it.each([
        { name: 'палец увели в сторону и отпустили', movedTo: { x: 120, y: 200 }, releasedAt: { x: 120, y: 200 } },
        {
            name: 'палец вернули на место, но успели увести дальше допуска',
            movedTo: { x: 120, y: 200 },
            releasedAt: { x: 100, y: 200 },
        },
        { name: 'палец увели без событий движения', movedTo: null, releasedAt: { x: 150, y: 200 } },
    ])('нажатие не тап, когда $name', ({ movedTo, releasedAt }) => {
        const recognizer = new DoubleTapRecognizer();

        recognizer.down(target, { x: 100, y: 200 });
        if (movedTo) recognizer.move(movedTo);

        expect(recognizer.up(releasedAt, firstUpAt)).toBeNull();
    });

    it.each([
        {
            name: 'перетаскиванием',
            interrupt: (recognizer: DoubleTapRecognizer) => {
                recognizer.down(target, { x: 100, y: 200 });
                recognizer.move({ x: 150, y: 200 });
                recognizer.up({ x: 150, y: 200 }, firstUpAt + 50);
            },
        },
        {
            name: 'нажатием, которое не отслеживалось (например, панорамирование)',
            interrupt: (recognizer: DoubleTapRecognizer) => {
                recognizer.up({ x: 100, y: 200 }, firstUpAt + 50);
            },
        },
    ])('жест прерывается $name между тапами', ({ interrupt }) => {
        const recognizer = new DoubleTapRecognizer();
        tap(recognizer, target, { x: 100, y: 200 }, firstUpAt);

        interrupt(recognizer);

        expect(tap(recognizer, target, { x: 100, y: 200 }, firstUpAt + 100)).toBeNull();
    });

    it('третий тап начинает новый жест, а не складывается со вторым', () => {
        const recognizer = new DoubleTapRecognizer();

        tap(recognizer, target, { x: 100, y: 200 }, firstUpAt);
        expect(tap(recognizer, target, { x: 100, y: 200 }, firstUpAt + 100)).toBe(target);
        expect(tap(recognizer, target, { x: 100, y: 200 }, firstUpAt + 200)).toBeNull();
        expect(tap(recognizer, target, { x: 100, y: 200 }, firstUpAt + 300)).toBe(target);
    });

    it('reset прерывает начатый жест', () => {
        const recognizer = new DoubleTapRecognizer();
        tap(recognizer, target, { x: 100, y: 200 }, firstUpAt);

        recognizer.reset();

        expect(tap(recognizer, target, { x: 100, y: 200 }, firstUpAt + 100)).toBeNull();
    });

    it('движение без нажатия ничего не делает', () => {
        const recognizer = new DoubleTapRecognizer();

        recognizer.move({ x: 100, y: 200 });

        expect(tap(recognizer, target, { x: 100, y: 200 }, firstUpAt)).toBeNull();
    });
});
