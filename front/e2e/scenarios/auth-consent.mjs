// Сценарий cookie-согласия и ссылки активации.
// 1) без согласия приложение закрыто баннером: нет канваса;
// 2) «Отказаться» — экран блокировки, выбор сохранён и переживает перезагрузку,
//    баннер с выбором больше не показывается;
// 3) «Согласиться» — перезагрузка, приложение открыто, в localStorage «accepted»;
// 4) ссылка активации с плохим кодом — один POST /users/activate с 404 и экран
//    «Ошибка активации аккаунта» вместо приложения.
// Запуск: make e2e-ui ARGS=auth-consent (из корня) или cd front && bun e2e/scenarios/auth-consent.mjs.
import assert from 'node:assert/strict';

import {
    API_BASE,
    APP_BASE,
    COOKIE_A,
    COOKIE_NAME,
    createStandData,
    cleanupStandData,
    fetchDiagramInfo,
} from '../lib/stand.mjs';
import {
    launchBrowser,
    openAppPage,
    createTrafficSink,
    screenshot,
    assertTrafficClean,
    allowErrorsSince,
    errorMarks,
} from '../lib/browser.mjs';
import { waitFor } from '../lib/wait.mjs';
import { waitDiagramOpened } from '../lib/edit.mjs';

const BANNER_TITLE = 'Использование cookie-файлов';
const BLOCKED_TITLE = 'Cookie-файлы отключены';
const ACTIVATION_ERROR_TITLE = 'Ошибка активации аккаунта';
const CONSENT_KEY = 'cookieConsent';

const traffic = { A: createTrafficSink(), anon: createTrafficSink() };
let browser;
let stand;

const consentOf = (page) => page.evaluate((key) => localStorage.getItem(key), CONSENT_KEY);
// Заголовок сравнивается с регистром: у экрана блокировки в тексте есть
// «использование cookie-файлов», и независимый от регистра hasText путал бы окна.
const cookieModal = (page, title) =>
    page.locator('.cookie-modal').filter({ has: page.locator('h4', { hasText: title }) });

// assertAppClosed: баннер закрывает приложение — канвас (и весь интерфейс
// диаграммы) не отрисован. За баннером App.svelte всё равно запрашивает
// диаграмму и подключается к WS — сценарий это не запрещает.
async function assertAppClosed(page, tag, message) {
    assert.equal(await page.locator('#canvas-container').count(), 0, `${tag} ${message}: канвас не показан`);
    assert.equal(await page.locator('.toolbar, .statusbar').count(), 0, `${tag} ${message}: нет тулбара и статусбара`);
}

