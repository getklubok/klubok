import { describe, it, expect, vi, afterEach } from 'vitest';
import { prompt } from './prompt';

describe('prompt', () => {
    afterEach(() => {
        vi.restoreAllMocks();
    });

    it('диспатчит show-prompt, резолвится по prompt-result и снимает listener', async () => {
        const showListener = vi.fn();
        window.addEventListener('show-prompt', showListener, { once: true });
        const removeSpy = vi.spyOn(window, 'removeEventListener');

        const promise = prompt('Имя', 'по умолчанию');
        const detail = (showListener.mock.calls[0][0] as CustomEvent).detail;
        window.dispatchEvent(new CustomEvent('prompt-result', { detail: 'Иван' }));

        await expect(promise).resolves.toBe('Иван');
        expect(detail).toEqual({
            message: 'Имя',
            defaultValue: 'по умолчанию',
        });
        expect(removeSpy).toHaveBeenCalledWith('prompt-result', expect.any(Function));
    });

    it('объектная форма передаёт title и defaultValue и резолвит null при отмене', async () => {
        const showListener = vi.fn();
        window.addEventListener('show-prompt', showListener, { once: true });
        const removeSpy = vi.spyOn(window, 'removeEventListener');

        const promise = prompt({ message: 'Новое имя', title: 'Переименовать', defaultValue: 'Старое' });
        const detail = (showListener.mock.calls[0][0] as CustomEvent).detail;
        window.dispatchEvent(new CustomEvent('prompt-result', { detail: null }));

        await expect(promise).resolves.toBeNull();
        expect(detail).toEqual({
            message: 'Новое имя',
            title: 'Переименовать',
            defaultValue: 'Старое',
        });
        expect(removeSpy).toHaveBeenCalledWith('prompt-result', expect.any(Function));
    });
});
