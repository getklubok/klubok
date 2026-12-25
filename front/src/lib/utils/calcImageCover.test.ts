import { describe, expect, it } from 'vitest';
import { calcImageCover, type ImageCover } from './calcImageCover';

describe('calcImageCover', () => {
    it.each<{
        name: string;
        imageWidth: number;
        imageHeight: number;
        frameWidth: number;
        frameHeight: number;
        expected: ImageCover;
    }>([
        {
            name: 'картинка шире рамки — обрезает бока',
            imageWidth: 1920,
            imageHeight: 1080,
            frameWidth: 300,
            frameHeight: 300,
            expected: { cropX: 420, cropY: 0, width: 1080, height: 1080, scale: 300 / 1080 },
        },
        {
            name: 'картинка выше рамки — обрезает верх и низ',
            imageWidth: 500,
            imageHeight: 1000,
            frameWidth: 320,
            frameHeight: 320,
            expected: { cropX: 0, cropY: 250, width: 500, height: 500, scale: 320 / 500 },
        },
        {
            name: 'пропорции совпадают — кропа нет',
            imageWidth: 1600,
            imageHeight: 900,
            frameWidth: 320,
            frameHeight: 180,
            expected: { cropX: 0, cropY: 0, width: 1600, height: 900, scale: 0.2 },
        },
        {
            name: 'рамка уже картинки — обрезает бока',
            imageWidth: 1600,
            imageHeight: 900,
            frameWidth: 400,
            frameHeight: 300,
            expected: { cropX: 200, cropY: 0, width: 1200, height: 900, scale: 400 / 1200 },
        },
        {
            name: 'нулевая рамка — масштаб 0',
            imageWidth: 1600,
            imageHeight: 900,
            frameWidth: 0,
            frameHeight: 300,
            expected: { cropX: 0, cropY: 0, width: 1600, height: 900, scale: 0 },
        },
        {
            name: 'нулевая высота рамки — масштаб 0',
            imageWidth: 1600,
            imageHeight: 900,
            frameWidth: 300,
            frameHeight: 0,
            expected: { cropX: 0, cropY: 0, width: 1600, height: 900, scale: 0 },
        },
        {
            name: 'нулевая высота картинки — масштаб 0',
            imageWidth: 1600,
            imageHeight: 0,
            frameWidth: 300,
            frameHeight: 300,
            expected: { cropX: 0, cropY: 0, width: 1600, height: 0, scale: 0 },
        },
        {
            name: 'нулевая ширина картинки — масштаб 0',
            imageWidth: 0,
            imageHeight: 900,
            frameWidth: 300,
            frameHeight: 300,
            expected: { cropX: 0, cropY: 0, width: 0, height: 900, scale: 0 },
        },
        {
            name: 'отрицательные размеры картинки — обнуляются',
            imageWidth: -100,
            imageHeight: -200,
            frameWidth: 300,
            frameHeight: 300,
            expected: { cropX: 0, cropY: 0, width: 0, height: 0, scale: 0 },
        },
        {
            name: 'отрицательная рамка — масштаб 0',
            imageWidth: 1600,
            imageHeight: 900,
            frameWidth: -300,
            frameHeight: 300,
            expected: { cropX: 0, cropY: 0, width: 1600, height: 900, scale: 0 },
        },
    ])('$name', ({ imageWidth, imageHeight, frameWidth, frameHeight, expected }) => {
        const actual = calcImageCover(imageWidth, imageHeight, frameWidth, frameHeight);

        expect(actual.cropX).toBeCloseTo(expected.cropX);
        expect(actual.cropY).toBeCloseTo(expected.cropY);
        expect(actual.width).toBeCloseTo(expected.width);
        expect(actual.height).toBeCloseTo(expected.height);
        expect(actual.scale).toBeCloseTo(expected.scale);
    });
});
