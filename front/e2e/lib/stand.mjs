// Тестовые данные UI-стенда: четыре пользователя с сессиями (создаются напрямую
// в БД dev-стенда — REST-регистрация требует письма), диаграмма с коллабораторами
// и шейпами (через REST). A — владелец, B — редактор (нужны большинству
// сценариев), C — просмотр и D — без доступа (для viewer-readonly, share-access
// и embed; право C выдаёт сам сценарий через collaborators).
// Пользователи идемпотентны (фиксированные id), диаграмма на каждый вызов своя
// (уникальный суффикс в названии), cleanupStandData удаляет ровно созданное.
// См. docs/5-development/4-ui-stand.md.
import { execFileSync } from 'node:child_process';

import { ulid } from 'ulid';

const API_BASE = process.env.E2E_UI_API_BASE ?? 'http://localhost:5172/api';
const APP_BASE = process.env.E2E_UI_APP_BASE ?? 'http://localhost:5173';
const WS_BASE = process.env.E2E_UI_WS_BASE ?? 'ws://localhost:5171/ws';
const DB_CONTAINER = process.env.E2E_UI_DB_CONTAINER ?? 'klubok-postgres';
const DB_USER = process.env.E2E_UI_DB_USER ?? 'postgres';
const DB_NAME = process.env.E2E_UI_DB_NAME ?? 'postgres';
const COOKIE_NAME = process.env.E2E_UI_COOKIE_NAME ?? 'KLUBOK_SID';

// Фиксированные id (пользователи, сессии) — ULID: Crockford base32, алфавит
// без I, L, O, U. Бэк вставляет их мимо домена, но любой ulid.Parse или
// domain.IsID на пути сценария упадёт с невалидным id — проверяем при загрузке
// модуля, а не посреди прогона.
const ULID_RE = /^[0-7][0-9ABCDEFGHJKMNPQRSTVWXYZ]{25}$/u;

function assertValidUlid(id) {
    if (!ULID_RE.test(id)) {
        throw new Error(`Невалидный ULID в стенде: ${id}`);
    }

    return id;
}

// ('V5ER' = 'USER' без недопустимой в ULID буквы 'U')
const padId = (prefix, length) => prefix.padEnd(length, '0');
// Cookie — не ULID: бэк хранит cid строкой CHAR(30), ограничений алфавита нет.
const USERS = {
    A: {
        id: assertValidUlid('01E2EV5ERA0000000000000AAA'),
        name: 'e2e-user-a',
        sessionId: assertValidUlid(padId('01E2ESESSA', 26)),
        cookie: padId('01E2ECIDA', 30),
    },
    B: {
        id: assertValidUlid('01E2EV5ERB0000000000000BBB'),
        name: 'e2e-user-b',
        sessionId: assertValidUlid(padId('01E2ESESSB', 26)),
        cookie: padId('01E2ECIDB', 30),
    },
    C: {
        id: assertValidUlid('01E2EV5ERC0000000000000CCC'),
        name: 'e2e-user-c',
        sessionId: assertValidUlid(padId('01E2ESESSC', 26)),
        cookie: padId('01E2ECIDC', 30),
    },
    D: {
        id: assertValidUlid('01E2EV5ERD0000000000000DDD'),
        name: 'e2e-user-d',
        sessionId: assertValidUlid(padId('01E2ESESSD', 26)),
        cookie: padId('01E2ECIDD', 30),
    },
};
const USER_LIST = Object.values(USERS);
const STAND_USER_IDS_SQL = USER_LIST.map((user) => `'${user.id}'`).join(', ');
export const COOKIE_A = USERS.A.cookie;
export const COOKIE_B = USERS.B.cookie;
export const COOKIE_C = USERS.C.cookie;
export const COOKIE_D = USERS.D.cookie;

// Шейпы диаграммы стенда: позиции подобраны так, что при viewport 1400x900
// и центрированном виде они видны в предсказуемых экранных координатах.
const SHAPE_A = {
    tp: 'B',
    l: 400,
    t: 300,
    w: 200,
    h: 100,
    sx: 1,
    sy: 1,
    fc: '#FF0000',
    sc: '#000000',
    txt: 'TARGET',
    o: 'a0',
};
const SHAPE_B = {
    tp: 'B',
    l: 700,
    t: 300,
    w: 200,
    h: 100,
    sx: 1,
    sy: 1,
    fc: '#00FF00',
    sc: '#000000',
    txt: 'TARGET2',
    o: 'a1',
};

function psql(sql) {
    execFileSync(
        'docker',
        ['exec', DB_CONTAINER, 'psql', '-U', DB_USER, '-d', DB_NAME, '-v', 'ON_ERROR_STOP=1', '-c', sql],
        { stdio: ['ignore', 'pipe', 'pipe'] },
    );
}

