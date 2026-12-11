// Сценарий загрузки изображения: настоящий multipart из браузера, прелоадер,
// сохранение шейпа-изображения, синхронизация и восстановление после
// перезагрузки:
// 1) A загружает PNG через input[type=file] тулбара — уходит POST /images;
// 2) пока ответ /images удержан (page.route), виден прелоадер «Загрузка
//    изображения…» и исчезает после ответа;
// 3) автосейв шлёт один POST /shapes/batch с шейпом типа image: длинная
//    сторона IMAGE_INSERT_SIZE, пропорции исходника; B получает ровно один
//    shape:upserted, применяет его с превью и не пишет на сервер;
// 4) A перезагружает страницу — изображение восстановлено из REST с превью;
// 5) drag&drop файла в точку курсора — изображение появляется у курсора.
// Запуск: make e2e-ui ARGS=image-upload (из корня) или cd front && bun e2e/scenarios/image-upload.mjs.
import assert from 'node:assert/strict';

import {
    launchBrowser,
    openDiagramPage,
    createTrafficSink,
    screenshot,
    assertTrafficClean,
    viewportTransform,
} from '../lib/browser.mjs';
import { waitFor, waitForWs } from '../lib/wait.mjs';
import { waitSaved, assertNoWrites, waitShapes, reloadPage, screenToScene } from '../lib/edit.mjs';
import { makePng, countLoadedPreviews, dropFile } from '../lib/image.mjs';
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

// Длинная сторона вставленного изображения (constants.ts, IMAGE_INSERT_SIZE).
const IMAGE_INSERT_SIZE = 320;
const PREVIEW_PREFIX = 'data:image/jpeg;base64,';
// Исходники: горизонтальный для input, квадратный для drop — разные пропорции
// различают шейпы и проверяют расчёт размера.
const UPLOAD_PNG = { width: 64, height: 32, name: 'e2e-landscape.png' };
const DROP_PNG = { width: 40, height: 40, name: 'e2e-drop.png' };
// Точка drop — смещение от центра канваса (центр по умолчанию не проверяет
// координату курсора).
const DROP_SCREEN = { x: -300, y: 200 };
const CENTER_TOLERANCE_PX = 1;

// insertSize — ожидаемые w/h шейпа по пропорциям исходника
// (CanvasManager.uploadImage).
function insertSize({ width, height }) {
    const isLandscape = width >= height;
    const ratio = width / height;

    return isLandscape
        ? { w: IMAGE_INSERT_SIZE, h: Math.round(IMAGE_INSERT_SIZE / ratio) }
        : { w: Math.round(IMAGE_INSERT_SIZE * ratio), h: IMAGE_INSERT_SIZE };
}

// holdImageUpload удерживает ответ POST /images, пока сценарий не вызовет
// release(): прелоадер проверяется без гонки с быстрым ответом.
async function holdImageUpload(page) {
    let release;
    const gate = new Promise((resolve) => {
        release = resolve;
    });

    await page.route(
        (url) => url.pathname.endsWith('/images'),
        async (route) => {
            await gate;
            await route.continue();
        },
    );

    return () => release();
}

// imageUpserts — кадры shape:upserted шейпов-изображений (по img — id файла,
// он известен сценарию до создания шейпа).
function imageUpserts(frames, img) {
    return frames.filter(
        (frame) =>
            frame.direction === 'RECV' && frame.payload.type === 'shape:upserted' && frame.payload.data?.img === img,
    );
}

// singleImageUpsert требует ровно один кадр изображения и проверяет wire-поля.
function singleImageUpsert(frames, img, message) {
    const upserts = imageUpserts(frames, img);
    assert.equal(upserts.length, 1, `${message}: ожидался один shape:upserted, получено ${upserts.length}`);

    const shape = upserts[0].payload.data;
    assert.equal(shape.tp, 'I', `${message}: tp должен быть "I"`);
    assert.ok(shape.pv?.startsWith(PREVIEW_PREFIX), `${message}: превью (pv) — data URL JPEG`);

    return shape;
}

