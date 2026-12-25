import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { DriveStep, Driver } from 'driver.js';

import { tutorialService } from './TutorialService';
import {
    commentsShow,
    connections,
    contextMenu,
    drawingMode,
    shapes,
    type Connection,
    type ShapeElement,
} from '../stores';

// Подменяем driver.js: реальному нужен DOM, здесь важен только учёт переходов между шагами.
type FakeDriver = Pick<Driver, 'destroy' | 'drive' | 'isActive' | 'getActiveIndex' | 'moveNext'> & {
    movedFrom: number[];
    highlight: (index: number) => void;
    options: { steps: DriveStep[]; showProgress?: boolean };
};

// Созданные драйверы: последний — активный тур.
const fakeDrivers: FakeDriver[] = [];

vi.mock('driver.js', () => ({
    driver: (options: { steps: DriveStep[]; showProgress?: boolean; onDestroyed?: () => void }): FakeDriver => {
        let activeIndex = -1;
        const call = (name: 'onHighlighted' | 'onDeselected', index: number) => {
            const step = options.steps[index];
            const hook = step?.[name];
            if (hook) hook(null!, step, { index } as never);
        };

        const fake: FakeDriver = {
            options,
            movedFrom: [],
            isActive: () => activeIndex >= 0,
            getActiveIndex: () => activeIndex,
            drive: () => fake.highlight(0),
            highlight: (index: number) => {
                if (activeIndex >= 0) call('onDeselected', activeIndex);
                activeIndex = index;
                call('onHighlighted', index);
            },
            moveNext: () => {
                fake.movedFrom.push(activeIndex);
                fake.highlight(activeIndex + 1);
            },
            destroy: () => {
                if (activeIndex >= 0) call('onDeselected', activeIndex);
                activeIndex = -1;
                options.onDestroyed?.();
            },
        };
        fakeDrivers.push(fake);
        return fake;
    },
}));

async function flushTimer(): Promise<void> {
    await vi.advanceTimersByTimeAsync(1);
}

function ellipse(id: string): ShapeElement {
    return { id, type: 'ellipse' } as unknown as ShapeElement;
}

function square(id: string): ShapeElement {
    return { id, type: 'square' } as unknown as ShapeElement;
}

