// Ожидания UI-стенда: опрос условия вместо фиксированных пауз и разбор
// WS-кадров из трафика. См. front/e2e/README.md.
import assert from 'node:assert/strict';

export const DEFAULT_TIMEOUT_MS = 10_000;
const POLL_INTERVAL_MS = 100;

// waitFor опрашивает fn, пока она не вернёт истину (или не истечёт timeout).
// Исключение внутри fn запоминается: на таймауте оно попадает в сообщение.
export async function waitFor(fn, { timeout = DEFAULT_TIMEOUT_MS, message = 'условие' } = {}) {
    const deadline = Date.now() + timeout;
    let lastError;

    while (Date.now() < deadline) {
        try {
            const result = await fn();
            if (result) return result;
        } catch (error) {
            lastError = error;
        }

        await settle(POLL_INTERVAL_MS);
    }

    const detail = lastError ? `; последняя ошибка: ${lastError.message}` : '';
    throw new Error(`Таймаут ${timeout} мс: ${message}${detail}`);
}

// settle — намеренная пауза: нужна только для негативной проверки, когда
// отсутствие события иначе не отличить от «ещё не случилось».
export function settle(ms) {
    return new Promise((resolve) => setTimeout(resolve, ms));
}

export function parseWsFrame(line) {
    const sep = line.indexOf(' ');
    if (sep === -1) return null;

    try {
        return { direction: line.slice(0, sep), payload: JSON.parse(line.slice(sep + 1)) };
    } catch {
        return null;
    }
}

// wsEvents возвращает распарсенные WS-кадры вкладки: только приём или все.
export function wsEvents(traffic, { direction, type } = {}) {
    return traffic.ws
        .map(parseWsFrame)
        .filter(
            (frame) => frame && (!direction || frame.direction === direction) && (!type || frame.payload.type === type),
        );
}

// waitForWs ждёт кадр, удовлетворяющий predicate(frames), где frames — весь
// накопленный трафик вкладки: события, пришедшие до начала ожидания, тоже видны.
// since отсекает уже полученные кадры, когда нужен именно новый (например,
// повторное нажатие Ctrl+Z после предыдущего события).
export function waitForWs(traffic, predicate, { timeout = DEFAULT_TIMEOUT_MS, message = 'WS-кадр', since = 0 } = {}) {
    return waitFor(
        () => {
            const frames = wsEvents({ ws: traffic.ws.slice(since) });
            return predicate(frames) ? frames : null;
        },
        { timeout, message },
    );
}

// waitForWsType ждёт принятый кадр нужного типа и возвращает все кадры с since.
// Ожидание «любой новый кадр» с фильтром по типу после него ненадёжно: первым
// часто приходит чужой кадр (cursor:move от мыши редактора), и фильтр находит 0.
export function waitForWsType(traffic, type, { since = 0, timeout, message = `WS-кадр ${type}` } = {}) {
    return waitForWs(
        traffic,
        (frames) => frames.some((frame) => frame.direction === 'RECV' && frame.payload.type === type),
        { timeout, message, since },
    );
}

// shapeUpserts — кадры shape:upserted нужного шейпа.
export function shapeUpserts(frames, shapeId) {
    return frames.filter(
        (frame) =>
            frame.direction === 'RECV' && frame.payload.type === 'shape:upserted' && frame.payload.data?.id === shapeId,
    );
}

// singleShapeUpsert требует ровно один кадр нужного шейпа и проверяет wire-поля:
// дубли рассылки, неверный `tp` или нечисловые координаты должны валить сценарий.
export function singleShapeUpsert(frames, shapeId, expectedType, message) {
    const upserts = shapeUpserts(frames, shapeId);
    assert.equal(upserts.length, 1, `${message}: ожидался один shape:upserted, получено ${upserts.length}`);

    const shape = upserts[0].payload.data;
    assert.equal(shape.tp, expectedType, `${message}: tp должен быть "${expectedType}"`);
    assert.ok(Number.isFinite(shape.l) && Number.isFinite(shape.t), `${message}: координаты l/t должны быть числами`);

    return shape;
}

// waitWsConnected ждёт кадр ws:connected: общий признак готовности
// диаграммного WS после открытия страницы, перезагрузки или смены диаграммы.
export function waitWsConnected(
    traffic,
    { since = 0, timeout, message = 'приложение подключилось к диаграммному WS' } = {},
) {
    return waitForWs(
        traffic,
        (frames) => frames.some((frame) => frame.direction === 'RECV' && frame.payload.type === 'ws:connected'),
        { since, timeout, message },
    );
}