// queryStandSql выполняет SQL и возвращает вывод без заголовков (psql -t -A):
// сценариям нужны коды активации/входа и уборка зарегистрированных через UI
// пользователей (их нет в фиксированном наборе фикстур).
export function queryStandSql(sql) {
    return execFileSync(
        'docker',
        ['exec', DB_CONTAINER, 'psql', '-U', DB_USER, '-d', DB_NAME, '-v', 'ON_ERROR_STOP=1', '-t', '-A', '-c', sql],
        { encoding: 'utf8' },
    ).trim();
}

async function api(method, path, { cookie = COOKIE_A, body } = {}) {
    const { status, json } = await apiRequest(method, path, { cookie, body });
    if (status >= 400) {
        throw new Error(`${method} ${path}: HTTP ${status} ${JSON.stringify(json)?.slice(0, 300)}`);
    }

    return json;
}

function insertUsersAndSessions() {
    psql(`
		INSERT INTO users (id, email, username, activate_code) VALUES
${USER_LIST.map((user) => `\t\t\t('${user.id}', 'e2e-${user.name.slice(-1)}@stand.local', '${user.name}', NULL)`).join(',\n')}
		ON CONFLICT (id) DO NOTHING;
		INSERT INTO sessions (id, cid, uid) VALUES
${USER_LIST.map((user) => `\t\t\t('${user.sessionId}', '${user.cookie}', '${user.id}')`).join(',\n')}
		ON CONFLICT (id) DO NOTHING;
`);
}

function deleteUsers() {
    psql(`DELETE FROM users WHERE id IN (${STAND_USER_IDS_SQL});`);
}

// Название диаграммы стенда: префикс + уникальный суффикс вызова, чтобы
// диаграммы разных вызовов/прогонов различались в БД. Пользователи при этом
// фиксированные и общие, поэтому параллельные прогоны на одном стенде
// всё равно не поддерживаются (см. docs/5-development/4-ui-stand.md).
const TITLE_PREFIX = 'e2e-ui-stand';

function deleteStandDiagrams(title) {
    // По названию — накрывает и недособранные (ошибка в середине createStandData,
    // когда сценарий ещё не знает id для REST-удаления); по владению — всё
    // остальное stand-пользователей, включая диаграммы прошлых незавершённых
    // прогонов и созданные сценарием (embed). Порядок важен: диаграммы удаляются
    // раньше пользователей, иначе diagram_embeds.user_id без CASCADE заблокирует
    // удаление создателя embed. Каскад снимает collaborators/shapes/embeds;
    // blob-файлов у стенда нет.
    psql(`
		DELETE FROM diagrams WHERE title = '${title}';
		DELETE FROM diagrams WHERE id IN (
			SELECT diagram_id FROM diagram_collaborators
			WHERE permission = 'OWNER' AND user_id IN (${STAND_USER_IDS_SQL})
		);
	`);
}

// preflightStand проверяет стенд до запуска браузера: живой API с готовой БД,
// доступный WS-сервер и рабочий docker exec psql (фикстуры пишутся напрямую
// в БД). Иначе первый же запрос падает голым "fetch failed".
async function preflightStand() {
    const hint = 'Проверь dev-стенд: make dev-status, логи — make dev-logs (запуск — make dev) из корня проекта.';

    let ready;
    try {
        ready = await fetch(`${API_BASE}/health/ready`, { signal: AbortSignal.timeout(5000) });
    } catch (error) {
        throw new Error(`API стенда недоступен (${API_BASE}/health/ready): ${error.message}. ${hint}`, {
            cause: error,
        });
    }

    if (ready.status !== 204) {
        throw new Error(
            `API стенда не готов (GET /health/ready → HTTP ${ready.status}): вероятно, не запущена БД. ${hint}`,
        );
    }

    // WS — отдельный порт: любой HTTP-ответ доказывает, что сервер слушает,
    // без авторизации он отвечает ошибкой апгрейда.
    try {
        await fetch(WS_BASE.replace(/^ws/u, 'http'), { signal: AbortSignal.timeout(5000) });
    } catch (error) {
        throw new Error(`WS-сервер стенда недоступен (${WS_BASE}): ${error.message}. ${hint}`, { cause: error });
    }

    try {
        psql('SELECT 1;');
    } catch (error) {
        throw new Error(`Не удалось подключиться к БД через docker exec ${DB_CONTAINER}: ${error.message}. ${hint}`, {
            cause: error,
        });
    }
}

// Состав диаграммы по умолчанию: B — EDIT, два шейпа без связей.
const DEFAULT_COLLABORATORS = [{ user: 'B', permission: 'EDIT' }];
const DEFAULT_SHAPES = [SHAPE_A, SHAPE_B];

