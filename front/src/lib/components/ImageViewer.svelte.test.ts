// @vitest-environment jsdom
import { describe, it, expect, afterEach } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import { get } from 'svelte/store';
import ImageViewer from './ImageViewer.svelte';
import { imageViewerUrl } from '../stores';

type Mounted = {
    component: ReturnType<typeof mount>;
    target: HTMLElement;
};

const mounted: Mounted[] = [];

function mountViewer() {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(ImageViewer, { target });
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

describe('ImageViewer.svelte', () => {
    afterEach(() => {
        unmountAll();
        imageViewerUrl.set(null);
    });

    it('ничего не рендерит без URL', () => {
        const { target } = mountViewer();

        expect(target.querySelector('.image-viewer')).toBeNull();
    });

    it('показывает изображение по URL из стора', () => {
        imageViewerUrl.set('data:image/png;base64,AAAA');
        const { target } = mountViewer();

        expect(target.querySelector('.image-viewer img')?.getAttribute('src')).toBe('data:image/png;base64,AAAA');
    });

    it('закрывается по Escape', () => {
        imageViewerUrl.set('data:image/png;base64,AAAA');
        const { target } = mountViewer();

        window.dispatchEvent(new KeyboardEvent('keydown', { key: 'a' }));
        flushSync();
        expect(target.querySelector('.image-viewer')).not.toBeNull();

        window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
        flushSync();

        expect(get(imageViewerUrl)).toBeNull();
        expect(target.querySelector('.image-viewer')).toBeNull();
    });

    it('закрывается кликом по фону', () => {
        imageViewerUrl.set('data:image/png;base64,AAAA');
        const { target } = mountViewer();

        target.querySelector<HTMLButtonElement>('.backdrop')?.click();
        flushSync();

        expect(get(imageViewerUrl)).toBeNull();
        expect(target.querySelector('.image-viewer')).toBeNull();
    });
});
