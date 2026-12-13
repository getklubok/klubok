<script lang="ts">
    import Fa from 'svelte-fa';
    import {
        faCircleHalfStroke,
        faCopy,
        faList,
        faMoon,
        faSignOut,
        faSun,
        faTrash,
        faUpload,
        faUser,
    } from '@fortawesome/free-solid-svg-icons';
    import DiagramListModal from './DiagramListModal.svelte';
    import UserAvatar from './UserAvatar.svelte';
    import { api } from '../Api';
    import { onDestroy } from 'svelte';
    import { avatarVersion, currentUser } from '../stores';
    import type { RespDataMsg } from '../types';
    import { resolvedThemeStore, themeStore, type Theme } from '../stores/theme';

    let showDiagramListModal = $state(false);
    let copySuccess = $state(false);
    let avatarInput = $state<HTMLInputElement>();
    let avatarSaving = $state(false);
    let avatarError = $state('');
    let copyTimer: ReturnType<typeof setTimeout> | undefined;

    onDestroy(() => {
        clearTimeout(copyTimer);
    });

    const MAX_BUTTON_LENGTH = 20;

    function truncate(text: string, maxLength: number): string {
        if (text.length <= maxLength) return text;
        // eslint-disable-next-line prefer-template
        return text.slice(0, maxLength - 3) + '...';
    }

    function setTheme(theme: Theme) {
        themeStore.set(theme);
    }

    async function copyUsername() {
        if ($currentUser?.username) {
            try {
                await navigator.clipboard.writeText($currentUser.username);
                copySuccess = true;
                clearTimeout(copyTimer);
                copyTimer = setTimeout(() => (copySuccess = false), 2000);
            } catch {
                copySuccess = false;
            }
        }
    }

    async function uploadAvatar(event: Event) {
        const input = event.currentTarget as HTMLInputElement;
        const file = input.files?.[0];
        input.value = '';
        if (!file) return;

        avatarSaving = true;
        avatarError = '';

        try {
            await api.userService.userAvatarSet({ file });
            avatarVersion.update((version) => version + 1);
        } catch (err) {
            avatarError = (err as RespDataMsg)?.response?.data?.message || 'Не удалось загрузить аватарку';
        } finally {
            avatarSaving = false;
        }
    }

    async function deleteAvatar() {
        avatarSaving = true;
        avatarError = '';

        try {
            await api.userService.userAvatarDelete();
            avatarVersion.update((version) => version + 1);
        } catch (err) {
            avatarError = (err as RespDataMsg)?.response?.data?.message || 'Не удалось удалить аватарку';
        } finally {
            avatarSaving = false;
        }
    }
</script>

