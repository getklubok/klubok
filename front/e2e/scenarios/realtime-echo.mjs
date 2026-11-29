// Сценарий realtime-синхронизации двух пользователей на одной диаграмме:
// 1) A двигает шейп — B применяет событие и НЕ отправляет ничего на сервер
//    (проверка отсутствия эхо-сохранений, см. AutoSaveService.applyRemoteUpdate);
// 2) B двигает шейп локально — автосейв B сохраняет правку, A получает событие.
// Запуск: make e2e-ui (из корня) или cd front && bun e2e/scenarios/realtime-echo.mjs.
import assert from 'node:assert/strict';
import { mkdirSync } from 'node:fs';
import { join } from 'node:path';

import { launchBrowser, openDiagramPage, createTrafficSink } from '../lib/browser.mjs';
import {
    APP_BASE,
    COOKIE_NAME,
    COOKIE_A,
    COOKIE_B,
    createStandData,
    cleanupStandData,
    fetchDiagramInfo,
} from '../lib/stand.mjs';

const ARTIFACTS_DIR = join(import.meta.dirname, '..', 'artifacts');

// Шаг сценария: дебаунс автосейва (2с) + запрос + доставка события.
const STEP_WAIT_MS = 4500;

// Экранные координаты шейпов стенда при viewport 1400x900 и центрированном
// виде (см. SHAPE_A/SHAPE_B в lib/stand.mjs): (400,300) и (700,300) сцены.
const DRAG_A = { from: [565, 450], to: [480, 640] };
const DRAG_B = { from: [900, 450], to: [1050, 620] };

function parseWsFrame(line) {
    const sep = line.indexOf(' ');
    if (sep === -1) return null;

    try {
        return { direction: line.slice(0, sep), payload: JSON.parse(line.slice(sep + 1)) };
    } catch {
        return null;
    }
}

// wsEvents возвращает распарсенные WS-кадры вкладки: только приём или все.
function wsEvents(traffic, { direction, type } = {}) {
    return traffic.ws
        .map(parseWsFrame)
        .filter(
            (frame) => frame && (!direction || frame.direction === direction) && (!type || frame.payload.type === type),
        );
}

async function drag(page, [fromX, fromY], [toX, toY]) {
    await page.mouse.move(fromX, fromY);
    await page.mouse.down();
    await page.mouse.move((fromX + toX) / 2, (fromY + toY) / 2, { steps: 5 });
    await page.mouse.move(toX, toY, { steps: 15 });
    await page.mouse.up();
}

async function screenshot(page, name) {
    mkdirSync(ARTIFACTS_DIR, { recursive: true });
    await page.screenshot({ path: join(ARTIFACTS_DIR, `${name}.png`) });
}

const traffic = { A: createTrafficSink(), B: createTrafficSink() };
let browser;
let stand;

try {
    stand = await createStandData();
    const [shapeA, shapeB] = stand.shapes;
    console.log(`[e2e-ui] Диаграмма стенда: ${stand.diagramId}, шейпы: ${shapeA.id}, ${shapeB.id}`);

    browser = await launchBrowser();

    const pageA = await openDiagramPage(browser, {
        appBase: APP_BASE,
        diagramId: stand.diagramId,
        cookie: COOKIE_A,
        tag: 'A',
        traffic,
        cookieName: COOKIE_NAME,
    });
    const pageB = await openDiagramPage(browser, {
        appBase: APP_BASE,
        diagramId: stand.diagramId,
        cookie: COOKIE_B,
        tag: 'B',
        traffic,
        cookieName: COOKIE_NAME,
    });

    // --- Шаг 1: A двигает шейп, B только применяет событие ---
    console.log('[e2e-ui] Шаг 1: A двигает TARGET');
    await drag(pageA, DRAG_A.from, DRAG_A.to);
    await new Promise((resolve) => setTimeout(resolve, STEP_WAIT_MS));
    await screenshot(pageA, 'realtime-echo-A-step1');
    await screenshot(pageB, 'realtime-echo-B-step1');

    const receivedByB = wsEvents(traffic.B, { direction: 'RECV', type: 'shape:upserted' });
    assert.ok(
        receivedByB.some((frame) => frame.payload.data?.id === shapeA.id),
        'B должен получить shape:upserted сдвинутого шейпа',
    );

    assert.equal(
        traffic.B.api.length,
        0,
        `B не должен отправлять не-GET запросы после чужого изменения (эхо-сейв): [${traffic.B.api.join('; ')}]`,
    );

    assert.equal(
        wsEvents(traffic.A, { direction: 'RECV', type: 'shape:upserted' }).length,
        0,
        'A не должен получать эхо своего изменения',
    );
    console.log('[e2e-ui] Шаг 1 OK: B применил событие без эхо-сохранений');

    // --- Шаг 2: B двигает второй шейп локально ---
    console.log('[e2e-ui] Шаг 2: B двигает TARGET2 локально');
    await drag(pageB, DRAG_B.from, DRAG_B.to);
    await new Promise((resolve) => setTimeout(resolve, STEP_WAIT_MS));
    await screenshot(pageA, 'realtime-echo-A-step2');
    await screenshot(pageB, 'realtime-echo-B-step2');

    assert.ok(
        traffic.B.api.some((call) => call.includes('/shapes/batch')),
        'локальная правка B должна уйти в автосейв (POST /shapes/batch)',
    );

    const receivedByA = wsEvents(traffic.A, { direction: 'RECV', type: 'shape:upserted' });
    assert.ok(
        receivedByA.some((frame) => frame.payload.data?.id === shapeB.id),
        'A должен получить shape:upserted правки B',
    );
    console.log('[e2e-ui] Шаг 2 OK: локальная правка B сохранена и доставлена A');

    // --- Финальное состояние на сервере ---
    const info = await fetchDiagramInfo(stand.diagramId);
    const serverShapeA = info.shapes.find((s) => s.id === shapeA.id);
    const serverShapeB = info.shapes.find((s) => s.id === shapeB.id);
    assert.ok(serverShapeA && serverShapeB, 'оба шейпа должны остаться в диаграмме');
    assert.notEqual(serverShapeA.l, shapeA.l, 'позиция TARGET на сервере должна измениться');
    assert.notEqual(serverShapeB.l, shapeB.l, 'позиция TARGET2 на сервере должна измениться');

    assert.deepEqual(
        traffic.A.errors.concat(traffic.B.errors),
        [],
        `на страницах не должно быть необработанных ошибок: ${traffic.A.errors.concat(traffic.B.errors)}`,
    );

    console.log('[e2e-ui] PASS: realtime-синхронизация без эхо-сохранений');
} catch (error) {
    console.error(`[e2e-ui] FAIL: ${error.message}`);
    console.error('[e2e-ui] Скриншоты шагов и трафик: front/e2e/artifacts/');
    console.error(`[e2e-ui] Трафик A: ${JSON.stringify(traffic.A)}`);
    console.error(`[e2e-ui] Трафик B: ${JSON.stringify(traffic.B)}`);
    process.exitCode = 1;
} finally {
    await browser?.close();
    await cleanupStandData(stand);
}
