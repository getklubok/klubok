import { describe, it, expect, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import { onlineUsers } from '../stores';
import { onlineUserStoreManager } from './OnlineUserStoreManager';
import type { OnlineUser } from '../ApiSpec';

const alice: OnlineUser = { id: 'u1', userName: 'alice' };
const bob: OnlineUser = { id: 'u2', userName: 'bob' };
const charlie: OnlineUser = { id: 'u3', userName: 'charlie' };

describe('OnlineUserStoreManager', () => {
    beforeEach(() => {
        onlineUsers.set([]);
    });

    it.each<{ name: string; initial: OnlineUser[]; next: OnlineUser[] }>([
        { name: 'устанавливает список', initial: [], next: [alice, bob] },
        { name: 'заменяет предыдущий список', initial: [alice], next: [bob, charlie] },
        { name: 'очищает список пустым массивом', initial: [alice], next: [] },
    ])('load: $name', ({ initial, next }) => {
        onlineUsers.set(initial);

        onlineUserStoreManager.load(next);

        expect(get(onlineUsers)).toEqual(next);
    });

    it('add дописывает пользователя и не добавляет дубликат по id', () => {
        onlineUserStoreManager.load([alice]);

        onlineUserStoreManager.add(bob);
        onlineUserStoreManager.add({ id: alice.id, userName: 'alice-renamed' });

        expect(get(onlineUsers)).toEqual([alice, bob]);
    });

    it.each<{ name: string; initial: OnlineUser[]; id: string; expected: OnlineUser[] }>([
        { name: 'удаляет по id', initial: [alice, bob, charlie], id: bob.id, expected: [alice, charlie] },
        {
            name: 'ничего не меняет для отсутствующего id',
            initial: [alice, bob],
            id: 'missing',
            expected: [alice, bob],
        },
        { name: 'работает с пустым списком', initial: [], id: alice.id, expected: [] },
    ])('remove: $name', ({ initial, id, expected }) => {
        onlineUsers.set(initial);

        onlineUserStoreManager.remove(id);

        expect(get(onlineUsers)).toEqual(expected);
    });

    it('clear очищает список', () => {
        onlineUserStoreManager.load([alice, bob]);

        onlineUserStoreManager.clear();

        expect(get(onlineUsers)).toEqual([]);
    });
});
