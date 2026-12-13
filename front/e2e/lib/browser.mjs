// Браузерная часть UI-стенда: запуск chromium, открытие диаграммы в двух
// изолированных сессиях и сбор трафика (WS-кадры, не-GET запросы, ошибки).
// См. front/e2e/README.md.
import assert from 'node:assert/strict';
import { accessSync, constants, mkdirSync } from 'node:fs';
import { join } from 'node:path';

import { chromium } from 'playwright';

import { waitForWs } from './wait.mjs';

// Ключ localStorage, которым TutorialService помечает пройденный туториал
// (front/src/lib/services/TutorialService.ts, STORAGE_KEY): сценариям нужен
// канвас без перекрывающего модала.
const TUTORIAL_STORAGE_KEY = 'klubok-tutorial-completed';
// Ключ cookie-согласия (CookieConsent.svelte): согласие ставится заранее,
// чтобы баннер не перезагружал страницу посреди открытия.
const CONSENT_STORAGE_KEY = 'cookieConsent';

// Ожидание загрузки приложения: модули, монтирование канваса, первый WS-кадр.
const APP_LOAD_TIMEOUT_MS = 15_000;

const ARTIFACTS_DIR = join(import.meta.dirname, '..', 'artifacts');

// Размер окна: координаты драгов в сценариях подобраны под него.
export const VIEWPORT = { width: 1400, height: 900 };

// launchBrowser запускает chromium: явный путь из E2E_UI_CHROMIUM, собственный
// браузер playwright или, если тому не хватает системных библиотек (NixOS), —
// chromium из PATH.
export async function launchBrowser() {
    console.log('[e2e-ui] Запускаю chromium');
    const override = process.env.E2E_UI_CHROMIUM;
    if (override) {
        return chromium.launch({ executablePath: override, args: ['--no-sandbox'] });
    }

    try {
        return await chromium.launch();
    } catch (error) {
        const system = findSystemChromium();
        if (!system) {
            throw launchFailure(error, '');
        }
        console.log(`[e2e-ui] Браузер playwright не запустился — пробую chromium из PATH: ${system}`);
        try {
            return await chromium.launch({ executablePath: system, args: ['--no-sandbox'] });
        } catch (systemError) {
            throw launchFailure(
                error,
                `\n- chromium из PATH (${system}) тоже не запустился: ${launchCause(systemError)}`,
            );
        }
    }
}

// Типовые имена исполняемых файлов chromium в Unix-системах.
const SYSTEM_CHROMIUM_NAMES = ['chromium', 'chromium-browser', 'google-chrome', 'google-chrome-stable'];

// Путь к первому исполняемому chromium в PATH или null.
function findSystemChromium() {
    for (const dir of (process.env.PATH ?? '').split(':')) {
        for (const name of SYSTEM_CHROMIUM_NAMES) {
            const candidate = join(dir, name);
            try {
                accessSync(candidate, constants.X_OK);
                return candidate;
            } catch {
                // нет такого файла или он не исполняемый — смотрим дальше
            }
        }
    }

    return null;
}

function launchFailure(error, extra) {
    return new Error(
        [
            'Не удалось запустить chromium для UI-стенда.',
            '- установи браузер playwright: cd front && make browser-install;',
            '- не хватает системных библиотек: bunx playwright install --with-deps chromium (нужен root);',
            '- или укажи путь к своему chromium в переменной E2E_UI_CHROMIUM.',
            `Причина: ${launchCause(error)}`,
        ]
            .join('\n')
            .concat(extra),
        { cause: error },
    );
}

// Первая строка ошибки playwright всегда общая («browser has been closed»),
// суть запуска — дальше: нет исполняемого файла или системной библиотеки.
function launchCause(error) {
    const line = error.message
        .split('\n')
        .find((item) =>
            /executable doesn't exist|Host system is missing dependencies|error while loading shared libraries/u.test(
                item,
            ),
        );

    return line?.replace(/^\[pid=\d+\](\[err\])? /u, '') ?? error.message.split('\n')[0];
}

