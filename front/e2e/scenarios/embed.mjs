// Сценарий встраивания: создание кода, открытие без сессии, тема и отзыв.
// 1) A создаёт код в EmbedModal — POST /embeds, код «Активен», токен читается
//    из DOM;
// 2) аноним открывает /embed/#/token/<token> в контексте без cookie —
//    диаграмма отрисована без авторизации (единственный запрос к API —
//    GET /embed/<token>, WS нет), есть панорама, нет тулбара приложения;
// 3) тема: ?theme=dark и ?theme=light применяются к <html>; без параметра
//    переключатель меняет тему локально;
// 4) просмотры считаются на сервере; A отзывает код — DELETE /embeds/{id},
//    «Отозван» в списке, аноним получает экран ошибки.
// Запуск: make e2e-ui ARGS=embed (из корня) или cd front && bun e2e/scenarios/embed.mjs.
import assert from 'node:assert/strict';

import {
    API_BASE,
    APP_BASE,
    COOKIE_A,
    COOKIE_NAME,
    createStandData,
    cleanupStandData,
    apiRequest,
} from '../lib/stand.mjs';
import {
    launchBrowser,
    openDiagramPage,
    openEmbedPage,
    createTrafficSink,
    screenshot,
    assertTrafficClean,
    allowErrors,
    drag,
} from '../lib/browser.mjs';
import { waitFor } from '../lib/wait.mjs';
import { modal, openDiagramList, closeModal } from '../lib/ui.mjs';

const EMBED_TITLE = 'Встраивание диаграммы';
const LIST_TITLE = 'Список диаграмм';

// assertEmbedRendered проверяет страницу embed: заголовок диаграммы, панель
// управления и ничего из приложения (тулбар, статусбар, модальные окна).
async function assertEmbedRendered(page, title, tag) {
    assert.equal(
        (await page.locator('.embed-topbar .diagram-title').innerText()).trim(),
        title,
        `${tag}: embed показывает заголовок диаграммы`,
    );
    assert.equal(await page.locator('.error-screen').count(), 0, `${tag}: экрана ошибки нет`);
    for (const titleAttr of ['Центрировать', 'Показать всё', 'Экспорт в PNG', 'Экспорт в файл']) {
        assert.equal(
            await page.locator(`.embed-controls button[title="${titleAttr}"]`).count(),
            1,
            `${tag}: в embed есть «${titleAttr}»`,
        );
    }
    assert.equal(
        await page.locator('.toolbar, .navbar, .statusbar, .modal').count(),
        0,
        `${tag}: в embed нет тулбара и модальных окон приложения`,
    );
}

// canvasSnapshot — содержимое отрисованного канваса: панорама обязана его менять.
function canvasSnapshot(page) {
    return page.locator('#embed-canvas-container canvas.lower-canvas').evaluate((canvas) => canvas.toDataURL());
}

const traffic = { A: createTrafficSink(), anon: createTrafficSink() };
let browser;
let stand;
let anonContext;

