// Сценарий присутствия и чужих курсоров.
// 1) A открывает диаграмму — в статусбаре только A; B открывает её же — оба
//    видят двух участников (REST совпадает), A получил user:connected с id B;
// 2) B двигает мышь — уходит cursor:move с координатами сцены, A получает кадр
//    с id и именем B, на канвасе A появляется курсор B в той же точке; своему
//    отправителю кадр не возвращается (нет эха); то же зеркально для A;
// 3) B уходит — A получает user:disconnected, участник пропадает из статусбара
//    и его курсор — с канваса.
// Запуск: make e2e-ui ARGS=presence-cursor (из корня) или cd front && bun e2e/scenarios/presence-cursor.mjs.
import assert from 'node:assert/strict';

import {
    APP_BASE,
    COOKIE_A,
    COOKIE_B,
    COOKIE_NAME,
    createStandData,
    cleanupStandData,
    apiRequest,
} from '../lib/stand.mjs';
import {
    launchBrowser,
    openDiagramPage,
    createTrafficSink,
    screenshot,
    assertTrafficClean,
    viewportTransform,
    sceneToScreen,
} from '../lib/browser.mjs';
import { waitFor, waitForWs, wsEvents } from '../lib/wait.mjs';
import { remoteCursors } from '../lib/edit.mjs';

// Точка курсора в координатах сцены: пустое место под фигурами стенда.
const CURSOR_SCENE = { x: 550, y: 520 };
const POSITION_TOLERANCE = 1;
// Троттлинг отправки курсора (CanvasManager.cursorThrottleMs).
const CURSOR_THROTTLE_MS = 50;

const traffic = { A: createTrafficSink(), B: createTrafficSink() };
let browser;
let stand;

// onlineNames — ники участников в статусбаре, в порядке отрисовки.
function onlineNames(page) {
    return page
        .locator('.statusbar .online-users .user-avatar')
        .evaluateAll((nodes) => nodes.map((node) => node.title.trim()));
}

// waitOnline ждёт состав участников в статусбаре (порядок не важен).
async function waitOnline(page, names, message) {
    await waitFor(async () => JSON.stringify((await onlineNames(page)).sort()) === JSON.stringify([...names].sort()), {
        message,
    });
}

const cursorFrames = (sink) => wsEvents(sink, { direction: 'RECV', type: 'cursor:move' });

// moveCursor двигает мышь отправителя в точку сцены и возвращает кадр
// cursor:move, который получила другая вкладка: кто прислал (id, имя) и куда.
async function moveCursor({ sender, senderSink, senderId, otherSink, otherSince, tag }) {
    const [x, y] = sceneToScreen(await viewportTransform(sender), CURSOR_SCENE);

    // Отправка троттлится (CanvasManager.cursorThrottleMs = 50): первый рывок
    // уходит кадром, ждём окно троттлинга по времени страницы и только затем
    // двигаем мышь в точку — последний кадр гарантированно в точке курсора.
    await sender.mouse.move(x - 40, y - 40);
    const sent = await waitFor(() => wsEvents(senderSink, { direction: 'SENT', type: 'cursor:move' }).at(-1) ?? null, {
        message: `${tag}: после движения мыши ушёл cursor:move`,
    });
    await waitFor(
        async () => (await sender.evaluate(() => Date.now())) - sent.payload.timestamp >= CURSOR_THROTTLE_MS,
        { message: `${tag}: окно троттлинга курсора прошло` },
    );
    await sender.mouse.move(x, y);

    // Отправителю его кадр не возвращается; положительное условие — кадр дошёл
    // до другой вкладки (сервер рассылку выполнил).
    await waitForWs(
        otherSink,
        (frames) => {
            const last = frames.findLast((item) => item.direction === 'RECV' && item.payload.type === 'cursor:move');

            return last && Math.abs(last.payload.data.x - CURSOR_SCENE.x) <= POSITION_TOLERANCE;
        },
        { since: otherSince, message: `${tag}: другая вкладка получила cursor:move в точке курсора` },
    );
    assert.equal(
        cursorFrames(senderSink).filter((frame) => frame.payload.data?.userId === senderId).length,
        0,
        `${tag}: свой курсор не возвращается отправителю по WS`,
    );

    return cursorFrames(otherSink).at(-1).payload;
}

// waitCursor ждёт на канвасе ровно count чужих курсоров и возвращает их.
function waitCursor(page, count, message) {
    return waitFor(async () => ((await remoteCursors(page)).length === count ? remoteCursors(page) : null), {
        message,
    });
}

function assertPosition(cursor, frame, tag) {
    assert.ok(
        Math.abs(cursor.left - frame.data.x) <= POSITION_TOLERANCE,
        `${tag}: x курсора (${cursor.left}) = x кадра (${frame.data.x})`,
    );
    assert.ok(
        Math.abs(cursor.top - frame.data.y) <= POSITION_TOLERANCE,
        `${tag}: y курсора (${cursor.top}) = y кадра (${frame.data.y})`,
    );
}

