// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';

const { mockApi, mockCanvasManager, MockFabricCanvas } = vi.hoisted(() => {
    class CanvasStub {
        static instances: CanvasStub[] = [];
        on = vi.fn();
        setDimensions = vi.fn();
        requestRenderAll = vi.fn();
        dispose = vi.fn();

        constructor(_element: HTMLCanvasElement, _options: unknown) {
            CanvasStub.instances.push(this);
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
    };
});

vi.mock('fabric/es', () => ({
    Canvas: MockFabricCanvas,
    FabricObject: class {},
    ActiveSelection: class {},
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
import { diagramTitle } from '../stores';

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

function mountEmbed() {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(EmbedPage, { target, props: { token: 'tok' } });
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
});
