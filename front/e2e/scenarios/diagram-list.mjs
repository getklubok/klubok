// Сценарий списка диаграмм: автосоздание первой диаграммы, создание,
// переименование, клонирование, удаление и индикаторы строки.
// 1) D без диаграмм открывает приложение — список автосоздаёт «Моя диаграмму»
//    (один POST /diagrams) и уводит D на неё;
// 2) «Создать» — второй POST /diagrams, приложение уходит на новую диаграмму;
// 3) «Изменить название» — PATCH …/title, строка и REST показывают новое имя;
// 4) «Клонировать» — POST …/clone, клон «<название> (copy)» открыт у D;
// 5) индикаторы строки: у владельца (A) — участники, embed и непрочитанный
//    комментарий и полный набор действий; у редактора (B) — только клонирование;
// 6) удаление открытой диаграммы — DELETE, строка пропала, приложение вернулось
//    к списку без повторного автосоздания.
// Запуск: make e2e-ui ARGS=diagram-list (из корня) или cd front && bun e2e/scenarios/diagram-list.mjs.
import assert from 'node:assert/strict';

import {
    API_BASE,
    APP_BASE,
    COOKIE_A,
    COOKIE_B,
    COOKIE_D,
    COOKIE_NAME,
    createStandData,
    cleanupStandData,
    apiRequest,
    fetchDiagramInfo,
} from '../lib/stand.mjs';
import {
    launchBrowser,
    openAppPage,
    openDiagramPage,
    createTrafficSink,
    screenshot,
    assertTrafficClean,
} from '../lib/browser.mjs';
import { waitFor } from '../lib/wait.mjs';
import { waitDiagramOpened, APP_LOAD_TIMEOUT_MS } from '../lib/edit.mjs';
import { modal, openDiagramList } from '../lib/ui.mjs';

const LIST_TITLE = 'Список диаграмм';
const AUTO_TITLE = 'Моя диаграмма';
const CREATED_TITLE = 'E2E созданная';
const RENAMED_TITLE = 'E2E переименованная';
const OWNER_TOOLS = [
    'Клонировать диаграмму',
    'Изменить название',
    'Встраивание диаграммы',
    'Настроить доступ',
    'Удалить диаграмму',
];

const DIAGRAMS_URL = `${API_BASE}/diagrams`;

// Служебные даты ответа DiagramList: в сравнениях не участвуют.
const DATE_FIELDS = ['createdAt', 'updatedAt'];

// listDiagrams — REST-список диаграмм пользователя: что реально на сервере.
async function listDiagrams(cookie) {
    const { status, json } = await apiRequest('GET', '/diagrams', { cookie });
    assert.equal(status, 200, 'REST: список диаграмм доступен');

    return json.diagrams.map((diagram) =>
        Object.fromEntries(Object.entries(diagram).filter(([key]) => !DATE_FIELDS.includes(key))),
    );
}

// answerDialog отвечает в окне prompt/confirm (заголовок + текст кнопки) и
// ждёт, пока окно закрылось.
// answerDialog отвечает в окно prompt (value — текст) или confirm и
// ждёт, пока окно закрылось.
async function answerDialog(page, title, { value = null, button }) {
    const dialog = modal(page, title);
    if (value !== null) await dialog.locator('input').fill(value);
    await dialog.locator('.modal-footer button', { hasText: button }).click();
    await dialog.waitFor({ state: 'detached', message: `окно «${title}» закрылось` });
}

// rowBadges — индикаторы строки списка: title бейджа → текст.
async function rowBadges(row) {
    return Object.fromEntries(
        await row
            .locator('.badge')
            .evaluateAll((badges) =>
                badges
                    .filter((badge) => badge.getAttribute('title'))
                    .map((badge) => [badge.getAttribute('title'), badge.textContent.replace(/\s+/gu, '')]),
            ),
    );
}

// waitRows ждёт, пока в списке загрузились строки (не «Загрузка...»).
async function waitRows(list) {
    await list.locator('.diagram-row').first().waitFor({ message: 'в списке диаграмм есть строки' });
}

const traffic = { A: createTrafficSink(), B: createTrafficSink(), D: createTrafficSink() };
let browser;
let stand;

