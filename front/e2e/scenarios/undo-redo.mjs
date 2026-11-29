// Сценарий undo/redo (HistoryManager) на двоих пользователей:
// 1) A двигает шейп → Ctrl+Z возвращает исходную позицию, изменение уходит
//    в автосейв и доставляется B; Ctrl+Shift+Z повторяет действие;
// 2) A двигает второй шейп, затем B двигает тот же шейп — чужая правка
//    инвалидирует записи A: Ctrl+Z у A отменяет только своё (первый шейп),
//    позицию шейпа, изменённую B, не трогает.
// Запуск: make e2e-ui ARGS=undo-redo (из корня) или cd front && bun e2e/scenarios/undo-redo.mjs.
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
// TARGET2: сцена (700,300) → экран (900,450).
const TARGET2_SCREEN = [900, 450];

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

    // --- Шаг 1: A двигает TARGET, автосейв уводит правку на сервер ---
    console.log('[e2e-ui] Шаг 1: A двигает TARGET');
    await drag(pageA, DRAG_A.from, DRAG_A.to);
    await new Promise((resolve) => setTimeout(resolve, STEP_WAIT_MS));
    await screenshot(pageA, 'undo-redo-A-step1');

    let info = await fetchDiagramInfo(stand.diagramId);
    let serverShapeA = info.shapes.find((s) => s.id === shapeA.id);
    assert.notEqual(serverShapeA.l, shapeA.l, 'после драга позиция TARGET на сервере должна измениться');
    console.log('[e2e-ui] Шаг 1 OK: правка сохранена на сервере');

    // --- Шаг 2: Ctrl+Z у A возвращает исходную позицию и уходит в автосейв ---
    console.log('[e2e-ui] Шаг 2: A нажимает Ctrl+Z');
    const apiBeforeUndo = traffic.A.api.length;
    await pageA.keyboard.press('Control+z');
    await new Promise((resolve) => setTimeout(resolve, STEP_WAIT_MS));
    await screenshot(pageA, 'undo-redo-A-step2');

    info = await fetchDiagramInfo(stand.diagramId);
    serverShapeA = info.shapes.find((s) => s.id === shapeA.id);
    assert.equal(serverShapeA.l, shapeA.l, 'после undo позиция TARGET должна вернуться на сервере');

    const apiAfterUndo = traffic.A.api.slice(apiBeforeUndo);
    assert.ok(
        apiAfterUndo.some((call) => call.includes('/shapes/batch')),
        `undo должен уйти в автосейв (POST /shapes/batch): [${apiAfterUndo.join('; ')}]`,
    );
    assert.ok(
        wsEvents(traffic.B, { direction: 'RECV', type: 'shape:upserted' }).some(
            (frame) => frame.payload.data?.id === shapeA.id,
        ),
        'B должен получить shape:upserted с отменённой позицией',
    );
    console.log('[e2e-ui] Шаг 2 OK: undo вернул позицию и разошёлся участникам');

    // --- Шаг 3: Ctrl+Shift+Z у A повторяет действие ---
    console.log('[e2e-ui] Шаг 3: A нажимает Ctrl+Shift+Z');
    await pageA.keyboard.press('Control+Shift+z');
    await new Promise((resolve) => setTimeout(resolve, STEP_WAIT_MS));
    await screenshot(pageA, 'undo-redo-A-step3');

    info = await fetchDiagramInfo(stand.diagramId);
    serverShapeA = info.shapes.find((s) => s.id === shapeA.id);
    assert.notEqual(serverShapeA.l, shapeA.l, 'после redo позиция TARGET должна снова измениться');
    console.log('[e2e-ui] Шаг 3 OK: redo повторил действие');

    // --- Шаг 4: A двигает TARGET2, затем B двигает тот же шейп ---
    console.log('[e2e-ui] Шаг 4: A двигает TARGET2, следом B двигает его же');
    await drag(pageA, TARGET2_SCREEN, [1000, 560]);
    await new Promise((resolve) => setTimeout(resolve, STEP_WAIT_MS));

    info = await fetchDiagramInfo(stand.diagramId);
    const shapeBAfterA = info.shapes.find((s) => s.id === shapeB.id);
    assert.notEqual(shapeBAfterA.l, shapeB.l, 'правка A для TARGET2 должна сохраниться');

    // B двигает шейп там же, где он теперь виден (экран = сцена + смещение вида).
    await drag(pageB, [1000, 560], [1100, 650]);
    await new Promise((resolve) => setTimeout(resolve, STEP_WAIT_MS));
    await screenshot(pageA, 'undo-redo-A-step4');

    info = await fetchDiagramInfo(stand.diagramId);
    const shapeBAfterB = info.shapes.find((s) => s.id === shapeB.id);
    assert.notEqual(shapeBAfterB.l, shapeBAfterA.l, 'правка B для TARGET2 должна сохраниться');
    // A получил чужую правку: запись о TARGET2 в его истории инвалидирована
    assert.ok(
        wsEvents(traffic.A, { direction: 'RECV', type: 'shape:upserted' }).some(
            (frame) => frame.payload.data?.id === shapeB.id,
        ),
        'A должен получить shape:upserted правки B',
    );
    console.log('[e2e-ui] Шаг 4 OK: обе правки TARGET2 на сервере, A получил чужую');

    // --- Шаг 5: Ctrl+Z у A отменяет только своё, не трогая правку B ---
    console.log('[e2e-ui] Шаг 5: A нажимает Ctrl+Z после чужой правки');
    await pageA.keyboard.press('Control+z');
    await new Promise((resolve) => setTimeout(resolve, STEP_WAIT_MS));
    await screenshot(pageA, 'undo-redo-A-step5');
    await screenshot(pageB, 'undo-redo-B-step5');

    info = await fetchDiagramInfo(stand.diagramId);
    serverShapeA = info.shapes.find((s) => s.id === shapeA.id);
    const serverShapeB = info.shapes.find((s) => s.id === shapeB.id);
    assert.equal(serverShapeA.l, shapeA.l, 'undo у A должен отменить его правку TARGET');
    assert.equal(serverShapeB.l, shapeBAfterB.l, 'undo у A не должен трогать TARGET2 после чужой правки (инвалидация)');

    assert.deepEqual(
        traffic.A.errors.concat(traffic.B.errors),
        [],
        `на страницах не должно быть необработанных ошибок: ${traffic.A.errors.concat(traffic.B.errors)}`,
    );

    console.log('[e2e-ui] PASS: undo/redo работают, чужая правка инвалидирует историю');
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
