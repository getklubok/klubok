// Сценарий панели действий фигуры, просмотра/скачивания изображения и справки.
// 1) «Управление» в статусбаре открывает HelpModal с подсказками и закрывается
//    кнопкой (без запросов к API);
// 2) выбор фигуры на канвасе показывает GroupPanel и DebugPanel с её данными;
// 3) выравнивание текста и слой меняют объект fabric-канваса и уходят в
//    автосейв (POST /shapes/batch), REST хранит textAlign и новый order;
// 4) «Клонировать» из панели с подтверждением создаёт копию со смещением на
//    шаг сетки, «Удалить» из панели удаляет её (DELETE /shapes/{id});
// 5) у Image-шейпа панель без текста/клона; «На весь экран» открывает
//    ImageViewer с загруженной картинкой (Escape закрывает), «Скачать оригинал»
//    отдаёт настоящий файл исходника через download.
// Запуск: make e2e-ui ARGS=group-actions (из корня) или cd front && bun e2e/scenarios/group-actions.mjs.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

import { ulid } from 'ulid';

import {
    API_BASE,
    APP_BASE,
    COOKIE_A,
    COOKIE_NAME,
    createStandData,
    cleanupStandData,
    apiRequest,
    fetchDiagramInfo,
} from '../lib/stand.mjs';
import {
    launchBrowser,
    openDiagramPage,
    createTrafficSink,
    screenshot,
    assertTrafficClean,
    allowErrors,
    viewportTransform,
    sceneToScreen,
    debugPosition,
} from '../lib/browser.mjs';
import { waitFor } from '../lib/wait.mjs';
import { waitSaved, waitShapes, shapeCenter } from '../lib/edit.mjs';
import { makePng } from '../lib/image.mjs';

const PANEL_GRID_STEP = 20;
const IMAGE_PNG = { width: 64, height: 32, name: 'e2e-panel.png', mimeType: 'image/png' };
const IMAGE_SHAPE = { l: 400, t: 520, w: 320, h: 160, o: 'a2' };

// uploadImage отправляет настоящий multipart через REST-стенд: шейп-изображение
// нужен сценарию как готовая фикстура (загрузка через UI проверяется в image-upload).
async function uploadImage(diagramId, buffer, name, mimeType) {
    const form = new FormData();
    form.append('file', new Blob([buffer], { type: mimeType }), name);
    const response = await fetch(`${API_BASE}/diagrams/${diagramId}/images`, {
        method: 'POST',
        headers: { Cookie: `${COOKIE_NAME}=${COOKIE_A}` },
        body: form,
    });
    assert.equal(response.status, 200, `POST /images: HTTP ${response.status}`);

    return response.json();
}

async function createImageShape(diagramId, uploaded) {
    const shape = {
        id: ulid(),
        tp: 'I',
        l: IMAGE_SHAPE.l,
        t: IMAGE_SHAPE.t,
        w: IMAGE_SHAPE.w,
        h: IMAGE_SHAPE.h,
        sx: 1,
        sy: 1,
        fc: '#FF0000',
        sc: '#000000',
        txt: 'i',
        o: IMAGE_SHAPE.o,
        img: uploaded.id,
    };
    const { status, json } = await apiRequest('POST', `/diagrams/${diagramId}/shapes`, { body: { shape } });
    assert.ok(status < 400, `POST изображения-шейпа: HTTP ${status} ${JSON.stringify(json)}`);

    return shape;
}

function shapeTextAlign(page, shapeId) {
    return page.evaluate((id) => {
        const shape = window.__klubokE2ECanvas?.getObjects().find((obj) => obj.name === id);
        if (!shape) throw new Error(`Фигура ${id} не найдена на канвасе`);

        return shape.getObjects()[1]?.textAlign ?? null;
    }, shapeId);
}

function canvasShapeOrder(page, ids) {
    return page.evaluate(
        (shapeIds) =>
            window.__klubokE2ECanvas
                .getObjects()
                .filter((obj) => shapeIds.includes(obj.name))
                .map((obj) => obj.name),
        ids,
    );
}

function imageLoaded(page) {
    return page.evaluate(() => {
        const image = document.querySelector('.image-viewer img');
        return Boolean(image?.complete && image.naturalWidth > 0);
    });
}

const traffic = { A: createTrafficSink() };
let browser;
let stand;

