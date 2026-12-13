// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import { features, type FeaturesState } from '../stores';

vi.mock('./Login.svelte', async () => ({ default: (await import('./TestLoginStub.svelte')).default }));
vi.mock('./Register.svelte', async () => ({ default: (await import('./TestRegisterStub.svelte')).default }));

import AuthModal from './AuthModal.svelte';

type Mounted = {
    component: ReturnType<typeof mount>;
    target: HTMLElement;
};

const mounted: Mounted[] = [];
const onSuccess = vi.fn();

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

function mountModal(show = true) {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(AuthModal, { target, props: { show, onSuccess } });
    mounted.push({ component, target });
    flushSync();
    return { component, target };
}

function unmountAll() {
    for (const { component, target } of mounted.splice(0)) {
        unmount(component);
        target.remove();
    }
    document.body.innerHTML = '';
    flushSync();
}

function buttonByText(target: HTMLElement, text: string): HTMLButtonElement {
    const button = [...target.querySelectorAll<HTMLButtonElement>('button')].find((item) =>
        item.textContent?.includes(text),
    );
    expect(button).toBeDefined();
    return button as HTMLButtonElement;
}

describe('AuthModal.svelte', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        setFeatures();
    });

    afterEach(() => {
        unmountAll();
        setFeatures();
    });

    it('не рендерит модалку при show=false', () => {
        const { target } = mountModal(false);

        expect(target.querySelector('.modal')).toBeNull();
        expect(target.querySelector('.login-stub')).toBeNull();
    });

    it('по умолчанию показывает вкладку входа и переключается на регистрацию', () => {
        const { target } = mountModal();

        expect(target.querySelector('.login-stub')).not.toBeNull();
        expect(buttonByText(target, 'Вход').classList.contains('active')).toBe(true);

        buttonByText(target, 'Регистрация').click();
        flushSync();

        expect(target.querySelector('.register-stub')).not.toBeNull();
        expect(target.querySelector('.login-stub')).toBeNull();
        expect(buttonByText(target, 'Регистрация').classList.contains('active')).toBe(true);
    });

    it('при успешном входе закрывает модалку и вызывает onSuccess(false)', () => {
        const { target } = mountModal();

        target.querySelector<HTMLButtonElement>('.login-success')?.click();
        flushSync();

        expect(onSuccess).toHaveBeenCalledWith(false);
        expect(target.querySelector('.modal')).toBeNull();
    });

    it('при успешной регистрации закрывает модалку и вызывает onSuccess(true)', () => {
        const { target } = mountModal();
        buttonByText(target, 'Регистрация').click();
        flushSync();

        target.querySelector<HTMLButtonElement>('.register-success')?.click();
        flushSync();

        expect(onSuccess).toHaveBeenCalledWith(true);
        expect(target.querySelector('.modal')).toBeNull();
    });

    it('без authEmailEnabled скрывает вкладку регистрации', () => {
        setFeatures({ authEmailEnabled: false });
        const { target } = mountModal();

        expect(buttonByText(target, 'Вход')).toBeDefined();
        expect([...target.querySelectorAll('button')].some((b) => b.textContent?.includes('Регистрация'))).toBe(false);
        expect(target.querySelector('.login-stub')).not.toBeNull();
    });

    it('при выключении authEmailEnabled возвращает активную вкладку на вход', () => {
        const { target } = mountModal();
        buttonByText(target, 'Регистрация').click();
        flushSync();
        expect(target.querySelector('.register-stub')).not.toBeNull();

        setFeatures({ authEmailEnabled: false });
        flushSync();

        expect(target.querySelector('.login-stub')).not.toBeNull();
        expect(target.querySelector('.register-stub')).toBeNull();
    });
});