describe('TutorialService.waitFor', () => {
    // Индексы шагов тура: 0 — интро, 1 — «Квадрат», 2 — «Поставьте квадрат», 5 — «Стрелка».
    const SQUARE_TOOL = 1;
    const PLACE_SQUARE = 2;
    const ARROW_TOOL = 5;
    const ELLIPSE_TOOL = 3;
    const PLACE_ELLIPSE = 4;
    const CONTEXT_MENU = 8;
    const COMMENTS = 9;

    /** Запускает тур и подсвечивает шаг с ожиданием (интро пропускается). */
    function startAt(index: number): FakeDriver {
        tutorialService.start();
        const fake = fakeDrivers[fakeDrivers.length - 1];
        fake.highlight(index);
        return fake;
    }

    beforeEach(() => {
        vi.useFakeTimers();
        drawingMode.set('select');
        shapes.set([]);
        commentsShow.set(false);
        contextMenu.set({ visible: false, x: 0, y: 0, target: null });
        connections.set([]);
    });

    afterEach(() => {
        tutorialService.stop();
        fakeDrivers.length = 0;
        vi.useRealTimers();
    });

    it('условие уже выполнено при показе шага — переходит дальше один раз', async () => {
        drawingMode.set('square');
        const drv = startAt(SQUARE_TOOL);

        expect(drv.movedFrom).toEqual([]);
        await flushTimer();

        expect(drv.movedFrom).toEqual([SQUARE_TOOL]);
    });

    it('условие выполнено после изменения стора — переходит дальше', async () => {
        const drv = startAt(SQUARE_TOOL);
        await flushTimer();

        expect(drv.movedFrom).toEqual([]);

        drawingMode.set('square');
        await flushTimer();

        expect(drv.movedFrom).toEqual([SQUARE_TOOL]);
        expect(drv.getActiveIndex()).toBe(SQUARE_TOOL + 1);
    });

    it('изменение стора без выполнения условия — шаг остаётся', async () => {
        const drv = startAt(SQUARE_TOOL);

        drawingMode.set('ellipse');
        await flushTimer();

        expect(drv.movedFrom).toEqual([]);
        expect(drv.getActiveIndex()).toBe(SQUARE_TOOL);
    });

    it('onStart запоминает исходное состояние: уже существующая фигура не считается новой', async () => {
        shapes.set([square('s1')]);
        const drv = startAt(PLACE_SQUARE);
        await flushTimer();

        shapes.set([square('s1'), square('s1')]);
        await flushTimer();

        expect(drv.movedFrom).toEqual([]);

        shapes.set([square('s1'), square('s2')]);
        await flushTimer();

        expect(drv.movedFrom).toEqual([PLACE_SQUARE]);
    });

    it('подписка снимается после перехода: повторные изменения не двигают тур', async () => {
        const drv = startAt(SQUARE_TOOL);

        drawingMode.set('square');
        await flushTimer();
        drawingMode.set('select');
        drawingMode.set('square');
        await flushTimer();

        expect(drv.movedFrom).toEqual([SQUARE_TOOL]);
    });

    it('несколько подходящих изменений до тика таймера — один переход', async () => {
        const drv = startAt(ARROW_TOOL);

        connections.set([{} as Connection]);
        connections.set([{} as Connection, {} as Connection]);
        await flushTimer();

        expect(drv.movedFrom).toEqual([ARROW_TOOL]);
    });

    it('чужой стор не влияет на шаг', async () => {
        const drv = startAt(ARROW_TOOL);

        drawingMode.set('arrow');
        await flushTimer();

        expect(drv.movedFrom).toEqual([]);

        connections.set([{} as Connection]);
        await flushTimer();

        expect(drv.movedFrom).toEqual([ARROW_TOOL]);
    });

    it('после ухода со шага (onDeselected) изменения стора не двигают тур', async () => {
        const drv = startAt(SQUARE_TOOL);
        await flushTimer();

        // Пользователь сам нажал «Далее»: шаг деселектнут, активен следующий
        drv.moveNext();
        drawingMode.set('square');
        await flushTimer();

        expect(drv.movedFrom).toEqual([SQUARE_TOOL]);
        expect(drv.getActiveIndex()).toBe(SQUARE_TOOL + 1);
    });

    it('тур закрыт — переход не вызывается', async () => {
        const drv = startAt(SQUARE_TOOL);
        await flushTimer();

        tutorialService.stop();
        drawingMode.set('square');
        await flushTimer();

        expect(drv.movedFrom).toEqual([]);
        expect(drv.isActive()).toBe(false);
    });

    it('maybeStart запускает тур, если флаг завершения не установлен', () => {
        tutorialService.maybeStart();

        expect(fakeDrivers).toHaveLength(1);
        expect(fakeDrivers[0].isActive()).toBe(true);
    });

    it('maybeStart не запускает тур после установленного флага', () => {
        window.localStorage.setItem('klubok-tutorial-completed', '1');

        tutorialService.maybeStart();

        expect(fakeDrivers).toHaveLength(0);
    });

    it('maybeStart не запускает тур после завершения тура (onDestroyed ставит флаг)', () => {
        tutorialService.start();
        tutorialService.stop();
        tutorialService.maybeStart();

        expect(fakeDrivers).toHaveLength(1);
        expect(fakeDrivers[0].isActive()).toBe(false);
    });

    it('isCompleted читает localStorage и при ошибке считает тур незавершённым', () => {
        vi.spyOn(window.localStorage, 'getItem').mockImplementationOnce(() => {
            throw new Error('denied');
        });

        tutorialService.maybeStart();

        expect(fakeDrivers).toHaveLength(1);
    });

    it('повторный start при активном драйвере не создаёт новый драйвер', () => {
        tutorialService.start();
        tutorialService.start();

        expect(fakeDrivers).toHaveLength(1);
        expect(fakeDrivers[0].isActive()).toBe(true);
    });

    it('шаг выбора круга переходит после установки режима ellipse', async () => {
        const drv = startAt(ELLIPSE_TOOL);
        await flushTimer();

        drawingMode.set('ellipse');
        await flushTimer();

        expect(drv.movedFrom).toEqual([ELLIPSE_TOOL]);
        expect(drv.getActiveIndex()).toBe(PLACE_ELLIPSE);
    });

    it('onStart шага круга запоминает уже существующие эллипсы', async () => {
        shapes.set([ellipse('e1')]);
        const drv = startAt(PLACE_ELLIPSE);
        await flushTimer();

        shapes.set([ellipse('e1'), ellipse('e1')]);
        await flushTimer();
        expect(drv.movedFrom).toEqual([]);

        shapes.set([ellipse('e1'), ellipse('e2')]);
        await flushTimer();
        expect(drv.movedFrom).toEqual([PLACE_ELLIPSE]);
    });

    it('шаг контекстного меню ждёт contextMenu.visible', async () => {
        const drv = startAt(CONTEXT_MENU);
        await flushTimer();

        contextMenu.set({ visible: true, x: 1, y: 2, target: null });
        await flushTimer();

        expect(drv.movedFrom).toEqual([CONTEXT_MENU]);
    });

    it('шаг комментариев ждёт открытия панели комментариев', async () => {
        const drv = startAt(COMMENTS);
        await flushTimer();

        commentsShow.set(true);
        await flushTimer();

        expect(drv.movedFrom).toEqual([COMMENTS]);
    });

    it('очищает запланированный таймер при уходе со шага', () => {
        drawingMode.set('square');
        const drv = startAt(SQUARE_TOOL);
        expect(vi.getTimerCount()).toBeGreaterThan(0);

        drv.moveNext();

        expect(vi.getTimerCount()).toBe(0);
    });

    it('не переходит, если драйвер неактивен, хотя индекс совпадает', async () => {
        const drv = startAt(SQUARE_TOOL);
        await flushTimer();

        drawingMode.set('square');
        vi.spyOn(drv, 'isActive').mockReturnValue(false);
        await flushTimer();

        expect(drv.movedFrom).toEqual([]);
    });

    it('передаёт driver.js настройки и корректные описания шагов', () => {
        tutorialService.start();
        const drv = fakeDrivers[fakeDrivers.length - 1];
        const steps = drv.options.steps;

        expect(drv.options.showProgress).toBe(true);
        expect(steps[2].allowPageInteraction).toBe(true);
        expect(steps[4].allowPageInteraction).toBe(true);
        expect(steps[5].allowPageInteraction).toBe(true);
        expect(steps[8].allowPageInteraction).toBe(true);
        expect(steps[6].allowPageInteraction).toBe(true);

        const intro = (steps[0].popover?.description ?? '') as string;
        expect(intro).toContain('связи, оставляйте');
        expect(intro).toContain('файл. Давайте');

        expect(steps[7].popover?.description).toContain('редактирование, клонирование');
        expect(steps[8].popover?.description).toContain('нажатие. Откройте');
        expect(steps[11].popover?.description).toContain('элементы. Приятной');
    });
});
