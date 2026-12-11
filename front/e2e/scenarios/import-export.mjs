// Сценарий импорта/экспорта `.klubok`: выгрузка файла и загрузка его обратно.
// 1) «Экспорт в файл» на диаграмме с двумя фигурами и связью — скачивается
//    JSON с source/type/title, фигурами и связью по номерам;
// 2) «Импортировать» этого файла — POST /diagrams/import, новая диаграмма с
//    новыми id, связь на месте (на канвасе и на сервере);
// 3) битый JSON и чужой формат — пользователю показывается алерт об ошибке,
//    запроса на импорт нет.
// Запуск: make e2e-ui ARGS=import-export (из корня) или cd front && bun e2e/scenarios/import-export.mjs.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

import {
    API_BASE,
    APP_BASE,
    COOKIE_A,
    COOKIE_NAME,
    createStandData,
    cleanupStandData,
    fetchDiagramInfo,
} from '../lib/stand.mjs';
import {
    launchBrowser,
    openDiagramPage,
    createTrafficSink,
    screenshot,
    assertTrafficClean,
    allowErrors,
} from '../lib/browser.mjs';
import { waitFor, waitForWs } from '../lib/wait.mjs';
import { waitShapes, canvasConnections, APP_LOAD_TIMEOUT_MS } from '../lib/edit.mjs';
import { modal, openDiagramList, closeModal } from '../lib/ui.mjs';

const LIST_TITLE = 'Список диаграмм';
const IMPORT_ERROR_TITLE = 'Ошибка импортирования диаграммы';
const KLUBOK_FILE = { name: 'e2e-export.klubok', mimeType: 'application/json' };

// importFile нажимает «Импортировать» и подставляет файл в диалог выбора:
// input создаётся динамически, поэтому ловим событие filechooser.
async function importFile(page, buffer) {
    const [chooser] = await Promise.all([
        page.waitForEvent('filechooser'),
        modal(page, LIST_TITLE).locator('button', { hasText: 'Импортировать' }).click(),
    ]);
    await chooser.setFiles({ ...KLUBOK_FILE, buffer });
}

const traffic = { A: createTrafficSink() };
let browser;
let stand;