// createStandData готовит данные и возвращает контекст сценария: diagramId,
// title, cookies ({ A, B, C, D } — сессии есть у всех, независимо от состава),
// userIds ({ A, B, C, D }), shapes. options.collaborators — [{ user: 'B' | 'C' | 'D', permission: 'VIEW' | 'EDIT' }]
// ([] — режим без коллаборатора), options.shapes — шейпы диаграммы ([] — пустая),
// options.connections — связи [{ from, to }] по индексам шейпов.
export async function createStandData({
    collaborators = DEFAULT_COLLABORATORS,
    shapes: shapeSpecs = DEFAULT_SHAPES,
    connections = [],
} = {}) {
    for (const { user } of collaborators) {
        if (user === 'A' || !(user in USERS)) {
            throw new Error(`Неизвестный коллаборатор стенда: ${String(user)}`);
        }
    }

    console.log('[e2e-ui] Готовлю данные стенда (пользователи, диаграмма)');
    await preflightStand();
    insertUsersAndSessions();

    const title = `${TITLE_PREFIX}-${ulid().toLowerCase()}`;
    const created = await api('POST', '/diagrams', { cookie: COOKIE_A, body: { title } });
    const diagramId = created.diagram.id;

    const shapes = shapeSpecs.map((shape) => ({ ...shape, id: ulid() }));
    try {
        for (const { user, permission } of collaborators) {
            await api('POST', `/diagrams/${diagramId}/collaborators`, {
                cookie: COOKIE_A,
                body: { userNameOrEmail: USERS[user].name, permission },
            });
        }

        for (const shape of shapes) {
            await api('POST', `/diagrams/${diagramId}/shapes`, { cookie: COOKIE_A, body: { shape } });
        }

        for (const { from, to } of connections) {
            if (!shapes[from] || !shapes[to]) {
                throw new Error(`Связь стенда ссылается на несуществующий шейп: ${from} → ${to}`);
            }

            await api('POST', `/diagrams/${diagramId}/connections`, {
                cookie: COOKIE_A,
                body: { connection: { fid: shapes[from].id, tid: shapes[to].id } },
            });
        }
    } catch (error) {
        // Не оставляем недособранную диаграмму: сценарий не узнает её id
        deleteStandDiagrams(title);
        throw error;
    }

    return {
        diagramId,
        title,
        cookies: Object.fromEntries(Object.entries(USERS).map(([key, user]) => [key, user.cookie])),
        userIds: Object.fromEntries(Object.entries(USERS).map(([key, user]) => [key, user.id])),
        shapes,
    };
}

// cleanupStandData убирает за сценарием: своя диаграмма — через REST (каскадом
// с collaborators/shapes), остальные диаграммы stand-пользователей (в том числе
// прошлых незавершённых прогонов) — из БД, затем пользователи с сессиями.
export async function cleanupStandData(stand) {
    if (stand?.diagramId) {
        try {
            await api('DELETE', `/diagrams/${stand.diagramId}`, { cookie: COOKIE_A });
        } catch (error) {
            console.warn(`[e2e-ui] Не удалось удалить диаграмму: ${error.message}`);
        }
    }

    try {
        deleteStandDiagrams(stand?.title ?? `${TITLE_PREFIX}-`);
        deleteUsers();
    } catch (error) {
        console.warn(`[e2e-ui] Не удалось удалить тестовые данные из БД: ${error.message}`);
    }
}

// apiRequest — запрос к API стенда от имени cookie без падения на ошибке:
// возвращает { status, json } (json — null для пустого ответа). Нужен сценариям,
// где ошибка — ожидаемый результат (пользователь без доступа), и для сверок,
// для которых нет хелпера.
export async function apiRequest(method, path, { cookie = COOKIE_A, body } = {}) {
    const hasBody = Boolean(body);
    const response = await fetch(`${API_BASE}${path}`, {
        method,
        headers: {
            ...(hasBody ? { 'Content-Type': 'application/json' } : {}),
            Cookie: `${COOKIE_NAME}=${cookie}`,
        },
        body: hasBody ? JSON.stringify(body) : null,
    });

    const text = await response.text();

    return { status: response.status, json: text ? JSON.parse(text) : null };
}

// fetchDiagramInfo возвращает diagramInfo: удобно сверять финальное состояние.
// По умолчанию спрашивает A (владелец диаграммы стенда); cookie нужен, когда
// диаграмма создана другим пользователем.
export async function fetchDiagramInfo(diagramId, { cookie = COOKIE_A } = {}) {
    const { status, json } = await apiRequest('GET', `/diagrams/${diagramId}`, { cookie });

    if (status !== 200) {
        throw new Error(`GET /diagrams/${diagramId}: HTTP ${status}`);
    }

    return json.diagramInfo;
}

export { API_BASE, APP_BASE, COOKIE_NAME };
