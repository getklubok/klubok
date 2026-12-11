// Сценарий общего доступа: приглашение через DiagramAccessModal и отзыв права.
// 1) A открывает доступ к диаграмме без участников; приглашение неизвестного
//    пользователя показывает алерт об ошибке, участник не добавляется;
// 2) A приглашает D с правом VIEW — POST /collaborators, D появляется в списке
//    с бейджем «Просмотр»;
// 3) D открывает диаграмму: read-only (бейдж «Просмотр», только инструменты
//    зрителя), драг фигуры не двигает её и не пишет на сервер;
// 4) A удаляет D — DELETE /collaborators/{id}, на сервере нет участников;
//    после перезагрузки D получает 404 и не видит диаграмму.
// Запуск: make e2e-ui ARGS=share-access (из корня) или cd front && bun e2e/scenarios/share-access.mjs.
import assert from 'node:assert/strict';

import {
    API_BASE,
    APP_BASE,
    COOKIE_A,
    COOKIE_D,
    COOKIE_NAME,
    createStandData,
    cleanupStandData,
    apiRequest,
} from '../lib/stand.mjs';
import {
    launchBrowser,
    openDiagramPage,
    createTrafficSink,
    drag,
    screenshot,
    assertTrafficClean,
    viewportTransform,
    sceneToScreen,
    allowErrors,
} from '../lib/browser.mjs';
import { waitFor } from '../lib/wait.mjs';
import {
    assertNoWrites,
    assertViewerUi,
    waitShapes,
    shapeCenter,
    canvasShapePosition,
    reloadPage,
    APP_LOAD_TIMEOUT_MS,
} from '../lib/edit.mjs';
import { modal, openDiagramList, closeModal } from '../lib/ui.mjs';

const ACCESS_TITLE = 'Общий доступ к диаграмме';
const LIST_TITLE = 'Список диаграмм';
// Смещение драга в координатах сцены: запас больше допуска позиции, чтобы
// «фигура не двигалась» не проходило случайно.
const DRAG_DELTA = { x: 120, y: 90 };
const POSITION_TOLERANCE = 1;

// openAccessModal открывает из списка диаграмм окно доступа к stand-диаграмме.
async function openAccessModal(page, stand) {
    const row = await openDiagramList(page, stand.title);
    await row.locator('button[title="Настроить доступ"]').click();
    const access = modal(page, ACCESS_TITLE);
    await access.locator('h6', { hasText: 'Участники' }).waitFor({ message: 'открылось окно общего доступа' });
    await waitCollaboratorsLoaded(access);

    return access;
}

// waitCollaboratorsLoaded ждёт, когда список участников догрузился: не
// «Загрузка...», а либо строки участников, либо «Нет участников».
function waitCollaboratorsLoaded(access) {
    return waitFor(
        async () =>
            (await access.locator('p', { hasText: 'Загрузка...' }).count()) === 0 &&
            ((await access.locator('.list-group-item').count()) > 0 ||
                (await access.locator('p', { hasText: 'Нет участников' }).count()) > 0),
        { message: 'список участников загрузился' },
    );
}

// invite заполняет ник и право и отправляет форму.
async function invite(access, userName, permission) {
    await access.locator('input[placeholder="Введите никнейм"]').fill(userName);
    await access.locator('select.select-permission').selectOption(permission);
    await access.locator('button', { hasText: 'Пригласить' }).click();
}

const traffic = { A: createTrafficSink(), D: createTrafficSink() };
let browser;
let stand;