try {
    // Связь нужна для проверки, что она переживает экспорт и импорт.
    stand = await createStandData({ collaborators: [], connections: [{ from: 0, to: 1 }] });
    const [shapeA, shapeB] = stand.shapes;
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

    // --- Шаг 1: экспорт ---
    console.log('[e2e-ui] Шаг 1: A экспортирует диаграмму в файл');
    const [download] = await Promise.all([
        pageA.waitForEvent('download'),
        pageA.locator('.toolbar button[title="Экспорт в файл"]').click(),
    ]);
    const exported = JSON.parse(readFileSync(await download.path(), 'utf8'));

    assert.equal(exported.source, 'https://github.com/getklubok/klubok', 'source файла');
    assert.equal(exported.type, 'klubok', 'type файла');
    assert.equal(exported.title, stand.title, 'title файла — название диаграммы');
    assert.deepEqual(
        Object.keys(exported).sort(),
        ['connections', 'shapes', 'source', 'title', 'type', 'version'],
        'поля файла',
    );

    // В файле фигуры идентифицируются номерами (1..N) вместо id.
    assert.deepEqual(exported.shapes.map((shape) => shape.id).sort(), [1, 2], 'фигуры пронумерованы с 1');
    const byId = Object.fromEntries(exported.shapes.map((shape) => [shape.id, shape]));
    for (const [number, source] of [
        [1, shapeA],
        [2, shapeB],
    ]) {
        const shape = byId[number];
        assert.ok(shape, `в файле есть фигура ${number}`);
        assert.equal(shape.type, 'box', `фигура ${number}: type`);
        assert.equal(shape.left, source.l, `фигура ${number}: left`);
        assert.equal(shape.top, source.t, `фигура ${number}: top`);
        assert.equal(shape.width, source.w, `фигура ${number}: width`);
        assert.equal(shape.height, source.h, `фигура ${number}: height`);
        assert.equal(shape.fill.toLowerCase(), source.fc.toLowerCase(), `фигура ${number}: fill`);
        assert.equal(shape.stroke.toLowerCase(), source.sc.toLowerCase(), `фигура ${number}: stroke`);
        assert.equal(shape.text, source.txt, `фигура ${number}: text`);
        assert.equal(shape.order, source.o, `фигура ${number}: order`);
    }
    // Связь фигуры A к фигуре B: номера берутся из позиций фигур в файле.
    const numberOf = (source) => exported.shapes.find((shape) => shape.left === source.l && shape.top === source.t).id;
    assert.deepEqual(
        exported.connections,
        [[numberOf(shapeA), numberOf(shapeB)]],
        'связь в файле: номер фигуры A → номер фигуры B',
    );
    console.log('[e2e-ui] Шаг 1 OK: файл содержит фигуры и связь');

    // --- Шаг 2: импорт ---
    console.log('[e2e-ui] Шаг 2: A импортирует файл');
    const aApiBefore = traffic.A.api.length;
    const aWsBefore = traffic.A.ws.length;
    const aWsErrorsBefore = traffic.A.wsErrors.length;
    await openDiagramList(pageA, stand.title);
    await importFile(pageA, Buffer.from(JSON.stringify(exported)));
    await waitFor(() => traffic.A.api.length > aApiBefore, { message: 'A отправил POST /diagrams/import' });
    assert.deepEqual(
        traffic.A.api.slice(aApiBefore),
        [`POST ${API_BASE}/diagrams/import`],
        'импорт — один POST /diagrams/import',
    );

    // Приложение уходит на новую диаграмму: hash меняется, WS переподключается.
    await waitFor(
        () => {
            const hash = new URL(pageA.url()).hash;

            return /^#\/diagrams\/[0-9A-Z]{26}$/iu.test(hash) && hash !== `#/diagrams/${stand.diagramId}`;
        },
        { message: 'приложение перешло на импортированную диаграмму' },
    );
    const importedId = new URL(pageA.url()).hash.replace('#/diagrams/', '');
    // Закрытие WS старой диаграммы — штатное событие смены диаграммы.
    await waitForWs(
        traffic.A,
        (frames) => frames.some((frame) => frame.direction === 'RECV' && frame.payload.type === 'ws:connected'),
        {
            since: aWsBefore,
            timeout: APP_LOAD_TIMEOUT_MS,
            message: 'приложение подключилось к WS новой диаграммы',
        },
    );
    traffic.A.wsErrors.splice(aWsErrorsBefore);

    await waitShapes(pageA, 2, 'A: на импортированной диаграмме две фигуры');
    assert.equal(await canvasConnections(pageA), 1, 'A: связь восстановлена на канвасе');
    // Список диаграмм открыт до импорта: если он остался поверх канваса — закрываем.
    if ((await modal(pageA, LIST_TITLE).count()) > 0) {
        console.log('[e2e-ui] Заметка: список диаграмм остался открыт поверх импортированной диаграммы');
        await closeModal(pageA, LIST_TITLE);
    }
    await screenshot(pageA, 'import-export-A-step2');

    const imported = await fetchDiagramInfo(importedId);
    // Бэк помечает импортированную диаграмму: «<название> (imported <дата>)».
    assert.ok(
        imported.title.startsWith(`${stand.title} (imported`),
        `REST: название импортированной диаграммы — «${stand.title} (imported …)», получил «${imported.title}»`,
    );
    assert.equal(imported.shapes.length, 2, 'REST: две фигуры');
    const importedIds = imported.shapes.map((shape) => shape.id);
    for (const id of importedIds) {
        assert.ok(!stand.shapes.some((shape) => shape.id === id), `REST: у фигуры новый id (${id})`);
    }
    const importedAt = (source) => imported.shapes.find((shape) => shape.l === source.l && shape.t === source.t);
    const newA = importedAt(shapeA);
    const newB = importedAt(shapeB);
    assert.ok(newA && newB, 'REST: фигуры на тех же местах, что в исходной диаграмме');
    assert.equal(newA.txt, shapeA.txt, 'REST: текст фигуры A');
    assert.equal(newB.txt, shapeB.txt, 'REST: текст фигуры B');
    assert.equal(newA.tp, 'B', 'REST: тип фигуры');
    assert.deepEqual(imported.connections, [{ fid: newA.id, tid: newB.id }], 'REST: связь указывает на новые id фигур');
    console.log('[e2e-ui] Шаг 2 OK: импортирована новая диаграмма с новыми id и связью');

    // --- Шаг 3: невалидный файл ---
    console.log('[e2e-ui] Шаг 3: A импортирует невалидные файлы');
    const broken = [
        { buffer: Buffer.from('{это не json'), message: null },
        {
            buffer: Buffer.from(JSON.stringify({ source: 'example.com', type: 'other', shapes: [] })),
            message: 'Invalid file format',
        },
    ];
    for (const file of broken) {
        const apiBefore = traffic.A.api.length;
        await openDiagramList(pageA, stand.title);
        await allowErrors(traffic.A, { console: /Failed to import file/u }, async () => {
            await importFile(pageA, file.buffer);
            await pageA
                .locator('.alert.alert-danger', { hasText: IMPORT_ERROR_TITLE })
                .waitFor({ message: 'алерт об ошибке импорта' });
        });
        const alertBox = pageA.locator('.alert.alert-danger', { hasText: IMPORT_ERROR_TITLE });
        const alertText = await alertBox.innerText();
        if (file.message) assert.ok(alertText.includes(file.message), `алерт объясняет причину: «${file.message}»`);
        assert.equal(traffic.A.api.length, apiBefore, 'невалидный файл не отправляется на сервер');
        await closeModal(pageA, LIST_TITLE);
        // Алерт не исчезает сам и перекрывает кнопку «Мои диаграммы» — закрываем его.
        await alertBox.locator('.btn-close').click();
        await alertBox.waitFor({ state: 'detached', message: 'алерт об ошибке импорта закрыт' });
    }
    await screenshot(pageA, 'import-export-A-step3');
    console.log('[e2e-ui] Шаг 3 OK: невалидный файл даёт алерт, а не тихую ошибку');

    assertTrafficClean({ A: traffic.A });
    console.log('[e2e-ui] PASS: экспорт и импорт сохраняют фигуры и связи, ошибки импорта видны пользователю');
} catch (error) {
    console.error(`[e2e-ui] FAIL: ${error.message}`);
    console.error('[e2e-ui] Скриншоты шагов и трафик: front/e2e/artifacts/');
    console.error(`[e2e-ui] Трафик A: ${JSON.stringify(traffic.A)}`);
    process.exitCode = 1;
} finally {
    await browser?.close();
    await cleanupStandData(stand);
}
