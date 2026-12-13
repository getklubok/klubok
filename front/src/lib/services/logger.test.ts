import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

describe('logger', () => {
    let consoleLog: ReturnType<typeof vi.spyOn>;
    let consoleError: ReturnType<typeof vi.spyOn>;
    let consoleInfo: ReturnType<typeof vi.spyOn>;
    let consoleWarn: ReturnType<typeof vi.spyOn>;

    beforeEach(() => {
        consoleLog = vi.spyOn(console, 'log').mockImplementation(() => {});
        consoleError = vi.spyOn(console, 'error').mockImplementation(() => {});
        consoleInfo = vi.spyOn(console, 'info').mockImplementation(() => {});
        consoleWarn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    });

    afterEach(() => {
        vi.restoreAllMocks();
        vi.unstubAllEnvs();
        vi.unstubAllGlobals();
        vi.resetModules();
    });

    it.each<{
        dev: boolean;
        method: 'log' | 'error' | 'info' | 'warn';
        getSpy: () => ReturnType<typeof vi.spyOn>;
    }>([
        { dev: true, method: 'log', getSpy: () => consoleLog },
        { dev: false, method: 'log', getSpy: () => consoleLog },
        { dev: true, method: 'error', getSpy: () => consoleError },
        { dev: true, method: 'info', getSpy: () => consoleInfo },
        { dev: true, method: 'warn', getSpy: () => consoleWarn },
    ])('DEV=$dev: $method пишет в console только при DEV=true', async ({ dev, method, getSpy }) => {
        vi.stubEnv('DEV', dev);
        const logger = (await import('./logger')).default;
        logger[method]('test');

        if (dev) {
            expect(getSpy()).toHaveBeenCalledWith(expect.stringMatching(/^\[logger\.test\.ts(:[\w.]+)?\]$/), 'test');
        } else {
            expect(getSpy()).not.toHaveBeenCalled();
        }
    });

    it.each<{
        method: 'mustLog' | 'mustError' | 'mustInfo' | 'mustWarn';
        getSpy: () => ReturnType<typeof vi.spyOn>;
    }>([
        { method: 'mustLog', getSpy: () => consoleLog },
        { method: 'mustError', getSpy: () => consoleError },
        { method: 'mustInfo', getSpy: () => consoleInfo },
        { method: 'mustWarn', getSpy: () => consoleWarn },
    ])('$method вызывает свой console-метод с локацией даже при DEV=false', async ({ method, getSpy }) => {
        vi.stubEnv('DEV', false);
        const logger = (await import('./logger')).default;
        logger[method]('msg', { extra: 1 });

        expect(getSpy()).toHaveBeenCalledWith(expect.stringMatching(/^\[logger\.test\.ts(:[\w.]+)?\]$/), 'msg', {
            extra: 1,
        });
    });

    it('форматирует локацию из кадра стека как [файл:функция] и переживает пустой stack', async () => {
        vi.stubEnv('DEV', false);
        const stack = [
            'Error',
            '    at getCallerLocation (http://localhost/src/lib/services/logger.ts:5:10)',
            '    at handleSave (http://localhost/src/lib/services/logger.test.ts:42:9)',
        ].join('\n');
        vi.stubGlobal('Error', function () {
            return { stack };
        } as unknown as ErrorConstructor);
        const logger = (await import('./logger')).default;
        logger.mustLog('msg');

        expect(consoleLog).toHaveBeenCalledWith('[logger.test.ts:handleSave]', 'msg');

        vi.resetModules();
        vi.stubGlobal('Error', function () {
            return { stack: '' };
        } as unknown as ErrorConstructor);
        const emptyLogger = (await import('./logger')).default;
        emptyLogger.mustLog('fallback');

        expect(consoleLog).toHaveBeenLastCalledWith('', 'fallback');
    });
});
