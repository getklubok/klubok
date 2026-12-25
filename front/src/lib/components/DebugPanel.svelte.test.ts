// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import DebugPanel from './DebugPanel.svelte';
import { selectedObject, type IDebugObject } from '../stores';

type Mounted = {
    component: ReturnType<typeof mount>;
    target: HTMLElement;
};

const mounted: Mounted[] = [];

function makeDebugObject(overrides: Partial<IDebugObject> = {}): IDebugObject {
    return {
        name: 'abcdefghijklmnopqrst',
        type: 'ellipse',
        order: 'a1',
        object: {} as never,
        group: { left: 10.4, top: 20.6, width: 100.2, height: 50.7, scaleX: 1.234, scaleY: 2.345 },
        shape: {
            left: 1.4,
            top: 2.6,
            width: 3.2,
            height: 4.7,
            scaleX: 1.5,
            scaleY: 2.5,
            rx: 10.25,
            ry: 20.75,
        },
        ...overrides,
    };
}

function mountPanel() {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(DebugPanel, { target });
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
    selectedObject.set(null);
}

describe('DebugPanel.svelte', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        selectedObject.set(null);
        Object.defineProperty(navigator, 'clipboard', {
            value: { writeText: vi.fn().mockResolvedValue(undefined) },
            configurable: true,
        });
    });

    afterEach(() => {
        unmountAll();
        vi.useRealTimers();
    });

    it('скрыт без выбранного объекта', () => {
        const { target } = mountPanel();

        expect(target.querySelector('.debug-panel')).toBeNull();
    });

    it('показывает обрезанное имя, тип, order, геометрию group и shape', () => {
        selectedObject.set(makeDebugObject());
        const { target } = mountPanel();

        expect(target.querySelector('.debug-panel')).not.toBeNull();
        expect(target.textContent).not.toContain('Скопировано!');
        expect(target.textContent).toContain('DEBUG');
        expect(target.textContent).toContain('...ijklmnopqrst');
        expect(target.textContent).toContain('ellipse');
        expect(target.textContent).toContain('a1');
        expect(target.textContent).toContain('10');
        expect(target.textContent).toContain('21');
        expect(target.textContent).toContain('100');
        expect(target.textContent).toContain('51');
        expect(target.textContent).toContain('1.23');
        expect(target.textContent).toContain('1.50');
        expect(target.textContent).toContain('2.50');
        expect(target.textContent).toContain('10.25');
        expect(target.textContent).toContain('20.75');
    });

    it('не показывает rx/ry, если они null', () => {
        selectedObject.set(
            makeDebugObject({
                shape: {
                    left: 0,
                    top: 0,
                    width: 10,
                    height: 10,
                    scaleX: 1,
                    scaleY: 1,
                    rx: null,
                    ry: null,
                },
            }),
        );
        const { target } = mountPanel();

        expect(target.textContent).not.toContain('rx:');
        expect(target.textContent).not.toContain('ry:');
    });

    it('копирует объект в буфер и скрывает подтверждение через 2 секунды', async () => {
        vi.useFakeTimers();
        const debugObject = makeDebugObject();
        selectedObject.set(debugObject);
        const { target } = mountPanel();

        target.querySelector<HTMLButtonElement>('.copy-btn')?.click();
        await Promise.resolve();
        await Promise.resolve();
        flushSync();

        expect(navigator.clipboard.writeText).toHaveBeenCalledWith(JSON.stringify(debugObject, null, 2));
        expect(target.textContent).toContain('Скопировано!');

        vi.advanceTimersByTime(2000);
        flushSync();

        expect(target.textContent).not.toContain('Скопировано!');
    });

    it('реагирует на изменение выбранного объекта', () => {
        const { target } = mountPanel();
        expect(target.querySelector('.debug-panel')).toBeNull();

        selectedObject.set(makeDebugObject());
        flushSync();
        expect(target.querySelector('.debug-panel')).not.toBeNull();

        selectedObject.set(null);
        flushSync();
        expect(target.querySelector('.debug-panel')).toBeNull();
    });
});
