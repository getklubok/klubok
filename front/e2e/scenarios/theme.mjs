// Сценарий темы: переключение из меню «Тема».
// 1) по умолчанию системная тема (в headless — светлая): атрибуты <html>, фон
//    канваса и светлая заливка фигур;
// 2) «Тёмная» — <html data-bs-theme="dark" class="theme-dark">, фон и заливка
//    перекрашены, выбор записан в localStorage;
// 3) перезагрузка — тёмная тема сохранена;
// 4) «Светлая» — светлая тема, выбор записан;
// 5) «Системная» — следует за prefers-color-scheme без перезагрузки.
// Переключение темы — локальное: ни одного запроса к API, кроме чтения диаграммы.
// Запуск: make e2e-ui ARGS=theme (из корня) или cd front && bun e2e/scenarios/theme.mjs.
import assert from 'node:assert/strict';

import { APP_BASE, COOKIE_A, COOKIE_NAME, createStandData, cleanupStandData, fetchDiagramInfo } from '../lib/stand.mjs';
import { launchBrowser, openDiagramPage, createTrafficSink, screenshot, assertTrafficClean } from '../lib/browser.mjs';
import { waitFor, wsEvents } from '../lib/wait.mjs';
import { reloadPage, canvasBackground } from '../lib/edit.mjs';

const THEME_KEY = 'klubok-theme';
// getComputedStyle отдаёт фон контейнера в rgb().
const LIGHT_BACKGROUND = 'rgb(248, 249, 250)';
const DARK_BACKGROUND = 'rgb(26, 26, 46)';

const traffic = { A: createTrafficSink() };
let browser;
let stand;

const storedTheme = (page) => page.evaluate((key) => localStorage.getItem(key), THEME_KEY);

// shapeFills — заливки фигуры на канвасе (цвета верхней группы): перекрашиваются
// под тему вместе с фоном (CanvasManager.recolorAll).
function shapeFills(page, shapeId) {
    return page.evaluate((id) => {
        const canvas = window.__klubokE2ECanvas;
        if (!canvas) throw new Error('E2E-хук __klubokE2ECanvas не инициализирован');

        const shape = canvas.getObjects().find((obj) => obj.name === id);
        if (!shape) throw new Error(`Фигура ${id} не найдена на канвасе`);

        return shape.getObjects().map((obj) => obj.fill);
    }, shapeId);
}

// selectTheme выбирает пункт в меню «Тема».
async function selectTheme(page, name) {
    await page.locator('.tools button', { hasText: 'Тема' }).click();
    await page.locator('.tools .dropdown-menu .dropdown-item', { hasText: name }).click();
}

// assertTheme ждёт применённой темы: атрибуты <html>, класс тёмной и фон канваса.
async function assertTheme(page, theme, message) {
    const html = page.locator('html');
    if (theme === 'dark') {
        await page.locator('html[data-bs-theme="dark"].theme-dark').waitFor({ state: 'attached', message });
    } else {
        await page.locator('html[data-bs-theme="light"]:not(.theme-dark)').waitFor({ state: 'attached', message });
    }
    await waitFor(
        async () => (await canvasBackground(page)) === (theme === 'dark' ? DARK_BACKGROUND : LIGHT_BACKGROUND),
        {
            message: `${message}: фон канваса перекрашен`,
        },
    );
    assert.equal(
        await html.evaluate((node) => node.style.getPropertyValue('color-scheme')),
        theme,
        `${message}: color-scheme <html>`,
    );
}

// activeTheme — активный пункт меню «Тема».
async function activeTheme(page) {
    await page.locator('.tools button', { hasText: 'Тема' }).click();
    const name = (await page.locator('.tools .dropdown-menu .dropdown-item.active').innerText()).trim();
    await page.locator('.tools button', { hasText: 'Тема' }).click();

    return name;
}

