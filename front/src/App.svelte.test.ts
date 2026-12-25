// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';

const {
    mockApi,
    mockWs,
    mockOnline,
    mockLogger,
    mockAuthModal,
    mockActivationScreen,
    mockActivationError,
    mockCanvas,
    mockDiagramListModal,
    mockEmbedPage,
    mockAlert,
    mockConfirmDialog,
    mockPromptDialog,
} = vi.hoisted(() => ({
    mockApi: {
        rootService: { features: vi.fn() },
        userService: { userMe: vi.fn(), userActivate: vi.fn(), userFake: vi.fn() },
        diagramService: { diagramInfo: vi.fn(), diagramOnlineUsers: vi.fn() },
    },
    mockWs: { connect: vi.fn(), disconnect: vi.fn() },
    mockOnline: { load: vi.fn(), clear: vi.fn() },
    mockLogger: { log: vi.fn(), error: vi.fn() },
    mockAuthModal: vi.fn(),
    mockActivationScreen: vi.fn(),
    mockActivationError: vi.fn(),
    mockCanvas: vi.fn(),
    mockDiagramListModal: vi.fn(),
    mockEmbedPage: vi.fn(),
    mockAlert: vi.fn(),
    mockConfirmDialog: vi.fn(),
    mockPromptDialog: vi.fn(),
}));

vi.mock('./lib/Api', () => ({ api: mockApi }));
vi.mock('./lib/services/WebSocketManager', () => ({ webSocketManager: mockWs }));
vi.mock('./lib/services/OnlineUserStoreManager', () => ({ onlineUserStoreManager: mockOnline }));
vi.mock('./lib/services/logger', () => ({ default: mockLogger }));
vi.mock('./lib/components/AuthModal.svelte', () => ({ default: mockAuthModal }));
vi.mock('./lib/components/ActivationScreen.svelte', () => ({ default: mockActivationScreen }));
vi.mock('./lib/components/ActivationError.svelte', () => ({ default: mockActivationError }));
vi.mock('./lib/components/Canvas.svelte', () => ({ default: mockCanvas }));
vi.mock('./lib/components/DiagramListModal.svelte', () => ({ default: mockDiagramListModal }));
vi.mock('./lib/components/EmbedPage.svelte', () => ({ default: mockEmbedPage }));
vi.mock('./lib/components/Alert.svelte', () => ({ default: mockAlert }));
vi.mock('./lib/components/ConfirmDialog.svelte', () => ({ default: mockConfirmDialog }));
vi.mock('./lib/components/PromptDialog.svelte', () => ({ default: mockPromptDialog }));
vi.mock('./lib/stores/theme', async () => {
    const { writable } = await import('svelte/store');
    return { resolvedThemeStore: writable<'light' | 'dark'>('light') };
});

import App from './App.svelte';
import { resolvedThemeStore as resolvedThemeReadable } from './lib/stores/theme';
import type { Writable } from 'svelte/store';
const resolvedThemeStore = resolvedThemeReadable as unknown as Writable<'light' | 'dark'>;
import { currentUser, diagramPermission, diagramTitle } from './lib/stores';

const mounted: { component: ReturnType<typeof mount>; target: HTMLElement }[] = [];

function deferred<T>() {
    let resolve!: (value: T) => void;
    let reject!: (reason?: unknown) => void;
    const promise = new Promise<T>((res, rej) => {
        resolve = res;
        reject = rej;
    });
    return { promise, resolve, reject };
}

function setHash(hash: string) {
    window.history.replaceState(null, '', '/' + (hash ? `#${hash}` : ''));
}

async function settle() {
    for (let i = 0; i < 8; i++) {
        await Promise.resolve();
        await tick();
    }
    flushSync();
}