// createTrafficSink собирает трафик одной вкладки: WS-кадры ("SENT"/"RECV" + JSON),
// не-GET запросы к API, ошибки страницы/консоли и неуспешные ответы.
export function createTrafficSink() {
    return {
        ws: [],
        api: [],
        requests: [], // все запросы к API, включая GET
        errors: [], // pageerror — необработанные исключения
        consoleErrors: [],
        responses: [], // API-ответы ≥400
        requestFailures: [],
        wsErrors: [], // ошибки и закрытия диаграммного WS
    };
}

// 404 аватара — штатный ответ продукта для пользователя без аватара (у
// stand-пользователей его нет): такой трафик не считается ошибкой сценария.
const BENIGN_ERROR_URL = /\/api\/users\/[^/]+\/avatar$/u;

function isBenignError(url) {
    return BENIGN_ERROR_URL.test(url);
}

export function wireTraffic(page, tag, traffic) {
    const sink = traffic[tag];

    page.on('websocket', (ws) => {
        // Ловим только диаграммный WS: у страницы бывает служебный ws (vite HMR)
        if (!ws.url().includes('/ws')) return;

        ws.on('framesent', (frame) => sink.ws.push(`SENT ${String(frame.payload)}`));
        ws.on('framereceived', (frame) => sink.ws.push(`RECV ${String(frame.payload)}`));
        ws.on('socketerror', (error) => sink.wsErrors.push(`${ws.url()}: ${String(error)}`));
        ws.on('close', () => sink.wsErrors.push(`${ws.url()}: соединение закрыто`));
    });

    page.on('request', (req) => {
        if (!req.url().includes('/api/')) return;

        const call = `${req.method()} ${req.url()}`;
        sink.requests.push(call);
        if (req.method() !== 'GET') sink.api.push(call);
    });

    page.on('response', (res) => {
        if (!res.url().includes('/api/') || res.status() < 400 || isBenignError(res.url())) return;
        sink.responses.push(`${res.status()} ${res.url()}`);
    });

    page.on('requestfailed', (req) => {
        sink.requestFailures.push(`${req.method()} ${req.url()}: ${req.failure()?.errorText ?? 'failed'}`);
    });

    page.on('console', (msg) => {
        if (msg.type() !== 'error') return;

        const url = msg.location().url;
        if (isBenignError(url)) return;
        sink.consoleErrors.push(url ? `${msg.text()} (${url})` : msg.text());
    });

    page.on('pageerror', (err) => sink.errors.push(String(err?.message ?? err)));
}

// createAppContext открывает вкладку приложения с глушением туториала и (по
// умолчанию) cookie-баннера и подключает сбор трафика. cookie === null —
// контекст без сессии (embed).
async function createAppContext(browser, { appBase, cookie, tag, traffic, cookieName, acceptConsent = true }) {
    const context = await browser.newContext({ viewport: VIEWPORT });

    if (cookie) {
        const host = new URL(appBase).hostname;
        await context.addCookies([{ name: cookieName, value: cookie, domain: host, path: '/' }]);
    }

    const page = await context.newPage();
    await page.addInitScript(
        ({ tutorialKey, consentKey, consent }) => {
            localStorage.setItem(tutorialKey, '1');
            if (consent) localStorage.setItem(consentKey, 'accepted');
        },
        { tutorialKey: TUTORIAL_STORAGE_KEY, consentKey: CONSENT_STORAGE_KEY, consent: acceptConsent },
    );

    wireTraffic(page, tag, traffic);

    return { context, page };
}

// waitDiagramReady ждёт готовности канваса: ws:connected, <canvas> и (если
// задано) ожидаемое число шейпов.
async function waitDiagramReady(page, tag, traffic, expectedShapes) {
    await page.waitForSelector('#canvas-container canvas', { timeout: APP_LOAD_TIMEOUT_MS });
    await waitForWs(
        traffic[tag],
        (frames) => frames.some((frame) => frame.direction === 'RECV' && frame.payload.type === 'ws:connected'),
        { timeout: APP_LOAD_TIMEOUT_MS, message: 'приложение подключилось к диаграммному WS (ws:connected)' },
    );

    if (typeof expectedShapes === 'number') {
        // data-shapes выставляет Canvas.svelte: контейнер появляется до
        // restoreState, поэтому одного селектора канваса мало.
        await page.waitForSelector(`#canvas-container[data-shapes="${expectedShapes}"]`, {
            timeout: APP_LOAD_TIMEOUT_MS,
        });
    }
}

