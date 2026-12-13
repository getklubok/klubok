// @vitest-environment jsdom
import { describe, it, expect, vi, afterEach } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import Alert from './Alert.svelte';

const mounted: { component: ReturnType<typeof mount>; target: HTMLElement }[] = [];

function mountAlert() {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(Alert, { target });
    mounted.push({ component, target });
    flushSync();
    return { component, target };
}

afterEach(() => {
    for (const { component, target } of mounted.splice(0)) {
        unmount(component);
        target.remove();
    }
    document.body.innerHTML = '';
    vi.restoreAllMocks();
});

describe('Alert.svelte', () => {
    it('показывает алерт по show-alert и снимает обработчик при уничтожении', () => {
        const addSpy = vi.spyOn(window, 'addEventListener');
        const removeSpy = vi.spyOn(window, 'removeEventListener');
        const { component, target } = mountAlert();

        const alertCall = addSpy.mock.calls.find(([type]) => type === 'show-alert');
        expect(alertCall).toBeDefined();

        window.dispatchEvent(new CustomEvent('show-alert', { detail: { message: 'Привет', title: 'Заголовок' } }));
        flushSync();
        expect(target.querySelector('.alert')?.textContent).toContain('Привет');

        unmount(component);
        mounted.splice(0, 1);
        target.remove();
        flushSync();

        expect(removeSpy).toHaveBeenCalledWith('show-alert', alertCall?.[1]);
    });
});