try {
    // Данные стенда нужны только индикаторам (шаг 5); у D диаграмм нет.
    stand = await createStandData();
    const [shapeA] = stand.shapes;
    console.log(`[e2e-ui] Диаграмма стенда: ${stand.diagramId}`);

    browser = await launchBrowser();
    const pageD = await openAppPage(browser, {
        appBase: APP_BASE,
        hash: '#/diagrams',
        traffic,
        cookieName: COOKIE_NAME,
        cookie: COOKIE_D,
        tag: 'D',
    });

    // --- Шаг 1: автосоздание ---
    console.log('[e2e-ui] Шаг 1: у D нет диаграмм — список автосоздаёт первую');
    const autoId = await waitDiagramOpened(pageD, traffic.D, {
        shapes: 0,
        message: 'автосоздание увело D на диаграмму',
    });
    assert.deepEqual(traffic.D.api, [`POST ${DIAGRAMS_URL}`], 'автосоздание — один POST /diagrams');
    assert.equal(
        (await fetchDiagramInfo(autoId, { cookie: COOKIE_D })).title,
        AUTO_TITLE,
        'REST: автосозданная диаграмма — «Моя диаграмма»',
    );
    assert.deepEqual(
        await listDiagrams(COOKIE_D),
        [
            {
                id: autoId,
                title: AUTO_TITLE,
                permission: 'OWNER',
                hasCollaborators: false,
                hasEmbeds: false,
                unreadCommentCount: 0,
            },
        ],
        'REST: у D ровно одна диаграмма — автосозданная',
    );
    console.log(`[e2e-ui] Шаг 1 OK: автосоздана «${AUTO_TITLE}» (${autoId})`);

    // --- Шаг 2: создание ---
    console.log('[e2e-ui] Шаг 2: D создаёт диаграмму через «Создать»');
    let wsBefore = traffic.D.ws.length;
    let wsErrorsBefore = traffic.D.wsErrors.length;
    await openDiagramList(pageD, AUTO_TITLE);
    await modal(pageD, LIST_TITLE).locator('.modal-footer button', { hasText: 'Создать' }).click();
    await answerDialog(pageD, 'Новая диаграмма', { value: CREATED_TITLE, button: 'ОК' });
    const createdId = await waitDiagramOpened(pageD, traffic.D, {
        wsSince: wsBefore,
        exclude: [autoId],
        shapes: 0,
        message: 'после создания приложение открыло новую диаграмму',
    });
    traffic.D.wsErrors.splice(wsErrorsBefore);
    assert.notEqual(createdId, autoId, 'создана новая диаграмма, а не открыта автосозданная');
    assert.deepEqual(
        traffic.D.api,
        [`POST ${DIAGRAMS_URL}`, `POST ${DIAGRAMS_URL}`],
        'создание — второй POST /diagrams',
    );
    assert.equal(
        (await fetchDiagramInfo(createdId, { cookie: COOKIE_D })).title,
        CREATED_TITLE,
        'REST: название созданной диаграммы',
    );
    assert.equal(
        (await pageD.locator('.statusbar .diagram-title').textContent())?.trim(),
        CREATED_TITLE,
        'D: статусбар показывает название новой диаграммы',
    );
    await screenshot(pageD, 'diagram-list-D-step2');
    console.log(`[e2e-ui] Шаг 2 OK: создана «${CREATED_TITLE}» (${createdId})`);

    // --- Шаг 3: переименование ---
    console.log('[e2e-ui] Шаг 3: D переименовывает диаграмму');
    let row = await openDiagramList(pageD, CREATED_TITLE);
    await row.locator('button[title="Изменить название"]').click();
    const rename = modal(pageD, 'Обновление названия диаграммы');
    await rename.locator('input').waitFor({ message: 'открылся ввод нового названия' });
    assert.equal(
        await rename.locator('input').inputValue(),
        CREATED_TITLE,
        'окно переименования подставляет текущее название',
    );
    await answerDialog(pageD, 'Обновление названия диаграммы', { value: RENAMED_TITLE, button: 'ОК' });
    row = await openDiagramList(pageD, RENAMED_TITLE);
    assert.deepEqual(
        traffic.D.api,
        [`POST ${DIAGRAMS_URL}`, `POST ${DIAGRAMS_URL}`, `PATCH ${DIAGRAMS_URL}/${createdId}/title`],
        'переименование — один PATCH …/title',
    );
    assert.equal(
        (await fetchDiagramInfo(createdId, { cookie: COOKIE_D })).title,
        RENAMED_TITLE,
        'REST: название обновлено',
    );
    await screenshot(pageD, 'diagram-list-D-step3');
    console.log('[e2e-ui] Шаг 3 OK: диаграмма переименована');

    // --- Шаг 4: клонирование ---
    console.log('[e2e-ui] Шаг 4: D клонирует диаграмму');
    wsBefore = traffic.D.ws.length;
    wsErrorsBefore = traffic.D.wsErrors.length;
    await row.locator('button[title="Клонировать диаграмму"]').click();
    await answerDialog(pageD, 'Клонирование диаграммы', { button: 'Да' });
    const cloneId = await waitDiagramOpened(pageD, traffic.D, {
        wsSince: wsBefore,
        exclude: [autoId, createdId],
        shapes: 0,
        message: 'после клонирования приложение открыло копию',
    });
    traffic.D.wsErrors.splice(wsErrorsBefore);
    assert.ok(![autoId, createdId].includes(cloneId), 'клон — новая диаграмма');
    assert.ok(
        traffic.D.api.includes(`POST ${DIAGRAMS_URL}/${createdId}/clone`),
        `клонирование — POST …/clone: [${traffic.D.api.join('; ')}]`,
    );
    const clone = await fetchDiagramInfo(cloneId, { cookie: COOKIE_D });
    assert.equal(clone.title, `${RENAMED_TITLE} (copy)`, 'REST: клон называется «<название> (copy)»');
    assert.equal(clone.permission, 'OWNER', 'REST: клон принадлежит клонировавшему');
    assert.deepEqual(
        (await listDiagrams(COOKIE_D)).map((diagram) => diagram.id).sort(),
        [autoId, createdId, cloneId].sort(),
        'REST: у D три диаграммы',
    );
    await screenshot(pageD, 'diagram-list-D-step4');
    console.log(`[e2e-ui] Шаг 4 OK: клон «${clone.title}» (${cloneId})`);

    // --- Шаг 5: индикаторы строки ---
    console.log('[e2e-ui] Шаг 5: индикаторы строки у владельца и редактора');
    const embeds = await apiRequest('POST', `/diagrams/${stand.diagramId}/embeds`);
    assert.equal(embeds.status, 201, 'REST: код встраивания создан');
    const comment = await apiRequest('POST', `/diagrams/${stand.diagramId}/comments/${shapeA.id}`, {
        cookie: COOKIE_B,
        body: { text: 'E2E непрочитанный комментарий' },
    });
    assert.equal(comment.status, 201, 'REST: комментарий B создан');

    const pageA = await openDiagramPage(browser, {
        appBase: APP_BASE,
        diagramId: stand.diagramId,
        traffic,
        cookieName: COOKIE_NAME,
        cookie: COOKIE_A,
        tag: 'A',
        expectedShapes: stand.shapes.length,
    });
    const ownerRow = await openDiagramList(pageA, stand.title);
    assert.deepEqual(
        await rowBadges(ownerRow),
        {
            'Есть участники': '',
            'Есть активные коды встраивания': '',
            'Непрочитанные комментарии': '1',
        },
        'A: строка показывает участников, embed и непрочитанный комментарий',
    );
    assert.equal(
        (await ownerRow.locator('.badge.text-bg-success').textContent())?.replace(/\s+/gu, ''),
        'Полныйдоступ',
        'A: бейдж права — «Полный доступ»',
    );
    assert.deepEqual(
        await ownerRow.locator('.diagram-col-actions button').evaluateAll((buttons) => buttons.map((b) => b.title)),
        OWNER_TOOLS,
        'A: владельцу доступны все действия',
    );
    await screenshot(pageA, 'diagram-list-A-step5');

    const pageB = await openDiagramPage(browser, {
        appBase: APP_BASE,
        diagramId: stand.diagramId,
        traffic,
        cookieName: COOKIE_NAME,
        cookie: COOKIE_B,
        tag: 'B',
        expectedShapes: stand.shapes.length,
    });
    const editorRow = await openDiagramList(pageB, stand.title);
    // Индикаторы участников и embed сервер считает только для владельца
    // (DiagramList), свой комментарий непрочитанным не считается.
    assert.deepEqual(
        await rowBadges(editorRow),
        {},
        'B: в строке редактора нет индикаторов владельца и непрочитанных комментариев',
    );
    assert.deepEqual(
        await listDiagrams(COOKIE_B),
        [
            {
                id: stand.diagramId,
                title: stand.title,
                permission: 'EDIT',
                hasCollaborators: false,
                hasEmbeds: false,
                unreadCommentCount: 0,
            },
        ],
        'REST: список B — только диаграмма стенда с правом EDIT',
    );
    assert.equal(
        (await editorRow.locator('.badge.text-bg-primary').textContent())?.replace(/\s+/gu, ''),
        'Редактирование',
        'B: бейдж права — «Редактирование»',
    );
    assert.deepEqual(
        await editorRow.locator('.diagram-col-actions button').evaluateAll((buttons) => buttons.map((b) => b.title)),
        ['Клонировать диаграмму', 'Изменить название'],
        'B: редактору доступны клонирование и переименование, без доступа, embed и удаления',
    );
    // Список закрывается сам, когда диаграмма открывается по ссылке строки.
    await editorRow.locator('a.diagram-title').click();
    await modal(pageB, LIST_TITLE).waitFor({ state: 'detached', message: 'переход по названию закрывает список' });
    console.log('[e2e-ui] Шаг 5 OK: индикаторы и действия соответствуют правам');

    // --- Шаг 6: удаление ---
    console.log('[e2e-ui] Шаг 6: D удаляет открытую диаграмму');
    wsErrorsBefore = traffic.D.wsErrors.length;
    row = await openDiagramList(pageD, `${RENAMED_TITLE} (copy)`);
    await row.locator('button[title="Удалить диаграмму"]').click();
    await answerDialog(pageD, 'Удаление диаграммы', { button: 'Да' });
    await waitFor(() => new URL(pageD.url()).hash === '#/diagrams', {
        timeout: APP_LOAD_TIMEOUT_MS,
        message: 'после удаления открытой диаграммы приложение вернулось к списку',
    });
    // Закрытие WS удалённой диаграммы — штатное событие ухода с диаграммы.
    traffic.D.wsErrors.splice(wsErrorsBefore);

    // Окно списка из Tools исчезает вместе с канвасом, остаётся одно — уже от App.
    const list = modal(pageD, LIST_TITLE);
    await list.waitFor({ message: 'после удаления открыт список диаграмм' });
    assert.equal(await list.count(), 1, 'D: открыт ровно один список диаграмм, без наложенных окон');
    await waitRows(list);
    await waitFor(async () => (await list.locator('p', { hasText: 'Загрузка...' }).count()) === 0, {
        message: 'список после удаления догрузился',
    });
    assert.deepEqual(
        (await list.locator('.diagram-title').allTextContents()).map((title) => title.trim()).sort(),
        [AUTO_TITLE, RENAMED_TITLE].sort(),
        'D: удалённая диаграмма пропала из списка, автосоздания не было',
    );
    assert.equal(await pageD.locator('#canvas-container').count(), 0, 'D: канвас удалённой диаграммы не показан');
    assert.equal(
        traffic.D.api.filter((call) => call === `DELETE ${DIAGRAMS_URL}/${cloneId}`).length,
        1,
        'удаление — один DELETE /diagrams/{id}',
    );
    assert.deepEqual(
        (await listDiagrams(COOKIE_D)).map((diagram) => diagram.id).sort(),
        [autoId, createdId].sort(),
        'REST: на сервере две диаграммы',
    );
    assert.equal(
        (await apiRequest('GET', `/diagrams/${cloneId}`, { cookie: COOKIE_D })).status,
        404,
        'REST: клон удалён',
    );
    await screenshot(pageD, 'diagram-list-D-step6');
    console.log('[e2e-ui] Шаг 6 OK: диаграмма удалена, список без автосоздания');

    assertTrafficClean({ A: traffic.A, B: traffic.B, D: traffic.D });
    console.log('[e2e-ui] PASS: список диаграмм создаёт, переименовывает, клонирует и удаляет диаграммы');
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
