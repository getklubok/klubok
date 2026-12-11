// PNG-фикстура UI-стенда: маленький файл собирается в памяти (без внешних
// файлов и зависимостей) — настоящий PNG, который бэк декодирует как картинку.
// См. front/e2e/README.md.
import { deflateSync } from 'node:zlib';

const CRC_TABLE = Array.from({ length: 256 }, (_, n) => {
    let c = n;
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    return c >>> 0;
});

function crc32(buf) {
    let crc = 0xffffffff;
    for (const byte of buf) crc = CRC_TABLE[(crc ^ byte) & 0xff] ^ (crc >>> 8);
    return (crc ^ 0xffffffff) >>> 0;
}

function chunk(type, data) {
    const length = Buffer.alloc(4);
    length.writeUInt32BE(data.length);

    const body = Buffer.concat([Buffer.from(type, 'ascii'), data]);
    const crc = Buffer.alloc(4);
    crc.writeUInt32BE(crc32(body));

    return Buffer.concat([length, body, crc]);
}

// makePng собирает непрозрачный RGB-PNG заданного размера: верхняя половина
// красная, нижняя — синяя, чтобы превью было что кодировать.
export function makePng(width, height) {
    const signature = Buffer.from('89504e470d0a1a0a', 'hex');

    const header = Buffer.alloc(13);
    header.writeUInt32BE(width, 0);
    header.writeUInt32BE(height, 4);
    header[8] = 8; // глубина
    header[9] = 2; // цвет: truecolor RGB
    header[10] = 0;
    header[11] = 0;
    header[12] = 0;

    const raw = Buffer.alloc((1 + width * 3) * height);
    for (let y = 0; y < height; y++) {
        const [r, g, b] = y < height / 2 ? [220, 40, 40] : [40, 40, 220];
        for (let x = 0; x < width; x++) raw.set([r, g, b], y * (1 + width * 3) + 1 + x * 3);
    }

    return Buffer.concat([
        signature,
        chunk('IHDR', header),
        chunk('IDAT', deflateSync(raw)),
        chunk('IEND', Buffer.alloc(0)),
    ]);
}

// countLoadedPreviews считает Image-шейпы канваса с загрузившимся превью:
// fabric.Image внутри группы шейпа (FabricManager.loadImagePreview), чей
// <img> уже декодирован. Это локальное состояние клиента: «превью грузится»
// проверяется по канвасу, а не по полученному WS-кадру.
export function countLoadedPreviews(page) {
    return page.evaluate(() => {
        const canvas = window.__klubokE2ECanvas;
        if (!canvas) throw new Error('E2E-хук __klubokE2ECanvas не инициализирован');

        const parts = canvas.getObjects().flatMap((obj) => (obj.getObjects ? obj.getObjects() : [obj]));

        return parts.filter((obj) => {
            const img = obj.type === 'image' ? obj.getElement?.() : null;
            return img?.complete && img.naturalWidth > 0;
        }).length;
    });
}

// dropFile отправляет на канвас настоящее событие drop с файлом в DataTransfer
// (как drag&drop из файлового менеджера). Точка — смещение от центра канваса;
// клиентские координаты события пересчитываются в координату canvas, как у
// настоящего drop в точку курсора. Возвращает экранную точку drop.
export async function dropFile(page, { buffer, name, mimeType }, offset) {
    const [dropPage, dropAt] = await page.evaluate((off) => {
        const rect = document.querySelector('#canvas-container .lower-canvas').getBoundingClientRect();
        const point = [rect.left + rect.width / 2 + off.x, rect.top + rect.height / 2 + off.y];
        return [point, [point[0] - rect.left, point[1] - rect.top]];
    }, offset);

    await page.evaluate(
        ({ base64, name: fileName, mimeType: type, x, y }) => {
            const bytes = Uint8Array.from(atob(base64), (char) => char.charCodeAt(0));
            const dataTransfer = new DataTransfer();
            dataTransfer.items.add(new File([bytes], fileName, { type }));

            const target = document.querySelector('#canvas-container .lower-canvas');
            if (!target) throw new Error('Не найден canvas для drop');
            // Клиентские координаты пересчитываются в координату canvas, как у настоящего события.
            const rect = target.getBoundingClientRect();
            target.dispatchEvent(
                new DragEvent('drop', {
                    bubbles: true,
                    cancelable: true,
                    dataTransfer,
                    clientX: rect.left + x,
                    clientY: rect.top + y,
                }),
            );
        },
        { base64: Buffer.from(buffer).toString('base64'), name, mimeType, x: dropAt[0], y: dropAt[1] },
    );

    return dropPage;
}
