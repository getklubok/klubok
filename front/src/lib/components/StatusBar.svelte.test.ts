// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';

const { mockViewportManager, mockTutorialService, mockHelpModal } = vi.hoisted(() => ({
    mockViewportManager: { centerView: vi.fn(), fitView: vi.fn() },
    mockTutorialService: { start: vi.fn() },
    mockHelpModal: vi.fn(),
}));

vi.mock('../services/ViewportManager', () => ({ viewportManager: mockViewportManager }));
vi.mock('../services/TutorialService', () => ({ tutorialService: mockTutorialService }));
vi.mock('./HelpModal.svelte', () => ({ default: mockHelpModal }));
vi.mock('./UserAvatar.svelte', () => ({ default: vi.fn() }));
vi.mock('./PermissionBadge.svelte', () => ({ default: vi.fn() }));

import StatusBar from './StatusBar.svelte';
import { avatarVersion, coordinates, diagramPermission, diagramTitle, onlineUsers, syncStatus } from '../stores';

const mounted: { component: ReturnType<typeof mount>; target: HTMLElement }[] = [];

function mountStatusBar() {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(StatusBar, { target });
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

function lastHelpShow(): unknown {
    const calls = vi.mocked(mockHelpModal).mock.calls;
    const call = calls[calls.length - 1];
    return (call?.[1] as { show?: unknown } | undefined)?.show;
}

describe('StatusBar.svelte', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        coordinates.set({ x: 0, y: 0, zoom: 1.5 });
        diagramTitle.set('Диаграмма');
        diagramPermission.set('OWNER');
        syncStatus.set('idle');
        onlineUsers.set([]);
        avatarVersion.set(0);
    });

    afterEach(() => {
        unmountAll();
        coordinates.set({ x: 0, y: 0, zoom: 1 });
        diagramTitle.set(null);
        diagramPermission.set(null);
        syncStatus.set('idle');
        onlineUsers.set([]);
    });

    it('показывает масштаб в процентах (zoom * 100) и обновляет его по стору', () => {
        const { target } = mountStatusBar();
        expect(target.textContent).toContain('150%');

        coordinates.set({ x: 0, y: 0, zoom: 2 });
        flushSync();
        expect(target.textContent).toContain('200%');
    });

    it('модалка управления изначально закрыта и открывается по кнопке', () => {
        const { target } = mountStatusBar();
        expect(lastHelpShow()).toBe(false);

        target.querySelector<HTMLButtonElement>('button[title="Управление"]')?.click();
        flushSync();

        expect(lastHelpShow()).toBe(true);
    });

    it('вызывает центрирование, fitView и старт обучения при наличии прав', () => {
        const { target } = mountStatusBar();

        target.querySelector<HTMLButtonElement>('button[title="Центрировать"]')?.click();
        target.querySelector<HTMLButtonElement>('button[title="Показать всё"]')?.click();
        target.querySelector<HTMLButtonElement>('button[title="Пройти обучение"]')?.click();

        expect(mockViewportManager.centerView).toHaveBeenCalled();
        expect(mockViewportManager.fitView).toHaveBeenCalledWith({
            padding: { left: 50, right: 50, top: 50, bottom: 50 },
            maxZoom: 5,
            minZoom: 0.1,
        });
        expect(mockTutorialService.start).toHaveBeenCalled();
    });

    it('для VIEW скрывает кнопку обучения и показывает статусы синхронизации', () => {
        diagramPermission.set('VIEW');
        const { target } = mountStatusBar();
        expect(target.querySelector('button[title="Пройти обучение"]')).toBeNull();

        syncStatus.set('saving');
        flushSync();
        expect(target.textContent).toContain('Сохранение...');

        syncStatus.set('saved');
        flushSync();
        expect(target.textContent).toContain('Сохранено');

        syncStatus.set('error');
        flushSync();
        expect(target.textContent).toContain('Ошибка');

        syncStatus.set('idle');
        flushSync();
        expect(target.textContent).toContain('Синхронизировано');
    });
});
