import { HttpClient, ApiSpec } from './ApiSpec';

export function getBaseUrl() {
    if (import.meta.env.DEV) {
        return import.meta.env.VITE_API_BASE_URL;
    }

    return `${location.protocol}//${location.host}/api`;
}

export function getSsoLoginUrl() {
    return `${getBaseUrl()}/auth/sso/login`;
}

// Прямая ссылка на вариант изображения: браузер сам скачает файл (в том числе по
// Content-Disposition) и отправит cookie сессии, поэтому fetch не нужен.
export function getImageUrl(diagramId: string, imageId: string, variant: 'full' | 'download') {
    return `${getBaseUrl()}/diagrams/${diagramId}/images/${imageId}/${variant}`;
}

// Прямая ссылка на аватар: version сбрасывает кэш после загрузки новой аватарки.
export function getAvatarUrl(userId: string, version = 0) {
    const url = `${getBaseUrl()}/users/${userId}/avatar`;

    return version > 0 ? `${url}?v=${version}` : url;
}

const httpClient = new HttpClient({
    baseURL: getBaseUrl(),
    withCredentials: true,
});

export const api = new ApiSpec(httpClient);
