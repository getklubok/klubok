// @vitest-environment jsdom
import { describe, it, expect, afterEach } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import ActivationScreen from './ActivationScreen.svelte';

type Mounted = {
    component: ReturnType<typeof mount>;
    target: HTMLElement;
};

const mounted: Mounted[] = [];

function mountScreen() {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(ActivationScreen, { target });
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

describe('ActivationScreen.svelte', () => {
    afterEach(() => {
        unmountAll();
    });

    it('показывает инструкцию проверить почту', () => {
        const { target } = mountScreen();

        expect(target.querySelector('.card-title')?.textContent).toBe('Активация аккаунта');
        expect(target.textContent).toContain('перейдите по ссылке');
        expect(target.textContent).toContain('отправленной на вашу почту');
        expect(target.querySelector('.alert-info')?.textContent).toContain('Проверьте почту');
        expect(target.querySelector('.alert-info')?.textContent).toContain('Мы отправили письмо');
    });
});
