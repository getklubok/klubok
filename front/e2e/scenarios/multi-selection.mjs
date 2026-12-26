// Сценарий мультивыделения Shift+ЛКМ:
// 1) редактор A кликом выделяет фигуру, Shift+клик добавляет вторую,
//    повторный Shift+клик снимает её из выделения;
// 2) Shift+клик по связи не добавляет связь в мультивыделение;
// 3) зритель C Shift+кликом не набирает мультивыделение и не пишет на сервер;
// 4) мультивыделение перетаскивается целиком и сохраняется на сервере.
// Запуск: make e2e-ui ARGS=multi-selection (из корня) или cd front && bun e2e/scenarios/multi-selection.mjs.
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
} from '../lib/browser.mjs';
import { waitSaved, waitShapes } from '../lib/edit.mjs';
import {
    APP_BASE,
    COOKIE_NAME,
    COOKIE_A,
    COOKIE_C,
    createStandData,
    cleanupStandData,
    fetchDiagramInfo,
} from '../lib/stand.mjs';

const DRAG_DELTA = { x: 120, y: 60 };

// activeNames — имена объектов текущего выделения Fabric (одиночного или ActiveSelection).
function activeNames(page) {
    return page.evaluate(() =>
        window.__klubokE2ECanvas
            .getActiveObjects()
            .map((obj) => obj.name)
            .sort(),
    );
}

// shiftClick — ЛКМ с зажатым Shift (Fabric selectionKey).
async function shiftClick(page, [x, y]) {
    await page.keyboard.down('Shift');
    await page.mouse.click(x, y);
    await page.keyboard.up('Shift');
}

// objectSceneCenter — геометрический центр объекта на канвасе в координатах сцены.
function objectSceneCenter(page, id) {
    return page.evaluate((shapeId) => {
        const canvas = window.__klubokE2ECanvas;
        if (!canvas) throw new Error('E2E-хук __klubokE2ECanvas не инициализирован');

        const shape = canvas.getObjects().find((obj) => obj.name === shapeId);
        if (!shape) throw new Error(`Фигура ${shapeId} не найдена на канвасе`);

        const center = shape.getCenterPoint();
        return [center.x, center.y];
    }, id);
}

// connectionCenter — центр связи на канвасе в координатах сцены.
function connectionCenter(page) {
    return page.evaluate(() => {
        const canvas = window.__klubokE2ECanvas;
        if (!canvas) throw new Error('E2E-хук __klubokE2ECanvas не инициализирован');

        const connection = canvas.getObjects().find((obj) => obj.isConnection);
        if (!connection) throw new Error('Связь не найдена на канвасе');

        const center = connection.getCenterPoint();
        return [center.x, center.y];
    });
}

const traffic = { A: createTrafficSink(), C: createTrafficSink() };
let browser;
let stand;

