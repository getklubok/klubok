// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';

const { mockApi, mockRenderSmartCaptcha, mockGetCaptchaToken, mockPrivacy } = vi.hoisted(() => ({
    mockApi: {
        userService: {
            userRegister: vi.fn(),
        },
    },
    mockRenderSmartCaptcha: vi.fn(),
    mockGetCaptchaToken: vi.fn(),
    mockPrivacy: vi.fn(),
}));

vi.mock('../Api', () => ({ api: mockApi }));
vi.mock('../services/SmartCaptcha', () => ({
    renderSmartCaptcha: mockRenderSmartCaptcha,
    getCaptchaToken: mockGetCaptchaToken,
}));
vi.mock('./Privacy.svelte', () => ({ default: mockPrivacy }));

import Register from './Register.svelte';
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

function mountRegister() {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const onSuccess = vi.fn();
    const component = mount(Register, { target, props: { onSuccess } });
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

function submitRegisterForm() {
    const input = document.querySelector<HTMLInputElement>('#email');
    const form = input?.closest('form');
    expect(form).not.toBeNull();
    (form as HTMLFormElement).dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
}

function privacyShow(): unknown {
    const calls = mockPrivacy.mock.calls;
    const call = calls[calls.length - 1];
    return (call?.[1] as { show?: unknown } | undefined)?.show;
}

describe('Register.svelte', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        setFeatures();
        mockGetCaptchaToken.mockReturnValue('captcha-token');
        mockApi.userService.userRegister.mockResolvedValue(undefined);
    });

    afterEach(() => {
        unmountAll();
    });

    it('при выключенной регистрации по email показывает предупреждение', () => {
        setFeatures({ authEmailEnabled: false });
        const { target } = mountRegister();

        expect(target.textContent).toContain('Регистрация по email недоступна');
        expect(target.querySelector('form')).toBeNull();
    });

    it.each([
        { captcha: true, email: true, expected: true },
        { captcha: false, email: true, expected: false },
        { captcha: true, email: false, expected: false },
    ])('капча: captcha=$captcha, email=$email → рендерится: $expected', ({ captcha, email, expected }) => {
        setFeatures({ captchaEnabled: captcha, authEmailEnabled: email, captchaSiteKey: 'site-key' });
        const { target } = mountRegister();

        if (expected) {
            expect(mockRenderSmartCaptcha).toHaveBeenCalledWith(
                'js-register-captcha-container',
                get(smartCaptchaConfig),
            );
            expect(mockRenderSmartCaptcha).toHaveBeenCalledTimes(1);
            setFeatures({ captchaEnabled: true, authEmailEnabled: true, captchaSiteKey: 'site-key-2' });
            flushSync();
            expect(mockRenderSmartCaptcha).toHaveBeenCalledTimes(1);
            expect(target.querySelector('#js-register-captcha-container')).not.toBeNull();
        } else {
            expect(mockRenderSmartCaptcha).not.toHaveBeenCalled();
            expect(target.querySelector('#js-register-captcha-container')).toBeNull();
        }
    });

    it.each([
        { email: '', username: '' },
        { email: 'user@example.com', username: '' },
        { email: '', username: 'user1' },
    ])('пустые поля ($email, $username) → ошибка валидации', async ({ email, username }) => {
        const { target } = mountRegister();

        await setInput('#email', email);
        await setInput('#username', username);
        submitRegisterForm();
        await settle();

        expect(target.textContent).toContain('Заполните все поля');
        expect(mockApi.userService.userRegister).not.toHaveBeenCalled();
    });

    it('кнопка регистрации заблокирована без согласия с политикой', async () => {
        const { target } = mountRegister();
        const button = target.querySelector<HTMLButtonElement>('button[type="submit"]') as HTMLButtonElement;
        const checkbox = target.querySelector<HTMLInputElement>('#acceptPrivacy') as HTMLInputElement;

        expect(button.disabled).toBe(true);
        expect(button.textContent).toContain('Зарегистрироваться');

        checkbox.click();
        flushSync();

        expect(button.disabled).toBe(false);
    });

    it('ссылка политики открывает Privacy через preventDefault', () => {
        const { target } = mountRegister();
        const link = target.querySelector<HTMLAnchorElement>('a[href="#"]') as HTMLAnchorElement;
        const event = new MouseEvent('click', { bubbles: true, cancelable: true });

        expect(privacyShow()).toBe(false);
        link.dispatchEvent(event);
        flushSync();

        expect(event.defaultPrevented).toBe(true);
        expect(privacyShow()).toBe(true);
    });

    it.each([
        { captcha: true, token: 'captcha-token' },
        { captcha: false, token: '' },
    ])('успешная регистрация (captcha=$captcha) вызывает API, onSuccess и очищает поля', async ({ captcha, token }) => {
        setFeatures({ captchaEnabled: captcha });
        const { target, onSuccess } = mountRegister();

        await setInput('#email', 'user@example.com');
        await setInput('#username', 'user1');
        (target.querySelector('#acceptPrivacy') as HTMLInputElement).click();
        flushSync();
        submitRegisterForm();
        await settle();

        expect(mockApi.userService.userRegister).toHaveBeenCalledWith({
            email: 'user@example.com',
            username: 'user1',
            captchaToken: token,
        });
        if (captcha) {
            expect(mockGetCaptchaToken).toHaveBeenCalledWith('js-register-captcha-container');
        } else {
            expect(mockGetCaptchaToken).not.toHaveBeenCalled();
        }
        expect(onSuccess).toHaveBeenCalledTimes(1);
        expect((target.querySelector('#email') as HTMLInputElement).value).toBe('');
        expect((target.querySelector('#username') as HTMLInputElement).value).toBe('');
    });

    it.each([
        [{ response: { data: { message: 'Email занят' } } }, 'Email занят'],
        [new Error('network'), 'Ошибка регистрации'],
    ])('показывает ошибку регистрации: %s', async (error, expectedMessage) => {
        mockApi.userService.userRegister.mockRejectedValueOnce(error);
        const { target, onSuccess } = mountRegister();

        await setInput('#email', 'user@example.com');
        await setInput('#username', 'user1');
        submitRegisterForm();
        await settle();

        expect(target.textContent).toContain(expectedMessage);
        expect(onSuccess).not.toHaveBeenCalled();
        expect((target.querySelector('#email') as HTMLInputElement).value).toBe('user@example.com');
    });
    it('во время регистрации показывает спиннер и блокирует кнопку, после успеха снимает загрузку', async () => {
        let resolveRegister!: () => void;
        mockApi.userService.userRegister.mockImplementationOnce(
            () =>
                new Promise<void>((resolve) => {
                    resolveRegister = resolve;
                }),
        );
        const { target } = mountRegister();
        await setInput('#email', 'user@example.com');
        await setInput('#username', 'user1');
        (target.querySelector('#acceptPrivacy') as HTMLInputElement).click();
        flushSync();
        submitRegisterForm();
        await tick();
        flushSync();

        const submit = target.querySelector<HTMLButtonElement>('button[type="submit"]');
        expect(submit?.disabled).toBe(true);
        expect(submit?.textContent).toContain('Регистрация...');

        resolveRegister();
        await settle();
        const after = target.querySelector<HTMLButtonElement>('button[type="submit"]');
        expect(after?.disabled).toBe(false);
        expect(after?.textContent).toContain('Зарегистрироваться');
    });
});
