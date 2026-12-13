import { describe, it, expect, vi } from 'vitest';
import { alert } from './alert';

describe('alert', () => {
    it('диспатчит show-alert с detail', () => {
        const listener = vi.fn();
        window.addEventListener('show-alert', listener, { once: true });

        const options = { message: 'Ошибка', title: 'Внимание', type: 'error' as const };
        alert(options);

        expect(listener).toHaveBeenCalledTimes(1);
        expect((listener.mock.calls[0][0] as CustomEvent).detail).toEqual(options);
    });
});
