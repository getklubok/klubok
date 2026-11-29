// Тестовые данные UI-стенда: два пользователя с сессиями (создаются напрямую
// в БД dev-стенда — REST-регистрация требует письма), диаграмма с коллаборатором
// и двумя шейпами (через REST). createStandData идемпотентен: фиксированные id
// переживают повторные запуски, cleanupStandData удаляет ровно их.
// См. front/e2e/README.md.
import { execFileSync } from 'node:child_process';

import { ulid } from 'ulid';

const API_BASE = process.env.E2E_UI_API_BASE ?? 'http://localhost:5172/api';
const APP_BASE = process.env.E2E_UI_APP_BASE ?? 'http://localhost:5173';
const DB_CONTAINER = process.env.E2E_UI_DB_CONTAINER ?? 'klubok-postgres';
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

// Владелец диаграммы ('V5ER' = 'USER' без недопустимой в ULID буквы 'U')
const USER_A_ID = assertValidUlid('01E2EV5ERA0000000000000AAA');
const USER_A_NAME = 'e2e-user-a';
// Редактор (вторая сессия)
const USER_B_ID = assertValidUlid('01E2EV5ERB0000000000000BBB');
const USER_B_NAME = 'e2e-user-b';

const padId = (prefix, length) => prefix.padEnd(length, '0');
const SESSION_A_ID = assertValidUlid(padId('01E2ESESSA', 26));
const SESSION_B_ID = assertValidUlid(padId('01E2ESESSB', 26));
// Cookie — не ULID: бэк хранит cid строкой CHAR(30), ограничений алфавита нет.
export const COOKIE_A = padId('01E2ECIDA', 30);
export const COOKIE_B = padId('01E2ECIDB', 30);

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
        ['exec', DB_CONTAINER, 'psql', '-U', 'postgres', '-d', 'postgres', '-v', 'ON_ERROR_STOP=1', '-c', sql],
        { stdio: ['ignore', 'pipe', 'pipe'] },
    );
}

async function api(method, path, { cookie, body } = {}) {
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
    if (!response.ok) {
        throw new Error(`${method} ${path}: HTTP ${response.status} ${text.slice(0, 300)}`);
    }

    return text ? JSON.parse(text) : null;
}

function insertUsersAndSessions() {
    psql(`
		INSERT INTO users (id, email, username, activate_code) VALUES
			('${USER_A_ID}', 'e2e-a@stand.local', '${USER_A_NAME}', NULL),
			('${USER_B_ID}', 'e2e-b@stand.local', '${USER_B_NAME}', NULL)
		ON CONFLICT (id) DO NOTHING;
		INSERT INTO sessions (id, cid, uid) VALUES
			('${SESSION_A_ID}', '${COOKIE_A}', '${USER_A_ID}'),
			('${SESSION_B_ID}', '${COOKIE_B}', '${USER_B_ID}')
		ON CONFLICT (id) DO NOTHING;
	`);
}

function deleteUsers() {
    psql(`DELETE FROM users WHERE id IN ('${USER_A_ID}', '${USER_B_ID}');`);
}

function deleteStandDiagrams() {
    // Диаграммы по названию: накрывает и недособранные (ошибка в середине
    // createStandData, когда сценарий ещё не знает id для REST-удаления).
    // Каскад снимает collaborators/shapes; blob-файлов у стенда нет.
    psql(`DELETE FROM diagrams WHERE title = 'e2e-ui-stand';`);
}

// createStandData готовит данные и возвращает контекст сценария.
export async function createStandData() {
    insertUsersAndSessions();

    const created = await api('POST', '/diagrams', { cookie: COOKIE_A, body: { title: 'e2e-ui-stand' } });
    const diagramId = created.diagram.id;

    const shapes = [SHAPE_A, SHAPE_B].map((shape) => ({ ...shape, id: ulid() }));
    try {
        await api('POST', `/diagrams/${diagramId}/collaborators`, {
            cookie: COOKIE_A,
            body: { userNameOrEmail: USER_B_NAME, permission: 'EDIT' },
        });

        for (const shape of shapes) {
            await api('POST', `/diagrams/${diagramId}/shapes`, { cookie: COOKIE_A, body: { shape } });
        }
    } catch (error) {
        // Не оставляем недособранную диаграмму: сценарий не узнает её id
        await deleteStandDiagrams();
        throw error;
    }

    return { diagramId, cookies: { A: COOKIE_A, B: COOKIE_B }, shapes };
}

// cleanupStandData убирает за сценарием: диаграмма удаляется через REST
// (каскадом с collaborators/shapes), пользователи — вместе с сессиями из БД;
// по названию зачистка снимает и диаграммы незавершённых прогонов.
export async function cleanupStandData(stand) {
    if (stand?.diagramId) {
        try {
            await api('DELETE', `/diagrams/${stand.diagramId}`, { cookie: COOKIE_A });
        } catch (error) {
            console.warn(`[e2e-ui] Не удалось удалить диаграмму: ${error.message}`);
        }
    }

    try {
        deleteStandDiagrams();
        deleteUsers();
    } catch (error) {
        console.warn(`[e2e-ui] Не удалось удалить тестовые данные из БД: ${error.message}`);
    }
}

// fetchDiagramInfo возвращает diagramInfo: удобно сверять финальное состояние.
export async function fetchDiagramInfo(diagramId) {
    const info = await api('GET', `/diagrams/${diagramId}`, { cookie: COOKIE_A });

    return info.diagramInfo;
}

export { API_BASE, APP_BASE, COOKIE_NAME };