try {
    stand = await createStandData();
    const [shapeA, shapeB] = stand.shapes;
    const pngBytes = makePng(IMAGE_PNG.width, IMAGE_PNG.height);
    const uploaded = await uploadImage(stand.diagramId, pngBytes, IMAGE_PNG.name, IMAGE_PNG.mimeType);
    const imageShape = await createImageShape(stand.diagramId, uploaded);
    const shapeIds = [shapeA.id, shapeB.id, imageShape.id];
    console.log(`[e2e-ui] Диаграмма стенда: ${stand.diagramId}, фигуры: ${shapeIds.join(', ')}`);

    browser = await launchBrowser();
    const pageA = await openDiagramPage(browser, {
        appBase: APP_BASE,
        diagramId: stand.diagramId,
        traffic,
        cookieName: COOKIE_NAME,
        cookie: COOKIE_A,
        tag: 'A',
        expectedShapes: 3,
    });
    await pageA.clock.install();
    const vptA = await viewportTransform(pageA);

    // --- Шаг 1: справка ---
    console.log('[e2e-ui] Шаг 1: HelpModal из статусбара');
    const apiBeforeHelp = traffic.A.api.length;
    await pageA.locator('.statusbar button[title="Управление"]').click();
    const help = pageA.locator('.help-overlay');
    await help.waitFor({ message: 'открылась справка по управлению' });
    const helpText = await help.innerText();
    assert.match(helpText, /Колесико мыши/u, 'справка показывает масштабирование');
    assert.match(helpText, /Инструмент «Рука»/u, 'справка показывает панорамирование');
    assert.match(helpText, /Пробел/u, 'справка показывает временную панораму');
    await help.locator('.help-modal button', { hasText: 'Закрыть' }).click();
    await help.waitFor({ state: 'detached', message: 'справка закрылась' });
    assert.equal(traffic.A.api.length, apiBeforeHelp, 'справка не отправляет запросов к API');
    await screenshot(pageA, 'group-actions-A-step1');
    console.log('[e2e-ui] Шаг 1 OK: справка открывается и закрывается');

    // --- Шаг 2: выбор фигуры, панель и DebugPanel ---
    console.log('[e2e-ui] Шаг 2: выбор фигуры A');
    await pageA.mouse.click(...sceneToScreen(vptA, { x: shapeA.l, y: shapeA.t }));
    await pageA
        .locator('.group-panel button[title="Клонировать"]')
        .waitFor({ message: 'GroupPanel показывает действия редактора' });
    await waitFor(
        async () => {
            const debug = await debugPosition(pageA);
            return debug?.left === Math.round(shapeA.l) && debug?.top === Math.round(shapeA.t);
        },
        { message: 'DebugPanel показывает выбранную фигуру с её координатами' },
    );
    for (const title of ['Редактировать текст', 'По левому краю', 'На передний план']) {
        assert.equal(
            await pageA.locator(`.group-panel button[title="${title}"]`).count(),
            1,
            `у box-фигуры есть кнопка «${title}»`,
        );
    }
    assert.equal(
        await pageA.locator('.group-panel button[title="На весь экран"]').count(),
        0,
        'у box-фигуры нет просмотра изображения',
    );
    console.log('[e2e-ui] Шаг 2 OK: панель и DebugPanel показывают выбранную фигуру');

    // --- Шаг 3: выравнивание текста и слои ---
    console.log('[e2e-ui] Шаг 3: выравнивание текста и смена слоя');
    const apiBeforeAlign = traffic.A.api.length;
    await pageA.locator('.group-panel button[title="По левому краю"]').click();
    await waitFor(async () => (await shapeTextAlign(pageA, shapeA.id)) === 'left', {
        message: 'текст фигуры выровнен по левому краю на канвасе',
    });
    await waitSaved(pageA, 'выравнивание текста: индикатор дошёл до «Сохранено»');
    assert.deepEqual(
        traffic.A.api.slice(apiBeforeAlign),
        [`POST ${API_BASE}/diagrams/${stand.diagramId}/shapes/batch`],
        'выравнивание уходит одним POST /shapes/batch',
    );
    let info = await fetchDiagramInfo(stand.diagramId);
    assert.equal(info.shapes.find((s) => s.id === shapeA.id)?.ta, 'left', 'REST сохранил textAlign фигуры');

    const orderBefore = info.shapes.find((s) => s.id === shapeA.id)?.o;
    await pageA.locator('.group-panel button[title="На передний план"]').click();
    await waitFor(async () => (await canvasShapeOrder(pageA, shapeIds)).at(-1) === shapeA.id, {
        message: 'фигура A поднята наверх среди фигур канваса',
    });
    await waitSaved(pageA, 'смена слоя: индикатор дошёл до «Сохранено»');
    info = await fetchDiagramInfo(stand.diagramId);
    const orderAfter = info.shapes.find((s) => s.id === shapeA.id)?.o;
    assert.notEqual(orderAfter, orderBefore, 'REST сохранил новый order фигуры');
    await screenshot(pageA, 'group-actions-A-step3');
    console.log('[e2e-ui] Шаг 3 OK: выравнивание и слой изменяют канвас и сохраняются');

    // --- Шаг 4: клонирование и удаление из панели ---
    console.log('[e2e-ui] Шаг 4: клонирование и удаление фигуры из панели');
    const knownIds = new Set(shapeIds);
    await pageA.locator('.group-panel button[title="Клонировать"]').click();
    await pageA.locator('.modal .btn-primary', { hasText: 'Да' }).click();
    await waitShapes(pageA, 4, 'после клонирования на канвасе четыре фигуры');
    await waitSaved(pageA, 'клонирование: индикатор дошёл до «Сохранено»');
    info = await fetchDiagramInfo(stand.diagramId);
    assert.equal(info.shapes.length, 4, 'REST: после клонирования четыре фигуры');
    const clone = info.shapes.find((s) => !knownIds.has(s.id));
    assert.ok(clone, 'на сервере появилась новая фигура-клон');
    assert.equal(clone.l - shapeA.l, PANEL_GRID_STEP, 'клон смещён на шаг сетки по left');
    assert.equal(clone.t - shapeA.t, PANEL_GRID_STEP, 'клон смещён на шаг сетки по top');

    const apiBeforeDelete = traffic.A.api.length;
    await pageA.locator('.group-panel button[title="Удалить"]').click();
    await pageA.locator('.modal .btn-primary', { hasText: 'Да' }).click();
    await waitShapes(pageA, 3, 'после удаления клона на канвасе три фигуры');
    await waitSaved(pageA, 'удаление клона: индикатор дошёл до «Сохранено»');
    assert.deepEqual(
        traffic.A.api.slice(apiBeforeDelete),
        [`DELETE ${API_BASE}/diagrams/${stand.diagramId}/shapes/${clone.id}`],
        'удаление клона из панели — один DELETE /shapes/{id}',
    );
    info = await fetchDiagramInfo(stand.diagramId);
    assert.deepEqual(
        info.shapes.map((s) => s.id).sort(),
        shapeIds.toSorted(),
        'REST: после удаления клона остались исходные три фигуры',
    );
    console.log('[e2e-ui] Шаг 4 OK: клон создан и удалён через GroupPanel');

    // --- Шаг 5: изображение — просмотр и скачивание ---
    console.log('[e2e-ui] Шаг 5: изображение — на весь экран и скачивание оригинала');
    await pageA.mouse.click(...shapeCenter(vptA, imageShape));
    await pageA
        .locator('.group-panel button[title="На весь экран"]')
        .waitFor({ message: 'у Image-шейпа появились действия изображения' });
    assert.equal(
        await pageA.locator('.group-panel button[title="Редактировать текст"]').count(),
        0,
        'у изображения нет редактирования текста',
    );
    assert.equal(
        await pageA.locator('.group-panel button[title="Клонировать"]').count(),
        0,
        'у изображения нет клонирования',
    );

    await pageA.locator('.group-panel button[title="На весь экран"]').click();
    const viewer = pageA.locator('.image-viewer');
    await viewer.waitFor({ message: 'открылся просмотр изображения на весь экран' });
    const expectedFullUrl = `${API_BASE}/diagrams/${stand.diagramId}/images/${uploaded.id}/full`;
    assert.equal(await viewer.locator('img').getAttribute('src'), expectedFullUrl, 'просмотр грузит full-вариант');
    await waitFor(() => imageLoaded(pageA), { message: 'картинка просмотра загрузилась' });
    await screenshot(pageA, 'group-actions-A-step5-viewer');
    await pageA.keyboard.press('Escape');
    await viewer.waitFor({ state: 'detached', message: 'Escape закрывает просмотр изображения' });

    const downloadUrl = `${API_BASE}/diagrams/${stand.diagramId}/images/${uploaded.id}/download`;
    const downloadPromise = pageA.waitForEvent('download');
    let download;
    // Скачивание — навигация на attachment: браузер помечает её ERR_ABORTED,
    // когда отдаёт файл. Ошибка ожидаемая, allowErrors проверяет, что она была.
    await allowErrors(traffic.A, { url: downloadUrl }, async () => {
        await pageA.locator('.group-panel a[title="Скачать оригинал"]').click();
        download = await downloadPromise;
        await waitFor(() => traffic.A.requestFailures.some((line) => line.includes(downloadUrl)), {
            message: 'скачивание оригинала помечено браузером как прерванная навигация',
        });
    });
    assert.match(download.suggestedFilename(), /\.png$/u, 'скачивается PNG-файл');
    const downloadPath = await download.path();
    assert.ok(downloadPath, 'браузер сохранил скачанный файл');
    assert.deepEqual(readFileSync(downloadPath), pngBytes, 'скачанный файл совпадает с исходным PNG');
    await screenshot(pageA, 'group-actions-A-step5');
    console.log('[e2e-ui] Шаг 5 OK: просмотр и скачивание оригинала работают');

    assertTrafficClean({ A: traffic.A });
    console.log('[e2e-ui] PASS: панель фигуры, справка, просмотр и скачивание изображения работают');
} catch (error) {
    console.error(`[e2e-ui] FAIL: ${error.message}`);
    console.error('[e2e-ui] Скриншоты шагов и трафик: front/e2e/artifacts/');
    console.error(`[e2e-ui] Трафик A: ${JSON.stringify(traffic.A)}`);
    process.exitCode = 1;
} finally {
    await browser?.close();
    await cleanupStandData(stand);
}
