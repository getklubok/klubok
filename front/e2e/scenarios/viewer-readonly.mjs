// Сценарий прав VIEW: пользователь C открывает диаграмму только для просмотра.
// 1) C видит панораму, но не инструменты рисования, изображения и undo/redo;
// 2) драг фигуры у C не двигает её ни локально, ни на сервере, C не делает
//    ни одного не-GET запроса;
// 3) Ctrl+Z / Ctrl+Shift+Z, двойной клик по тексту и drop изображения ничего
//    не создают и не меняют;
// 4) в контекстном меню только «Открыть комментарии»;
// 5) правка B (EDIT) доходит до C: read-only не ломает приём WS.
// Запуск: make e2e-ui ARGS=viewer-readonly (из корня) или cd front && bun e2e/scenarios/viewer-readonly.mjs.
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
import { waitFor, waitForWs, singleShapeUpsert } from '../lib/wait.mjs';
import {
    assertNoWrites,
    assertViewerUi,
    waitSaved,
    waitShapes,
    clickPoint,
    shapeCenter,
    canvasShapePosition,
} from '../lib/edit.mjs';
import { makePng, dropFile } from '../lib/image.mjs';
import {
    APP_BASE,
    COOKIE_NAME,
    COOKIE_B,
    COOKIE_C,
    createStandData,
    cleanupStandData,
    fetchDiagramInfo,
} from '../lib/stand.mjs';

// Смещения драгов в координатах сцены: запас больше допуска позиции, чтобы
// «фигура не двигалась» не проходило случайно.
const DRAG_DELTA = { x: 120, y: 90 };
const POSITION_TOLERANCE = 1;
// Панорамирование: экранные точки относительно центра канваса.
const PAN_SCREEN = { x: -160, y: 90 };
// Точки dblclick и drop — пустые места рядом с фигурами стенда.
const DROP_SCREEN = { x: -300, y: 200 };
const DROP_PNG = { width: 40, height: 40, name: 'e2e-viewer-drop.png', mimeType: 'image/png' };

// Состояние зрителя после действия, которое не должно было ничего изменить:
// положительное условие — кадр отрисован; затем короткий settle, за который
// эхо-запрос успел бы дойти до перехвата (assertNoWrites).
async function afterRender(page) {
    await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))));
}

// editingObjects — объекты канваса в режиме редактора текста (fabric isEditing).
function editingObjects(page) {
    return page.evaluate(() => window.__klubokE2ECanvas.getObjects().filter((obj) => obj.isEditing === true).length);
}

// (позиция с сервера приходит дробной).
// waitCanvasPosition ждёт позицию фигуры на канвасе с допуском: позиция с
// сервера приходит дробной.
function waitCanvasPosition(page, shape, message) {
    return waitFor(
        async () => {
            const { left, top } = await canvasShapePosition(page, shape.id);
            return Math.abs(left - shape.l) <= POSITION_TOLERANCE && Math.abs(top - shape.t) <= POSITION_TOLERANCE;
        },
        { message },
    );
}

// assertUntouched проверяет, что действие зрителя ничего не изменило: индикатор
// остался «Синхронизировано», записей нет, на канвасе прежнее число фигур.
async function assertUntouched(page, sink, count, message) {
    await waitShapes(page, count, `${message}: число фигур не изменилось`);
    await assertNoWrites(page, sink, 'C', message);
}

// contextMenuLabels — подписи пунктов открытого контекстного меню.
function contextMenuLabels(page) {
    return page.locator('.context-menu .menu-item span').allTextContents();
}

const traffic = { B: createTrafficSink(), C: createTrafficSink() };
let browser;
let stand;

