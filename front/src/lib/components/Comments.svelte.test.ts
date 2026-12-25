// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';
import { get } from 'svelte/store';

const { mockApi, mockBadgeManager, mockLogger } = vi.hoisted(() => ({
    mockApi: {
        diagramService: {
            commentList: vi.fn(),
            commentMarkRead: vi.fn(),
            commentCreate: vi.fn(),
        },
    },
    mockBadgeManager: { markRead: vi.fn(), increment: vi.fn() },
    mockLogger: { mustError: vi.fn() },
}));

vi.mock('../Api', () => ({ api: mockApi }));
vi.mock('../services/CommentBadgeManager', () => ({ commentBadgeManager: mockBadgeManager }));
vi.mock('../services/logger', () => ({ default: mockLogger }));

import Comments from './Comments.svelte';
import { commentsSelectedGroup, commentsShow, currentUser } from '../stores';

type Comment = {
    id: string;
    userName: string;
    text: string;
    isUnread?: boolean;
    createdAt: string;
};

const mounted: { component: ReturnType<typeof mount>; target: HTMLElement }[] = [];

function makeComment(overrides: Partial<Comment> = {}): Comment {
    return {
        id: 'c1',
        userName: 'alice',
        text: 'Привет',
        isUnread: false,
        createdAt: new Date().toISOString(),
        ...overrides,
    };
}

async function settle() {
    for (let i = 0; i < 6; i++) {
        await Promise.resolve();
        await tick();
    }
    flushSync();
}

