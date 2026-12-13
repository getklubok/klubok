// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

let originalLocation: Location;

function setLocation(protocol: string, host: string) {
    delete (window as unknown as { location?: unknown }).location;
    (window as unknown as { location: unknown }).location = { protocol, host } as Location;
}

async function loadApi() {
    vi.resetModules();
    return import('./Api');
}

describe('Api', () => {
    beforeEach(() => {
        vi.unstubAllEnvs();
        originalLocation = window.location;
    });

    afterEach(() => {
        vi.unstubAllEnvs();
        vi.resetModules();
        (window as unknown as { location: Location }).location = originalLocation;
    });

    it('getBaseUrl в DEV возвращает VITE_API_BASE_URL', async () => {
        vi.stubEnv('DEV', true);
        vi.stubEnv('VITE_API_BASE_URL', 'http://dev-api.test:8080/api');
        const { getBaseUrl } = await loadApi();

        expect(getBaseUrl()).toBe('http://dev-api.test:8080/api');
    });

    it('getBaseUrl в production собирает URL из protocol и host', async () => {
        vi.stubEnv('DEV', false);
        vi.stubEnv('VITE_API_BASE_URL', 'http://ignored.test');
        setLocation('https:', 'klubok.example');
        const { getBaseUrl } = await loadApi();

        expect(getBaseUrl()).toBe('https://klubok.example/api');
    });

    it.each([
        { dev: true, base: 'http://dev-api.test/api', expected: 'http://dev-api.test/api/auth/sso/login' },
        { dev: false, base: 'https://klubok.example/api', expected: 'https://klubok.example/api/auth/sso/login' },
    ])('getSsoLoginUrl при DEV=$dev', async ({ dev, base, expected }) => {
        vi.stubEnv('DEV', dev);
        vi.stubEnv('VITE_API_BASE_URL', base);
        setLocation('https:', 'klubok.example');
        const { getSsoLoginUrl } = await loadApi();

        expect(getSsoLoginUrl()).toBe(expected);
    });

    it.each(['full', 'download'] as const)('getImageUrl собирает ссылку на вариант %s', async (variant) => {
        vi.stubEnv('DEV', false);
        setLocation('https:', 'klubok.example');
        const { getImageUrl } = await loadApi();

        expect(getImageUrl('diagram-1', 'image-1', variant)).toBe(
            `https://klubok.example/api/diagrams/diagram-1/images/image-1/${variant}`,
        );
    });

    it.each([
        { version: undefined, expected: 'https://klubok.example/api/users/user-1/avatar' },
        { version: 0, expected: 'https://klubok.example/api/users/user-1/avatar' },
        { version: 1, expected: 'https://klubok.example/api/users/user-1/avatar?v=1' },
        { version: 42, expected: 'https://klubok.example/api/users/user-1/avatar?v=42' },
        { version: -1, expected: 'https://klubok.example/api/users/user-1/avatar' },
    ])('getAvatarUrl version=$version → $expected', async ({ version, expected }) => {
        vi.stubEnv('DEV', false);
        setLocation('https:', 'klubok.example');
        const { getAvatarUrl } = await loadApi();

        expect(version === undefined ? getAvatarUrl('user-1') : getAvatarUrl('user-1', version)).toBe(expected);
    });

    it('api создаётся с baseURL из getBaseUrl и withCredentials', async () => {
        vi.stubEnv('DEV', true);
        vi.stubEnv('VITE_API_BASE_URL', 'http://dev-api.test/api');
        const { api } = await loadApi();

        expect(api.http.instance.defaults.baseURL).toBe('http://dev-api.test/api');
        expect(api.http.instance.defaults.withCredentials).toBe(true);
    });
});
