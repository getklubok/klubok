// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';

const {
    mockApi,
    mockCanvasManager,
    MockFabricCanvas,
    MockFabricObject,
    MockFabricActiveSelection,
    mockActiveSelectionSet,
} = vi.hoisted(() => {
    class CanvasStub {
        static instances: CanvasStub[] = [];
        on = vi.fn();
        setDimensions = vi.fn();
        requestRenderAll = vi.fn();
        dispose = vi.fn();
        backgroundColor = '';
        options: Record<string, unknown> = {};

        constructor(_element: HTMLCanvasElement, options: Record<string, unknown> = {}) {
            this.options = options;
            CanvasStub.instances.push(this);
        }
    }
    class FabricObjectStub {}
    const activeSelectionSet = vi.fn();
    class ActiveSelectionStub {
        set(...args: unknown[]) {
            activeSelectionSet(...args);
        }
    }

    return {
        mockApi: { diagramService: { embedData: vi.fn() } },
        mockCanvasManager: {
            onMouseWheel: vi.fn(),
            onMouseDown: vi.fn(),
            onMouseMove: vi.fn(),
            onMouseUp: vi.fn(),
            init: vi.fn(),
            setDiagramInfo: vi.fn(),
            setCurrentDrawingMode: vi.fn(),
            recolorAll: vi.fn(),
            reset: vi.fn(),
        },
        MockFabricCanvas: CanvasStub,
        MockFabricObject: FabricObjectStub,
        MockFabricActiveSelection: ActiveSelectionStub,
        mockActiveSelectionSet: activeSelectionSet,
    };
});

vi.mock('fabric/es', () => ({
    Canvas: MockFabricCanvas,
    FabricObject: MockFabricObject,
    ActiveSelection: MockFabricActiveSelection,
}));
vi.mock('../Api', () => ({ api: mockApi }));
vi.mock('../services/CanvasManager', () => ({ canvasManager: mockCanvasManager }));
vi.mock('../services/CoordinatesManager', () => ({ coordinatesManager: { setCanvas: vi.fn(), update: vi.fn() } }));
vi.mock('../services/ViewportManager', () => ({
    viewportManager: { setCanvas: vi.fn(), fitView: vi.fn(), centerView: vi.fn() },
}));
vi.mock('../services/CommentBadgeManager', () => ({ commentBadgeManager: { setCanvas: vi.fn() } }));
vi.mock('../services/ExporterManager', () => ({
    exporterManager: { setCanvas: vi.fn(), toPNG: vi.fn(), toFile: vi.fn() },
}));
vi.mock('./HelpModal.svelte', () => ({ default: vi.fn() }));

import EmbedPage from './EmbedPage.svelte';
import HelpModal from './HelpModal.svelte';
import { coordinates, diagramTitle } from '../stores';

type CanvasInstance = InstanceType<typeof MockFabricCanvas>;

const mounted: { component: ReturnType<typeof mount>; target: HTMLElement }[] = [];
let originalMatchMedia: typeof window.matchMedia | undefined;

function canvasInstances(): CanvasInstance[] {
    return (MockFabricCanvas as unknown as { instances: CanvasInstance[] }).instances;
}

async function settle() {
    for (let i = 0; i < 6; i++) {
        await Promise.resolve();
        flushSync();
    }
}

function deferred<T>() {
    let resolve!: (value: T) => void;
    let reject!: (reason?: unknown) => void;
    const promise = new Promise<T>((res, rej) => {
        resolve = res;
        reject = rej;
    });
    return { promise, resolve, reject };
}

