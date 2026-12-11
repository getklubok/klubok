// Сценарий комментариев: создание, бейджи и отметка прочтения.
// 1) A создаёт комментарий через панель — POST + PUT .../read, у A бейдж «1» без
//    непрочитанности, своего комментария A по WS не получает; B получает
//    comment:added и непрочитанный бейдж;
// 2) B открывает тред, видит текст с меткой «новый», PUT .../read снимает
//    непрочитанность бейджа;
// 3) B отвечает: панель A открыта, но пришедший комментарий остаётся
//    непрочитанным (REST: unreadCount 1); A переоткрывает тред — прочитано;
//    свой ответ B не помечает непрочитанным.
// Запуск: make e2e-ui ARGS=comments (из корня) или cd front && bun e2e/scenarios/comments.mjs.
import assert from 'node:assert/strict';

import {
    API_BASE,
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
} from '../lib/browser.mjs';
import { waitFor, waitForWs, wsEvents } from '../lib/wait.mjs';
import { commentBadges, shapeCenter } from '../lib/edit.mjs';

const COMMENT_A = 'E2E комментарий A';
const REPLY_B = 'E2E ответ B';

// waitBadges ждёт состояния бейджей на канвасе (по одному на фигуру с комментариями).
function waitBadges(page, expected, message) {
    return waitFor(
        async () => {
            const badges = await commentBadges(page);

            return badges.length === expected.length &&
                expected.every((item) =>
                    badges.some((badge) => badge.count === item.count && badge.unread === item.unread),
                )
                ? badges
                : null;
        },
        { message },
    );
}

// openThread выделяет фигуру и открывает панель комментариев.
async function openThread(page, vpt, shape) {
    await page.mouse.click(...shapeCenter(vpt, shape));
    await page.locator('.group-panel button[title="Открыть комментарии"]').click();
    await page.locator('.comments-container').waitFor({ message: 'открылась панель комментариев' });
}

// addComment вводит текст и отправляет; ждёт, пока комментарий появился в панели.
async function addComment(page, text) {
    await page.locator('.new-comment textarea').fill(text);
    await page.locator('.new-comment button', { hasText: 'Добавить' }).click();
    await page
        .locator('.comment-text', { hasText: text })
        .waitFor({ message: `комментарий «${text}» появился в панели` });
}

// commentThreads — кадры comment:added нужной фигуры.
function commentThreads(frames, shapeId) {
    return frames.filter(
        (frame) =>
            frame.direction === 'RECV' && frame.payload.type === 'comment:added' && frame.payload.data === shapeId,
    );
}

// commentStat — счётчики комментариев фигуры из REST-состояния диаграммы
// (shapeCommentStats) в глазах конкретного участника.
async function commentStat(diagramId, shapeId, cookie) {
    const { status, json } = await apiRequest('GET', `/diagrams/${diagramId}`, { cookie });
    assert.equal(status, 200, `GET /diagrams/${diagramId}: HTTP ${status}`);

    const stat = json.diagramInfo.shapeCommentStats.find((item) => item.shapeId === shapeId) ?? {
        commentCount: 0,
        unreadCount: 0,
    };

    return { commentCount: stat.commentCount, unreadCount: stat.unreadCount };
}

const traffic = { A: createTrafficSink(), B: createTrafficSink() };
let browser;
let stand;