try {
    stand = await createStandData({
        collaborators: [
            { user: 'B', permission: 'EDIT' },
            { user: 'C', permission: 'VIEW' },
        ],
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
    const pageB = await openDiagramPage(browser, { ...pageOptions, cookie: COOKIE_B, tag: 'B' });
    const pageC = await openDiagramPage(browser, { ...pageOptions, cookie: COOKIE_C, tag: 'C' });

    // Автосейв и остальные таймеры страниц двигаем вручную (см. assertNoWrites).
    await pageB.clock.install();
    await pageC.clock.install();

    // --- Шаг 1: инструменты зрителя ---
    console.log('[e2e-ui] Шаг 1: C открывает диаграмму с правом VIEW');
    await assertViewerUi(pageC, 'C');

    // Панорама: инструмент «Рука» сдвигает вид.
    const vptBeforePan = await viewportTransform(pageC);
    let vptC = vptBeforePan;
    const panFrom = await clickPoint(pageC, PAN_SCREEN);
    await pageC.locator('.toolbar button[title="Рука: Панорамирование"]').click();
    await drag(pageC, panFrom, [panFrom[0] - 120, panFrom[1] + 60]);
    await waitFor(
        async () => {
            vptC = await viewportTransform(pageC);
            return vptC[4] !== vptBeforePan[4] || vptC[5] !== vptBeforePan[5];
        },
        { message: 'панорама у зрителя сдвигает вид (viewportTransform изменился)' },
    );
    await pageC.locator('.toolbar button[title="Выбор"]').click();
    await assertNoWrites(pageC, traffic.C, 'C', 'не должен отправлять записи при панораме');
    await screenshot(pageC, 'viewer-readonly-C-step1');
    console.log('[e2e-ui] Шаг 1 OK: только просмотр — панорама есть, инструментов правки нет');

    // --- Шаг 2: драг фигуры ---
    console.log('[e2e-ui] Шаг 2: C пытается сдвинуть фигуру');
    await pageC.mouse.click(...shapeCenter(vptC, shapeA));
    await waitCanvasPosition(pageC, shapeA, 'C выделил фигуру: на канвасе исходная позиция');
    const [fromX, fromY] = shapeCenter(vptC, shapeA);
    await drag(
        pageC,
        [fromX, fromY],
        sceneToScreen(vptC, { x: shapeA.l + shapeA.w / 2 + DRAG_DELTA.x, y: shapeA.t + shapeA.h / 2 + DRAG_DELTA.y }),
    );
    await afterRender(pageC);
    await waitCanvasPosition(pageC, shapeA, 'нарисованная фигура не должна двигаться');
    await assertUntouched(pageC, traffic.C, 2, 'драг зрителя не должен запускать сохранение');
    await screenshot(pageC, 'viewer-readonly-C-step2');
    console.log('[e2e-ui] Шаг 2 OK: драг зрителя не двигает фигуру и не пишет на сервер');

    // --- Шаг 3: Ctrl+Z, Ctrl+Shift+Z, двойной клик, drop изображения ---
    console.log('[e2e-ui] Шаг 3: C жмёт Ctrl+Z / Ctrl+Shift+Z, двойной клик, drop изображения');
    await pageC.keyboard.press('Control+z');
    await pageC.keyboard.press('Control+Shift+z');
    await pageC.keyboard.press('Control+y');
    await pageC.mouse.dblclick(...shapeCenter(vptC, shapeA));
    await afterRender(pageC);
    // Если редактор всё же открылся — ввод ушёл бы в текст фигуры.
    await pageC.keyboard.type('зритель правит');
    await dropFile(pageC, { buffer: makePng(DROP_PNG.width, DROP_PNG.height), ...DROP_PNG }, DROP_SCREEN);
    await assertUntouched(pageC, traffic.C, 2, 'undo/redo, двойной клик и drop зрителя не должны ничего менять');
    assert.equal(await editingObjects(pageC), 0, 'двойной клик зрителя не должен открывать редактор текста');
    await waitCanvasPosition(pageC, shapeA, 'нарисованная фигура на месте');
    console.log('[e2e-ui] Шаг 3 OK: undo/redo, редактор текста и drop у зрителя ничего не делают');

    // --- Шаг 4: контекстное меню ---
    console.log('[e2e-ui] Шаг 4: C открывает контекстное меню');
    await pageC.mouse.click(...shapeCenter(vptC, shapeA), { button: 'right' });
    await pageC
        .locator('.context-menu')
        .waitFor({ state: 'attached', message: 'у зрителя открывается контекстное меню' });
    assert.deepEqual(
        await contextMenuLabels(pageC),
        ['Открыть комментарии'],
        'в меню зрителя только «Открыть комментарии» — без удаления, слоёв и клона',
    );
    await screenshot(pageC, 'viewer-readonly-C-step4');
    console.log('[e2e-ui] Шаг 4 OK: в контекстном меню только комментарии');

    // --- Шаг 5: правка B доходит до C ---
    console.log('[e2e-ui] Шаг 5: B двигает фигуру, C наблюдает');
    const vptB = await viewportTransform(pageB);
    const cFramesBefore = traffic.C.ws.length;
    const bApiBefore = traffic.B.api.length;
    const [bFromX, bFromY] = shapeCenter(vptB, shapeA);
    await drag(
        pageB,
        [bFromX, bFromY],
        sceneToScreen(vptB, { x: shapeA.l + shapeA.w / 2 + DRAG_DELTA.x, y: shapeA.t + shapeA.h / 2 + DRAG_DELTA.y }),
    );
    await waitSaved(pageB, 'правка B: индикатор дошёл до «Сохранено»');
    const moved = singleShapeUpsert(
        await waitForWs(traffic.C, (frames) => frames.length > 0, {
            since: cFramesBefore,
            message: 'C получил shape:upserted правки B',
        }),
        shapeA.id,
        'B',
        'правка B у C',
    );
    assert.notEqual(moved.l, shapeA.l, 'B должен сдвинуть фигуру');
    // Проверка локального состояния C: нарисованная фигура встала в позицию из кадра.
    await waitCanvasPosition(pageC, moved, 'C применил WS-событие: нарисованная фигура встала в позицию правки B');
    await assertNoWrites(pageC, traffic.C, 'C', 'не должен отправлять записи после чужой правки');
    assert.ok(
        traffic.B.api.slice(bApiBefore).some((call) => call.includes('/shapes/batch')),
        'B сохранил правку',
    );
    await screenshot(pageC, 'viewer-readonly-C-step5');

    const info = await fetchDiagramInfo(stand.diagramId);
    const serverA = info.shapes.find((s) => s.id === shapeA.id);
    const serverB = info.shapes.find((s) => s.id === shapeB.id);
    assert.equal(info.shapes.length, 2, 'действия зрителя не создали фигур');
    assert.equal(serverA.l, moved.l, 'на сервере позиция из правки B, а не зрителя (left)');
    assert.equal(serverA.t, moved.t, 'на сервере позиция из правки B, а не зрителя (top)');
    assert.equal(serverA.txt, shapeA.txt, 'действия зрителя не изменили текст');
    assert.equal(serverB.l, shapeB.l, 'вторая фигура не двигалась (left)');
    assert.equal(serverB.t, shapeB.t, 'вторая фигура не двигалась (top)');
    assert.ok(
        info.shapes.every((s) => s.tp !== 'I'),
        'drop зрителя не создал изображение',
    );

    assertTrafficClean({ B: traffic.B, C: traffic.C });
    console.log('[e2e-ui] PASS: VIEW-пользователь только смотрит и получает чужие правки');
} catch (error) {
    console.error(`[e2e-ui] FAIL: ${error.message}`);
    console.error('[e2e-ui] Скриншоты шагов и трафик: front/e2e/artifacts/');
    console.error(`[e2e-ui] Трафик B: ${JSON.stringify(traffic.B)}`);
    console.error(`[e2e-ui] Трафик C: ${JSON.stringify(traffic.C)}`);
    process.exitCode = 1;
} finally {
    await browser?.close();
    await cleanupStandData(stand);
}