// openAppPage открывает страницу приложения в отдельном контексте браузера под
// своей сессией (cookie), глушит туториал и cookie-баннер и подключает сбор
// трафика — без ожидания готовности канваса. Нужен страницам без диаграммы
// (список диаграмм, экран активации, cookie-баннер): их состояние проверяет
// сценарий.
export async function openAppPage(
    browser,
    { appBase, hash = '', cookie, tag, traffic, cookieName, acceptConsent = true },
) {
    const { page } = await createAppContext(browser, { appBase, cookie, tag, traffic, cookieName, acceptConsent });

    console.log(`[e2e-ui] Открываю страницу ${hash} (сессия ${tag})`);
    await page.goto(`${appBase}/${hash}`, { waitUntil: 'domcontentloaded' });

    return page;
}

// openDiagramPage открывает диаграмму в отдельном контексте браузера под своей
// сессией (cookie), глушит туториал и cookie-баннер, подключает сбор трафика и
// ждёт готовности канваса: ws:connected, <canvas> и ожидаемое число шейпов.
export async function openDiagramPage(
    browser,
    { appBase, diagramId, cookie, tag, traffic, cookieName, expectedShapes, acceptConsent = true },
) {
    const page = await openAppPage(browser, {
        appBase,
        hash: `#/diagrams/${diagramId}`,
        cookie,
        tag,
        traffic,
        cookieName,
        acceptConsent,
    });
    await waitDiagramReady(page, tag, traffic, expectedShapes);

    return page;
}

// openEmbedPage открывает embed-страницу в контексте без cookie и ждёт конца
// загрузки (экран прелоадера снят): диаграмма либо отрисована, либо показана
// ошибка — это проверяет сценарий.
export async function openEmbedPage(browser, { appBase, token, theme, tag, traffic }) {
    const query = theme ? `?theme=${theme}` : '';
    const { context, page } = await createAppContext(browser, { appBase, cookie: null, tag, traffic });

    console.log(`[e2e-ui] Открываю embed-страницу (сессия ${tag})`);
    await page.goto(`${appBase}/embed/#/token/${token}${query}`, { waitUntil: 'domcontentloaded' });
    await page.locator('#embed-canvas-container canvas').first().waitFor({ timeout: APP_LOAD_TIMEOUT_MS });
    await page.locator('.loading-screen').waitFor({
        state: 'detached',
        timeout: APP_LOAD_TIMEOUT_MS,
        message: 'embed-страница закончила загрузку',
    });

    return { context, page };
}

// allowErrors выполняет action и снимает с трафика ожидаемые ошибки: ответ API
// с адресом url (и его след в консоли) и записи консоли по регулярному
// выражению console. Сценарий проверяет, что ошибка показана пользователю, —
// без этого ассерт «трафик чистый» падал бы на заведомо ошибочном запросе.
// Валится, если ожидаемой ошибки не было: сценарий не должен проходить, когда
// продукт перестал её возвращать.
export async function allowErrors(sink, expected, action) {
    const marks = errorMarks(sink);

    await action();
    stripExpectedErrors(sink, expected, marks);
}

// errorMarks запоминает положение в трафиках вкладки; отметка нужна
// allowErrorsSince, когда ошибочный запрос уже произошел.
export function errorMarks(sink) {
    const keys = ['responses', 'consoleErrors', 'requestFailures'];

    return Object.fromEntries(keys.map((key) => [key, sink[key].length]));
}

