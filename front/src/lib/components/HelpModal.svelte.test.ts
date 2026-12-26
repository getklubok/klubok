// @vitest-environment jsdom
import { describe, it, expect, afterEach } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import HelpModal from './HelpModal.svelte';

type Mounted = {
    component: ReturnType<typeof mount>;
    target: HTMLElement;
};

const mounted: Mounted[] = [];

function mountHelp(show = true, panAlways = false) {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(HelpModal, { target, props: { show, panAlways } });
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

describe('HelpModal.svelte', () => {
    afterEach(() => {
        unmountAll();
    });

    it('не рендерит оверлей при show=false', () => {
        const { target } = mountHelp(false);

        expect(target.querySelector('.help-overlay')).toBeNull();
    });

    it('по умолчанию скрыт, если show не передан', () => {
        const target = document.createElement('div');
        document.body.appendChild(target);
        const component = mount(HelpModal, { target });
        mounted.push({ component, target });
        flushSync();

        expect(target.querySelector('.help-overlay')).toBeNull();
    });

    it('по умолчанию panAlways=false и показывает обычные подсказки', () => {
        const target = document.createElement('div');
        document.body.appendChild(target);
        const component = mount(HelpModal, { target, props: { show: true } });
        mounted.push({ component, target });
        flushSync();

        const items = [...target.querySelectorAll('.help-modal li')].map((li) => li.textContent?.trim());
        expect(items).toContain('Инструмент «Рука» — панорамирование');
        expect(items).not.toContain('ЛКМ — панорамирование');
    });

    it('показывает подсказки для обычного режима', () => {
        const { target } = mountHelp();

        expect(target.querySelector('.help-modal h3')?.textContent).toBe('Управление диаграммой');
        const items = [...target.querySelectorAll('.help-modal li')].map((li) => li.textContent?.trim());
        expect(items).toEqual([
            'Колесико мыши — масштабирование',
            'Инструмент «Рука» — панорамирование',
            'Пробел + ЛКМ — панорамирование в любом режиме',
            'Shift + ЛКМ — добавить или убрать объект из выделения',
            'Delete — удалить выбранный объект',
        ]);
    });

    it('в panAlways показывает панорамирование ЛКМ без подсказки про инструмент', () => {
        const { target } = mountHelp(true, true);

        const items = [...target.querySelectorAll('.help-modal li')].map((li) => li.textContent?.trim());
        expect(items).toEqual(['Колесико мыши — масштабирование', 'ЛКМ — панорамирование']);
        expect(target.textContent).not.toContain('Инструмент «Рука»');
    });

    it('клик по оверлею закрывает, клик внутри модалки — нет', () => {
        const { target } = mountHelp();

        target.querySelector<HTMLElement>('.help-modal')?.click();
        flushSync();
        expect(target.querySelector('.help-overlay')).not.toBeNull();

        target.querySelector<HTMLElement>('.help-overlay')?.click();
        flushSync();
        expect(target.querySelector('.help-overlay')).toBeNull();
    });

    it('кнопка Закрыть закрывает модалку', () => {
        const { target } = mountHelp();

        target.querySelector<HTMLButtonElement>('.help-modal button')?.click();
        flushSync();

        expect(target.querySelector('.help-overlay')).toBeNull();
    });
});