try {
    stand = await createStandData();
    const diagramId = stand.diagramId;
    const [shapeA, shapeB] = stand.shapes;
    console.log(`[e2e-ui] Диаграмма стенда: ${diagramId}, шейпы: ${shapeA.id}, ${shapeB.id}`);

    browser = await launchBrowser();

    const pageOptions = {
        appBase: APP_BASE,
        diagramId,
        traffic,
        cookieName: COOKIE_NAME,
        expectedShapes: stand.shapes.length,
    };
    const pageA = await openDiagramPage(browser, { ...pageOptions, cookie: COOKIE_A, tag: 'A' });
    const pageB = await openDiagramPage(browser, { ...pageOptions, cookie: COOKIE_B, tag: 'B' });
    const vptA = await viewportTransform(pageA);
    const vptB = await viewportTransform(pageB);

    // --- Шаг 1: A создаёт комментарий ---
    console.log('[e2e-ui] Шаг 1: A создаёт комментарий');
    await openThread(pageA, vptA, shapeA);
    await addComment(pageA, COMMENT_A);

    // Создание и отметка прочтения — два запроса; тред не считается правкой
    // фигуры, поэтому автосейва быть не должно.
    assert.deepEqual(
        traffic.A.api,
        [
            `POST ${API_BASE}/diagrams/${diagramId}/comments/${shapeA.id}`,
            `PUT ${API_BASE}/diagrams/${diagramId}/comments/${shapeA.id}/read`,
        ],
        'A: создание комментария и отметка прочтения — без запросов правки фигур',
    );
    // Свой комментарий не приходит автору по WS и не помечается непрочитанным.
    await waitBadges(pageA, [{ count: 1, unread: false }], 'A: бейдж «1» без непрочитанности после своего комментария');
    assert.equal(
        commentThreads(wsEvents(traffic.A), shapeA.id).length,
        0,
        'A не должен получать comment:added своего комментария',
    );

    const bFrames = await waitForWs(traffic.B, (frames) => commentThreads(frames, shapeA.id).length > 0, {
        message: 'B получил comment:added',
    });
    assert.equal(commentThreads(bFrames, shapeA.id).length, 1, 'B должен получить ровно один comment:added');
    await waitBadges(pageB, [{ count: 1, unread: true }], 'B: непрочитанный бейдж «1» после комментария A');
    await screenshot(pageB, 'comments-B-step1');
    console.log('[e2e-ui] Шаг 1 OK: комментарий создан, у B непрочитанный бейдж');

    // --- Шаг 2: B открывает тред ---
    console.log('[e2e-ui] Шаг 2: B открывает тред и отмечает его прочитанным');
    const bApiBefore = traffic.B.api.length;
    await openThread(pageB, vptB, shapeA);
    await pageB
        .locator('.comment.unread-comment .comment-text', { hasText: COMMENT_A })
        .waitFor({ message: 'B видит комментарий A с меткой непрочитанного' });
    assert.equal(await pageB.locator('.comment .new-label').count(), 1, 'метка «новый» ровно у одного комментария');

    await waitFor(() => traffic.B.api.length > bApiBefore, { message: 'B отправил отметку прочтения' });
    assert.deepEqual(
        traffic.B.api.slice(bApiBefore),
        [`PUT ${API_BASE}/diagrams/${diagramId}/comments/${shapeA.id}/read`],
        'B: открытие треда отмечает его прочитанным и ничего не правит',
    );
    await waitBadges(pageB, [{ count: 1, unread: false }], 'B: бейдж потерял непрочитанность после открытия треда');
    await screenshot(pageB, 'comments-B-step2');
    console.log('[e2e-ui] Шаг 2 OK: тред прочитан, бейдж без непрочитанности');

    // --- Шаг 3: B отвечает ---
    console.log('[e2e-ui] Шаг 3: B отвечает, A читает ответ');
    const aFramesBefore = traffic.A.ws.length;
    await addComment(pageB, REPLY_B);
    await waitBadges(pageB, [{ count: 2, unread: false }], 'B: свой ответ не помечается непрочитанным');
    assert.deepEqual(
        traffic.B.api.slice(bApiBefore),
        [
            `PUT ${API_BASE}/diagrams/${diagramId}/comments/${shapeA.id}/read`,
            `POST ${API_BASE}/diagrams/${diagramId}/comments/${shapeA.id}`,
            `PUT ${API_BASE}/diagrams/${diagramId}/comments/${shapeA.id}/read`,
        ],
        'B: ответ — создание и отметка прочтения, без запросов правки фигур',
    );

    const aFrames = await waitForWs(traffic.A, (frames) => commentThreads(frames, shapeA.id).length > 0, {
        since: aFramesBefore,
        message: 'A получил comment:added с ответом B',
    });
    assert.equal(commentThreads(aFrames, shapeA.id).length, 1, 'A должен получить ровно один comment:added');
    await waitBadges(pageA, [{ count: 2, unread: true }], 'A: ответ B помечен непрочитанным');

    // Панель A всё это время открыта (открыта в шаге 1): пришедший во время
    // открытия панели комментарий должен остаться непрочитанным и на сервере.
    assert.deepEqual(
        await commentStat(diagramId, shapeA.id, COOKIE_A),
        { commentCount: 2, unreadCount: 1 },
        'REST: ответ B непрочитан для A, хотя панель A открыта',
    );
    assert.deepEqual(
        await commentStat(diagramId, shapeA.id, COOKIE_B),
        { commentCount: 2, unreadCount: 0 },
        'REST: у B нет непрочитанных комментариев',
    );
    // Вторая фигура без комментариев — бейджа у неё нет.
    assert.equal(
        (await commentStat(diagramId, shapeB.id, COOKIE_B)).commentCount,
        0,
        'REST: у второй фигуры нет комментариев',
    );

    await pageA.locator('.comments-header .close').click();
    await openThread(pageA, vptA, shapeA);
    await pageA
        .locator('.comment.unread-comment .comment-text', { hasText: REPLY_B })
        .waitFor({ message: 'A видит ответ B непрочитанным' });
    assert.equal(await pageA.locator('.comment .new-label').count(), 1, 'A: непрочитанный только ответ B');
    await waitBadges(pageA, [{ count: 2, unread: false }], 'A: бейдж потерял непрочитанность после чтения ответа');
    assert.deepEqual(
        await commentStat(diagramId, shapeA.id, COOKIE_A),
        { commentCount: 2, unreadCount: 0 },
        'REST: после открытия треда у A нет непрочитанных',
    );
    await screenshot(pageA, 'comments-A-step3');
    console.log('[e2e-ui] Шаг 3 OK: ответ доставлен, прочитан, счётчики на сервере сходятся');

    assertTrafficClean({ A: traffic.A, B: traffic.B });
    console.log('[e2e-ui] PASS: комментарии создаются, бейджи считают и прочитание снимается');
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