function mountComments(group: { name?: string } | null = { name: 's1' }) {
    commentsSelectedGroup.set(group as never);
    const target = document.createElement('div');
    document.body.appendChild(target);
    const component = mount(Comments, { target, props: { diagramId: 'd1' } });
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

describe('Comments.svelte', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        currentUser.set({ id: 'u1', username: 'alice' } as never);
        commentsShow.set(true);
        mockApi.diagramService.commentList.mockResolvedValue({ comments: [makeComment()] });
        mockApi.diagramService.commentMarkRead.mockResolvedValue({});
        mockApi.diagramService.commentCreate.mockResolvedValue({});
    });

    afterEach(() => {
        unmountAll();
        commentsSelectedGroup.set(null);
        commentsShow.set(false);
        currentUser.set(null);
    });

    it('ничего не грузит без выбранной группы или без её имени', async () => {
        mountComments(null);
        await settle();
        expect(mockApi.diagramService.commentList).not.toHaveBeenCalled();
        unmountAll();

        mountComments({ name: '' });
        await settle();
        expect(mockApi.diagramService.commentList).not.toHaveBeenCalled();
    });

    it('загружает комментарии, помечает последний прочитанным и отдаёт его в markRead', async () => {
        mockApi.diagramService.commentList.mockResolvedValue({
            comments: [makeComment({ id: 'c1' }), makeComment({ id: 'c2', text: 'Второй', isUnread: true })],
        });
        const group = { name: 's1' };
        const { target } = mountComments(group);
        await settle();

        expect(mockApi.diagramService.commentList).toHaveBeenCalledWith('d1', 's1');
        expect(target.textContent).toContain('Привет');
        expect(target.textContent).toContain('Второй');
        expect(target.querySelectorAll('.comment')).toHaveLength(2);
        expect(target.querySelector('.unread-comment')).not.toBeNull();
        expect(target.querySelector('.new-label')?.textContent).toBe('новый');
        expect(mockApi.diagramService.commentMarkRead).toHaveBeenCalledWith('d1', 's1', { lastCommentId: 'c2' });
        expect(mockBadgeManager.markRead).toHaveBeenCalledWith(group);
    });

    it('не помечает прочтение при пустом списке комментариев', async () => {
        mockApi.diagramService.commentList.mockResolvedValue({ comments: [] });
        mountComments();
        await settle();

        expect(mockApi.diagramService.commentMarkRead).not.toHaveBeenCalled();
        expect(mockBadgeManager.markRead).not.toHaveBeenCalled();
    });

    it('при ошибке загрузки очищает список и логирует ошибку', async () => {
        mockApi.diagramService.commentList.mockRejectedValueOnce(new Error('fail'));
        const { target } = mountComments();
        await settle();

        expect(mockLogger.mustError).toHaveBeenCalledWith('Ошибка загрузки комментариев:', expect.any(Error));
        expect(target.querySelectorAll('.comment')).toHaveLength(0);
    });

    it('при ошибке отметки прочтения логирует, но не ломает панель', async () => {
        mockApi.diagramService.commentMarkRead.mockRejectedValueOnce(new Error('fail'));
        mountComments();
        await settle();

        expect(mockLogger.mustError).toHaveBeenCalledWith('Ошибка отметки прочтения комментариев:', expect.any(Error));
        expect(mockBadgeManager.markRead).not.toHaveBeenCalled();
    });

    it('создаёт комментарий с непустым текстом, очищает поле и обновляет число бейджа', async () => {
        const group = { name: 's1' };
        const { target } = mountComments(group);
        await settle();

        const textarea = target.querySelector<HTMLTextAreaElement>('.new-comment textarea')!;
        const button = target.querySelector<HTMLButtonElement>('.new-comment button')!;
        expect(button.disabled).toBe(true);

        textarea.value = '  Новый текст  ';
        textarea.dispatchEvent(new Event('input', { bubbles: true }));
        await tick();
        flushSync();
        expect(button.disabled).toBe(false);

        mockApi.diagramService.commentList.mockResolvedValue({
            comments: [makeComment(), makeComment({ id: 'c2', text: 'Новый текст' })],
        });
        button.click();
        await settle();

        expect(mockApi.diagramService.commentCreate).toHaveBeenCalledWith('d1', 's1', { text: 'Новый текст' });
        expect(mockBadgeManager.increment).toHaveBeenCalledWith(group, false);
        expect(textarea.value).toBe('');
        expect(target.textContent).toContain('Новый текст');
    });

    it('не создаёт комментарий для пустого текста и без группы/имени', async () => {
        const { target } = mountComments();
        await settle();
        mockApi.diagramService.commentCreate.mockClear();

        const textarea = target.querySelector<HTMLTextAreaElement>('.new-comment textarea')!;
        textarea.value = '   ';
        textarea.dispatchEvent(new Event('input', { bubbles: true }));
        await tick();
        flushSync();
        target.querySelector<HTMLButtonElement>('.new-comment button')?.click();
        await settle();
        expect(mockApi.diagramService.commentCreate).not.toHaveBeenCalled();
        unmountAll();

        for (const group of [{ name: '' }, null]) {
            const second = mountComments(group);
            await settle();
            const area = second.target.querySelector<HTMLTextAreaElement>('.new-comment textarea')!;
            area.value = 'текст';
            area.dispatchEvent(new Event('input', { bubbles: true }));
            await tick();
            flushSync();
            second.target.querySelector<HTMLButtonElement>('.new-comment button')?.click();
            await settle();
            expect(mockApi.diagramService.commentCreate).not.toHaveBeenCalled();
            unmountAll();
        }
    });

    it('при ошибке создания комментария логирует ошибку', async () => {
        mockApi.diagramService.commentCreate.mockRejectedValueOnce(new Error('fail'));
        const { target } = mountComments();
        await settle();
        const textarea = target.querySelector<HTMLTextAreaElement>('.new-comment textarea')!;
        textarea.value = 'текст';
        textarea.dispatchEvent(new Event('input', { bubbles: true }));
        await tick();
        flushSync();
        target.querySelector<HTMLButtonElement>('.new-comment button')?.click();
        await settle();

        expect(mockLogger.mustError).toHaveBeenCalledWith('Ошибка создания комментария:', expect.any(Error));
    });

    it('кнопка закрытия сбрасывает группу и скрывает панель', () => {
        const { target } = mountComments();

        target.querySelector<HTMLButtonElement>('.comments-header .close')?.click();

        expect(get(commentsSelectedGroup)).toBeNull();
        expect(get(commentsShow)).toBe(false);
    });

    it('форматирует сегодняшние и старые даты по-разному', async () => {
        const oldDate = '2020-01-02T03:04:00';
        mockApi.diagramService.commentList.mockResolvedValue({
            comments: [makeComment({ id: 'old', createdAt: oldDate })],
        });
        const { target } = mountComments();
        await settle();

        const meta = target.querySelector('.created-at')?.textContent ?? '';
        expect(meta).toContain('02.01.2020');
        expect(meta).not.toContain('NaN');
    });
});