try {
    stand = await createStandData();
    const [shapeA] = stand.shapes;
    // Снимок серверного состояния до переключений: сервер дополняет фигуру
    // полями по умолчанию, поэтому сверять надо с ним, а не с фикстурой.
    const serverBefore = await fetchDiagramInfo(stand.diagramId);
    console.log(`[e2e-ui] Диаграмма стенда: ${stand.diagramId}`);

    browser = await launchBrowser();
    const pageA = await openDiagramPage(browser, {
        appBase: APP_BASE,
        diagramId: stand.diagramId,
        traffic,
        cookieName: COOKIE_NAME,
        cookie: COOKIE_A,
        tag: 'A',
        expectedShapes: stand.shapes.length,
    });

    // --- Шаг 1: системная тема по умолчанию ---
    console.log('[e2e-ui] Шаг 1: системная тема по умолчанию (светлая)');
    await assertTheme(pageA, 'light', 'системная тема в светлом окружении — светлая');
    assert.equal(await storedTheme(pageA), 'system', 'A: по умолчанию выбрана системная тема');
    assert.equal(await activeTheme(pageA), 'Системная', 'A: в меню активна «Системная»');
    const lightFills = await shapeFills(pageA, shapeA.id);
    await screenshot(pageA, 'theme-A-step1');
    console.log('[e2e-ui] Шаг 1 OK: светлая тема');

    // --- Шаг 2: тёмная ---
    console.log('[e2e-ui] Шаг 2: A выбирает тёмную тему');
    let requestsBefore = traffic.A.requests.length;
    await selectTheme(pageA, 'Тёмная');
    await assertTheme(pageA, 'dark', '«Тёмная» применяет тёмную тему');
    assert.equal(await storedTheme(pageA), 'dark', 'A: выбор записан в localStorage');
    assert.equal(await activeTheme(pageA), 'Тёмная', 'A: в меню активна «Тёмная»');
    const darkFills = await shapeFills(pageA, shapeA.id);
    assert.notDeepEqual(darkFills, lightFills, 'A: цвета фигуры перекрашены под тёмную тему');
    await screenshot(pageA, 'theme-A-step2');
    console.log('[e2e-ui] Шаг 2 OK: тёмная тема');

    // --- Шаг 3: перезагрузка ---
    console.log('[e2e-ui] Шаг 3: тёмная тема переживает перезагрузку');
    await reloadPage(pageA, traffic.A);
    // Тему до загрузки приложения ставит theme-init.js (без мигания светлой).
    assert.equal(
        await pageA.locator('html').evaluate((node) => node.classList.contains('theme-dark')),
        true,
        'A: после перезагрузки <html> с классом тёмной темы',
    );
    await assertTheme(pageA, 'dark', 'после перезагрузки тёмная тема сохранена');
    assert.equal(await activeTheme(pageA), 'Тёмная', 'A: в меню после перезагрузки активна «Тёмная»');
    await screenshot(pageA, 'theme-A-step3');
    console.log('[e2e-ui] Шаг 3 OK: тёмная тема сохранена');

    // Перезагрузка делает свой набор GET: ниже считаются только переключения темы.
    requestsBefore = traffic.A.requests.length;
    // --- Шаг 4: светлая ---
    console.log('[e2e-ui] Шаг 4: A выбирает светлую тему');
    await selectTheme(pageA, 'Светлая');
    await assertTheme(pageA, 'light', '«Светлая» применяет светлую тему');
    assert.equal(await storedTheme(pageA), 'light', 'A: выбор записан в localStorage');
    assert.equal(await activeTheme(pageA), 'Светлая', 'A: в меню активна «Светлая»');
    assert.deepEqual(await shapeFills(pageA, shapeA.id), lightFills, 'A: цвета фигуры вернулись к светлой теме');
    console.log('[e2e-ui] Шаг 4 OK: светлая тема');

    // --- Шаг 5: системная следует за prefers-color-scheme ---
    console.log('[e2e-ui] Шаг 5: системная тема следует за системой');
    await pageA.emulateMedia({ colorScheme: 'dark' });
    await selectTheme(pageA, 'Системная');
    await assertTheme(pageA, 'dark', '«Системная» в тёмном окружении — тёмная');
    assert.equal(await storedTheme(pageA), 'system', 'A: выбор записан в localStorage');

    await pageA.emulateMedia({ colorScheme: 'light' });
    await assertTheme(pageA, 'light', 'смена системной темы применяется без перезагрузки');
    await screenshot(pageA, 'theme-A-step5');
    console.log('[e2e-ui] Шаг 5 OK: системная тема следит за системой');

    // Тема — локальная настройка: после загрузки диаграммы ни одного запроса к API
    // и ни одной отправки в WS (кроме ответов на ping).
    assert.equal(traffic.A.requests.length, requestsBefore, 'переключение темы не обращается к API');
    assert.deepEqual(
        wsEvents(traffic.A, { direction: 'SENT' }).filter((frame) => frame.payload.type !== 'ws:pong'),
        [],
        'переключение темы ничего не отправляет в WS',
    );

    // Состояние на сервере не изменилось: перекраска объектов канваса под тему
    // не должна попадать в автосейв.
    assert.deepEqual(await fetchDiagramInfo(stand.diagramId), serverBefore, 'REST: диаграмма не изменилась');

    assertTrafficClean({ A: traffic.A });
    console.log('[e2e-ui] PASS: тема применяется, сохраняется и следует за системой');
} catch (error) {
    console.error(`[e2e-ui] FAIL: ${error.message}`);
    console.error('[e2e-ui] Скриншоты шагов и трафик: front/e2e/artifacts/');
    console.error(`[e2e-ui] Трафик A: ${JSON.stringify(traffic.A)}`);
    process.exitCode = 1;
} finally {
    await browser?.close();
    await cleanupStandData(stand);
}
