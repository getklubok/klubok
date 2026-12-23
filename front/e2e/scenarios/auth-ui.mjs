// Сценарий входа/регистрации в реальном браузере: форма, политика, активация,
// редирект и cookie-сессия.
// 1) без cookie и без автосоздания аккаунта открывается AuthModal (вкладки
//    «Вход»/«Регистрация»), канваса и WS нет — только 401 /users/me и 404 /users/fake;
// 2) ссылка политики в регистрации открывает Privacy: реальный GET /privacy.md,
//    Markdown отрендерен и очищен, модалка закрывается;
// 3) регистрация: кнопка заблокирована без согласия, отправка — один
//    POST /users/register, затем экран активации вместо приложения;
// 4) ссылка активации: POST /users/activate ставит cookie и редиректит на
//    origin без hash — приложение открывает диаграмму (WS), пользователь создан;
// 5) вход из нового контекста: POST /users/login → код из БД → POST
//    /users/login/verify, перезагрузка и список диаграмм пользователя.
// Запуск: make e2e-ui ARGS=auth-ui (из корня) или cd front && bun e2e/scenarios/auth-ui.mjs.
import assert from 'node:assert/strict';

import { ulid } from 'ulid';

import {
    API_BASE,
    APP_BASE,
    COOKIE_A,
    COOKIE_B,
    COOKIE_C,
    COOKIE_D,
    COOKIE_NAME,
    createStandData,
    cleanupStandData,
    queryStandSql,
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
import { waitDiagramOpened } from '../lib/edit.mjs';

const PRIVACY_TITLE = 'Политика в отношении обработки персональных данных';
const ACTIVATION_SCREEN_TITLE = 'Активация аккаунта';
// Домены стенда: пользователь создаётся через UI и убирается из БД в finally.
const authUserSuffix = ulid().toLowerCase();
const authEmail = `e2e-auth-${authUserSuffix}@stand.local`;
const authUsername = `e2e${authUserSuffix}`;

const traffic = { anon: createTrafficSink(), login: createTrafficSink() };
let browser;
let stand;
let userId;

// authModal сужает поиск до формы входа/регистрации (у Privacy вложенная модалка).
function authModal(page) {
    return page.locator('.modal', { has: page.locator('.nav-tabs') });
}

function privacyModal(page) {
    return page.locator('.modal .modal', { hasText: PRIVACY_TITLE });
}

// stripAuthProbeErrors снимает штатные ошибки проверки сессии анонима:
// 401 /users/me и 404 /users/fake при выключенном автосоздании аккаунтов.
function stripAuthProbeErrors(sink, marks) {
    allowErrorsSince(sink, { url: `${API_BASE}/users/me` }, marks);
    allowErrorsSince(
        sink,
        { url: `${API_BASE}/users/fake`, console: /Ошибка создания автоматического аккаунта/u },
        marks,
    );
}

function cookieValue(context, name) {
    return context.cookies().then((cookies) => cookies.find((cookie) => cookie.name === name)?.value ?? null);
}

// cleanupAuthUser убирает созданного через UI пользователя и его диаграммы:
// cleanupStandData знает только фиксированных stand-пользователей.
function cleanupAuthUser() {
    if (!userId) return;

    queryStandSql(`
		DELETE FROM diagrams WHERE id IN (
			SELECT diagram_id FROM diagram_collaborators WHERE user_id = '${userId}'
		);
		DELETE FROM privacy_log WHERE user_id = '${userId}';
		DELETE FROM users WHERE id = '${userId}';
	`);
}

try {
    stand = await createStandData({ collaborators: [] });
    console.log(`[e2e-ui] Диаграмма стенда: ${stand.diagramId}, тестовый пользователь: ${authEmail}`);

    browser = await launchBrowser();

    // --- Шаг 1: AuthModal без сессии ---
    console.log('[e2e-ui] Шаг 1: аноним открывает приложение — форма входа');
    const anonMarks = errorMarks(traffic.anon);
    const pageAnon = await openAppPage(browser, {
        appBase: APP_BASE,
        traffic,
        cookieName: COOKIE_NAME,
        cookie: null,
        tag: 'anon',
    });
    await authModal(pageAnon).waitFor({ message: 'показана AuthModal без сессии' });
    stripAuthProbeErrors(traffic.anon, anonMarks);

    assert.equal(await pageAnon.locator('#login-email').count(), 1, 'по умолчанию активна вкладка входа');
    assert.equal(
        await pageAnon.locator('.modal .nav-tabs button', { hasText: 'Регистрация' }).count(),
        1,
        'есть вкладка регистрации',
    );
    assert.equal(await pageAnon.locator('#canvas-container').count(), 0, 'канвас не показан');
    assert.deepEqual(traffic.anon.ws, [], 'аноним не подключается к диаграммному WS');
    await screenshot(pageAnon, 'auth-ui-anon-step1');
    console.log('[e2e-ui] Шаг 1 OK: форма входа показана, приложение закрыто');

    // --- Шаг 2: Privacy в форме регистрации ---
    console.log('[e2e-ui] Шаг 2: регистрация, политика конфиденциальности');
    await pageAnon.locator('.modal .nav-tabs button', { hasText: 'Регистрация' }).click();
    const registerButton = pageAnon.locator('form button[type="submit"]', { hasText: 'Зарегистрироваться' });
    await registerButton.waitFor({ message: 'открыта форма регистрации' });
    assert.equal(await registerButton.isDisabled(), true, 'регистрация заблокирована без согласия с политикой');

    const privacyResponse = pageAnon.waitForResponse((res) => new URL(res.url()).pathname === '/privacy.md');
    await pageAnon.locator('form a', { hasText: 'политикой конфиденциальности' }).click();
    assert.equal((await privacyResponse).status(), 200, 'политика загружается реальным GET /privacy.md');
    await privacyModal(pageAnon).locator('.policy-content').waitFor({ message: 'политика отрендерена из Markdown' });
    const policyText = await privacyModal(pageAnon).locator('.policy-content').innerText();
    assert.match(policyText, /Редакция от 10 июля 2026 года/u, 'политика содержит текст из privacy.md');
    assert.match(policyText, /Общие положения/u, 'Markdown-заголовки отрендерены');
    assert.equal(
        await privacyModal(pageAnon).locator('.policy-content script').count(),
        0,
        'DOMPurify не пропускает script в политику',
    );
    await screenshot(pageAnon, 'auth-ui-anon-step2');
    await privacyModal(pageAnon).locator('.btn-close').click();
    await privacyModal(pageAnon).waitFor({ state: 'detached', message: 'модалка политики закрылась' });
    console.log('[e2e-ui] Шаг 2 OK: политика загружена и отрендерена');

    // --- Шаг 3: регистрация и экран активации ---
    console.log('[e2e-ui] Шаг 3: регистрация нового пользователя');
    await pageAnon.locator('#email').fill(authEmail);
    await pageAnon.locator('#username').fill(authUsername);
    await pageAnon.locator('#acceptPrivacy').check();
    assert.equal(await registerButton.isEnabled(), true, 'согласие с политикой разблокирует регистрацию');

    const registerResponse = pageAnon.waitForResponse(
        (res) => res.request().method() === 'POST' && res.url().endsWith('/users/register'),
    );
    const apiBeforeRegister = traffic.anon.api.length;
    await registerButton.click();
    const registered = await registerResponse;
    assert.equal(registered.status(), 200, 'регистрация возвращает 200');
    const registeredUser = await registered.json();
    userId = registeredUser.id;
    assert.ok(userId, 'ответ регистрации содержит id пользователя');
    assert.deepEqual(
        traffic.anon.api.slice(apiBeforeRegister),
        [`POST ${API_BASE}/users/register`],
        'регистрация — один POST /users/register',
    );

    await authModal(pageAnon).waitFor({ state: 'detached', message: 'AuthModal закрылась после регистрации' });
    await pageAnon
        .locator('h2', { hasText: ACTIVATION_SCREEN_TITLE })
        .waitFor({ message: 'показан экран активации аккаунта' });
    assert.match(
        await pageAnon.locator('body').innerText(),
        /Проверьте почту/u,
        'экран активации просит проверить почту',
    );
    assert.equal(await pageAnon.locator('#canvas-container').count(), 0, 'приложение закрыто экраном активации');
    assert.deepEqual(traffic.anon.ws, [], 'неактивированный пользователь не подключается к WS');
    await screenshot(pageAnon, 'auth-ui-anon-step3');
    console.log('[e2e-ui] Шаг 3 OK: регистрация переводит на экран активации');

    // --- Шаг 4: ссылка активации ---
    console.log('[e2e-ui] Шаг 4: переход по ссылке активации');
    const activateCode = queryStandSql(`SELECT activate_code FROM users WHERE id = '${userId}'`);
    assert.equal(activateCode.length, 40, 'у зарегистрированного пользователя есть код активации');

    const apiBeforeActivate = traffic.anon.api.length;
    // Goto на тот же URL с другим hash не перезагружает документ — onMount
    // прочитает hash только после явной перезагрузки.
    await pageAnon.goto(`${APP_BASE}/#/activate/${userId}/${activateCode}`, { waitUntil: 'domcontentloaded' });
    await pageAnon.reload({ waitUntil: 'domcontentloaded' });
    const activatedDiagramId = await waitDiagramOpened(pageAnon, traffic.anon, {
        shapes: 0,
        message: 'после активации приложение открыло диаграмму',
    });
    assert.notEqual(activatedDiagramId, stand.diagramId, 'активированному пользователю открыта его диаграмма');
    assert.equal(
        await pageAnon.locator('.statusbar .diagram-title').innerText(),
        'Моя диаграмма',
        'диаграмма создана автосозданием списка',
    );
    const anonApi = traffic.anon.api.slice(apiBeforeActivate);
    assert.equal(anonApi[0], `POST ${API_BASE}/users/activate`, 'активация — первый запрос после перехода');
    assert.equal(new URL(pageAnon.url()).hash, `#/diagrams/${activatedDiagramId}`, 'hash перешёл на диаграмму');
    const anonCookie = await cookieValue(pageAnon.context(), COOKIE_NAME);
    assert.ok(anonCookie, 'активация ставит cookie сессии');
    assert.ok(
        ![COOKIE_A, COOKIE_B, COOKIE_C, COOKIE_D].includes(anonCookie),
        'сессия активированного пользователя новая, а не стендовая',
    );
    await screenshot(pageAnon, 'auth-ui-anon-step4');
    console.log('[e2e-ui] Шаг 4 OK: активация ставит сессию и открывает приложение');

    await pageAnon.context().close();

    // --- Шаг 5: вход по email и коду из нового контекста ---
    console.log('[e2e-ui] Шаг 5: вход по email и коду');
    const loginMarks = errorMarks(traffic.login);
    const pageLogin = await openAppPage(browser, {
        appBase: APP_BASE,
        traffic,
        cookieName: COOKIE_NAME,
        cookie: null,
        tag: 'login',
    });
    await authModal(pageLogin).waitFor({ message: 'показана AuthModal для входа' });
    stripAuthProbeErrors(traffic.login, loginMarks);

    await pageLogin.locator('#login-email').fill(authEmail);
    const loginResponse = pageLogin.waitForResponse(
        (res) => res.request().method() === 'POST' && res.url().endsWith('/users/login'),
    );
    await pageLogin.locator('form button[type="submit"]', { hasText: 'Отправить код' }).click();
    assert.equal((await loginResponse).status(), 204, 'POST /users/login возвращает 204');
    await pageLogin.locator('#login-code').waitFor({ message: 'форма перешла к вводу кода из email' });

    const authCode = queryStandSql(`SELECT code FROM auth_codes WHERE user_email = '${authEmail}'`);
    assert.equal(authCode.length, 6, 'в БД появился шестизначный код входа');
    await pageLogin.locator('#login-code').fill(authCode);

    const verifyResponse = pageLogin.waitForResponse(
        (res) => res.request().method() === 'POST' && res.url().endsWith('/users/login/verify'),
    );
    const meAfterLogin = pageLogin.waitForResponse(
        (res) => res.request().method() === 'GET' && res.url().endsWith('/users/me'),
    );
    await pageLogin.locator('.modal .btn-success', { hasText: 'Войти' }).click();
    assert.equal((await verifyResponse).status(), 204, 'POST /users/login/verify возвращает 204');
    assert.equal((await meAfterLogin).status(), 200, 'после перезагрузки /users/me возвращает 200');

    await pageLogin
        .locator('.diagram-row')
        .filter({ hasText: 'Моя диаграмма' })
        .waitFor({ message: 'после входа открыт список диаграмм пользователя' });
    const loginCookie = await cookieValue(pageLogin.context(), COOKIE_NAME);
    assert.ok(loginCookie, 'вход ставит cookie сессии');
    assert.notEqual(loginCookie, anonCookie, 'вход создаёт отдельную сессию');
    await screenshot(pageLogin, 'auth-ui-login-step5');
    console.log('[e2e-ui] Шаг 5 OK: вход по коду открывает приложение');

    assertTrafficClean({ anon: traffic.anon, login: traffic.login });
    console.log('[e2e-ui] PASS: формы входа/регистрации, политика, активация и cookie-сессии работают');
} catch (error) {
    console.error(`[e2e-ui] FAIL: ${error.message}`);
    console.error('[e2e-ui] Скриншоты шагов и трафик: front/e2e/artifacts/');
    for (const [tag, sink] of Object.entries(traffic)) {
        console.error(`[e2e-ui] Трафик ${tag}: ${JSON.stringify(sink)}`);
    }
    process.exitCode = 1;
} finally {
    await browser?.close();
    try {
        cleanupAuthUser();
    } catch (error) {
        console.warn(`[e2e-ui] Не удалось удалить auth-пользователя: ${error.message}`);
    }
    await cleanupStandData(stand);
}