function mountEmbed(embedTheme?: 'system' | 'light' | 'dark') {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(EmbedPage, { target, props: { token: 'tok', embedTheme } });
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

const diagramInfo = { id: 'd1', title: 'Embed Diagram', permission: 'VIEW' } as never;

describe('EmbedPage.svelte', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        (MockFabricCanvas as unknown as { instances: CanvasInstance[] }).instances = [];
        diagramTitle.set(null);
        originalMatchMedia = window.matchMedia;
        Object.defineProperty(window, 'matchMedia', {
            value: vi.fn().mockReturnValue({ matches: false, addEventListener: vi.fn() }),
            configurable: true,
            writable: true,
        });
    });

    afterEach(() => {
        unmountAll();
        diagramTitle.set(null);
        document.documentElement.removeAttribute('data-bs-theme');
        document.documentElement.classList.remove('theme-dark');
        document.documentElement.style.removeProperty('color-scheme');
        if (originalMatchMedia) {
            Object.defineProperty(window, 'matchMedia', {
                value: originalMatchMedia,
                configurable: true,
                writable: true,
            });
        }
    });

    it('unmount до завершения загрузки безопасен и не создаёт canvas после ответа', async () => {
        const pending = deferred<{ diagramInfo: typeof diagramInfo }>();
        mockApi.diagramService.embedData.mockReturnValue(pending.promise);
        const { component, target } = mountEmbed();

        expect(() => unmount(component)).not.toThrow();
        target.remove();
        mounted.splice(0, 1);
        flushSync();

        pending.resolve({ diagramInfo });
        await settle();

        expect(canvasInstances()).toHaveLength(0);
        expect(mockCanvasManager.setDiagramInfo).not.toHaveBeenCalled();
    });

    it('unmount до ошибки загрузки не показывает error-screen', async () => {
        const pending = deferred<{ diagramInfo: typeof diagramInfo }>();
        mockApi.diagramService.embedData.mockReturnValue(pending.promise);
        const { component, target } = mountEmbed();

        unmount(component);
        mounted.splice(0, 1);
        flushSync();

        pending.reject(new Error('network'));
        await settle();

        expect(target.querySelector('.error-screen')).toBeNull();
        expect(canvasInstances()).toHaveLength(0);
    });

    it('ошибка инициализации canvas не даёт эффекту темы трогать незавершённый canvas', async () => {
        mockApi.diagramService.embedData.mockResolvedValue({ diagramInfo });
        mockCanvasManager.setCurrentDrawingMode.mockImplementationOnce(() => {
            throw new Error('init fail');
        });
        const { target } = mountEmbed();
        await settle();

        const canvas = canvasInstances()[0];
        expect(canvas).toBeDefined();
        target.querySelector<HTMLButtonElement>('button[title="Сменить на тёмную тему"]')?.click();
        await settle();

        expect(canvas.backgroundColor).toBe('');
        expect(mockCanvasManager.recolorAll).not.toHaveBeenCalled();
        expect(canvas.requestRenderAll).not.toHaveBeenCalled();
    });

    it.each([
        [{ response: { data: { message: 'Нет доступа' } } }, 'Нет доступа'],
        [new Error('network'), 'Ошибка загрузки диаграммы'],
    ])('при ошибке API показывает ошибку и не создаёт canvas: %s', async (error, expectedMessage) => {
        mockApi.diagramService.embedData.mockRejectedValue(error);
        const { target } = mountEmbed();
        await settle();

        expect(target.querySelector('.error-screen')?.textContent).toContain(expectedMessage);
        expect(target.querySelector('.loading-screen')).toBeNull();
        expect(canvasInstances()).toHaveLength(0);
        expect(mockCanvasManager.setDiagramInfo).not.toHaveBeenCalled();
        expect(() => window.dispatchEvent(new Event('resize'))).not.toThrow();
    });
    it('при успешной загрузке создаёт canvas, скрывает загрузку и настраивает прототипы', async () => {
        mockApi.diagramService.embedData.mockResolvedValue({ diagramInfo });
        const { target } = mountEmbed();

        expect(target.querySelector('.loading-screen')).not.toBeNull();
        await settle();

        expect(target.querySelector('.loading-screen')).toBeNull();
        expect(mockApi.diagramService.embedData).toHaveBeenCalledWith('tok', { withCredentials: false });
        expect(canvasInstances()).toHaveLength(1);
        const canvas = canvasInstances()[0];
        expect(canvas.options).toMatchObject({ selection: false, stateful: true });
        expect(mockCanvasManager.setCurrentDrawingMode).toHaveBeenCalledWith('pan');
        expect(mockCanvasManager.setDiagramInfo).toHaveBeenCalledWith(diagramInfo);
        expect(mockCanvasManager.recolorAll).toHaveBeenCalled();

        const fabricObject = MockFabricObject as unknown as { prototype: Record<string, unknown> };
        expect(fabricObject.prototype.lockRotation).toBe(true);
        expect(fabricObject.prototype.originX).toBe('center');
        expect(fabricObject.prototype.originY).toBe('center');
        expect(mockActiveSelectionSet).toHaveBeenCalledWith({ hasControls: false, hasBorders: false });
    });

    it('масштаб в координатах умножается на 100 для отображения', async () => {
        mockApi.diagramService.embedData.mockResolvedValue({ diagramInfo });
        const { target } = mountEmbed();
        await settle();

        coordinates.set({ x: 0, y: 0, zoom: 2 });
        flushSync();

        expect(target.querySelector('.zoom-label')?.textContent).toContain('200%');
    });

    it('фон берётся из --diagram-bg с fallback #ffffff', async () => {
        mockApi.diagramService.embedData.mockResolvedValue({ diagramInfo });
        document.documentElement.style.setProperty('--diagram-bg', '');
        const { target } = mountEmbed();
        await settle();
        expect(canvasInstances()[0].backgroundColor).toBe('#ffffff');

        document.documentElement.style.setProperty('--diagram-bg', '#123456');
        target.querySelector<HTMLButtonElement>('button[title="Сменить на тёмную тему"]')?.click();
        await settle();
        expect(canvasInstances()[0].backgroundColor).toBe('#123456');
        document.documentElement.style.removeProperty('--diagram-bg');
    });

    it.each<{ theme: 'system' | 'light' | 'dark'; dark: boolean; matches: boolean; expectedDark: boolean }>([
        { theme: 'dark', dark: true, matches: false, expectedDark: true },
        { theme: 'light', dark: false, matches: true, expectedDark: false },
        { theme: 'system', dark: true, matches: true, expectedDark: true },
        { theme: 'system', dark: false, matches: false, expectedDark: false },
    ])('тема $theme (system dark=$matches) → isDark=$expectedDark', async ({ theme, matches, expectedDark }) => {
        Object.defineProperty(window, 'matchMedia', {
            value: vi.fn().mockReturnValue({ matches, addEventListener: vi.fn() }),
            configurable: true,
            writable: true,
        });
        mockApi.diagramService.embedData.mockResolvedValue({ diagramInfo });
        const { target } = mountEmbed(theme);
        await settle();

        const html = document.documentElement;
        expect(html.getAttribute('data-bs-theme')).toBe(expectedDark ? 'dark' : '');
        expect(html.classList.contains('theme-dark')).toBe(expectedDark);
        expect(html.style.getPropertyValue('color-scheme')).toBe(expectedDark ? 'dark' : 'light');
        const toggle = target.querySelector<HTMLButtonElement>('button[title*="тему"]');
        expect(toggle?.title).toBe(expectedDark ? 'Сменить на светлую тему' : 'Сменить на тёмную тему');
    });

    it('переключатель темы меняет тему только локально', async () => {
        mockApi.diagramService.embedData.mockResolvedValue({ diagramInfo });
        const { target } = mountEmbed('light');
        await settle();

        target.querySelector<HTMLButtonElement>('button[title="Сменить на тёмную тему"]')?.click();
        flushSync();

        expect(document.documentElement.classList.contains('theme-dark')).toBe(true);
        expect(localStorage.getItem('klubok-theme')).not.toBe('dark');
    });
    it('модалка помощи изначально закрыта и открывается по кнопке', async () => {
        mockApi.diagramService.embedData.mockResolvedValue({ diagramInfo });
        const { target } = mountEmbed();
        await settle();
        const help = HelpModal as unknown as { mock: { calls: unknown[][] } };
        const lastShow = () => {
            const calls = help.mock.calls;
            return (calls[calls.length - 1]?.[1] as { show?: unknown } | undefined)?.show;
        };
        expect(lastShow()).toBe(false);

        target.querySelector<HTMLButtonElement>('button[title="Управление"]')?.click();
        flushSync();
        expect(lastShow()).toBe(true);
    });
});
