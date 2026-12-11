// Сценарий жизненного цикла правки: создание фигуры, текст, связь, перезагрузка
// и удаление. Проверяет real fabric + автосейв + WS на каждом шаге:
// 1) A создаёт квадрат кликом по пустому месту — POST /shapes/batch, B получает
//    shape:upserted и не пишет на сервер;
// 2) A правит текст через редактор — автосейв, текст на сервере и у B;
// 3) A соединяет фигуры стрелкой — connection:upserted, связь в REST и у B;
// 4) A перезагружает страницу — фигуры и связь восстановлены из REST;
// 5) A удаляет фигуру через контекстное меню — B получает shape:deleted,
//    убирает фигуру со связью и не делает записей.
// Запуск: make e2e-ui ARGS=edit-lifecycle (из корня) или cd front && bun e2e/scenarios/edit-lifecycle.mjs.
import assert from 'node:assert/strict';

import {
    launchBrowser,
    openDiagramPage,
    createTrafficSink,
    screenshot,
    assertTrafficClean,
    viewportTransform,
} from '../lib/browser.mjs';
import {
    waitSaved,
    assertNoWrites,
    waitShapes,
    clickPoint,
    screenToScene,
    shapeCenter,
    reloadPage,
    canvasConnections,
} from '../lib/edit.mjs';
import { waitFor, waitForWs, wsEvents, shapeUpserts } from '../lib/wait.mjs';
import {
    API_BASE,
    APP_BASE,
    COOKIE_NAME,
    COOKIE_A,
    COOKIE_B,
    createStandData,
    cleanupStandData,
    fetchDiagramInfo,
} from '../lib/stand.mjs';

const EDITED_TEXT = 'E2E текст';

// Точки кликов на экране — относительно центра канваса, поэтому сценарий не
// зависит от viewport и от сдвига вида. Новая фигура ставится верхним левым
// углом в точку клика (DEFAULT_SIZE 100x100); EMPTY_SCREEN — пустое место.
const SQUARE_SCREEN = { x: -250, y: -150 };
const TEXT_SCREEN = { x: 40, y: 150 };
const EMPTY_SCREEN = { x: -250, y: 230 };
// Допуск позиции фигуры: клик привязывается к сетке (PAGE_GRID_STEP).
const GRID_STEP = 20;

// pickTool включает инструмент тулбара по title.
function pickTool(page, title) {
    return page.locator(`.toolbar button[title="${title}"]`).click();
}

// createdShape возвращает payload кадра создания: среди новых кадров B ровно
// один shape:upserted с ещё не встречавшимся id.
function createdShape(frames, { knownIds, type, at, message }) {
    const created = frames.filter(
        (frame) =>
            frame.direction === 'RECV' &&
            frame.payload.type === 'shape:upserted' &&
            !knownIds.includes(frame.payload.data?.id),
    );
    assert.equal(created.length, 1, `${message}: ожидался один shape:upserted создания, получено ${created.length}`);

    const shape = created[0].payload.data;
    assert.equal(shape.tp, type, `${message}: tp должен быть "${type}"`);
    // Фигура привязывается к сетке: точка клика ± шаг сетки.
    assert.ok(
        Math.abs(shape.l - at.x) <= GRID_STEP / 2 && Math.abs(shape.t - at.y) <= GRID_STEP / 2,
        `${message}: фигура должна встать у точки клика (${at.x}, ${at.y}), получила ${shape.l}, ${shape.t}`,
    );
    return shape;
}

const traffic = { A: createTrafficSink(), B: createTrafficSink() };
let browser;
let stand;

