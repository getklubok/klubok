// Сценарий undo/redo (HistoryManager) на двоих пользователей:
// 1) A двигает шейп → Ctrl+Z возвращает исходную позицию, изменение уходит
//    в автосейв и доставляется B; Ctrl+Shift+Z повторяет действие;
// 2) A двигает второй шейп, затем B двигает тот же шейп — чужая правка
//    инвалидирует записи A: Ctrl+Z у A отменяет только своё (первый шейп),
//    позицию шейпа, изменённую B, не трогает.
// Запуск: make e2e-ui ARGS=undo-redo (из корня) или cd front && bun e2e/scenarios/undo-redo.mjs.
import assert from 'node:assert/strict';

import {
    launchBrowser,
    openDiagramPage,
    createTrafficSink,
    drag,
    screenshot,
    assertTrafficClean,
    viewportTransform,
    sceneToScreen,
    debugPosition,
} from '../lib/browser.mjs';
import { waitFor, waitForWs, shapeUpserts, singleShapeUpsert } from '../lib/wait.mjs';
import {
    APP_BASE,
    COOKIE_NAME,
    COOKIE_A,
    COOKIE_B,
    createStandData,
    cleanupStandData,
    fetchDiagramInfo,
} from '../lib/stand.mjs';

// Драги задаются смещением в координатах сцены; экранные точки считаются через
// viewportTransform страницы (см. dragFromScene), а не хардкодятся под 1400x900.
const STEP1_DELTA = { x: -85, y: 190 };
const STEP4_DELTA_A = { x: 100, y: 110 };
const STEP4_DELTA_B = { x: 100, y: 90 };

// Автосейв дебаунсится на 2с (AutoSaveService.debounceDelay): чтобы шаги не
// шли по 2с каждый, прокручиваем таймеры страницы вместо реального ожидания.
const AUTOSAVE_DEBOUNCE_MS = 2000;

async function fastForwardSave(page) {
    await page.clock.fastForward(AUTOSAVE_DEBOUNCE_MS);
}

// dragFromScene тянет шейп из его центра (l/t) на смещение в координатах сцены.
async function dragFromScene(page, vpt, shape, delta) {
    await drag(
        page,
        sceneToScreen(vpt, { x: shape.l, y: shape.t }),
        sceneToScreen(vpt, { x: shape.l + delta.x, y: shape.t + delta.y }),
    );
}

// waitUpsert ждёт новый кадр shape:upserted нужного шейпа и проверяет, что он
// ровно один и с валидными wire-полями (tp, координаты).
function waitUpsert(traffic, shapeId, { since = 0, match = () => true, message }) {
    return waitForWs(traffic, (frames) => shapeUpserts(frames, shapeId).some((frame) => match(frame.payload.data)), {
        since,
        message,
    }).then((frames) => singleShapeUpsert(frames, shapeId, 'B', message));
}