try {
    stand = await createStandData({ collaborators: [] });
    const [shapeA] = stand.shapes;
    console.log(`[e2e-ui] Диаграмма стенда: ${stand.diagramId} (без участников)`);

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

    // --- Шаг 1: приглашение неизвестного пользователя ---
    console.log('[e2e-ui] Шаг 1: A приглашает неизвестного пользователя');
    let access = await openAccessModal(pageA, stand);
    const collaboratorsUrl = `${API_BASE}/diagrams/${stand.diagramId}/collaborators`;

    await allowErrors(traffic.A, { url: collaboratorsUrl }, async () => {
        await invite(access, 'e2e-nobody', 'EDIT');
        await pageA
            .locator('.alert.alert-danger', { hasText: 'Ошибка добавления участника' })
            .waitFor({ message: 'алерт об ошибке приглашения' });
    });
    assert.deepEqual(traffic.A.api, [`POST ${collaboratorsUrl}`], 'неудачное приглашение — один POST /collaborators');
    assert.ok(
        (await access.locator('p', { hasText: 'Нет участников' }).count()) > 0,
        'неудачное приглашение не добавляет участника',
    );
    console.log('[e2e-ui] Шаг 1 OK: ошибка приглашения показана алертом');

    // --- Шаг 2: A приглашает D с правом VIEW ---
    console.log('[e2e-ui] Шаг 2: A приглашает D с правом VIEW');
    await invite(access, 'e2e-user-d', 'VIEW');
    const invitedRow = access.locator('.list-group-item', { hasText: 'e2e-user-d' });
    await invitedRow.waitFor({ message: 'D появился в списке участников' });
    assert.equal(
        await invitedRow
            .locator('.badge')
            .innerText()
            .then((text) => text.trim()),
        'Просмотр',
        'право D в списке — «Просмотр»',
    );
    assert.deepEqual(
        traffic.A.api,
        [`POST ${collaboratorsUrl}`, `POST ${collaboratorsUrl}`],
        'приглашение D — второй POST /collaborators',
    );
    await closeModal(pageA, ACCESS_TITLE);
    await closeModal(pageA, LIST_TITLE);
    await screenshot(pageA, 'share-access-A-step2');
    console.log('[e2e-ui] Шаг 2 OK: D приглашён с правом VIEW');

    // --- Шаг 3: D открывает диаграмму ---
    console.log('[e2e-ui] Шаг 3: D открывает диаграмму с правом VIEW');
    const pageD = await openDiagramPage(browser, {
        appBase: APP_BASE,
        diagramId: stand.diagramId,
        traffic,
        cookieName: COOKIE_NAME,
        cookie: COOKIE_D,
        tag: 'D',
        expectedShapes: stand.shapes.length,
    });
    await assertViewerUi(pageD, 'D');

    // Таймеры страницы двигаем вручную (см. assertNoWrites).
    await pageD.clock.install();
    const vptD = await viewportTransform(pageD);
    await pageD.mouse.click(...shapeCenter(vptD, shapeA));
    await waitFor(
        async () => {
            const { left, top } = await canvasShapePosition(pageD, shapeA.id);

            return Math.abs(left - shapeA.l) <= POSITION_TOLERANCE && Math.abs(top - shapeA.t) <= POSITION_TOLERANCE;
        },
        { message: 'D выделил фигуру: на канвасе исходная позиция' },
    );
    const [fromX, fromY] = shapeCenter(vptD, shapeA);
    await drag(
        pageD,
        [fromX, fromY],
        sceneToScreen(vptD, { x: shapeA.l + shapeA.w / 2 + DRAG_DELTA.x, y: shapeA.t + shapeA.h / 2 + DRAG_DELTA.y }),
    );
    await waitShapes(pageD, stand.shapes.length, 'D: число фигур не изменилось');
    assert.deepEqual(
        await canvasShapePosition(pageD, shapeA.id),
        { left: shapeA.l, top: shapeA.t },
        'драг зрителя не двигает фигуру',
    );
    await assertNoWrites(pageD, traffic.D, 'D', 'не должен отправлять записи (драг зрителя)');
    await screenshot(pageD, 'share-access-D-step3');
    console.log('[e2e-ui] Шаг 3 OK: D видит диаграмму только для просмотра');

    // --- Шаг 4: A удаляет D ---
    console.log('[e2e-ui] Шаг 4: A удаляет D из участников');
    access = await openAccessModal(pageA, stand);
    await access
        .locator('.list-group-item', { hasText: 'e2e-user-d' })
        .locator('button', { hasText: 'Удалить' })
        .click();
    await access.locator('p', { hasText: 'Нет участников' }).waitFor({ message: 'список участников опустел' });
    const aApi = traffic.A.api;
    assert.equal(aApi.length, 3, 'удаление участника — один DELETE');
    assert.ok(
        aApi[2].startsWith(`DELETE ${collaboratorsUrl}/`),
        `удаление участника: DELETE /collaborators/{id}, получил ${aApi[2]}`,
    );
    await closeModal(pageA, ACCESS_TITLE);
    await closeModal(pageA, LIST_TITLE);

    const { status, json } = await apiRequest('GET', `/diagrams/${stand.diagramId}/collaborators`);
    assert.equal(status, 200, 'REST: список участников доступен владельцу');
    assert.deepEqual(json.collaborators, [], 'REST: на сервере нет участников');
    console.log('[e2e-ui] Шаг 4 OK: D удалён, на сервере участников нет');

    // --- Шаг 5: D теряет доступ ---
    console.log('[e2e-ui] Шаг 5: D теряет доступ');
    const diagramUrl = `${API_BASE}/diagrams/${stand.diagramId}`;
    // Перезагрузка без права даёт 404 на диаграмму; список диаграмм D при этом
    // пуст, поэтому приложение автосоздаёт ему «Моя диаграмму» и уходит на неё.
    await allowErrors(traffic.D, { url: diagramUrl, console: /Ошибка получения диаграммы/u }, async () => {
        await reloadPage(pageD, traffic.D);
        await pageD.locator('#canvas-container, .diagram-row').first().waitFor({
            timeout: APP_LOAD_TIMEOUT_MS,
            message: 'после потери доступа приложение показало список диаграмм или ушло на другую',
        });
    });
    assert.ok(
        !pageD.url().includes(stand.diagramId),
        `после потери доступа D не на диаграмме стенда, а на ${pageD.url()}`,
    );
    const lost = await apiRequest('GET', `/diagrams/${stand.diagramId}`, { cookie: COOKIE_D });
    assert.equal(lost.status, 404, 'REST: без права D получает на диаграмму 404');
    await screenshot(pageD, 'share-access-D-step5');
    console.log('[e2e-ui] Шаг 5 OK: D больше не видит диаграмму');

    assertTrafficClean({ A: traffic.A, D: traffic.D });
    console.log('[e2e-ui] PASS: доступ выдаётся и отзывается через UI, ошибки приглашения видны пользователю');
} catch (error) {
    console.error(`[e2e-ui] FAIL: ${error.message}`);
    console.error('[e2e-ui] Скриншоты шагов и трафик: front/e2e/artifacts/');
    console.error(`[e2e-ui] Трафик A: ${JSON.stringify(traffic.A)}`);
    console.error(`[e2e-ui] Трафик D: ${JSON.stringify(traffic.D)}`);
    process.exitCode = 1;
} finally {
    await browser?.close();
    await cleanupStandData(stand);
}
