export interface EmbedRoute {
    token: string;
    theme: 'light' | 'dark' | 'system';
}

// Разбирает hash на embed-маршрут /token/TOKEN?theme=... (query-параметры идут внутри hash,
// window.location.search при этом пуст). Возвращает { token, theme } или null, если это не embed.
export function parseEmbedRoute(hash: string): EmbedRoute | null {
    // Явная проверка намерения: путь начинается с /token/. Количество сегментов ниже — вторичная
    // защита от чужого hash, у которого случайно ровно 3 части (например, /foo/bar/baz).
    if (!hash.startsWith('/token/')) return null;

    const parts = hash.split('/');
    if (parts.length !== 3) return null;

    // Query-параметры (например, ?theme=dark) идут после токена в hash — отрезаем их.
    // Тему парсим здесь, чтобы App не применял тему из localStorage поверх локальной темы embed.
    const embedPart = parts[2];
    const queryStart = embedPart.indexOf('?');
    const token = queryStart === -1 ? embedPart : embedPart.substring(0, queryStart);
    const themeParam = queryStart === -1 ? null : new URLSearchParams(embedPart.substring(queryStart)).get('theme');
    const theme: 'light' | 'dark' | 'system' = themeParam === 'light' || themeParam === 'dark' ? themeParam : 'system';
    return { token, theme };
}