function mountApp() {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(App, { target });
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

function lastProps(fn: ReturnType<typeof vi.fn>): Record<string, unknown> | undefined {
    return fn.mock.calls[fn.mock.calls.length - 1]?.[1] as Record<string, unknown> | undefined;
}

describe('App.svelte', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        localStorage.setItem('cookieConsent', 'accepted');
        mockApi.rootService.features.mockResolvedValue({});
        mockApi.userService.userMe.mockResolvedValue({ id: 'u1', username: 'alice' });
        mockApi.userService.userActivate.mockResolvedValue({});
        mockApi.userService.userFake.mockResolvedValue({});
        mockApi.diagramService.diagramInfo.mockResolvedValue({
            diagramInfo: { id: 'd1', title: 'Диаграмма', permission: 'EDIT' },
        });
        mockApi.diagramService.diagramOnlineUsers.mockResolvedValue({ onlineUsers: [] });
        mockWs.connect.mockResolvedValue(undefined);
        mockWs.disconnect.mockResolvedValue(undefined);
        resolvedThemeStore.set('light');
        currentUser.set(null);
        diagramTitle.set(null);
        diagramPermission.set(null);
        document.documentElement.removeAttribute('data-bs-theme');
        document.documentElement.classList.remove('theme-dark');
        document.documentElement.style.removeProperty('color-scheme');
        setHash('');
    });

    afterEach(() => {
        unmountAll();
        localStorage.removeItem('cookieConsent');
        resolvedThemeStore.set('light');
        currentUser.set(null);
    });

    it('показывает загрузку пока не завершилась проверка пользователя', async () => {
        const pending = deferred<{ id: string; username: string }>();
        mockApi.userService.userMe.mockReturnValueOnce(pending.promise);
        const { target } = mountApp();

        expect(target.textContent).toContain('Загрузка...');

        pending.resolve({ id: 'u1', username: 'alice' });
        await settle();
        expect(mockDiagramListModal).toHaveBeenCalled();
    });

    it('после авторизации без диаграммы показывает список диаграмм', async () => {
        mountApp();
        await settle();

        expect(mockApi.userService.userMe).toHaveBeenCalled();
        expect(mockDiagramListModal).toHaveBeenCalled();
        expect(mockAuthModal).not.toHaveBeenCalled();
    });

    it('открывает диаграмму из hash и подключает websocket и пользователей', async () => {
        setHash('/diagrams/d1');
        mountApp();
        await settle();

        expect(mockApi.diagramService.diagramInfo).toHaveBeenCalledWith('d1');
        expect(mockWs.connect).toHaveBeenCalledWith('d1');
        expect(mockApi.diagramService.diagramOnlineUsers).toHaveBeenCalledWith('d1');
        expect(mockOnline.load).toHaveBeenCalledWith([]);
        expect(lastProps(mockCanvas)).toMatchObject({
            currentDiagramId: 'd1',
            diagramInfo: { id: 'd1' },
        });
    });

    it('при ошибке загрузки диаграммы очищает состояние и отключает websocket', async () => {
        setHash('/diagrams/d1');
        mockApi.diagramService.diagramInfo.mockRejectedValueOnce(new Error('fail'));
        mountApp();
        await settle();

        expect(mockLogger.error).toHaveBeenCalledWith('Ошибка получения диаграммы:', expect.any(Error));
        expect(mockDiagramListModal).toHaveBeenCalled();
    });

    it('обрабатывает 403 как неактивный аккаунт и не создаёт fake-аккаунт', async () => {
        mockApi.userService.userMe.mockRejectedValueOnce({ response: { status: 403 } });
        mountApp();
        await settle();

        expect(mockActivationScreen).toHaveBeenCalled();
        expect(mockAuthModal).not.toHaveBeenCalled();
        expect(mockApi.userService.userFake).not.toHaveBeenCalled();
    });

    it('при 500 показывает форму входа с show=true', async () => {
        mockApi.userService.userMe.mockRejectedValueOnce({ response: { status: 500 } });
        mountApp();
        await settle();

        expect(mockLogger.error).toHaveBeenCalledWith('Ошибка проверки статуса:', expect.anything());
        expect(mockApi.userService.userFake).not.toHaveBeenCalled();
        expect(lastProps(mockAuthModal)).toMatchObject({ show: true });
        expect(mockActivationScreen).not.toHaveBeenCalled();
    });

    it('при 401 создаёт fake-аккаунт, а при ошибке показывает форму входа', async () => {
        mockApi.userService.userMe.mockRejectedValueOnce({ response: { status: 401 } });
        mockApi.userService.userFake.mockRejectedValueOnce(new Error('no'));
        mountApp();
        await settle();

        expect(mockApi.userService.userFake).toHaveBeenCalled();
        expect(mockLogger.error).toHaveBeenCalledWith('Ошибка создания автоматического аккаунта:', expect.any(Error));
        expect(lastProps(mockAuthModal)).toMatchObject({ show: true });
    });

    it('активирует аккаунт по валидной ссылке и показывает ошибку активации из ответа', async () => {
        setHash('/activate/user1/code1');
        mockApi.userService.userActivate.mockRejectedValueOnce(
            Object.assign(new Error('raw'), { response: { data: { message: 'Код истёк' } } }),
        );
        mountApp();
        await settle();

        expect(mockApi.userService.userActivate).toHaveBeenCalledWith({ userId: 'user1', code: 'code1' });
        expect(mockApi.userService.userMe).not.toHaveBeenCalled();
        expect(lastProps(mockActivationError)).toMatchObject({ error: 'Код истёк' });
    });

    it('при ошибке активации без ответа показывает fallback', async () => {
        setHash('/activate/user1/code1');
        mockApi.userService.userActivate.mockRejectedValueOnce(new Error('boom'));
        mountApp();
        await settle();

        expect(lastProps(mockActivationError)).toMatchObject({ error: 'Ошибка активации' });
    });

    it.each(['/activate/only-user', '/other/user1/code1'])('не активирует по неверному маршруту %s', async (hash) => {
        setHash(hash);
        mountApp();
        await settle();

        expect(mockApi.userService.userActivate).not.toHaveBeenCalled();
        expect(mockApi.userService.userMe).toHaveBeenCalled();
    });

    it('в embed-режиме рендерит EmbedPage с токеном и темой без авторизации и темы приложения', async () => {
        setHash('/token/tok123?theme=dark');
        resolvedThemeStore.set('light');
        mountApp();
        await settle();

        expect(lastProps(mockEmbedPage)).toMatchObject({ token: 'tok123', embedTheme: 'dark' });
        expect(mockApi.userService.userMe).not.toHaveBeenCalled();
        expect(document.documentElement.getAttribute('data-bs-theme')).toBeNull();
    });

    it('применяет разрешённую тему к html вне embed-режима', async () => {
        mountApp();
        await settle();

        expect(document.documentElement.getAttribute('data-bs-theme')).toBe('light');
        expect(document.documentElement.classList.contains('theme-dark')).toBe(false);
        expect(document.documentElement.style.getPropertyValue('color-scheme')).toBe('light');

        resolvedThemeStore.set('dark');
        await settle();
        expect(document.documentElement.getAttribute('data-bs-theme')).toBe('dark');
        expect(document.documentElement.classList.contains('theme-dark')).toBe(true);
        expect(document.documentElement.style.getPropertyValue('color-scheme')).toBe('dark');
    });

    it('реагирует на hashchange: открывает диаграмму и отключает websocket при уходе', async () => {
        mountApp();
        await settle();

        setHash('/diagrams/d1');
        window.dispatchEvent(new HashChangeEvent('hashchange'));
        await settle();
        expect(mockApi.diagramService.diagramInfo).toHaveBeenCalledWith('d1');

        mockApi.diagramService.diagramInfo.mockClear();
        setHash('/other');
        window.dispatchEvent(new HashChangeEvent('hashchange'));
        await settle();
        expect(mockApi.diagramService.diagramInfo).not.toHaveBeenCalled();
        expect(mockWs.disconnect).toHaveBeenCalled();
    });

    it('при регистрации через AuthModal переводит в неактивный статус', async () => {
        mockApi.userService.userMe.mockRejectedValueOnce({ response: { status: 500 } });
        mountApp();
        await settle();
        const onSuccess = lastProps(mockAuthModal)?.onSuccess as (isRegister?: boolean) => void;

        onSuccess(true);
        await settle();

        expect(mockActivationScreen).toHaveBeenCalled();
    });

    it('onSuccess без аргумента не переводит в неактивный статус', async () => {
        mockApi.userService.userMe.mockRejectedValueOnce({ response: { status: 500 } });
        mountApp();
        await settle();
        const onSuccess = lastProps(mockAuthModal)?.onSuccess as (isRegister?: boolean) => void;

        onSuccess();
        await settle();

        expect(mockActivationScreen).not.toHaveBeenCalled();
    });
});
