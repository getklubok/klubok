// Браузерная часть UI-стенда: запуск chromium, открытие диаграммы в двух
// изолированных сессиях и сбор трафика (WS-кадры, не-GET запросы, ошибки).
// См. front/e2e/README.md.
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';

import { chromium } from 'playwright';

const execFileAsync = promisify(execFile);

// Ключ localStorage, которым TutorialService помечает пройденный туториал
// (front/src/lib/services/TutorialService.ts, STORAGE_KEY): сценариям нужен
// канвас без перекрывающего модала.
const TUTORIAL_STORAGE_KEY = 'klubok-tutorial-completed';

// Ожидание загрузки приложения: открытие WS, restoreState канваса.
const APP_LOAD_WAIT_MS = 4000;
// Ожидание после принятия cookie-баннера: он перезагружает страницу.
const CONSENT_SETTLE_WAIT_MS = 1500;

// Размер окна: координаты драгов в сценариях подобраны под него.
export const VIEWPORT = { width: 1400, height: 900 };

// findNixChromium ищет chromium через nix-shell — запасной вариант для
// окружений (например, NixOS/WSL2), где у playwright-браузеров нет системных
// библиотек. Вызывается только когда обычный запуск не удался, поэтому
// без кэша: nix-shell выполняется раз за прогон сценария.
async function findNixChromium() {
    try {
        await execFileAsync('nix-shell', ['--version']);
        const { stdout } = await execFileAsync('nix-shell', ['-p', 'chromium', '--run', 'which chromium'], {
            timeout: 120_000,
        });

        return stdout.trim() || null;
    } catch {
        // nix нет или chromium не собрался — считаем вариант недоступным
        return null;
    }
}

// launchBrowser запускает chromium: сначала явный путь из E2E_UI_CHROMIUM,
// затем собственные браузеры playwright, затем nix-chromium как запасной вариант.
export async function launchBrowser() {
    const override = process.env.E2E_UI_CHROMIUM;
    if (override) {
        return chromium.launch({ executablePath: override, args: ['--no-sandbox'] });
    }

    try {
        return await chromium.launch();
    } catch (error) {
        const nixPath = await findNixChromium();
        if (nixPath) {
            return chromium.launch({ executablePath: nixPath, args: ['--no-sandbox'] });
        }

        throw new Error(
            [
                'Не удалось запустить chromium для UI-стенда.',
                '- установи браузеры playwright: cd front && bunx playwright install chromium;',
                '- или укажи путь к chromium в переменной E2E_UI_CHROMIUM;',
                '- в NixOS-окружениях можно положиться на автоматический nix fallback.',
            ].join('\n'),
            { cause: error },
        );
    }
}

// createTrafficSink собирает трафик одной вкладки: WS-кадры ("SENT"/"RECV" + JSON),
// не-GET запросы к API и ошибки страницы.
export function createTrafficSink() {
    return { ws: [], api: [], errors: [] };
}

function wireTraffic(page, tag, traffic) {
    page.on('websocket', (ws) => {
        // Ловим только диаграммный WS: у страницы бывает служебный ws (vite HMR)
        if (!ws.url().includes('/ws')) return;

        ws.on('framesent', (frame) => traffic[tag].ws.push(`SENT ${String(frame.payload)}`));
        ws.on('framereceived', (frame) => traffic[tag].ws.push(`RECV ${String(frame.payload)}`));
    });

    page.on('request', (req) => {
        if (!req.url().includes('/api/') || req.method() === 'GET') return;
        traffic[tag].api.push(`${req.method()} ${req.url()}`);
    });

    page.on('pageerror', (err) => traffic[tag].errors.push(String(err?.message ?? err)));
}

// openDiagramPage открывает диаграмму в отдельном контексте браузера под своей
// сессией (cookie), глушит туториал, принимает cookie-баннер и подключает
// сбор трафика. Возвращает страницу.
export async function openDiagramPage(browser, { appBase, diagramId, cookie, tag, traffic, cookieName }) {
    const context = await browser.newContext({ viewport: VIEWPORT });

    const host = new URL(appBase).hostname;
    await context.addCookies([{ name: cookieName, value: cookie, domain: host, path: '/' }]);

    const page = await context.newPage();
    await page.addInitScript((key) => window.localStorage.setItem(key, '1'), TUTORIAL_STORAGE_KEY);

    wireTraffic(page, tag, traffic);

    await page.goto(`${appBase}/#/diagrams/${diagramId}`, { waitUntil: 'domcontentloaded' });
    await page.waitForTimeout(APP_LOAD_WAIT_MS);

    const consent = page.getByRole('button', { name: 'Согласиться' });
    if ((await consent.count()) > 0) {
        await consent.click();
        await page.waitForTimeout(CONSENT_SETTLE_WAIT_MS);
    }

    return page;
}
