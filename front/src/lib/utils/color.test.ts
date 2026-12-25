import { describe, it, expect } from 'vitest';
import { darkenColor, lightenColor, resolveColor } from './color';

describe('darkenColor', () => {
    it('должен инвертировать светло-серый в тёмно-серый', () => {
        // #808080 → L=50 → 100-50=50; s=0 → без насыщенности
        expect(darkenColor('#808080')).toBe('#7F7F7F');
    });

    it('должен превращать белый (L=100) в тёмно-серый c min-яркостью 8%', () => {
        expect(darkenColor('#FFFFFF')).toBe('#141414');
    });

    it('должен превращать чёрный (L=0) в белый', () => {
        expect(darkenColor('#000000')).toBe('#FFFFFF');
    });

    it('должен гасить насыщенность на 15 пунктов', () => {
        // #00FF00: H=120, S=100 → S=85; L=50 → L=50
        expect(darkenColor('#00FF00')).toBe('#13EC13');
    });

    it('должен возвращать transparent без изменений', () => {
        expect(darkenColor('transparent')).toBe('transparent');
    });

    it('должен возвращать невалидный цвет без изменений', () => {
        expect(darkenColor('not-a-color')).toBe('not-a-color');
        expect(darkenColor('#12345')).toBe('#12345');
        // '#12gggg' — длина 6, но не шестнадцатеричный: раньше parseInt молча
        // обрезал символы и принимал его как валидный цвет
        expect(darkenColor('#12gggg')).toBe('#12gggg');
    });

    it.each<{ name: string; input: string; expected: string }>([
        { name: '#RGB', input: '#F00', expected: '#EC1313' },
        { name: 'trim пробелов', input: '  #808080  ', expected: '#7F7F7F' },
        { name: 'без #', input: '808080', expected: '#7F7F7F' },
        { name: '#RGB в нижнем регистре', input: '#0f0', expected: '#13EC13' },
    ])('parseHex: $name', ({ input, expected }) => {
        expect(darkenColor(input)).toBe(expected);
    });

    it.each<{ input: string; expected: string }>([
        { input: '#0000FF', expected: '#1313EC' },
        { input: '#8000FF', expected: '#8013EC' },
        { input: '#00FFFF', expected: '#13ECEC' },
        { input: '#FF0080', expected: '#EC1380' },
    ])('граничные ветки max === bn / gn < bn: $input → $expected', ({ input, expected }) => {
        expect(darkenColor(input)).toBe(expected);
    });

    it.each<{ input: string; expected: string }>([
        // min > 0: d = max - min отличается от max + min
        { input: '#8080FF', expected: '#0A0A75' },
        // l === 0.5 (граница l > 0.5) с d != 1
        { input: '#FF0000', expected: '#EC1313' },
        // светлый цвет (l > 0.5), ветка s = d / (2 - max - min)
        { input: '#FFCCCC', expected: '#2F0404' },
        // тёмный цвет (l < 0.5), ветка s = d / (max + min)
        { input: '#330000', expected: '#FBD0D0' },
        // максимум — зелёный, r != b
        { input: '#00FF80', expected: '#13EC80' },
        // максимум — синий, g > 0 и d != 1
        { input: '#4080FF', expected: '#0E45B1' },
        // тёмный насыщенный: ln < 0.5 в hslToHex
        { input: '#800000', expected: '#F58989' },
        // светлый насыщенный: ln > 0.5 в hslToHex
        { input: '#FF8080', expected: '#750A0A' },
    ])('ветки rgbToHsl/hslToHex: $input → $expected', ({ input, expected }) => {
        expect(darkenColor(input)).toBe(expected);
    });
});

describe('lightenColor', () => {
    it('должен гасить насыщенность на 10 пунктов, слабее чем darkenColor', () => {
        expect(lightenColor('#00FF00')).toBe('#0DF20D');
    });

    it('должен превращать белый в тёмно-серый', () => {
        expect(lightenColor('#FFFFFF')).toBe('#141414');
    });

    it('должен превращать чёрный в белый', () => {
        expect(lightenColor('#000000')).toBe('#FFFFFF');
    });

    it('должен возвращать transparent без изменений', () => {
        expect(lightenColor('transparent')).toBe('transparent');
    });

    it.each<{ input: string; expected: string }>([
        { input: '#0000FF', expected: '#0D0DF2' },
        { input: '#8000FF', expected: '#800DF2' },
        { input: '#00FFFF', expected: '#0DF2F2' },
        { input: '#FF0080', expected: '#F20D80' },
    ])('граничные ветки max === bn / gn < bn: $input → $expected', ({ input, expected }) => {
        expect(lightenColor(input)).toBe(expected);
    });
});

describe('resolveColor', () => {
    it('в светлой теме возвращает цвет без изменений', () => {
        expect(resolveColor('#FF0000', false, 'fill')).toBe('#FF0000');
        expect(resolveColor('#00FF00', false, 'stroke')).toBe('#00FF00');
    });

    it('в тёмной теме для fill использует darkenColor', () => {
        expect(resolveColor('#00FF00', true, 'fill')).toBe('#13EC13');
    });

    it('в тёмной теме для stroke использует lightenColor', () => {
        expect(resolveColor('#00FF00', true, 'stroke')).toBe('#0DF20D');
    });

    it('fill и stroke в тёмной теме конвертируются по-разному', () => {
        // Для насыщенного цвета разница между darken (S-15) и lighten (S-10) видна
        expect(resolveColor('#00FF00', true, 'fill')).toBe('#13EC13');
        expect(resolveColor('#00FF00', true, 'stroke')).toBe('#0DF20D');
    });

    it('по умолчанию роль — fill', () => {
        expect(resolveColor('#00FF00', true)).toBe('#13EC13');
    });

    it('transparent остаётся transparent в тёмной теме', () => {
        expect(resolveColor('transparent', true, 'fill')).toBe('transparent');
        expect(resolveColor('transparent', true, 'stroke')).toBe('transparent');
    });

    it.each<{ input: string; fill: string; stroke: string }>([
        { input: '#0000FF', fill: '#1313EC', stroke: '#0D0DF2' },
        { input: '#8000FF', fill: '#8013EC', stroke: '#800DF2' },
        { input: '#00FFFF', fill: '#13ECEC', stroke: '#0DF2F2' },
    ])('синие/голубые оттенки ($input) конвертируются по ролям', ({ input, fill, stroke }) => {
        expect(resolveColor(input, true, 'fill')).toBe(fill);
        expect(resolveColor(input, true, 'stroke')).toBe(stroke);
    });
});
