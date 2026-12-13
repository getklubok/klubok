import { defineConfig } from 'vitest/config';
import { svelte } from '@sveltejs/vite-plugin-svelte';

export default defineConfig({
    plugins: [svelte()],
    // jsdom-тесты компонентов должны использовать браузерную сборку Svelte (mount/unmount),
    // а не серверную, где эти функции недоступны.
    resolve: {
        conditions: ['browser'],
    },
    test: {
        expect: { requireAssertions: true },
        setupFiles: ['./vitest.setup.ts'],
        environment: 'jsdom',
    },
});
