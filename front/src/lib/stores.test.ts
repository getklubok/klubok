import { describe, it, expect, vi, beforeEach } from 'vitest';
import { get } from 'svelte/store';

const { mockFeatures } = vi.hoisted(() => ({
    mockFeatures: vi.fn(),
}));

vi.mock('./Api', () => ({
    api: {
        rootService: {
            features: mockFeatures,
        },
    },
}));

describe('loadFeaturesOnce', () => {
    beforeEach(() => {
        vi.resetModules();
        mockFeatures.mockReset();
    });

    it('запрашивает фичи один раз и кэширует промис', async () => {
        mockFeatures.mockResolvedValue({
            captcha: { enabled: true, siteKey: 'site-key' },
            authEmail: { enabled: false },
            authSso: { enabled: true },
            devLogin: { enabled: true },
        });
        const stores = await import('./stores');

        const first = stores.loadFeaturesOnce();
        const second = stores.loadFeaturesOnce();

        expect(second).toBe(first);
        const state = await first;
        expect(mockFeatures).toHaveBeenCalledTimes(1);
        expect(state).toEqual({
            captchaEnabled: true,
            captchaSiteKey: 'site-key',
            authEmailEnabled: false,
            authSsoEnabled: true,
            devLoginEnabled: true,
            loaded: true,
        });
        expect(get(stores.features)).toEqual(state);
    });

    it('при отсутствии полей фич отдаёт fallback-значения', async () => {
        mockFeatures.mockResolvedValue({});
        const stores = await import('./stores');

        const state = await stores.loadFeaturesOnce();

        expect(state).toEqual({
            captchaEnabled: false,
            captchaSiteKey: '',
            authEmailEnabled: true,
            authSsoEnabled: false,
            devLoginEnabled: false,
            loaded: true,
        });
    });
    it('при ошибке запроса отдаёт fallback и кэширует его', async () => {
        mockFeatures.mockRejectedValue(new Error('network'));
        const stores = await import('./stores');

        const first = stores.loadFeaturesOnce();
        const state = await first;
        const second = await stores.loadFeaturesOnce();

        expect(state).toEqual({
            captchaEnabled: false,
            captchaSiteKey: '',
            authEmailEnabled: true,
            authSsoEnabled: false,
            devLoginEnabled: false,
            loaded: true,
        });
        expect(second).toEqual(state);
        expect(mockFeatures).toHaveBeenCalledTimes(1);
        expect(get(stores.features)).toEqual(state);
    });
});

describe('smartCaptchaConfig', () => {
    beforeEach(() => {
        vi.resetModules();
    });

    it('отдаёт sitekey из features и язык ru', async () => {
        const stores = await import('./stores');
        stores.features.update((state) => ({ ...state, captchaSiteKey: 'site-key' }));

        expect(get(stores.smartCaptchaConfig)).toEqual({ sitekey: 'site-key', hl: 'ru' });
    });
});

describe('clearState', () => {
    beforeEach(() => {
        vi.resetModules();
        mockFeatures.mockReset();
    });

    it('сбрасывает UI-сторы диаграммы и оставляет общие/сессионные сторы без изменений', async () => {
        const stores = await import('./stores');
        stores.drawingMode.set('square');
        stores.coordinates.set({ x: 10, y: 20, zoom: 2 });
        stores.shapes.set([{ id: 's1' } as never]);
        stores.connections.set([{ fromElement: { name: 'a' }, toElement: { name: 'b' } } as never]);
        stores.commentsShow.set(true);
        stores.commentsSelectedGroup.set({ name: 's1' } as never);
        stores.onlineUsers.set([{ id: 'u1', userName: 'user' }]);
        stores.cursors.set([{ user: { id: 'u1', userName: 'user' }, x: 1, y: 2 }]);
        stores.selectedObject.set({ name: 's1' } as never);
        stores.contextMenu.set({ visible: true, x: 5, y: 6, target: null });
        stores.imageViewerUrl.set('https://example.com/image.png');
        stores.canUndo.set(true);
        stores.canRedo.set(true);

        const persistent = {
            diagramTitle: 'Diagram',
            diagramPermission: 'OWNER' as never,
            syncStatus: 'saving' as const,
            currentUser: { id: 'u1', username: 'user' } as never,
            imageUploading: 2,
            avatarVersion: 3,
            features: {
                captchaEnabled: true,
                captchaSiteKey: 'site-key',
                authEmailEnabled: false,
                authSsoEnabled: true,
                devLoginEnabled: true,
                loaded: true,
            },
        };
        stores.diagramTitle.set(persistent.diagramTitle);
        stores.diagramPermission.set(persistent.diagramPermission);
        stores.syncStatus.set(persistent.syncStatus);
        stores.currentUser.set(persistent.currentUser);
        stores.imageUploading.set(persistent.imageUploading);
        stores.avatarVersion.set(persistent.avatarVersion);
        stores.features.set(persistent.features);

        stores.clearState();

        expect(get(stores.drawingMode)).toBe('select');
        expect(get(stores.coordinates)).toEqual({ x: 0, y: 0, zoom: 1 });
        expect(get(stores.shapes)).toEqual([]);
        expect(get(stores.connections)).toEqual([]);
        expect(get(stores.commentsShow)).toBe(false);
        expect(get(stores.commentsSelectedGroup)).toBeNull();
        expect(get(stores.onlineUsers)).toEqual([]);
        expect(get(stores.cursors)).toEqual([]);
        expect(get(stores.selectedObject)).toBeNull();
        expect(get(stores.contextMenu)).toEqual({ visible: false, x: 0, y: 0, target: null });
        expect(get(stores.imageViewerUrl)).toBeNull();
        expect(get(stores.canUndo)).toBe(false);
        expect(get(stores.canRedo)).toBe(false);

        expect(get(stores.diagramTitle)).toBe(persistent.diagramTitle);
        expect(get(stores.diagramPermission)).toBe(persistent.diagramPermission);
        expect(get(stores.syncStatus)).toBe(persistent.syncStatus);
        expect(get(stores.currentUser)).toBe(persistent.currentUser);
        expect(get(stores.imageUploading)).toBe(persistent.imageUploading);
        expect(get(stores.avatarVersion)).toBe(persistent.avatarVersion);
        expect(get(stores.features)).toBe(persistent.features);
    });
});