try {
    stand = await createStandData();
    console.log(`[e2e-ui] Диаграмма стенда: ${stand.diagramId}`);

    browser = await launchBrowser();

    // --- Шаг 1: баннер без согласия ---
    console.log('[e2e-ui] Шаг 1: без согласия приложение закрыто баннером');
    const pageA = await openAppPage(browser, {
        appBase: APP_BASE,
        hash: `#/diagrams/${stand.diagramId}`,
        traffic,
        cookieName: COOKIE_NAME,
        cookie: COOKIE_A,
        tag: 'A',
        acceptConsent: false,
    });
    // Баннер показывается после проверки сессии (до этого — прелоадер).
    await waitFor(async () => (await traffic.A.requests.filter((call) => call.endsWith('/users/me')).length) > 0, {
        message: 'A: приложение проверило сессию',
    });
    await cookieModal(pageA, BANNER_TITLE).waitFor({ message: 'показан баннер cookie-согласия' });
    assert.equal(await consentOf(pageA), null, 'A: согласие ещё не записано');
    assert.equal(
        await cookieModal(pageA, BANNER_TITLE).locator('button', { hasText: 'Отказаться' }).count(),
        1,
        'A: в баннере есть «Отказаться»',
    );
    await assertAppClosed(pageA, 'A', 'без согласия');
    await screenshot(pageA, 'auth-consent-A-step1');
    console.log('[e2e-ui] Шаг 1 OK: без согласия приложение не показано');

    // --- Шаг 2: отказ ---
    console.log('[e2e-ui] Шаг 2: A отказывается от cookie');
    await cookieModal(pageA, BANNER_TITLE).locator('button', { hasText: 'Отказаться' }).click();
    await cookieModal(pageA, BLOCKED_TITLE).waitFor({ message: 'показан экран блокировки' });
    assert.equal(await consentOf(pageA), 'rejected', 'A: отказ записан в localStorage');
    assert.equal(
        await cookieModal(pageA, BLOCKED_TITLE).locator('button', { hasText: 'Отказаться' }).count(),
        0,
        'A: на экране блокировки нет повторного отказа',
    );
    await assertAppClosed(pageA, 'A', 'после отказа');
    await screenshot(pageA, 'auth-consent-A-step2');

    await pageA.reload({ waitUntil: 'domcontentloaded' });
    await cookieModal(pageA, BLOCKED_TITLE).waitFor({ message: 'после перезагрузки снова экран блокировки' });
    assert.equal(await cookieModal(pageA, BANNER_TITLE).count(), 0, 'A: баннер с выбором больше не показывается');
    await assertAppClosed(pageA, 'A', 'после перезагрузки с отказом');
    console.log('[e2e-ui] Шаг 2 OK: отказ блокирует приложение и переживает перезагрузку');

    // --- Шаг 3: согласие с экрана блокировки ---
    console.log('[e2e-ui] Шаг 3: A соглашается с экрана блокировки');
    const apiBefore = traffic.A.api.length;
    await cookieModal(pageA, BLOCKED_TITLE).locator('button', { hasText: 'Согласиться' }).click();
    const openedId = await waitDiagramOpened(pageA, traffic.A, {
        shapes: stand.shapes.length,
        message: 'после согласия приложение открыло диаграмму',
    });
    assert.equal(openedId, stand.diagramId, 'A: после согласия открыта та же диаграмма');
    assert.equal(await consentOf(pageA), 'accepted', 'A: согласие записано в localStorage');
    assert.equal(await pageA.locator('.cookie-overlay').count(), 0, 'A: баннер и экран блокировки сняты');
    assert.equal(traffic.A.api.length, apiBefore, 'A: согласие не отправляет никаких записей');
    await screenshot(pageA, 'auth-consent-A-step3');
    console.log('[e2e-ui] Шаг 3 OK: после согласия приложение работает');

    // Согласие хранится только в localStorage: на сервере диаграмма не изменилась,
    // а без cookie сессии она по-прежнему недоступна.
    const info = await fetchDiagramInfo(stand.diagramId);
    assert.deepEqual(
        info.shapes.map((s) => s.id).sort(),
        stand.shapes.map((s) => s.id).sort(),
        'REST: диаграмма не изменилась',
    );
    // Только статус: тело этого 401 — невалидный JSON (неэкранированные кавычки
    // в сообщении сервера), apiRequest на нём падает. Пустое значение cookie не
    // годится — bun его не отправляет.
    const anonAccess = await fetch(`${API_BASE}/diagrams/${stand.diagramId}`, {
        headers: { Cookie: `${COOKIE_NAME}=e2e-no-session` },
    });
    assert.equal(anonAccess.status, 401, 'REST: без сессии диаграмма недоступна');

    // --- Шаг 4: ссылка активации с плохим кодом ---
    console.log('[e2e-ui] Шаг 4: ссылка активации с плохим кодом');
    const anonMarks = errorMarks(traffic.anon);
    const pageAnon = await openAppPage(browser, {
        appBase: APP_BASE,
        hash: `#/activate/${stand.userIds.A}/bad-code`,
        traffic,
        cookieName: COOKIE_NAME,
        cookie: null,
        tag: 'anon',
    });
    const activationUrl = `${API_BASE}/users/activate`;
    const errorBox = pageAnon.locator('.modal', { hasText: ACTIVATION_ERROR_TITLE });
    await errorBox.waitFor({ message: 'показан экран ошибки активации' });

    // Плохой код — штатный ответ 404; пользователь видит объяснение, а не пустую страницу.
    await allowErrorsSince(traffic.anon, { url: activationUrl }, anonMarks);
    assert.equal(
        (await errorBox.locator('.modal-body').textContent())?.trim(),
        'user not found',
        'экран активации объясняет причину ошибки',
    );
    assert.deepEqual(traffic.anon.api, [`POST ${activationUrl}`], 'активация — один POST /users/activate');
    assert.equal(
        await pageAnon.evaluate((key) => localStorage.getItem(key)),
        null,
        'неизвестная ссылка активации не заводит cookie-согласие',
        CONSENT_KEY,
    );
    assert.equal(await pageAnon.locator('#canvas-container').count(), 0, 'анон: приложения за экраном ошибки нет');
    assert.deepEqual(traffic.anon.ws, [], 'анон: диаграммный WS не открывался');
    await screenshot(pageAnon, 'auth-consent-anon-step4');
    console.log('[e2e-ui] Шаг 4 OK: плохой код активации даёт экран ошибки');

    assertTrafficClean({ A: traffic.A, anon: traffic.anon });
    console.log('[e2e-ui] PASS: cookie-согласие шлюзует приложение, ошибка активации видна пользователю');
} catch (error) {
    console.error(`[e2e-ui] FAIL: ${error.message}`);
    console.error('[e2e-ui] Скриншоты шагов и трафик: front/e2e/artifacts/');
    for (const [tag, sink] of Object.entries(traffic)) {
        console.error(`[e2e-ui] Трафик ${tag}: ${JSON.stringify(sink)}`);
    }
    process.exitCode = 1;
} finally {
    await browser?.close();
    await cleanupStandData(stand);
}