try {
    stand = await createStandData({ shapes: [] });
    console.log(`[e2e-ui] Диаграмма стенда: ${stand.diagramId} (пустая)`);

    browser = await launchBrowser();

    const pageOptions = {
        appBase: APP_BASE,
        diagramId: stand.diagramId,
        traffic,
        cookieName: COOKIE_NAME,
        expectedShapes: 0,
    };
    const pageA = await openDiagramPage(browser, { ...pageOptions, cookie: COOKIE_A, tag: 'A' });
    const pageB = await openDiagramPage(browser, { ...pageOptions, cookie: COOKIE_B, tag: 'B' });

    let vptA = await viewportTransform(pageA);
    // Точки кликов: фигуры — верхним левым углом в точку клика.
    const squareClick = await clickPoint(pageA, SQUARE_SCREEN);
    const textClick = await clickPoint(pageA, TEXT_SCREEN);

    // Автосейв и остальные таймеры страниц двигаем вручную (см. fastForwardSave).
    await pageA.clock.install();
    await pageB.clock.install();

    // --- Шаг 1: A создаёт квадрат ---
    console.log('[e2e-ui] Шаг 1: A создаёт квадрат');
    let bFramesBefore = traffic.B.ws.length;
    await pickTool(pageA, 'Квадрат');
    await pageA.mouse.click(...squareClick);
    await waitSaved(pageA, 'создание квадрата: индикатор дошёл до «Сохранено»');

    const square = createdShape(
        await waitForWs(traffic.B, (frames) => frames.length > 0, {
            since: bFramesBefore,
            message: 'B получил shape:upserted создания квадрата',
        }),
        { knownIds: [], type: 'S', at: screenToScene(vptA, squareClick), message: 'создание квадрата у B' },
    );

    assert.deepEqual(
        traffic.A.api,
        [`POST ${API_BASE}/diagrams/${stand.diagramId}/shapes/batch`],
        'создание квадрата должно уйти одним POST /shapes/batch',
    );

    await waitShapes(pageA, 1, 'A: на канвасе одна фигура');
    await waitShapes(pageB, 1, 'B применил создание: на канвасе одна фигура');
    await assertNoWrites(pageB, traffic.B, 'B', 'не должен отправлять записи после чужого создания (эхо-сейв)');
    console.log('[e2e-ui] Шаг 1 OK: квадрат создан, сохранён и доставлен B без эхо-записей');

    // --- Шаг 2: A создаёт текст и правит его в редакторе ---
    console.log('[e2e-ui] Шаг 2: A создаёт текст и правит его в редакторе');
    bFramesBefore = traffic.B.ws.length;
    await pickTool(pageA, 'Текст');
    await pageA.mouse.click(...textClick);
    await waitSaved(pageA, 'создание текста: индикатор дошёл до «Сохранено»');

    const textShape = createdShape(
        await waitForWs(traffic.B, (frames) => frames.length > 0, {
            since: bFramesBefore,
            message: 'B получил shape:upserted создания текста',
        }),
        { knownIds: [square.id], type: 'T', at: screenToScene(vptA, textClick), message: 'создание текста у B' },
    );

    // В режиме рисования клик по фигуре создаёт новую, поэтому перед двойным
    // кликом возвращаемся к инструменту «Выбор».
    await pickTool(pageA, 'Выбор');
    await pageA.mouse.dblclick(...shapeCenter(vptA, textShape));
    // Редактор открыт: скрытый textarea в фокусе, весь текст выбран — ввод заменяет его.
    await pageA.keyboard.type(EDITED_TEXT);
    await pageA.mouse.click(...(await clickPoint(pageA, EMPTY_SCREEN)));
    await waitSaved(pageA, 'правка текста: индикатор дошёл до «Сохранено»');

    const textFrames = await waitForWs(
        traffic.B,
        (frames) => shapeUpserts(frames, textShape.id).some((frame) => frame.payload.data.txt === EDITED_TEXT),
        { since: bFramesBefore, message: 'B получил shape:upserted правки текста' },
    );
    // Ровно два upsert: создание и правка — без дублей рассылки.
    assert.equal(
        shapeUpserts(textFrames, textShape.id).length,
        2,
        'B должен получить ровно два shape:upserted текста: создание и правку',
    );
    await screenshot(pageA, 'edit-lifecycle-A-step2');
    console.log('[e2e-ui] Шаг 2 OK: текст отредактирован, сохранён и доставлен B');

    // --- Шаг 3: A соединяет фигуры стрелкой ---
    console.log('[e2e-ui] Шаг 3: A соединяет фигуры стрелкой');
    bFramesBefore = traffic.B.ws.length;
    const step3ApiBefore = traffic.A.api.length;
    await pickTool(pageA, 'Стрелка');
    await pageA.mouse.click(...shapeCenter(vptA, square));
    await pageA.mouse.click(...shapeCenter(vptA, textShape));
    await waitSaved(pageA, 'создание связи: индикатор дошёл до «Сохранено»');
    assert.deepEqual(
        traffic.A.api.slice(step3ApiBefore),
        [`POST ${API_BASE}/diagrams/${stand.diagramId}/connections/batch`],
        'связь должна уйти одним POST /connections/batch',
    );

    const connectionFrames = await waitForWs(traffic.B, (frames) => frames.length > 0, {
        since: bFramesBefore,
        message: 'B получил connection:upserted',
    });
    const connectionEvents = connectionFrames.filter(
        (frame) => frame.direction === 'RECV' && frame.payload.type === 'connection:upserted',
    );
    assert.equal(connectionEvents.length, 1, 'B должен получить ровно один connection:upserted');
    assert.deepEqual(connectionEvents[0].payload.data, { fid: square.id, tid: textShape.id }, 'payload связи: fid/tid');
    await waitFor(async () => (await canvasConnections(pageB)) === 1, {
        message: 'B применил связь: на канвасе B одна связь',
    });
    await assertNoWrites(pageB, traffic.B, 'B', 'не должен отправлять записи после чужой связи (эхо-сейв)');

    let info = await fetchDiagramInfo(stand.diagramId);
    assert.equal(info.shapes.length, 2, 'на сервере две фигуры');
    assert.equal(
        info.shapes.find((s) => s.id === textShape.id)?.txt,
        EDITED_TEXT,
        'на сервере отредактированный текст',
    );
    assert.deepEqual(
        info.connections.map(({ fid, tid }) => ({ fid, tid })),
        [{ fid: square.id, tid: textShape.id }],
        'на сервере одна связь квадрат → текст',
    );
    await screenshot(pageA, 'edit-lifecycle-A-step3');
    console.log('[e2e-ui] Шаг 3 OK: связь сохранена и доставлена B');

    // --- Шаг 4: A перезагружает страницу ---
    console.log('[e2e-ui] Шаг 4: A перезагружает страницу');
    await reloadPage(pageA, traffic.A);
    // После перезагрузки вид центрируется по фигурам: экранные точки меняются.
    vptA = await viewportTransform(pageA);
    await waitShapes(pageA, 2, 'A после перезагрузки: на канвасе две фигуры');
    await waitFor(async () => (await canvasConnections(pageA)) === 1, {
        message: 'A после перезагрузки: на канвасе одна связь',
    });
    await screenshot(pageA, 'edit-lifecycle-A-step4');
    console.log('[e2e-ui] Шаг 4 OK: фигуры и связь восстановлены из REST');

    // --- Шаг 5: A удаляет квадрат ---
    console.log('[e2e-ui] Шаг 5: A удаляет квадрат через контекстное меню');
    await pickTool(pageA, 'Выбор');
    bFramesBefore = traffic.B.ws.length;
    const aApiBefore = traffic.A.api.length;
    await pageA.mouse.click(...shapeCenter(vptA, square), { button: 'right' });
    await pageA.locator('.context-menu .menu-item', { hasText: 'Удалить' }).click();
    await pageA.locator('.modal .btn-primary', { hasText: 'Да' }).click();
    await waitSaved(pageA, 'удаление: индикатор дошёл до «Сохранено»');

    const aApi = traffic.A.api.slice(aApiBefore);
    assert.deepEqual(
        aApi,
        [
            `DELETE ${API_BASE}/diagrams/${stand.diagramId}/shapes/${square.id}`,
            `DELETE ${API_BASE}/diagrams/${stand.diagramId}/connections/${square.id}/${textShape.id}`,
        ],
        'A должен удалить фигуру и её связь двумя DELETE (автосейв шлёт их отдельными операциями)',
    );

    const deletedFrames = await waitForWs(traffic.B, (frames) => frames.length > 0, {
        since: bFramesBefore,
        message: 'B получил shape:deleted',
    });
    const deletedEvents = deletedFrames.filter(
        (frame) => frame.direction === 'RECV' && frame.payload.type === 'shape:deleted',
    );
    assert.equal(deletedEvents.length, 1, 'B должен получить ровно один shape:deleted');
    assert.equal(deletedEvents[0].payload.data, square.id, 'payload удаления: id фигуры');

    await waitShapes(pageA, 1, 'A: на канвасе осталась одна фигура');
    await waitShapes(pageB, 1, 'B применил удаление: на канвасе одна фигура');
    assert.equal(await canvasConnections(pageB), 0, 'B убрал связь удалённой фигуры');
    await assertNoWrites(pageB, traffic.B, 'B', 'не должен отправлять записи после чужого удаления (эхо)');
    assert.equal(
        wsEvents(traffic.A, { direction: 'RECV', type: 'shape:deleted' }).length,
        0,
        'A не должен получать эхо своего удаления',
    );

    info = await fetchDiagramInfo(stand.diagramId);
    assert.deepEqual(
        info.shapes.map((s) => s.id),
        [textShape.id],
        'на сервере остался только текст',
    );
    assert.deepEqual(info.connections, [], 'на сервере не осталось связей удалённой фигуры');
    await screenshot(pageA, 'edit-lifecycle-A-step5');
    await screenshot(pageB, 'edit-lifecycle-B-step5');
    console.log('[e2e-ui] Шаг 5 OK: фигура и связь удалены, B применил без эхо-записей');

    assertTrafficClean({ A: traffic.A, B: traffic.B });

    console.log('[e2e-ui] PASS: создание, текст, связь, перезагрузка и удаление синхронизируются без эхо-записей');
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