try {
    stand = await createStandData();
    const { A: idA, B: idB } = stand.userIds;
    console.log(`[e2e-ui] Диаграмма стенда: ${stand.diagramId}`);

    browser = await launchBrowser();
    const pageA = await openDiagramPage(browser, {
        appBase: APP_BASE,
        diagramId: stand.diagramId,
        traffic,
        cookieName: COOKIE_NAME,
        cookie: COOKIE_A,
        tag: 'A',
        expectedShapes: stand.shapes.length,
    });

    // --- Шаг 1: участники в статусбаре ---
    console.log('[e2e-ui] Шаг 1: A один на диаграмме, затем заходит B');
    await waitOnline(pageA, ['e2e-user-a'], 'A: в статусбаре только A');
    assert.deepEqual(await remoteCursors(pageA), [], 'A: чужих курсоров нет');

    const aWsBefore = traffic.A.ws.length;
    const pageB = await openDiagramPage(browser, {
        appBase: APP_BASE,
        diagramId: stand.diagramId,
        traffic,
        cookieName: COOKIE_NAME,
        cookie: COOKIE_B,
        tag: 'B',
        expectedShapes: stand.shapes.length,
    });
    await waitForWs(
        traffic.A,
        (frames) =>
            frames.some(
                (frame) =>
                    frame.direction === 'RECV' &&
                    frame.payload.type === 'user:connected' &&
                    frame.payload.data?.id === idB,
            ),
        { since: aWsBefore, message: 'A получил user:connected о входе B' },
    );
    const connected = wsEvents(traffic.A, { type: 'user:connected' }).findLast(
        (frame) => frame.payload.data?.id === idB,
    );
    assert.deepEqual(
        connected.payload.data,
        { id: idB, username: 'e2e-user-b' },
        'A: кадр о входе содержит id и имя B',
    );

    await waitOnline(pageA, ['e2e-user-a', 'e2e-user-b'], 'A: в статусбаре оба участника');
    await waitOnline(pageB, ['e2e-user-a', 'e2e-user-b'], 'B: в статусбаре оба участника');
    const online = await apiRequest('GET', `/diagrams/${stand.diagramId}/onlineUsers`);
    assert.equal(online.status, 200, 'REST: список онлайн доступен');
    assert.deepEqual(
        online.json.onlineUsers.map((user) => user.id).sort(),
        [idA, idB].sort(),
        'REST: на диаграмме онлайн A и B',
    );
    await screenshot(pageA, 'presence-cursor-A-step1');
    console.log('[e2e-ui] Шаг 1 OK: оба видят двух участников');

    // --- Шаг 2: курсор B виден A ---
    console.log('[e2e-ui] Шаг 2: B двигает мышь — A видит курсор B');
    const fromB = await moveCursor({
        sender: pageB,
        senderSink: traffic.B,
        senderId: idB,
        otherSink: traffic.A,
        otherSince: traffic.A.ws.length,
        tag: 'B',
    });
    assert.deepEqual(
        { userId: fromB.data.userId, username: fromB.data.username },
        { userId: idB, username: 'e2e-user-b' },
        'A: кадр содержит id и имя отправителя B',
    );
    assert.ok(
        Math.abs(fromB.data.x - CURSOR_SCENE.x) <= POSITION_TOLERANCE,
        `A: x курсора — из точки сцены (${fromB.data.x})`,
    );
    assert.ok(
        Math.abs(fromB.data.y - CURSOR_SCENE.y) <= POSITION_TOLERANCE,
        `A: y курсора — из точки сцены (${fromB.data.y})`,
    );
    const [cursorB] = await waitCursor(pageA, 1, 'A: курсор B отрисован на канвасе');
    assertPosition(cursorB, fromB, 'A:');
    assert.deepEqual(await remoteCursors(pageB), [], 'B: своего курсора на канвасе нет');
    await screenshot(pageA, 'presence-cursor-A-step2');
    console.log('[e2e-ui] Шаг 2 OK: курсор B отрисован у A');

    // Зеркально: A двигает мышь — B видит курсор A, своего эха у A нет.
    const fromA = await moveCursor({
        sender: pageA,
        senderSink: traffic.A,
        senderId: idA,
        otherSink: traffic.B,
        otherSince: traffic.B.ws.length,
        tag: 'A',
    });
    assert.deepEqual(
        { userId: fromA.data.userId, username: fromA.data.username },
        { userId: idA, username: 'e2e-user-a' },
        'B: кадр содержит id и имя отправителя A',
    );
    const [cursorA] = await waitCursor(pageB, 1, 'B: курсор A отрисован на канвасе');
    assertPosition(cursorA, fromA, 'B:');
    await screenshot(pageB, 'presence-cursor-B-step2');
    console.log('[e2e-ui] Шаг 2 OK: курсор A отрисован у B');

    // --- Шаг 3: B уходит ---
    console.log('[e2e-ui] Шаг 3: B закрывает диаграмму');
    const bWsErrorsBefore = traffic.B.wsErrors.length;
    await pageB.close();
    const disconnected = await waitFor(
        () =>
            wsEvents(traffic.A, { type: 'user:disconnected' }).findLast(
                (frame) => frame.direction === 'RECV' && frame.payload.data?.id === idB,
            ) ?? null,
        { timeout: 30_000, message: 'A получил user:disconnected об уходе B' },
    );
    assert.deepEqual(
        disconnected.payload.data,
        { id: idB, username: 'e2e-user-b' },
        'A: кадр об уходе содержит id и имя B',
    );
    // Закрытие WS вкладки B — штатное событие ухода.
    traffic.B.wsErrors.splice(bWsErrorsBefore);

    await waitOnline(pageA, ['e2e-user-a'], 'A: после ухода B в статусбаре только A');
    await waitCursor(pageA, 0, 'A: курсор ушедшего B пропал с канваса');
    const left = await apiRequest('GET', `/diagrams/${stand.diagramId}/onlineUsers`);
    assert.deepEqual(
        left.json.onlineUsers.map((user) => user.id),
        [idA],
        'REST: после ухода B онлайн только A',
    );
    await screenshot(pageA, 'presence-cursor-A-step3');
    console.log('[e2e-ui] Шаг 3 OK: ушедший участник пропал из статусбара и с канваса');

    assertTrafficClean({ A: traffic.A, B: traffic.B });
    console.log('[e2e-ui] PASS: присутствие и курсоры синхронизируются между участниками');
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