// waitDebugPosition ждёт, пока DebugPanel выбранного шейпа покажет позицию:
// это проверка локального состояния клиента, а не полученного кадра.
function waitDebugPosition(page, shape, message) {
    return waitFor(
        async () => {
            const debug = await debugPosition(page);
            return debug?.left === Math.round(shape.l) && debug?.top === Math.round(shape.t);
        },
        { message },
    );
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
        expectedShapes: stand.shapes.length,
    });
    const pageB = await openDiagramPage(browser, {
        appBase: APP_BASE,
        diagramId: stand.diagramId,
        cookie: COOKIE_B,
        tag: 'B',
        traffic,
        cookieName: COOKIE_NAME,
        expectedShapes: stand.shapes.length,
    });

    const vptA = await viewportTransform(pageA);
    const vptB = await viewportTransform(pageB);

    // Автосейв и остальные таймеры страниц двигаем вручную (см. fastForwardSave).
    await pageA.clock.install();
    await pageB.clock.install();

    // --- Шаг 1: A двигает TARGET, автосейв уводит правку на сервер ---
    console.log('[e2e-ui] Шаг 1: A двигает TARGET');
    let bFramesBefore = traffic.B.ws.length;
    await dragFromScene(pageA, vptA, shapeA, STEP1_DELTA);
    await fastForwardSave(pageA);
    const shapeAAfterMove = waitUpsert(traffic.B, shapeA.id, {
        since: bFramesBefore,
        message: 'B получил shape:upserted правки TARGET',
    });
    const movedA = await shapeAAfterMove;
    assert.notEqual(movedA.l, shapeA.l, 'правка TARGET должна сдвинуть шейп по left');
    await screenshot(pageA, 'undo-redo-A-step1');
    console.log('[e2e-ui] Шаг 1 OK: правка сохранена на сервере');

    // --- Шаг 2: Ctrl+Z у A возвращает исходную позицию и уходит в автосейв ---
    console.log('[e2e-ui] Шаг 2: A нажимает Ctrl+Z');
    const apiBeforeUndo = traffic.A.api.length;
    bFramesBefore = traffic.B.ws.length;
    await pageA.keyboard.press('Control+z');
    await fastForwardSave(pageA);
    await waitUpsert(traffic.B, shapeA.id, {
        since: bFramesBefore,
        match: (shape) => shape.l === shapeA.l && shape.t === shapeA.t,
        message: 'B получил shape:upserted отменённой позиции TARGET',
    });
    await screenshot(pageA, 'undo-redo-A-step2');

    const apiAfterUndo = traffic.A.api.slice(apiBeforeUndo);
    assert.ok(
        apiAfterUndo.some((call) => call.includes('/shapes/batch')),
        `undo должен уйти в автосейв (POST /shapes/batch): [${apiAfterUndo.join('; ')}]`,
    );
    console.log('[e2e-ui] Шаг 2 OK: undo вернул позицию и разошёлся участникам');

    // --- Шаг 3: Ctrl+Shift+Z у A повторяет действие ---
    console.log('[e2e-ui] Шаг 3: A нажимает Ctrl+Shift+Z');
    bFramesBefore = traffic.B.ws.length;
    await pageA.keyboard.press('Control+Shift+z');
    await fastForwardSave(pageA);
    await waitUpsert(traffic.B, shapeA.id, {
        since: bFramesBefore,
        match: (shape) => shape.l === movedA.l && shape.t === movedA.t,
        message: 'B получил shape:upserted повторённой позиции TARGET',
    });
    await screenshot(pageA, 'undo-redo-A-step3');
    console.log('[e2e-ui] Шаг 3 OK: redo вернул точную позицию после шага 1');

    // --- Шаг 4: A двигает TARGET2, затем B двигает тот же шейп ---
    console.log('[e2e-ui] Шаг 4: A двигает TARGET2, следом B двигает его же');
    bFramesBefore = traffic.B.ws.length;
    await dragFromScene(pageA, vptA, shapeB, STEP4_DELTA_A);
    await fastForwardSave(pageA);
    const shapeBAfterA = await waitUpsert(traffic.B, shapeB.id, {
        since: bFramesBefore,
        message: 'B получил shape:upserted правки A для TARGET2',
    });

    // B двигает шейп из позиции, которую прислал сервер (сцена → экран через vpt).
    const aFramesBefore = traffic.A.ws.length;
    await dragFromScene(pageB, vptB, shapeBAfterA, STEP4_DELTA_B);
    await fastForwardSave(pageB);
    const shapeBAfterB = await waitUpsert(traffic.A, shapeB.id, {
        since: aFramesBefore,
        match: (shape) => shape.l !== shapeBAfterA.l,
        message: 'A получил shape:upserted правки B',
    });

    // TARGET2 выбран у A после его драга: DebugPanel должен применить чужую правку.
    await waitDebugPosition(pageA, shapeBAfterB, 'A применил WS-событие: DebugPanel показывает позицию TARGET2');

    await screenshot(pageA, 'undo-redo-A-step4');
    console.log('[e2e-ui] Шаг 4 OK: обе правки TARGET2 сохранены, A получил чужую');

    // --- Шаг 5: Ctrl+Z у A отменяет только своё, не трогая правку B ---
    console.log('[e2e-ui] Шаг 5: A нажимает Ctrl+Z после чужой правки');
    bFramesBefore = traffic.B.ws.length;
    await pageA.keyboard.press('Control+z');
    await fastForwardSave(pageA);
    await waitUpsert(traffic.B, shapeA.id, {
        since: bFramesBefore,
        match: (shape) => shape.l === shapeA.l && shape.t === shapeA.t,
        message: 'B получил shape:upserted отмены TARGET у A',
    });
    await screenshot(pageA, 'undo-redo-A-step5');
    await screenshot(pageB, 'undo-redo-B-step5');

    const info = await fetchDiagramInfo(stand.diagramId);
    const serverShapeA = info.shapes.find((s) => s.id === shapeA.id);
    const serverShapeB = info.shapes.find((s) => s.id === shapeB.id);
    assert.equal(serverShapeA.l, shapeA.l, 'undo у A должен отменить его правку TARGET (left)');
    assert.equal(serverShapeA.t, shapeA.t, 'undo у A должен отменить его правку TARGET (top)');
    assert.equal(serverShapeB.l, shapeBAfterB.l, 'undo у A не должен трогать TARGET2 после чужой правки (left)');
    assert.equal(serverShapeB.t, shapeBAfterB.t, 'undo у A не должен трогать TARGET2 после чужой правки (top)');

    assertTrafficClean({ A: traffic.A, B: traffic.B });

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
