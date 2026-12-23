// Хелперы сценариев правки (создание/удаление шейпов): прокрутка дебаунса
// автосейва, индикатор синхронизации и локальное состояние канваса. См. front/e2e/README.md.
import assert from 'node:assert/strict';

import { drag, sceneToScreen } from './browser.mjs';
import { settle, waitFor, waitWsConnected } from './wait.mjs';

// Автосейв дебаунсится на 2с (AutoSaveService.debounceDelay): сценарии
// прокручивают таймеры страниц (page.clock.install), чтобы не ждать реальные
// секунды на каждом шаге.
export const AUTOSAVE_DEBOUNCE_MS = 2000;
// После прокрутки таймера эхо-запрос (если баг вернётся) должен успеть дойти
// до перехвата Playwright — это короткий settle для негативной проверки.
export const ECHO_SETTLE_MS = 500;
export const APP_LOAD_TIMEOUT_MS = 15_000;

export async function fastForwardSave(page) {
    await page.clock.fastForward(AUTOSAVE_DEBOUNCE_MS);
}

// waitSaved ждёт положительного условия шага «локальная правка сохранена»:
// индикатор синхронизации (StatusBar) прошёл saving → saved после прокрутки
// дебаунса автосейва.
export async function waitSaved(page, message) {
    await page.locator('.sync-status.saving').waitFor({
        state: 'attached',
        timeout: 10_000,
        message: 'автосейв запустился (индикатор «Сохранение»)',
    });
    await fastForwardSave(page);
    await page.locator('.sync-status.saved').waitFor({ state: 'attached', timeout: 10_000, message });
}

// assertNoWrites: клиент только применял чужие правки и не запускал сохранение.
// Проверяется в два слоя: индикатор синхронизации не уходил из «Синхронизировано»
// (автосейв не запускался вообще) и после прокрутки таймеров не ушло ни одного
// запроса (даже если дифф пуст — запроса не будет, но запуск уже виден в UI).
export async function assertNoWrites(page, sink, tag, message) {
    const status = await page.locator('.sync-status').textContent();
    assert.equal(
        status?.trim(),
        'Синхронизировано',
        `${tag} ${message}: индикатор синхронизации должен остаться «Синхронизировано», получил «${status?.trim()}»`,
    );
    await fastForwardSave(page);
    await settle(ECHO_SETTLE_MS);
    assert.equal(sink.api.length, 0, `${tag} ${message}: [${sink.api.join('; ')}]`);
}

// waitShapes ждёт число фигур на канвасе (data-shapes из Canvas.svelte):
// локальное состояние клиента, а не полученный WS-кадр.
export function waitShapes(page, count, message) {
    return page.locator(`#canvas-container[data-shapes="${count}"]`).waitFor({ state: 'attached', message });
}

// clickPoint переводит смещение от центра канваса в экранную точку.
export async function clickPoint(page, offset) {
    const center = await page.evaluate(() => {
        const canvas = window.__klubokE2ECanvas;
        if (!canvas) throw new Error('E2E-хук __klubokE2ECanvas не инициализирован');

        return { x: canvas.getWidth() / 2, y: canvas.getHeight() / 2 };
    });

    return [center.x + offset.x, center.y + offset.y];
}

// screenToScene — обратный к sceneToScreen: координата сцены для экранной точки
// (без учёта зума: сценарии работают с видом после центрирования).
export function screenToScene(vpt, [x, y]) {
    return { x: (x - vpt[4]) / vpt[0], y: (y - vpt[5]) / vpt[3] };
}

// shapeCenter возвращает экранную точку центра фигуры (по payload с сервера).
export function shapeCenter(vpt, shape) {
    const [x, y] = sceneToScreen(vpt, { x: shape.l + shape.w / 2, y: shape.t + shape.h / 2 });
    return [x, y];
}

// dragFromScene тянет шейп из центра на смещение в координатах сцены:
// экранные точки считаются через viewportTransform страницы.
export async function dragFromScene(page, vpt, shape, delta) {
    await drag(
        page,
        shapeCenter(vpt, shape),
        sceneToScreen(vpt, { x: shape.l + shape.w / 2 + delta.x, y: shape.t + shape.h / 2 + delta.y }),
    );
}

// reloadPage перезагружает страницу и ждёт той же готовности, что openDiagramPage.
// Закрытие старого WS — штатное событие перезагрузки, снимаем его из трафика.
export async function reloadPage(page, sink) {
    const wsErrorsBefore = sink.wsErrors.length;
    await page.reload({ waitUntil: 'domcontentloaded' });
    await page.waitForSelector('#canvas-container canvas', { timeout: APP_LOAD_TIMEOUT_MS });
    await waitWsConnected(sink, {
        timeout: APP_LOAD_TIMEOUT_MS,
        message: 'приложение переподключилось к WS после перезагрузки',
    });
    sink.wsErrors.splice(wsErrorsBefore);
}

// canvasShapePosition читает позицию фигуры прямо из объекта канваса — то, что
// реально нарисовано. DebugPanel обновляется по object:moving/modified, которые
// есть только у редактора, поэтому для зрителя она не видит локальных сдвигов.
export function canvasShapePosition(page, shapeId) {
    return page.evaluate((id) => {
        const canvas = window.__klubokE2ECanvas;
        if (!canvas) throw new Error('E2E-хук __klubokE2ECanvas не инициализирован');

        const shape = canvas.getObjects().find((obj) => obj.name === id);
        if (!shape) throw new Error(`Фигура ${id} не найдена на канвасе`);

        return { left: shape.left, top: shape.top };
    }, shapeId);
}

