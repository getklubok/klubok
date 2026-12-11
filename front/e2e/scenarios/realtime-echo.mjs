// Сценарий realtime-синхронизации двух пользователей на одной диаграмме:
// 1) A двигает шейп — B применяет событие и НЕ отправляет ничего на сервер
//    (проверка отсутствия эхо-сохранений, см. AutoSaveService.applyRemoteUpdate);
// 2) B двигает шейп локально — автосейв B сохраняет правку, A получает событие.
// Запуск: make e2e-ui (из корня) или cd front && bun e2e/scenarios/realtime-echo.mjs.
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
import { waitFor, waitForWs, wsEvents, settle, shapeUpserts, singleShapeUpsert } from '../lib/wait.mjs';
import {
    APP_BASE,
    COOKIE_NAME,
    COOKIE_A,
    COOKIE_B,
    createStandData,
    cleanupStandData,
    fetchDiagramInfo,
} from '../lib/stand.mjs';

// Автосейв дебаунсится на 2с (AutoSaveService.debounceDelay): прокручиваем
// таймеры страниц, чтобы не ждать реальные секунды на каждом шаге.
const AUTOSAVE_DEBOUNCE_MS = 2000;
// После прокрутки таймера эхо-запрос (если баг вернётся) должен успеть дойти
// до перехвата Playwright — это короткий settle для негативной проверки.
const ECHO_SETTLE_MS = 500;

// Драг задаётся смещением в координатах сцены, экранные точки считаются через
// viewportTransform страницы (см. dragFromScene): хардкода под viewport нет.
const DRAG_A = { x: -85, y: 190 };
const DRAG_B = { x: 150, y: 170 };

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

    // B выбирает TARGET до чужой правки: позиция в DebugPanel — локальное
    // состояние клиента, по нему проверяем, что событие действительно применено.
    await pageB.mouse.click(...sceneToScreen(vptB, { x: shapeA.l, y: shapeA.t }));
    await waitFor(
        async () => {
            const debug = await debugPosition(pageB);
            return debug?.left === Math.round(shapeA.l) && debug?.top === Math.round(shapeA.t);
        },
        { message: 'B выбрал TARGET: DebugPanel показывает стартовую позицию' },
    );

    // --- Шаг 1: A двигает шейп, B только применяет событие ---
    console.log('[e2e-ui] Шаг 1: A двигает TARGET');
    await pageA.clock.install();
    await pageB.clock.install();
    const bFramesBefore = traffic.B.ws.length;
    await dragFromScene(pageA, vptA, shapeA, DRAG_A);
    await fastForwardSave(pageA);
    // Положительное условие: сервер сохранил правку и разослал её B —
    // так ждём без опроса REST (у API лимит запросов в минуту).
    const bFramesAfterA = await waitForWs(traffic.B, (frames) => shapeUpserts(frames, shapeA.id).length > 0, {
        since: bFramesBefore,
        message: 'B получил shape:upserted правки TARGET',
    });
    const shapeAAfterA = singleShapeUpsert(bFramesAfterA, shapeA.id, 'B', 'правка TARGET у B');
    assert.notEqual(shapeAAfterA.l, shapeA.l, 'правка TARGET должна сдвинуть шейп по left');
    assert.notEqual(shapeAAfterA.t, shapeA.t, 'правка TARGET должна сдвинуть шейп по top');

    // B применил событие локально: DebugPanel выбранного шейпа показывает
    // координаты из payload, а не только полученный WS-кадр.
    await waitFor(
        async () => {
            const debug = await debugPosition(pageB);
            return debug?.left === Math.round(shapeAAfterA.l) && debug?.top === Math.round(shapeAAfterA.t);
        },
        { message: 'B применил WS-событие: DebugPanel показывает новую позицию TARGET' },
    );
    await screenshot(pageA, 'realtime-echo-A-step1');
    await screenshot(pageB, 'realtime-echo-B-step1');

    // Прокручиваем таймеры B: если бы автосейв всё-таки запустился, дебаунс
    // сработал бы здесь и B отправил бы запрос.
    await fastForwardSave(pageB);
    await settle(ECHO_SETTLE_MS);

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
    const aFramesBefore = traffic.A.ws.length;
    await dragFromScene(pageB, vptB, shapeB, DRAG_B);
    await fastForwardSave(pageB);
    await waitFor(() => traffic.B.api.some((call) => call.includes('/shapes/batch')), {
        message: 'локальная правка B не ушла в автосейв (POST /shapes/batch)',
    });
    const aFramesAfterB = await waitForWs(traffic.A, (frames) => shapeUpserts(frames, shapeB.id).length > 0, {
        since: aFramesBefore,
        message: 'A получил shape:upserted правки TARGET2',
    });
    const shapeBAfterB = singleShapeUpsert(aFramesAfterB, shapeB.id, 'B', 'правка TARGET2 у A');
    assert.notEqual(shapeBAfterB.l, shapeB.l, 'правка TARGET2 должна сдвинуть шейп по left');
    await screenshot(pageA, 'realtime-echo-A-step2');
    await screenshot(pageB, 'realtime-echo-B-step2');
    console.log('[e2e-ui] Шаг 2 OK: локальная правка B сохранена и доставлена A');

    // --- Финальное состояние на сервере ---
    const info = await fetchDiagramInfo(stand.diagramId);
    const serverShapeA = info.shapes.find((s) => s.id === shapeA.id);
    const serverShapeB = info.shapes.find((s) => s.id === shapeB.id);
    assert.ok(serverShapeA && serverShapeB, 'оба шейпа должны остаться в диаграмме');
    assert.equal(serverShapeA.l, shapeAAfterA.l, 'сервер должен сохранить left правки TARGET');
    assert.equal(serverShapeA.t, shapeAAfterA.t, 'сервер должен сохранить top правки TARGET');
    assert.equal(serverShapeB.l, shapeBAfterB.l, 'сервер должен сохранить left правки TARGET2');
    assert.equal(serverShapeB.t, shapeBAfterB.t, 'сервер должен сохранить top правки TARGET2');

    assertTrafficClean({ A: traffic.A, B: traffic.B });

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