try {
    stand = await createStandData({
        collaborators: [
            { user: 'B', permission: 'EDIT' },
            { user: 'C', permission: 'VIEW' },
        ],
        connections: [{ from: 0, to: 1 }],
    });
    const [shapeA, shapeB] = stand.shapes;
    console.log(`[e2e-ui] Диаграмма стенда: ${stand.diagramId}, шейпы: ${shapeA.id}, ${shapeB.id}`);

    browser = await launchBrowser();
    const pageOptions = {
        appBase: APP_BASE,
        diagramId: stand.diagramId,
        traffic,
        cookieName: COOKIE_NAME,
        expectedShapes: stand.shapes.length,
    };
    const pageA = await openDiagramPage(browser, { ...pageOptions, cookie: COOKIE_A, tag: 'A' });
    const pageC = await openDiagramPage(browser, { ...pageOptions, cookie: COOKIE_C, tag: 'C' });

    // --- Шаг 1: одиночный выбор и toggle Shift+ЛКМ ---
    console.log('[e2e-ui] Шаг 1: A выделяет фигуры Shift+ЛКМ');
    const vptA = await viewportTransform(pageA);
    const aScene = await objectSceneCenter(pageA, shapeA.id);
    const aCenter = sceneToScreen(vptA, { x: aScene[0], y: aScene[1] });
    const bScene = await objectSceneCenter(pageA, shapeB.id);
    const bCenter = sceneToScreen(vptA, { x: bScene[0], y: bScene[1] });

    await pageA.mouse.click(...aCenter);
    assert.deepEqual(await activeNames(pageA), [shapeA.id], 'A: клик выделил фигуру A');

    await shiftClick(pageA, bCenter);
    assert.deepEqual(await activeNames(pageA), [shapeA.id, shapeB.id].sort(), 'A: Shift+клик добавил B');

    await shiftClick(pageA, bCenter);
    assert.deepEqual(await activeNames(pageA), [shapeA.id], 'A: Shift+клик снял B, осталась A');

    await shiftClick(pageA, bCenter);
    assert.deepEqual(await activeNames(pageA), [shapeA.id, shapeB.id].sort(), 'A: Shift+клик снова добавил B');
    await screenshot(pageA, 'multi-selection-A-step1');
    console.log('[e2e-ui] Шаг 1 OK: Shift+ЛКМ добавляет и снимает объект');

    // --- Шаг 2: связь не попадает в мультивыделение ---
    console.log('[e2e-ui] Шаг 2: A делает Shift+клик по связи');
    const [connX, connY] = await connectionCenter(pageA);
    await shiftClick(pageA, sceneToScreen(vptA, { x: connX, y: connY }));
    assert.deepEqual(
        await activeNames(pageA),
        [shapeA.id, shapeB.id].sort(),
        'A: связь не должна попасть в мультивыделение',
    );
    console.log('[e2e-ui] Шаг 2 OK: связь исключена из выделения');

    // --- Шаг 3: зрителю мультивыделение недоступно ---
    console.log('[e2e-ui] Шаг 3: C пытается добавить фигуру Shift+кликом');
    const vptC = await viewportTransform(pageC);
    const cAScene = await objectSceneCenter(pageC, shapeA.id);
    const cBScene = await objectSceneCenter(pageC, shapeB.id);
    await pageC.mouse.click(...sceneToScreen(vptC, { x: cAScene[0], y: cAScene[1] }));
    assert.deepEqual(await activeNames(pageC), [shapeA.id], 'C: клик выделил A');
    await shiftClick(pageC, sceneToScreen(vptC, { x: cBScene[0], y: cBScene[1] }));
    assert.deepEqual(await activeNames(pageC), [shapeB.id], 'C: Shift+клик не добавляет к выделению');
    assert.equal(
        await pageC.evaluate(() => window.__klubokE2ECanvas.selectionKey),
        null,
        'C: selectionKey отключён для зрителя',
    );
    assert.deepEqual(traffic.C.api, [], 'C: действия зрителя не отправляют записи');
    await waitShapes(pageC, 2, 'C: на канвасе осталось две фигуры');
    console.log('[e2e-ui] Шаг 3 OK: зритель не набирает мультивыделение');

    // --- Шаг 4: перетаскивание всего мультивыделения ---
    console.log('[e2e-ui] Шаг 4: A перетаскивает мультивыделение');
    await pageA.clock.install();
    const [toX, toY] = sceneToScreen(vptA, {
        x: aScene[0] + DRAG_DELTA.x,
        y: aScene[1] + DRAG_DELTA.y,
    });
    await drag(pageA, aCenter, [toX, toY]);
    await waitSaved(pageA, 'перетаскивание мультивыделения: индикатор дошёл до «Сохранено»');

    const info = await fetchDiagramInfo(stand.diagramId);
    const movedA = info.shapes.find((shape) => shape.id === shapeA.id);
    const movedB = info.shapes.find((shape) => shape.id === shapeB.id);
    assert.ok(Math.abs(movedA.l - shapeA.l - DRAG_DELTA.x) <= 20, 'на сервере A сдвинута по X');
    assert.ok(Math.abs(movedA.t - shapeA.t - DRAG_DELTA.y) <= 20, 'на сервере A сдвинута по Y');
    assert.ok(Math.abs(movedB.l - shapeB.l - DRAG_DELTA.x) <= 20, 'на сервере B сдвинута по X');
    assert.ok(Math.abs(movedB.t - shapeB.t - DRAG_DELTA.y) <= 20, 'на сервере B сдвинута по Y');
    await screenshot(pageA, 'multi-selection-A-step4');
    console.log('[e2e-ui] Шаг 4 OK: обе фигуры сдвинуты и сохранены');

    assertTrafficClean({ A: traffic.A, C: traffic.C });
    console.log('[e2e-ui] PASS: мультивыделение Shift+ЛКМ работает, связи и зрители ограничены');
} catch (error) {
    console.error(`[e2e-ui] FAIL: ${error.message}`);
    console.error('[e2e-ui] Скриншоты шагов и трафик: front/e2e/artifacts/');
    console.error(`[e2e-ui] Трафик A: ${JSON.stringify(traffic.A)}`);
    console.error(`[e2e-ui] Трафик C: ${JSON.stringify(traffic.C)}`);
    process.exitCode = 1;
} finally {
    await browser?.close();
    await cleanupStandData(stand);
}