// imageShapeById находит в REST шейп-изображение с данным img.
function imageShapeById(info, img) {
    return info.shapes.find((s) => s.tp === 'I' && s.img === img);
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

    // Автосейв и остальные таймеры страниц двигаем вручную (см. fastForwardSave).
    await pageA.clock.install();
    await pageB.clock.install();

    // --- Шаги 1–2: загрузка через input тулбара и прелоадер ---
    console.log('[e2e-ui] Шаги 1–2: A загружает PNG через тулбар, прелоадер');
    const releaseUpload = await holdImageUpload(pageA);
    const uploadResponse = pageA.waitForResponse(
        (res) => res.request().method() === 'POST' && res.url().endsWith('/images'),
    );

    await pageA
        .locator('.toolbar input[type="file"]')
        .waitFor({ state: 'attached', message: 'input загрузки изображения в тулбаре' });
    await pageA.locator('.toolbar input[type="file"]').setInputFiles({
        name: UPLOAD_PNG.name,
        mimeType: 'image/png',
        buffer: makePng(UPLOAD_PNG.width, UPLOAD_PNG.height),
    });

    await pageA.locator('.upload-overlay').waitFor({ state: 'attached', message: 'прелоадер «Загрузка изображения…»' });
    assert.equal(
        (await pageA.locator('.upload-indicator').textContent())?.trim(),
        'Загрузка изображения…',
        'текст прелоадера',
    );
    await screenshot(pageA, 'image-upload-preloader');

    await releaseUpload();
    const uploaded = await (await uploadResponse).json();
    await pageA
        .locator('.upload-overlay')
        .waitFor({ state: 'detached', message: 'прелоадер скрылся после ответа /images' });
    // Удержание больше не нужно: drop (шаг 5) идёт без перехвата.
    await pageA.unrouteAll({ behavior: 'wait' });

    assert.equal(uploaded.width, UPLOAD_PNG.width, 'ответ /images: width исходника');
    assert.equal(uploaded.height, UPLOAD_PNG.height, 'ответ /images: height исходника');
    assert.ok(uploaded.id, 'ответ /images: id изображения');
    assert.ok(uploaded.pv?.startsWith(PREVIEW_PREFIX), 'ответ /images: pv — data URL превью');
    console.log('[e2e-ui] Шаги 1–2 OK: multipart ушёл, прелоадер появился и скрылся');

    // --- Шаг 3: автосейв шейпа-изображения и доставка B ---
    console.log('[e2e-ui] Шаг 3: шейп-изображение сохранён и доставлен B');
    let bFramesBefore = traffic.B.ws.length;
    await waitSaved(pageA, 'сохранение изображения: индикатор дошёл до «Сохранено»');

    assert.deepEqual(
        traffic.A.api,
        [
            `POST ${API_BASE}/diagrams/${stand.diagramId}/images`,
            `POST ${API_BASE}/diagrams/${stand.diagramId}/shapes/batch`,
        ],
        'загрузка должна уйти POST /images и одним POST /shapes/batch',
    );

    const imageShape = singleImageUpsert(
        await waitForWs(traffic.B, (frames) => imageUpserts(frames, uploaded.id).length > 0, {
            since: bFramesBefore,
            message: 'B получил shape:upserted изображения',
        }),
        uploaded.id,
        'изображение у B',
    );
    const expectedSize = insertSize(UPLOAD_PNG);
    assert.equal(imageShape.w, expectedSize.w, 'w шейпа: длинная сторона IMAGE_INSERT_SIZE');
    assert.equal(imageShape.h, expectedSize.h, 'h шейпа: пропорции исходника');

    await waitShapes(pageA, 1, 'A: на канвасе одна фигура');
    await waitShapes(pageB, 1, 'B применил изображение: на канвасе одна фигура');
    await waitFor(async () => (await countLoadedPreviews(pageB)) === 1, {
        message: 'B: превью изображения загрузилось',
    });

    await assertNoWrites(pageB, traffic.B, 'B', 'не должен отправлять записи после чужого изображения (эхо-сейв)');

    let info = await fetchDiagramInfo(stand.diagramId);
    const saved = imageShapeById(info, uploaded.id);
    assert.ok(saved, 'на сервере шейп-изображение с img загруженного файла');
    assert.equal(saved.w, expectedSize.w, 'на сервере w шейпа-изображения');
    assert.equal(saved.h, expectedSize.h, 'на сервере h шейпа-изображения');
    assert.equal(saved.l, imageShape.l, 'на сервере та же позиция, что в WS-кадре');
    assert.equal(saved.t, imageShape.t, 'на сервере та же позиция, что в WS-кадре');
    await screenshot(pageA, 'image-upload-A-step3');
    await screenshot(pageB, 'image-upload-B-step3');
    console.log('[e2e-ui] Шаг 3 OK: шейп-изображение сохранён, B применил его без эхо-записей');

    // --- Шаг 4: перезагрузка A ---
    console.log('[e2e-ui] Шаг 4: A перезагружает страницу');
    await reloadPage(pageA, traffic.A);
    await waitShapes(pageA, 1, 'A после перезагрузки: на канвасе одна фигура');
    await waitFor(async () => (await countLoadedPreviews(pageA)) === 1, {
        message: 'A после перезагрузки: превью изображения загрузилось',
    });
    await screenshot(pageA, 'image-upload-A-step4');
    console.log('[e2e-ui] Шаг 4 OK: изображение восстановлено из REST с превью');

    // --- Шаг 5: drag&drop файла в точку курсора ---
    console.log('[e2e-ui] Шаг 5: A бросает файл в точку курсора');
    const aApiBefore = traffic.A.api.length;
    bFramesBefore = traffic.B.ws.length;
    const dropCanvasPoint = await dropFile(
        pageA,
        { buffer: makePng(DROP_PNG.width, DROP_PNG.height), name: DROP_PNG.name, mimeType: 'image/png' },
        DROP_SCREEN,
    );
    await waitSaved(pageA, 'drop изображения: индикатор дошёл до «Сохранено»');

    assert.deepEqual(
        traffic.A.api.slice(aApiBefore),
        [
            `POST ${API_BASE}/diagrams/${stand.diagramId}/images`,
            `POST ${API_BASE}/diagrams/${stand.diagramId}/shapes/batch`,
        ],
        'drop должен уйти POST /images и одним POST /shapes/batch',
    );

    const dropFrames = await waitForWs(
        traffic.B,
        (frames) =>
            frames.some(
                (f) =>
                    f.direction === 'RECV' &&
                    f.payload.type === 'shape:upserted' &&
                    f.payload.data?.id !== imageShape.id,
            ),
        { since: bFramesBefore, message: 'B получил shape:upserted изображения из drop' },
    );
    // Ровно один новый upsert — изображение из drop (id его файла сценарию
    // заранее неизвестен, поэтому «все, кроме первого»).
    const newUpserts = dropFrames.filter(
        (frame) =>
            frame.direction === 'RECV' &&
            frame.payload.type === 'shape:upserted' &&
            frame.payload.data?.id !== imageShape.id,
    );
    assert.equal(
        newUpserts.length,
        1,
        `изображение из drop у B: ожидался один shape:upserted, получено ${newUpserts.length}`,
    );
    const dropped = singleImageUpsert(newUpserts, newUpserts[0].payload.data.img, 'изображение из drop у B');
    assert.notEqual(dropped.img, uploaded.img, 'drop создаёт отдельное изображение');

    await waitShapes(pageA, 2, 'A: на канвасе две фигуры');
    await waitShapes(pageB, 2, 'B применил drop: на канвасе две фигуры');
    await waitFor(async () => (await countLoadedPreviews(pageB)) === 2, {
        message: 'B: превью обоих изображений загрузились',
    });
    await assertNoWrites(pageB, traffic.B, 'B', 'не должен отправлять записи после чужого drop (эхо-сейв)');

    info = await fetchDiagramInfo(stand.diagramId);
    assert.equal(info.shapes.length, 2, 'на сервере два изображения');
    const droppedSize = insertSize(DROP_PNG);
    const savedDrop = imageShapeById(info, dropped.img);
    assert.ok(savedDrop, 'на сервере шейп изображения из drop');
    assert.equal(savedDrop.w, droppedSize.w, 'w шейпа из drop');
    assert.equal(savedDrop.h, droppedSize.h, 'h шейпа из drop');

    // Drop ставит центр изображения в точку курсора (Canvas.svelte → getScenePoint).
    const dropPoint = screenToScene(await viewportTransform(pageA), dropCanvasPoint);
    assert.ok(
        Math.abs(savedDrop.l - dropPoint.x) <= CENTER_TOLERANCE_PX &&
            Math.abs(savedDrop.t - dropPoint.y) <= CENTER_TOLERANCE_PX,
        `изображение из drop должно встать в точку курсора (${dropPoint.x}, ${dropPoint.y}), получено ${savedDrop.l}, ${savedDrop.t}`,
    );
    await screenshot(pageA, 'image-upload-A-step5');
    console.log('[e2e-ui] Шаг 5 OK: drop создал изображение в точке курсора');

    assertTrafficClean({ A: traffic.A, B: traffic.B });

    console.log('[e2e-ui] PASS: изображение загружается, сохраняется и синхронизируется без эхо-запросов');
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
