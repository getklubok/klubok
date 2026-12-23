// Сценарий embed-страницы: справка и ошибка загрузки данных (сеть).
// 1) аноним открывает embed по токену — диаграмма отрисована; кнопка
//    «Управление» открывает HelpModal в embed-варианте (panAlways:
//    панорамирование ЛКМ без подсказки про инструмент и пробел);
// 2) запрос GET /embed/{token} обрывается на уровне сети — EmbedPage показывает
//    экран ошибки с фолбэком «Ошибка загрузки диаграммы», прелоадер снят,
//    диаграмма не отрисована; отозванный токен и серверное сообщение покрывает
//    сценарий embed.
// Запуск: make e2e-ui ARGS=embed-error (из корня) или cd front && bun e2e/scenarios/embed-error.mjs.
import assert from 'node:assert/strict';

import { API_BASE, APP_BASE, createStandData, cleanupStandData, apiRequest } from '../lib/stand.mjs';
import {
    launchBrowser,
    openEmbedPage,
    createTrafficSink,
    screenshot,
    assertTrafficClean,
    allowErrorsSince,
    errorMarks,
} from '../lib/browser.mjs';

const traffic = { anon: createTrafficSink() };
let browser;
let stand;

try {
    stand = await createStandData({ collaborators: [] });
    const { status, json } = await apiRequest('POST', `/diagrams/${stand.diagramId}/embeds`);
    assert.equal(status, 201, 'код встраивания создаётся через REST');
    const token = json.embed.embedCode;
    assert.ok(token, 'REST вернул токен встраивания');
    console.log(`[e2e-ui] Диаграмма стенда: ${stand.diagramId}, embed: ${token}`);

    browser = await launchBrowser();
    const { page: pageAnon } = await openEmbedPage(browser, {
        appBase: APP_BASE,
        token,
        tag: 'anon',
        traffic,
    });

    // --- Шаг 1: справка в embed ---
    console.log('[e2e-ui] Шаг 1: HelpModal в embed');
    await pageAnon.locator('.embed-controls button[title="Управление"]').click();
    const help = pageAnon.locator('.help-overlay');
    await help.waitFor({ message: 'в embed открылась справка' });
    const helpText = await help.innerText();
    assert.match(helpText, /Колесико мыши/u, 'справка показывает масштабирование');
    assert.match(helpText, /ЛКМ/u, 'справка embed показывает панорамирование ЛКМ');
    assert.doesNotMatch(helpText, /Инструмент «Рука»/u, 'в embed нет инструмента «Рука»');
    assert.doesNotMatch(helpText, /Пробел/u, 'в embed нет временной панорамы пробелом');
    await screenshot(pageAnon, 'embed-error-anon-step1');
    await help.locator('.help-modal button', { hasText: 'Закрыть' }).click();
    await help.waitFor({ state: 'detached', message: 'справка закрылась' });
    console.log('[e2e-ui] Шаг 1 OK: справка embed показывает panAlways-подсказки');

    // --- Шаг 2: обрыв сети при загрузке embed ---
    console.log('[e2e-ui] Шаг 2: загрузка embed при сетевой ошибке');
    const embedUrl = `${API_BASE}/embed/${token}`;
    const marks = errorMarks(traffic.anon);
    await pageAnon.route(
        (url) => url.pathname === `/api/embed/${token}`,
        (route) => route.abort(),
    );
    await pageAnon.reload({ waitUntil: 'domcontentloaded' });

    const errorScreen = pageAnon.locator('.error-screen');
    await errorScreen.waitFor({ message: 'сетевая ошибка показывает экран ошибки embed' });
    await pageAnon.locator('.loading-screen').waitFor({ state: 'detached', message: 'прелоадер снят' });
    const errorText = await errorScreen.innerText();
    assert.match(errorText, /Ошибка/u, 'экран ошибки с заголовком «Ошибка»');
    assert.match(errorText, /Ошибка загрузки диаграммы/u, 'фолбэк-сообщение при сетевой ошибке');
    assert.equal(
        await pageAnon.locator('.embed-topbar .diagram-title').innerText(),
        '',
        'диаграмма не загружена — заголовка нет',
    );
    // Упавший запрос — ожидаемый: снимаем его с трафика и проверяем, что он был.
    allowErrorsSince(traffic.anon, { url: embedUrl }, marks);
    await screenshot(pageAnon, 'embed-error-anon-step2');
    console.log('[e2e-ui] Шаг 2 OK: сетевая ошибка показывает экран ошибки');

    assertTrafficClean({ anon: traffic.anon });
    console.log('[e2e-ui] PASS: embed показывает справку и экран ошибки при обрыве загрузки');
} catch (error) {
    console.error(`[e2e-ui] FAIL: ${error.message}`);
    console.error('[e2e-ui] Скриншоты шагов и трафик: front/e2e/artifacts/');
    console.error(`[e2e-ui] Трафик anon: ${JSON.stringify(traffic.anon)}`);
    process.exitCode = 1;
} finally {
    await browser?.close();
    await cleanupStandData(stand);
}
