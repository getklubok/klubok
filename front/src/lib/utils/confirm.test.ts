import { describe, it, expect, vi, afterEach } from 'vitest';
import { confirm } from './confirm';

describe('confirm', () => {
    afterEach(() => {
        vi.restoreAllMocks();
    });

    it('диспатчит show-confirm, резолвится по confirm-result и снимает listener', async () => {
        const showListener = vi.fn();
        window.addEventListener('show-confirm', showListener, { once: true });
        const removeSpy = vi.spyOn(window, 'removeEventListener');

        const promise = confirm('Удалить?');
        const detail = (showListener.mock.calls[0][0] as CustomEvent).detail;
        window.dispatchEvent(new CustomEvent('confirm-result', { detail: true }));

        await expect(promise).resolves.toBe(true);
        expect(detail).toEqual({ message: 'Удалить?' });
        expect(removeSpy).toHaveBeenCalledWith('confirm-result', expect.any(Function));
    });

    it('объектная форма передаёт title и резолвит false при отмене', async () => {
        const showListener = vi.fn();
        window.addEventListener('show-confirm', showListener, { once: true });
        const removeSpy = vi.spyOn(window, 'removeEventListener');

        const promise = confirm({ message: 'Удалить?', title: 'Удаление' });
        const detail = (showListener.mock.calls[0][0] as CustomEvent).detail;
        window.dispatchEvent(new CustomEvent('confirm-result', { detail: false }));

        await expect(promise).resolves.toBe(false);
        expect(detail).toEqual({ message: 'Удалить?', title: 'Удаление' });
        expect(removeSpy).toHaveBeenCalledWith('confirm-result', expect.any(Function));
    });
});
