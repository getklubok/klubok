// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';

const { mockApi, mockRenderSmartCaptcha, mockGetCaptchaToken, mockGetSsoLoginUrl } = vi.hoisted(() => ({
    mockApi: {
        userService: {
            userLogin: vi.fn(),
            userLoginVerify: vi.fn(),
            userDevLogin: vi.fn(),
        },
    },
    mockRenderSmartCaptcha: vi.fn(),
    mockGetCaptchaToken: vi.fn(),
    mockGetSsoLoginUrl: vi.fn(() => 'https://sso.example/login'),
}));

vi.mock('../Api', () => ({
    api: mockApi,
    getSsoLoginUrl: mockGetSsoLoginUrl,
}));
vi.mock('../services/SmartCaptcha', () => ({
    renderSmartCaptcha: mockRenderSmartCaptcha,
    getCaptchaToken: mockGetCaptchaToken,
}));

import Login from './Login.svelte';
import { features, smartCaptchaConfig, type FeaturesState } from '../stores';
import { get } from 'svelte/store';

type Mounted = {
    component: ReturnType<typeof mount>;
    target: HTMLElement;
};

const mounted: Mounted[] = [];

const defaultFeatures: FeaturesState = {
    captchaEnabled: false,
    captchaSiteKey: '',
    authEmailEnabled: true,
    authSsoEnabled: false,
    devLoginEnabled: false,
    loaded: true,
};

function setFeatures(overrides: Partial<FeaturesState> = {}) {
    features.set({ ...defaultFeatures, ...overrides });
}

async function settle() {
    for (let i = 0; i < 5; i++) {
        await Promise.resolve();
        await tick();
    }
    flushSync();
}

function mountLogin() {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const onSuccess = vi.fn();
    const component = mount(Login, { target, props: { onSuccess } });
    mounted.push({ component, target });
    flushSync();
    return { component, target, onSuccess };
}

function unmountAll() {
    for (const { component, target } of mounted.splice(0)) {
        unmount(component);
        target.remove();
    }
    document.body.innerHTML = '';
    flushSync();
}

async function setInput(selector: string, value: string) {
    const input = document.querySelector<HTMLInputElement>(selector);
    expect(input).not.toBeNull();
    (input as HTMLInputElement).value = value;
    (input as HTMLInputElement).dispatchEvent(new Event('input', { bubbles: true }));
    await tick();
    flushSync();
}

function submitForm(selector: string) {
    const input = document.querySelector<HTMLInputElement>(selector);
    const form = input?.closest('form');
    expect(form).not.toBeNull();
    (form as HTMLFormElement).dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
}