// allowErrorsSince — тот же допуск ошибки, но для трафика, накопленного после
// отметки: страница уже открыта (openAppPage открывает адрес за один переход),
// и обернуть сам запрос действием нельзя. Условие то же — сценарий проверяет,
// что ошибка показана пользователю.
export function allowErrorsSince(sink, expected, marks) {
    stripExpectedErrors(sink, expected, marks);
}

const ERROR_KEYS = ['responses', 'consoleErrors', 'requestFailures'];

function stripExpectedErrors(sink, { url, console: consolePattern }, before) {
    const isExpected = (entry) =>
        Boolean((url && entry.includes(url)) || (consolePattern && consolePattern.test(entry)));
    let removed = 0;
    for (const key of ERROR_KEYS) {
        const kept = [];
        for (const [index, entry] of sink[key].entries()) {
            if (index < before[key] || !isExpected(entry)) {
                kept.push(entry);
            } else {
                removed += 1;
            }
        }
        sink[key] = kept;
    }

    const expected = [url, consolePattern].filter(Boolean).join(', ');
    assert.ok(removed > 0, `ожидалась ошибка в трафике (${expected}), но её не было`);
}

// viewportTransform читает матрицу Fabric (scene → screen) из dev-хука страницы
// (Canvas.svelte), поэтому сценарии не зависят от того, с какими query-хэшами
// Vite/HMR загрузил модули. Точки для драгов считаются из данных стенда.
export function viewportTransform(page) {
    return page.evaluate(() => {
        const canvas = window.__klubokE2ECanvas;
        if (!canvas) throw new Error('E2E-хук __klubokE2ECanvas не инициализирован');

        return [...canvas.viewportTransform];
    });
}

// sceneToScreen переводит точку сцены в экранные координаты той же формулой,
// что использует Fabric: p * zoom + смещение вида.
export function sceneToScreen(vpt, { x, y }) {
    return [x * vpt[0] + vpt[4], y * vpt[3] + vpt[5]];
}

// debugPosition читает позицию выбранного шейпа из DebugPanel (группа —
// первые left/top). Панель есть только в dev, поэтому это проверка локального
// состояния клиента без обращения к серверу.
export function debugPosition(page) {
    return page.evaluate(() => {
        const panel = document.querySelector('.debug-panel');
        if (!panel) return null;

        const read = (label) => {
            const row = [...panel.querySelectorAll('.debug-row')].find(
                (item) => item.querySelector('.debug-label')?.textContent.trim() === label,
            );
            const value = row?.querySelector('.debug-value')?.textContent.trim();

            return value ? Number(value) : null;
        };

        return {
            name: panel.querySelector('.debug-value')?.textContent.trim() ?? '',
            left: read('left:'),
            top: read('top:'),
        };
    });
}

export async function drag(page, [fromX, fromY], [toX, toY]) {
    await page.mouse.move(fromX, fromY);
    await page.mouse.down();
    await page.mouse.move((fromX + toX) / 2, (fromY + toY) / 2, { steps: 5 });
    await page.mouse.move(toX, toY, { steps: 15 });
    await page.mouse.up();
}

export async function screenshot(page, name) {
    mkdirSync(ARTIFACTS_DIR, { recursive: true });
    await page.screenshot({ path: join(ARTIFACTS_DIR, `${name}.png`) });
}

// assertTrafficClean валит сценарий на любом нежелательном трафике: ошибки
// страницы/консоли, ответы API ≥400, упавшие запросы и проблемы WS.
export function assertTrafficClean(traffic) {
    const problems = Object.entries(traffic).flatMap(([tag, sink]) => [
        ...sink.errors.map((message) => `${tag} pageerror: ${message}`),
        ...sink.consoleErrors.map((message) => `${tag} console: ${message}`),
        ...sink.responses.map((response) => `${tag} HTTP: ${response}`),
        ...sink.requestFailures.map((failure) => `${tag} request: ${failure}`),
        ...sink.wsErrors.map((error) => `${tag} ws: ${error}`),
    ]);

    assert.deepEqual(problems, [], `трафик не чистый:\n${problems.join('\n')}`);
}