<div class="tools">
    <div class="tools-item">
        <button class="btn btn-sm btn-outline-primary" type="button" onclick={() => (showDiagramListModal = true)}>
            <Fa class="mt-1 me-2" icon={faList} />Мои диаграммы
        </button>
    </div>
    {#if $currentUser}
        <div class="tools-item">
            <div class="dropdown">
                <button
                    class="btn btn-sm btn-outline-primary dropdown-toggle"
                    type="button"
                    data-bs-toggle="dropdown"
                    data-bs-auto-close="outside"
                >
                    <Fa class="mt-1 me-2" icon={faUser} />{truncate($currentUser.username, MAX_BUTTON_LENGTH)}
                </button>
                <ul class="dropdown-menu dropdown-menu-end">
                    <li>
                        <div class="dropdown-item-text avatar-item">
                            <UserAvatar
                                id={$currentUser.id}
                                name={$currentUser.username}
                                size={100}
                                version={$avatarVersion}
                            />
                            <div class="avatar-actions">
                                <button
                                    class="btn btn-sm btn-link p-0"
                                    type="button"
                                    title="Сменить аватарку"
                                    aria-label="Сменить аватарку"
                                    disabled={avatarSaving}
                                    onclick={() => avatarInput?.click()}
                                >
                                    <Fa icon={faUpload} />
                                </button>
                                <button
                                    class="btn btn-sm btn-link p-0 text-danger"
                                    type="button"
                                    title="Удалить аватарку"
                                    aria-label="Удалить аватарку"
                                    disabled={avatarSaving}
                                    onclick={deleteAvatar}
                                >
                                    <Fa icon={faTrash} />
                                </button>
                            </div>
                            <div class="avatar-details">
                                <span class="username-text">{$currentUser.username}</span>
                                <button
                                    class="copy-btn"
                                    type="button"
                                    title="Скопировать никнейм"
                                    aria-label="Скопировать никнейм"
                                    onclick={(e) => {
                                        e.stopPropagation();
                                        copyUsername();
                                    }}
                                >
                                    <Fa icon={faCopy} />
                                    {#if copySuccess}
                                        <span class="copy-success">Скопировано!</span>
                                    {/if}
                                </button>
                            </div>
                            {#if avatarError}
                                <span class="avatar-error">{avatarError}</span>
                            {/if}
                            <input
                                bind:this={avatarInput}
                                type="file"
                                accept="image/png,image/jpeg"
                                hidden
                                onchange={uploadAvatar}
                            />
                        </div>
                    </li>
                    {#if !$currentUser?.isFake}
                        <li><hr class="dropdown-divider" /></li>
                        <li>
                            <button
                                class="dropdown-item"
                                type="button"
                                onclick={async () => {
                                    await api.userService.userLogout();
                                    window.location.reload();
                                }}
                            >
                                <Fa class="me-2" icon={faSignOut} />Выход
                            </button>
                        </li>
                    {/if}
                </ul>
            </div>
        </div>
    {/if}
    <div class="tools-item">
        <div class="dropdown">
            <button class="btn btn-sm btn-outline-primary dropdown-toggle" type="button" data-bs-toggle="dropdown">
                <Fa class="mt-1 me-2" icon={$resolvedThemeStore === 'dark' ? faMoon : faSun} />Тема
            </button>
            <ul class="dropdown-menu dropdown-menu-end">
                <li>
                    <button
                        class:active={$themeStore === 'system'}
                        class="dropdown-item"
                        type="button"
                        onclick={() => setTheme('system')}
                    >
                        <Fa class="me-2" icon={faCircleHalfStroke} />Системная
                    </button>
                </li>
                <li>
                    <button
                        class:active={$themeStore === 'light'}
                        class="dropdown-item"
                        type="button"
                        onclick={() => setTheme('light')}
                    >
                        <Fa class="me-2" icon={faSun} />Светлая
                    </button>
                </li>
                <li>
                    <button
                        class:active={$themeStore === 'dark'}
                        class="dropdown-item"
                        type="button"
                        onclick={() => setTheme('dark')}
                    >
                        <Fa class="me-2" icon={faMoon} />Тёмная
                    </button>
                </li>
            </ul>
        </div>
    </div>
</div>

{#if showDiagramListModal}
    <DiagramListModal bind:show={showDiagramListModal} />
{/if}

<style>
    .tools {
        font-family: monospace;
        font-size: 15px;
        display: flex;
        gap: 15px;
    }

    .tools-item {
        display: flex;
        align-items: center;
    }

    .dropdown-item-text {
        display: flex;
        align-items: center;
        padding: 0.25rem 1rem;
        color: inherit;
        text-decoration: none;
    }

    .avatar-item {
        flex-direction: column;
        align-items: center;
        gap: 8px;
        padding: 0.75rem 1rem;
    }

    .avatar-details {
        display: flex;
        align-items: center;
        gap: 8px;
    }

    .avatar-actions {
        display: flex;
        gap: 8px;
    }

    .avatar-error {
        color: var(--bs-danger-text-emphasis);
        font-size: 12px;
        max-width: 200px;
    }

    .username-text {
        max-width: 200px;
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
    }

    .copy-btn {
        background: none;
        border: none;
        padding: 0;
        color: var(--bs-secondary-color);
        cursor: pointer;
        display: flex;
        align-items: center;
        gap: 4px;
    }

    .copy-btn:hover {
        color: var(--bs-link-color);
    }

    .copy-success {
        color: var(--bs-success-text-emphasis);
        font-size: 12px;
        margin-left: 4px;
    }
</style>