describe('Login.svelte', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        setFeatures();
        mockGetCaptchaToken.mockReturnValue('captcha-token');
        mockGetSsoLoginUrl.mockReturnValue('https://sso.example/login');
        mockApi.userService.userLogin.mockResolvedValue(undefined);
        mockApi.userService.userLoginVerify.mockResolvedValue(undefined);
        mockApi.userService.userDevLogin.mockResolvedValue(undefined);
    });

    afterEach(() => {
        unmountAll();
    });

    it('изначально кнопки активны и без спиннеров загрузки', () => {
        setFeatures({ devLoginEnabled: true });
        const { target } = mountLogin();

        const submit = target.querySelector<HTMLButtonElement>('button[type="submit"]');
        expect(submit?.disabled).toBe(false);
        expect(submit?.textContent).toContain('Отправить код');
        const devButton = [...target.querySelectorAll<HTMLButtonElement>('button')].find(
            (button) => button.textContent?.trim() === 'Войти',
        );
        expect(devButton?.disabled).toBe(false);
    });

    it('во время отправки кода показывает спиннер и блокирует кнопку, затем снимает загрузку', async () => {
        let resolveLogin!: () => void;
        mockApi.userService.userLogin.mockImplementationOnce(
            () =>
                new Promise<void>((resolve) => {
                    resolveLogin = resolve;
                }),
        );
        const { target } = mountLogin();
        await setInput('#login-email', 'user@example.com');
        submitForm('#login-email');
        await tick();
        flushSync();

        const submit = target.querySelector<HTMLButtonElement>('button[type="submit"]');
        expect(submit?.disabled).toBe(true);
        expect(submit?.textContent).toContain('Отправка...');

        resolveLogin();
        await settle();
        expect(target.querySelector('#login-code')).not.toBeNull();
        const verifyButton = target.querySelector<HTMLButtonElement>('button[type="submit"]');
        expect(verifyButton?.disabled).toBe(false);
        expect(verifyButton?.textContent).toContain('Войти');
    });

    it('во время верификации кода показывает спиннер и снимает загрузку после ошибки', async () => {
        const { target } = mountLogin();
        await setInput('#login-email', 'user@example.com');
        submitForm('#login-email');
        await settle();

        let rejectVerify!: (error: Error) => void;
        mockApi.userService.userLoginVerify.mockImplementationOnce(
            () =>
                new Promise<void>((_resolve, reject) => {
                    rejectVerify = reject;
                }),
        );
        await setInput('#login-code', '123456');
        submitForm('#login-code');
        await tick();
        flushSync();

        const submit = target.querySelector<HTMLButtonElement>('button[type="submit"]');
        expect(submit?.disabled).toBe(true);
        expect(submit?.textContent).toContain('Вход...');

        rejectVerify(new Error('fail'));
        await settle();
        const after = target.querySelector<HTMLButtonElement>('button[type="submit"]');
        expect(after?.disabled).toBe(false);
        expect(target.textContent).toContain('Ошибка верификации кода');
    });

    it('во время dev-входа показывает загрузку и снимает её после успеха', async () => {
        setFeatures({ devLoginEnabled: true });
        let resolveDev!: () => void;
        mockApi.userService.userDevLogin.mockImplementationOnce(
            () =>
                new Promise<void>((resolve) => {
                    resolveDev = resolve;
                }),
        );
        const { target } = mountLogin();
        await setInput('#login-dev-email', 'dev@example.com');
        submitForm('#login-dev-email');
        await tick();
        flushSync();

        const devButton = [...target.querySelectorAll<HTMLButtonElement>('button')].find(
            (button) => button.textContent?.trim() === 'Войти',
        );
        expect(devButton?.disabled).toBe(true);

        resolveDev();
        await settle();
        expect((target.querySelector('#login-dev-email') as HTMLInputElement).value).toBe('dev@example.com');
        const after = [...target.querySelectorAll<HTMLButtonElement>('button')].find(
            (button) => button.textContent?.trim() === 'Войти',
        );
        expect(after?.disabled).toBe(false);
    });
    it('показывает SSO-ссылку только при включённом SSO', () => {
        setFeatures({ authSsoEnabled: true });
        const first = mountLogin();
        const link = first.target.querySelector<HTMLAnchorElement>('a.btn');
        expect(link?.textContent).toContain('Войти через SSO');
        expect(link?.getAttribute('href')).toBe('https://sso.example/login');

        unmountAll();
        setFeatures({ authSsoEnabled: false });
        const second = mountLogin();
        expect(second.target.textContent).not.toContain('Войти через SSO');
    });

    it.each([
        { email: false, sso: false, warning: true, form: false },
        { email: false, sso: true, warning: false, form: false },
        { email: true, sso: false, warning: false, form: true },
        { email: true, sso: true, warning: false, form: true },
    ])('authEmail=$email, authSso=$sso → форма=$form, предупреждение=$warning', ({ email, sso, warning, form }) => {
        setFeatures({ authEmailEnabled: email, authSsoEnabled: sso });
        const { target } = mountLogin();

        expect(target.querySelector('#login-email') !== null).toBe(form);
        expect(target.textContent?.includes('Нет доступных способов входа')).toBe(warning);
    });

    it.each([
        { captcha: true, email: true, expected: true },
        { captcha: false, email: true, expected: false },
        { captcha: true, email: false, expected: false },
    ])('капча: captcha=$captcha, email=$email → рендерится: $expected', ({ captcha, email, expected }) => {
        setFeatures({ captchaEnabled: captcha, authEmailEnabled: email, captchaSiteKey: 'site-key' });
        const { target } = mountLogin();

        if (expected) {
            expect(mockRenderSmartCaptcha).toHaveBeenCalledWith('js-login-captcha-container', get(smartCaptchaConfig));
            expect(mockRenderSmartCaptcha).toHaveBeenCalledTimes(1);
            setFeatures({ captchaEnabled: true, authEmailEnabled: true, captchaSiteKey: 'site-key-2' });
            flushSync();
            expect(mockRenderSmartCaptcha).toHaveBeenCalledTimes(1);
            expect(target.querySelector('#js-login-captcha-container')).not.toBeNull();
        } else {
            expect(mockRenderSmartCaptcha).not.toHaveBeenCalled();
            expect(target.querySelector('#js-login-captcha-container')).toBeNull();
        }
    });

    it('показывает ошибку при пустом email и не вызывает API', async () => {
        const { target } = mountLogin();

        submitForm('#login-email');
        await settle();

        expect(target.textContent).toContain('Введите email');
        expect(mockApi.userService.userLogin).not.toHaveBeenCalled();
    });

    it.each([
        { captcha: true, token: 'captcha-token' },
        { captcha: false, token: '' },
    ])('отправляет код с captchaToken (captcha=$captcha) и переходит к вводу кода', async ({ captcha, token }) => {
        setFeatures({ captchaEnabled: captcha });
        const { target } = mountLogin();

        await setInput('#login-email', 'user@example.com');
        submitForm('#login-email');
        await settle();

        expect(mockApi.userService.userLogin).toHaveBeenCalledWith({
            email: 'user@example.com',
            captchaToken: token,
        });
        if (captcha) {
            expect(mockGetCaptchaToken).toHaveBeenCalledWith('js-login-captcha-container');
        } else {
            expect(mockGetCaptchaToken).not.toHaveBeenCalled();
        }
        expect(target.querySelector('#login-code')).not.toBeNull();
        expect(target.querySelector('#login-email')).toBeNull();
    });

    it.each([
        [{ response: { data: { message: 'Неверный email' } } }, 'Неверный email'],
        [new Error('network'), 'Ошибка отправки кода'],
    ])('показывает ошибку отправки кода: %s', async (error, expectedMessage) => {
        mockApi.userService.userLogin.mockRejectedValueOnce(error);
        const { target } = mountLogin();

        await setInput('#login-email', 'user@example.com');
        submitForm('#login-email');
        await settle();

        expect(target.textContent).toContain(expectedMessage);
        expect(target.querySelector('#login-code')).toBeNull();
    });

    it('показывает ошибку при пустом коде', async () => {
        const { target } = mountLogin();
        await setInput('#login-email', 'user@example.com');
        submitForm('#login-email');
        await settle();

        submitForm('#login-code');
        await settle();

        expect(target.textContent).toContain('Введите код');
        expect(mockApi.userService.userLoginVerify).not.toHaveBeenCalled();
    });

    it('успешно подтверждает код и вызывает onSuccess', async () => {
        const { onSuccess } = mountLogin();
        await setInput('#login-email', 'user@example.com');
        submitForm('#login-email');
        await settle();

        await setInput('#login-code', '123456');
        submitForm('#login-code');
        await settle();

        expect(mockApi.userService.userLoginVerify).toHaveBeenCalledWith({
            email: 'user@example.com',
            code: '123456',
        });
        expect(onSuccess).toHaveBeenCalledTimes(1);
    });

    it.each([
        [{ response: { data: { message: 'Код истёк' } } }, 'Код истёк'],
        [new Error('network'), 'Ошибка верификации кода'],
    ])('показывает ошибку верификации: %s', async (error, expectedMessage) => {
        mockApi.userService.userLoginVerify.mockRejectedValueOnce(error);
        const { target, onSuccess } = mountLogin();
        await setInput('#login-email', 'user@example.com');
        submitForm('#login-email');
        await settle();

        await setInput('#login-code', '123456');
        submitForm('#login-code');
        await settle();

        expect(target.textContent).toContain(expectedMessage);
        expect(onSuccess).not.toHaveBeenCalled();
    });

    it('кнопка «Назад» возвращает к вводу email и очищает код', async () => {
        const { target } = mountLogin();
        await setInput('#login-email', 'user@example.com');
        submitForm('#login-email');
        await settle();
        await setInput('#login-code', '123456');

        const back = [...target.querySelectorAll<HTMLButtonElement>('button')].find(
            (button) => button.textContent?.trim() === 'Назад',
        );
        back?.click();
        await settle();

        expect(target.querySelector('#login-email')).not.toBeNull();
        expect(target.querySelector('#login-code')).toBeNull();
        await setInput('#login-email', 'user@example.com');
        submitForm('#login-email');
        await settle();
        expect(mockApi.userService.userLogin).toHaveBeenCalledTimes(2);
    });

    it('dev-вход скрыт без флага и показывается с ним', () => {
        const first = mountLogin();
        expect(first.target.querySelector('#login-dev-email')).toBeNull();
        unmountAll();

        setFeatures({ devLoginEnabled: true });
        const second = mountLogin();
        expect(second.target.querySelector('#login-dev-email')).not.toBeNull();
    });

    it('dev-вход требует email', async () => {
        setFeatures({ devLoginEnabled: true });
        const { target } = mountLogin();

        submitForm('#login-dev-email');
        await settle();

        expect(target.textContent).toContain('Введите email');
        expect(mockApi.userService.userDevLogin).not.toHaveBeenCalled();
    });

    it('dev-вход успешно логинит и вызывает onSuccess', async () => {
        setFeatures({ devLoginEnabled: true });
        const { onSuccess } = mountLogin();

        await setInput('#login-dev-email', 'dev@example.com');
        submitForm('#login-dev-email');
        await settle();

        expect(mockApi.userService.userDevLogin).toHaveBeenCalledWith({ email: 'dev@example.com' });
        expect(onSuccess).toHaveBeenCalledTimes(1);
    });

    it.each([
        [{ response: { data: { message: 'Dev недоступен' } } }, 'Dev недоступен'],
        [new Error('network'), 'Ошибка dev-входа'],
    ])('показывает ошибку dev-входа: %s', async (error, expectedMessage) => {
        setFeatures({ devLoginEnabled: true });
        mockApi.userService.userDevLogin.mockRejectedValueOnce(error);
        const { target, onSuccess } = mountLogin();

        await setInput('#login-dev-email', 'dev@example.com');
        submitForm('#login-dev-email');
        await settle();

        expect(target.textContent).toContain(expectedMessage);
        expect(onSuccess).not.toHaveBeenCalled();
    });
});
