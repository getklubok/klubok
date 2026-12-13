import { defineConfig } from 'vitest/config';
import { svelte } from '@sveltejs/vite-plugin-svelte';

export default defineConfig(({ mode }) => {
    if (mode === 'development') {
        const csp =
            "default-src 'self'; script-src 'self'; script-src-elem 'self' https://smartcaptcha.cloud.yandex.ru; style-src 'self' 'unsafe-inline'; img-src 'self' data: http://localhost:*; connect-src 'self' http://localhost:* ws://localhost:* data:; font-src 'self'; object-src 'none'; media-src 'none'; frame-src 'self' https://smartcaptcha.cloud.yandex.ru; child-src 'none'; form-action 'none'; worker-src 'self'; manifest-src 'self'; frame-ancestors http: https: file:";

        return {
            plugins: [svelte()],
            server: {
                headers: {
                    'Content-Security-Policy': csp,
                },
            },
        };
    }

    return {
        plugins: [svelte()],
        server: {
            fs: {
                allow: ['.'],
            },
        },
    };
});
