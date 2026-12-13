// @vitest-environment jsdom
import { describe, it, expect, vi, afterEach } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';

vi.mock('../Api', () => ({
    getAvatarUrl: (id: string, version = 0) =>
        version > 0 ? `/api/users/${id}/avatar?v=${version}` : `/api/users/${id}/avatar`,
}));

import UserAvatar from './UserAvatar.svelte';
import avatarColor from '../services/avatarColor';

type Mounted = {
    component: ReturnType<typeof mount>;
    target: HTMLElement;
};

const mounted: Mounted[] = [];

function mountAvatar(props: { id: string; name: string; size?: number; marginLeft?: number; version?: number }) {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(UserAvatar, { target, props });
    mounted.push({ component, target });
    flushSync();
    return { component, target };
}

function unmountAll() {
    for (const { component, target } of mounted.splice(0)) {
        unmount(component);
        target.remove();
    }
    document.body.innerHTML = '';
    flushSync();
}

describe('UserAvatar.svelte', () => {
    afterEach(() => {
        unmountAll();
    });

    it('показывает инициал, цвет и ссылку на аватар с версией', () => {
        const { target } = mountAvatar({ id: 'u1', name: 'alice', size: 40, marginLeft: -5, version: 3 });
        const root = target.querySelector<HTMLElement>('.user-avatar');

        expect(root?.textContent?.trim()).toBe('A');
        expect(root?.getAttribute('title')).toBe('alice');
        expect(root?.style.width).toBe('40px');
        expect(root?.style.height).toBe('40px');
        expect(root?.style.marginLeft).toBe('-5px');
        expect(root?.style.fontSize).toBe('18px');
        const expectedColor = document.createElement('div');
        expectedColor.style.backgroundColor = avatarColor('alice');
        expect(root?.style.backgroundColor).toBe(expectedColor.style.backgroundColor);
        expect(target.querySelector('img')?.getAttribute('src')).toBe('/api/users/u1/avatar?v=3');
    });

    it('без версии использует базовый URL и значения размера по умолчанию', () => {
        const { target } = mountAvatar({ id: 'u2', name: 'bob' });
        const root = target.querySelector<HTMLElement>('.user-avatar');

        expect(root?.textContent?.trim()).toBe('B');
        expect(root?.style.width).toBe('30px');
        expect(root?.style.fontSize).toBe('13.5px');
        expect(target.querySelector('img')?.getAttribute('src')).toBe('/api/users/u2/avatar');
    });

    it('заменяет битую картинку прозрачным пикселем', () => {
        const { target } = mountAvatar({ id: 'u1', name: 'alice' });
        const img = target.querySelector<HTMLImageElement>('img');
        expect(img).not.toBeNull();

        img?.dispatchEvent(new Event('error'));

        expect(img?.getAttribute('src')).toMatch(/^data:image\/gif;base64,/);
        expect(target.querySelector('.user-avatar')?.textContent?.trim()).toBe('A');
    });
});
