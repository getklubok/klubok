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
    it('отображает title и type, а для строкового detail — type info', () => {
        const { target } = mountAlert();

        window.dispatchEvent(
            new CustomEvent('show-alert', { detail: { message: 'm', title: 'Заголовок', type: 'danger' } }),
        );
        window.dispatchEvent(new CustomEvent('show-alert', { detail: 'просто текст' }));
        flushSync();

        const alerts = [...target.querySelectorAll('.alert')];
        expect(alerts).toHaveLength(2);
        expect(alerts[0].textContent).toContain('Заголовок');
        expect(alerts[0].classList.contains('alert-danger')).toBe(true);
        expect(alerts[1].classList.contains('alert-info')).toBe(true);
    });

    it('алерт без duration не закрывается сам', () => {
        vi.useFakeTimers();
        const { target } = mountAlert();

        window.dispatchEvent(new CustomEvent('show-alert', { detail: { message: 'живёт' } }));
        flushSync();
        vi.advanceTimersByTime(5000);
        flushSync();

        expect(target.querySelector('.alert')?.textContent).toContain('живёт');
        vi.useRealTimers();
    });

    it('duration показывает прогресс и закрывает алерт по таймеру', () => {
        vi.useFakeTimers();
        const { target } = mountAlert();

        window.dispatchEvent(new CustomEvent('show-alert', { detail: { message: 'с прогрессом', duration: 1000 } }));
        flushSync();
        expect(target.querySelector('.progress-bar')).not.toBeNull();

        vi.advanceTimersByTime(500);
        flushSync();
        const width = parseFloat(target.querySelector<HTMLElement>('.progress-bar')?.style.width ?? '');
        expect(width).toBeGreaterThan(40);
        expect(width).toBeLessThan(60);

        vi.advanceTimersByTime(500);
        flushSync();
        expect(target.querySelector('.alert')).toBeNull();
        vi.useRealTimers();
    });

    it('останавливает интервал прогресса при достижении нуля', () => {
        vi.useFakeTimers();
        const clearSpy = vi.spyOn(globalThis, 'clearInterval');
        mountAlert();

        window.dispatchEvent(new CustomEvent('show-alert', { detail: { message: 'финиш', duration: 160 } }));
        flushSync();
        vi.advanceTimersByTime(160);

        expect(clearSpy).toHaveBeenCalledTimes(2);
        vi.useRealTimers();
    });

    it('кнопка закрытия скрывает только свой алерт и удаляет его из списка', () => {
        vi.useFakeTimers();
        const { target } = mountAlert();

        window.dispatchEvent(new CustomEvent('show-alert', { detail: { message: 'первый' } }));
        window.dispatchEvent(new CustomEvent('show-alert', { detail: { message: 'второй' } }));
        flushSync();

        target.querySelector<HTMLButtonElement>('.alert .btn-close')?.click();
        flushSync();
        expect(target.querySelectorAll('.alert')).toHaveLength(1);
        expect(target.textContent).toContain('второй');

        vi.advanceTimersByTime(300);
        flushSync();
        expect(target.textContent).toContain('второй');
        expect(target.textContent).not.toContain('первый');
        vi.useRealTimers();
    });
});