try {
    stand = await createStandData({ collaborators: [] });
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

    // --- Шаг 1: A создаёт код встраивания ---
    console.log('[e2e-ui] Шаг 1: A создаёт код встраивания');
    const row = await openDiagramList(pageA, stand.title);
    await row.locator('button[title="Встраивание диаграммы"]').click();
    let access = modal(pageA, EMBED_TITLE);
    await access
        .locator('p', { hasText: 'Нет созданных кодов встраивания' })
        .waitFor({ message: 'открылось окно встраивания без кодов' });

    await access.locator('button', { hasText: 'Создать' }).click();
    const embedItem = access.locator('.embed-item');
    await embedItem.locator('.badge', { hasText: 'Активен' }).waitFor({ message: 'код встраивания создан и активен' });
    const embedsUrl = `${API_BASE}/diagrams/${stand.diagramId}/embeds`;
    assert.deepEqual(traffic.A.api, [`POST ${embedsUrl}`], 'создание кода — один POST /embeds');

    const token = (await embedItem.locator('.token-mask').innerText()).trim();
    assert.ok(token.length >= 16, `токен встраивания читается из DOM, получил «${token}»`);
    const embedId = (await apiRequest('GET', `/diagrams/${stand.diagramId}/embeds`)).json.embeds[0].id;
    await screenshot(pageA, 'embed-A-step1');
    await closeModal(pageA, EMBED_TITLE);
    await closeModal(pageA, LIST_TITLE);
    console.log('[e2e-ui] Шаг 1 OK: код создан, токен прочитан из DOM');

    // --- Шаг 2: аноним открывает embed ---
    console.log('[e2e-ui] Шаг 2: аноним открывает embed без сессии');
    const opened = await openEmbedPage(browser, { appBase: APP_BASE, token, tag: 'anon', traffic });
    anonContext = opened.context;
    const pageAnon = opened.page;
    await assertEmbedRendered(pageAnon, stand.title, 'анон');
    assert.deepEqual(await anonContext.cookies(), [], 'у анонимного контекста нет cookie');
    // Кроме флага возможностей (запрашивается любой страницей приложения) embed
    // обращается к API только за данными по токену — в частности, без users/me.
    assert.deepEqual(
        traffic.anon.requests.filter((request) => !request.endsWith('/api/features')),
        [`GET ${API_BASE}/embed/${token}`],
        'embed запрашивает из API только данные по токену',
    );
    assert.deepEqual(traffic.anon.ws, [], 'embed не открывает WebSocket');

    // Панорама: drag по канвасу меняет отрисованную картинку.
    const before = await canvasSnapshot(pageAnon);
    await drag(pageAnon, [700, 500], [760, 540]);
    await waitFor(async () => (await canvasSnapshot(pageAnon)) !== before, {
        message: 'панорама в embed сдвигает картинку',
    });
    await screenshot(pageAnon, 'embed-anon-step2');
    console.log('[e2e-ui] Шаг 2 OK: диаграмма отрисована без авторизации, панорама работает');

    // --- Шаг 3: темы ---
    console.log('[e2e-ui] Шаг 3: темы embed');
    const dark = await openEmbedPage(browser, { appBase: APP_BASE, token, theme: 'dark', tag: 'anon', traffic });
    await dark.page
        .locator('html[data-bs-theme="dark"].theme-dark')
        .waitFor({ message: '?theme=dark применяет тёмную тему' });
    assert.equal(
        await dark.page.locator('.embed-controls button[title="Сменить на светлую тему"]').count(),
        1,
        'в тёмной теме переключатель предлагает светлую',
    );
    await screenshot(dark.page, 'embed-anon-step3-dark');
    await dark.context.close();

    const light = await openEmbedPage(browser, { appBase: APP_BASE, token, theme: 'light', tag: 'anon', traffic });
    // В светлой теме класс тёмной снят, а data-bs-theme пуст (EmbedPage).
    await light.page.locator('html:not(.theme-dark)').waitFor({ message: '?theme=light применяет светлую тему' });
    assert.notEqual(
        await light.page.locator('html').getAttribute('data-bs-theme'),
        'dark',
        '?theme=light: тема html не тёмная',
    );
    await light.context.close();

    // Без параметра тема системная (светлая в headless-браузере): переключатель
    // меняет её локально, в localStorage ничего не пишется.
    await pageAnon.locator('.embed-controls button[title="Сменить на тёмную тему"]').click();
    await pageAnon
        .locator('html[data-bs-theme="dark"].theme-dark')
        .waitFor({ message: 'переключатель сменил тему на тёмную' });
    assert.deepEqual(await anonContext.cookies(), [], 'переключатель темы не заводит cookie');
    console.log('[e2e-ui] Шаг 3 OK: темы из URL и переключателя применяются');

    // --- Шаг 4: просмотры и отзыв ---
    console.log('[e2e-ui] Шаг 4: A отзывает код');
    const embeds = await apiRequest('GET', `/diagrams/${stand.diagramId}/embeds`);
    assert.equal(embeds.json.embeds.length, 1, 'REST: у диаграммы один код встраивания');
    assert.ok(
        embeds.json.embeds[0].viewsCount >= 1,
        `REST: просмотры посчитаны, получил ${embeds.json.embeds[0].viewsCount}`,
    );

    await openDiagramList(pageA, stand.title);
    await pageA
        .locator('.diagram-row', { hasText: stand.title })
        .locator('button[title="Встраивание диаграммы"]')
        .click();
    access = modal(pageA, EMBED_TITLE);
    await access
        .locator('.embed-item .badge', { hasText: 'Активен' })
        .waitFor({ message: 'окно встраивания показывает активный код' });
    assert.match(
        await access.locator('.embed-item').innerText(),
        /Просмотров: [1-9]/u,
        'в окне показан счётчик просмотров',
    );

    await access.locator('button', { hasText: 'Отозвать' }).click();
    await modal(pageA, 'Отозвать код встраивания').locator('.btn-primary', { hasText: 'Да' }).click();
    await access.locator('.embed-item .badge', { hasText: 'Отозван' }).waitFor({ message: 'код отозван' });
    assert.deepEqual(
        traffic.A.api,
        [`POST ${embedsUrl}`, `DELETE ${embedsUrl}/${embedId}`],
        'отзыв — один DELETE /embeds/{id}',
    );

    const revoked = await apiRequest('GET', `/diagrams/${stand.diagramId}/embeds`);
    assert.equal(revoked.json.embeds[0].isActive, false, 'REST: код неактивен');
    await screenshot(pageA, 'embed-A-step4');
    await closeModal(pageA, EMBED_TITLE);
    await closeModal(pageA, LIST_TITLE);

    // --- Шаг 5: аноним после отзыва ---
    console.log('[e2e-ui] Шаг 5: аноним открывает отозванный код');
    await allowErrors(traffic.anon, { url: `${API_BASE}/embed/${token}` }, async () => {
        await pageAnon.reload({ waitUntil: 'domcontentloaded' });
        await pageAnon.locator('.error-screen').waitFor({ message: 'отозванный код показывает экран ошибки' });
    });
    assert.match(await pageAnon.locator('.error-screen').innerText(), /Ошибка/u, 'экран ошибки с заголовком «Ошибка»');
    await screenshot(pageAnon, 'embed-anon-step5');
    console.log('[e2e-ui] Шаг 5 OK: отозванный код не показывает диаграмму');

    assertTrafficClean({ A: traffic.A, anon: traffic.anon });
    console.log('[e2e-ui] PASS: embed работает без сессии, темы применяются, отзыв закрывает доступ');
} catch (error) {
    console.error(`[e2e-ui] FAIL: ${error.message}`);
    console.error('[e2e-ui] Скриншоты шагов и трафик: front/e2e/artifacts/');
    console.error(`[e2e-ui] Трафик A: ${JSON.stringify(traffic.A)}`);
    console.error(`[e2e-ui] Трафик anon: ${JSON.stringify(traffic.anon)}`);
    process.exitCode = 1;
} finally {
    await anonContext?.close();
    await browser?.close();
    await cleanupStandData(stand);
}
