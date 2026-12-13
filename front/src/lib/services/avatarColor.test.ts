import { describe, it, expect } from 'vitest';
import avatarColor from './avatarColor';

describe('avatarColor', () => {
    it.each([
        ['user', '#36EBCB'],
        ['alice', '#899680'],
        ['bob', '#017DB5'],
        ['', '#000000'],
        ['User', '#285FEB'],
        ['john doe', '#A670A5'],
        ['user@domain.com', '#AD44EC'],
        ['пользователь', '#B48759'],
    ])('для %j возвращает зафиксированный цвет %s', (name, expected) => {
        expect(avatarColor(name)).toBe(expected);
    });

    it('должен возвращать одинаковый цвет для одинакового имени', () => {
        const result1 = avatarColor('alice');
        const result2 = avatarColor('alice');
        expect(result1).toBe(result2);
    });

    it('должен возвращать разные цвета для разных имён', () => {
        const result1 = avatarColor('alice');
        const result2 = avatarColor('bob');
        expect(result1).not.toBe(result2);
    });
});