// canvasConnections считает связи на канвасе (группы с isConnection из
// FabricManager.createConnection): локальное состояние клиента.
export function canvasConnections(page) {
    return page.evaluate(() => {
        const canvas = window.__klubokE2ECanvas;
        if (!canvas) throw new Error('E2E-хук __klubokE2ECanvas не инициализирован');

        return canvas.getObjects().filter((obj) => obj.isConnection === true).length;
    });
}

// COMMENT_BADGE_UNREAD_FILL из constants.ts: sourceFill бейджа хранит светлый
// исходный цвет независимо от темы.
const COMMENT_BADGE_UNREAD_FILL = '#F59E0B';

// commentBadges читает бейджи комментариев прямо с канваса (CommentBadgeManager
// добавляет их отдельными группами «круг + число» без name): { count, unread } —
// локальное состояние клиента, а не полученный WS-кадр.
export function commentBadges(page) {
    return page.evaluate((unreadFill) => {
        const canvas = window.__klubokE2ECanvas;
        if (!canvas) throw new Error('E2E-хук __klubokE2ECanvas не инициализирован');

        return canvas
            .getObjects()
            .filter((obj) => {
                const parts = obj.getObjects?.() ?? [];

                return (
                    !obj.name &&
                    !obj.isConnection &&
                    parts.length === 2 &&
                    parts[0].type === 'circle' &&
                    parts[1].type === 'text'
                );
            })
            .map((badge) => {
                const [circle, text] = badge.getObjects();

                return { count: Number(text.text), unread: circle.sourceFill === unreadFill };
            });
    }, COMMENT_BADGE_UNREAD_FILL);
}

// Кнопки тулбара: что доступно зрителю и что должно быть скрыто.
const VIEWER_TOOLS = ['Выбор', 'Рука: Панорамирование', 'Экспорт в PNG', 'Экспорт в файл'];
const EDITOR_TOOLS = [
    'Квадрат',
    'Круг',
    'Ромб',
    'Контейнер',
    'Текст',
    'Стрелка',
    'Изображение',
    'Отменить (Ctrl+Z)',
    'Вернуть (Ctrl+Shift+Z)',
];

// assertViewerUi проверяет read-only в UI: бейдж «Просмотр» в статусбаре, в
// тулбаре только просмотр/экспорт, без загрузки изображения.
export async function assertViewerUi(page, tag) {
    const toolTitles = await page
        .locator('.toolbar button')
        .evaluateAll((buttons) => buttons.map((button) => button.getAttribute('title')));
    for (const title of VIEWER_TOOLS) {
        assert.ok(
            toolTitles.includes(title),
            `${tag}: тулбар зрителя должен содержать «${title}»: [${toolTitles.join('; ')}]`,
        );
    }
    for (const title of EDITOR_TOOLS) {
        assert.ok(!toolTitles.includes(title), `${tag}: тулбар зрителя не должен содержать «${title}»`);
    }
    assert.equal(
        await page.locator('.toolbar input[type="file"]').count(),
        0,
        `${tag}: у зрителя не должно быть input загрузки изображения`,
    );
    assert.deepEqual(
        await page
            .locator('.statusbar .badge')
            .allTextContents()
            .then((labels) => labels.map((label) => label.replace(/\s+/gu, ''))),
        ['Просмотр'],
        `${tag}: бейдж прав должен показывать «Просмотр»`,
    );
}

// remoteCursors читает чужие курсоры прямо с канваса (FabricManager.createRemoteCursor:
// группы «круг + буква + уголок» без name): локальное состояние клиента. Своего
// курсора на канвасе нет, поэтому число групп — это число видимых участников.
export function remoteCursors(page) {
    return page.evaluate(() => {
        const canvas = window.__klubokE2ECanvas;
        if (!canvas) throw new Error('E2E-хук __klubokE2ECanvas не инициализирован');

        return canvas
            .getObjects()
            .filter((obj) => {
                const parts = obj.getObjects?.() ?? [];

                return !obj.name && !obj.isConnection && parts.length === 3 && parts[0].type === 'circle';
            })
            .map((cursor) => ({ left: cursor.left, top: cursor.top }));
    });
}

// canvasBackground — видимый фон диаграммы: вычисленный background-color
// контейнера канваса (CSS-переменная --diagram-bg текущей темы; у самого
// fabric-канваса backgroundColor не задаётся).
export function canvasBackground(page) {
    return page.evaluate(() => getComputedStyle(document.querySelector('#canvas-container')).backgroundColor);
}

// waitDiagramOpened ждёт, когда приложение перешло на диаграмму (создание,
// клон, автосоздание в списке, перезагрузка после согласия на cookie), и она
// готова: <canvas>, новый ws:connected и (если задано) число фигур. Возвращает
// id диаграммы из hash; exclude — id, которые переходом не считаются (диаграмма,
// с которой сценарий уходит: hash меняется позже ответа API). Закрытие прежнего
// WS — штатное событие смены диаграммы, его снимает сценарий.
export async function waitDiagramOpened(
    page,
    sink,
    { wsSince = 0, shapes, exclude = [], message = 'приложение открыло диаграмму' },
) {
    const diagramId = await waitFor(
        () => {
            const match = /^#\/diagrams\/([0-9A-Za-z]{26})$/u.exec(new URL(page.url()).hash);

            return match && !exclude.includes(match[1]) ? match[1] : null;
        },
        { timeout: APP_LOAD_TIMEOUT_MS, message },
    );

    await page.waitForSelector('#canvas-container canvas', { timeout: APP_LOAD_TIMEOUT_MS });
    await waitWsConnected(sink, {
        since: wsSince,
        timeout: APP_LOAD_TIMEOUT_MS,
        message: `${message}: подключение к WS`,
    });

    if (typeof shapes === 'number') {
        await waitShapes(page, shapes, `${message}: на канвасе ${shapes} фигур`);
    }

    return diagramId;
}
