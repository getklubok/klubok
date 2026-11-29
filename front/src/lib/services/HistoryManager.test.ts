// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import { HistoryManager, type HistoryManagerDependencies } from './HistoryManager';
import { canUndo, canRedo, type ConnectionElement, type ShapeElement } from '../stores';
import { HISTORY_LIMIT } from '../constants';

vi.mock('./CanvasManager', () => ({
    canvasManager: {
        upsertShape: vi.fn(),
        removeShape: vi.fn(),
        upsertConnection: vi.fn(),
        removeConnection: vi.fn(),
        discardActiveObject: vi.fn(),
    },
}));

vi.mock('./ShapeStoreManager', () => ({
    shapeStoreManager: {
        getById: vi.fn(),
    },
}));

function makeShape(overrides: Partial<ShapeElement> = {}): ShapeElement {
    return {
        id: 's1',
        type: 'square',
        left: 0,
        top: 0,
        width: 100,
        height: 100,
        fill: '#fff',
        stroke: '#000',
        strokeWidth: 1,
        scaleX: 1,
        scaleY: 1,
        text: '',
        order: '',
        ...overrides,
    };
}

function makeConn(fromShapeId: string, toShapeId: string): ConnectionElement {
    return { fromShapeId, toShapeId };
}

function connKey(conn: { fromShapeId: string; toShapeId: string }): string {
    return `${conn.fromShapeId}-${conn.toShapeId}`;
}

type Harness = {
    manager: HistoryManager;
    shapes: Map<string, ShapeElement>;
    conns: Map<string, ConnectionElement>;
    deps: HistoryManagerDependencies;
};

function makeHarness(initialShapes: ShapeElement[] = [], initialConns: ConnectionElement[] = []): Harness {
    const shapes = new Map(initialShapes.map((s) => [s.id, { ...s }]));
    const conns = new Map(initialConns.map((c) => [connKey(c), { ...c }]));

    const deps: HistoryManagerDependencies = {
        getShapes: () => [...shapes.values()],
        getConnections: () => [...conns.values()],
        upsertShape: (shape) => {
            shapes.set(shape.id, { ...shape });
        },
        removeShapeById: (shapeId) => {
            shapes.delete(shapeId);
        },
        upsertConnection: (conn) => {
            conns.set(connKey(conn), { ...conn });
        },
        removeConnection: (conn) => {
            conns.delete(connKey(conn));
        },
        discardActiveObject: () => {},
    };

    return { manager: new HistoryManager(deps), shapes, conns, deps };
}

/** Сериализованное состояние мира — для сравнения с эталонной моделью. */
function snapshotState(harness: Harness): string {
    const shapes = [...harness.shapes.values()].sort((a, b) => a.id.localeCompare(b.id));
    const conns = [...harness.conns.values()].sort((a, b) => connKey(a).localeCompare(connKey(b)));
    return JSON.stringify({ shapes, conns });
}

describe('HistoryManager', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        // canUndo/canRedo — синглтоны, общие для всех тестов файла: приводим
        // их к стартовому состоянию, чтобы утечки между тестами не мешали
        canUndo.set(false);
        canRedo.set(false);
    });

    describe('run — запись диффа', () => {
        it('создание фигуры записывается и отменяется', () => {
            const harness = makeHarness();

            harness.manager.run('create', () => {
                harness.shapes.set('s1', makeShape());
            });

            expect(get(canUndo)).toBe(true);
            harness.manager.undo();
            expect(harness.shapes.has('s1')).toBe(false);
            expect(get(canUndo)).toBe(false);
            expect(get(canRedo)).toBe(true);
        });

        it('удаление фигуры записывается и отменяется', () => {
            const harness = makeHarness([makeShape()]);

            harness.manager.run('delete', () => {
                harness.shapes.delete('s1');
            });

            harness.manager.undo();
            expect(harness.shapes.has('s1')).toBe(true);
            expect(get(canRedo)).toBe(true);
        });

        it('изменение поля фигуры пишется с полным снимком до и после', () => {
            const harness = makeHarness([makeShape({ id: 's1', left: 0 })]);

            harness.manager.run('move', () => {
                harness.shapes.set('s1', makeShape({ id: 's1', left: 50 }));
            });

            harness.manager.undo();
            expect(harness.shapes.get('s1')?.left).toBe(0);

            harness.manager.redo();
            expect(harness.shapes.get('s1')?.left).toBe(50);
        });

        it('неизменённое состояние не создаёт записи', () => {
            const harness = makeHarness([makeShape()]);

            harness.manager.run('noop', () => {
                harness.shapes.set('s1', makeShape());
            });

            expect(get(canUndo)).toBe(false);
            expect(get(canRedo)).toBe(false);
        });

        it('запись созданной вместе с фигурой связи отменяется вместе с ней', () => {
            const harness = makeHarness([makeShape({ id: 'a' }), makeShape({ id: 'b' })]);

            harness.manager.run('create-connection', () => {
                harness.conns.set('a-b', makeConn('a', 'b'));
            });

            harness.manager.undo();
            expect(harness.conns.has('a-b')).toBe(false);

            harness.manager.redo();
            expect(harness.conns.get('a-b')).toEqual(makeConn('a', 'b'));
        });

        it('удаление фигуры каскадно снимает её связи и восстанавливается целиком', () => {
            const harness = makeHarness([makeShape({ id: 'a' }), makeShape({ id: 'b' })], [makeConn('a', 'b')]);

            harness.manager.run('delete-shape', () => {
                harness.shapes.delete('a');
                harness.conns.delete('a-b');
            });

            harness.manager.undo();
            expect(harness.shapes.get('a')).toEqual(makeShape({ id: 'a' }));
            expect(harness.conns.get('a-b')).toEqual(makeConn('a', 'b'));
        });

        it('снапшоты не содержат fabricGroup и не ссылаются на живые объекты', () => {
            const harness = makeHarness();
            const fabricGroup = { name: 's1' } as ShapeElement['fabricGroup'];

            harness.manager.run('create', () => {
                harness.shapes.set('s1', { ...makeShape(), fabricGroup });
            });
            harness.manager.undo();

            // После undo создание отменено; запись хранит копию без fabricGroup —
            // мутация исходного объекта не меняет снимок в истории
            harness.shapes.set('s1', { ...makeShape({ id: 's1', text: 'mutated' }), fabricGroup });
            harness.manager.redo();

            expect(harness.shapes.get('s1')?.text).toBe('');
            expect(harness.shapes.get('s1')).not.toHaveProperty('fabricGroup');
        });
    });

    describe('undo/redo — обход стека', () => {
        it('undo на пустой истории и redo без отмен — no-op', () => {
            const harness = makeHarness([makeShape()]);

            harness.manager.undo();
            harness.manager.redo();

            expect(harness.shapes.size).toBe(1);
            expect(get(canUndo)).toBe(false);
            expect(get(canRedo)).toBe(false);
        });

        it('последовательность undo отматывает записи в обратном порядке', () => {
            const harness = makeHarness();

            harness.manager.run('create-1', () => harness.shapes.set('s1', makeShape({ id: 's1' })));
            harness.manager.run('create-2', () => harness.shapes.set('s2', makeShape({ id: 's2' })));

            harness.manager.undo();
            expect([...harness.shapes.keys()]).toEqual(['s1']);

            harness.manager.undo();
            expect(harness.shapes.size).toBe(0);
            expect(get(canUndo)).toBe(false);
        });

        it('новое действие после undo обрезает redo-ветку', () => {
            const harness = makeHarness();

            harness.manager.run('create-1', () => harness.shapes.set('s1', makeShape({ id: 's1' })));
            harness.manager.run('create-2', () => harness.shapes.set('s2', makeShape({ id: 's2' })));
            harness.manager.undo();

            harness.manager.run('create-3', () => harness.shapes.set('s3', makeShape({ id: 's3' })));

            expect(get(canRedo)).toBe(false);
            expect(harness.manager.redo()).toBeUndefined();
            expect(harness.shapes.has('s2')).toBe(false);
        });

        it('применение undo/redo не записывает себя в историю', () => {
            const harness = makeHarness([makeShape({ id: 's1', left: 0 })]);

            harness.manager.run('move', () => {
                harness.shapes.set('s1', makeShape({ id: 's1', left: 50 }));
            });

            harness.manager.undo();
            // После undo доступен только redo — запись применения не создана
            expect(get(canUndo)).toBe(false);
            expect(get(canRedo)).toBe(true);

            harness.manager.redo();
            expect(get(canUndo)).toBe(true);
            expect(get(canRedo)).toBe(false);
        });

        it('мутации внутри применения не создают вложенных записей', () => {
            const harness = makeHarness([makeShape({ id: 's1', left: 0 })]);

            harness.manager.run('move', () => {
                harness.shapes.set('s1', makeShape({ id: 's1', left: 50 }));
            });

            // Аплайер вызывает run во время применения — guard isApplying пропускает его
            const nestedRun = vi.spyOn(harness.manager, 'run');
            harness.manager.undo();
            expect(nestedRun).not.toHaveBeenCalled();
            nestedRun.mockRestore();

            expect(harness.shapes.get('s1')?.left).toBe(0);
        });
    });

    describe('invalidateEntities — чужие правки', () => {
        it('удаляет записи о чужой фигуре, оставляя записи о своих', () => {
            const harness = makeHarness([makeShape({ id: 'a', left: 0 }), makeShape({ id: 'b', left: 0 })]);

            harness.manager.run('move-a', () => harness.shapes.set('a', makeShape({ id: 'a', left: 10 })));
            harness.manager.run('move-b', () => harness.shapes.set('b', makeShape({ id: 'b', left: 10 })));

            harness.manager.invalidateEntities(['a'], []);

            expect(get(canUndo)).toBe(true);
            harness.manager.undo();
            expect(harness.shapes.get('b')?.left).toBe(0);
            // Запись о фигуре a не применялась
            expect(harness.shapes.get('a')?.left).toBe(10);
            expect(get(canUndo)).toBe(false);
        });

        it('удаляет записи о связях с участием изменённой фигуры', () => {
            const harness = makeHarness([makeShape({ id: 'a' }), makeShape({ id: 'b' })]);

            harness.manager.run('create-connection', () => harness.conns.set('a-b', makeConn('a', 'b')));

            harness.manager.invalidateEntities(['a'], []);

            expect(get(canUndo)).toBe(false);
        });

        it('инвалидация по ключу связи', () => {
            const harness = makeHarness([makeShape({ id: 'a' }), makeShape({ id: 'b' })]);

            harness.manager.run('create-connection', () => harness.conns.set('a-b', makeConn('a', 'b')));
            harness.manager.run('move-b', () => harness.shapes.set('b', makeShape({ id: 'b', left: 5 })));

            harness.manager.invalidateEntities([], ['a-b']);

            expect(get(canUndo)).toBe(true);
            harness.manager.undo();
            expect(harness.shapes.get('b')?.left).toBe(0);
            expect(get(canUndo)).toBe(false);
        });

        it('инвалидация уже отменённых записей не ломает указатель', () => {
            const harness = makeHarness([makeShape({ id: 'a', left: 0 }), makeShape({ id: 'b', left: 0 })]);

            harness.manager.run('move-a', () => harness.shapes.set('a', makeShape({ id: 'a', left: 10 })));
            harness.manager.run('move-b', () => harness.shapes.set('b', makeShape({ id: 'b', left: 10 })));
            harness.manager.undo();

            expect(get(canUndo)).toBe(true);
            expect(get(canRedo)).toBe(true);

            // Инвалидируется запись, на которую указывает redo
            harness.manager.invalidateEntities(['b'], []);

            expect(get(canRedo)).toBe(false);
            expect(get(canUndo)).toBe(true);
            harness.manager.undo();
            expect(harness.shapes.get('a')?.left).toBe(0);
        });
    });

    describe('необратимые Image-шейпы', () => {
        it('undo удаления Image-шейпа пропускается, предыдущая запись применяется тем же нажатием', () => {
            const harness = makeHarness([
                makeShape({ id: 'sq', left: 0 }),
                makeShape({ id: 'img', type: 'image', left: 0, img: 'img-id' }),
            ]);

            harness.manager.run('move-square', () => harness.shapes.set('sq', makeShape({ id: 'sq', left: 10 })));
            harness.manager.run('delete-image', () => {
                harness.shapes.delete('img');
            });

            harness.manager.undo();
            // Запись удаления Image пропущена, но запись до неё отменилась
            // тем же нажатием — «мёртвого» нажатия нет
            expect(harness.shapes.has('img')).toBe(false);
            expect(harness.shapes.get('sq')?.left).toBe(0);
            expect(get(canUndo)).toBe(false);
            expect(get(canRedo)).toBe(true);

            // Redo вернёт обе записи: перемещение применится сразу, а повторное
            // удаление Image (уже отсутствующего) — вторым нажатием как no-op
            harness.manager.redo();
            expect(harness.shapes.get('sq')?.left).toBe(10);
            expect(harness.shapes.has('img')).toBe(false);
            expect(get(canRedo)).toBe(true);

            harness.manager.redo();
            expect(harness.shapes.has('img')).toBe(false);
            expect(get(canRedo)).toBe(false);
        });

        it('redo создания Image-шейпа после его undo пропускается', () => {
            const harness = makeHarness();

            harness.manager.run('create-image', () => {
                harness.shapes.set('img', makeShape({ id: 'img', type: 'image', img: 'img-id' }));
            });
            harness.manager.undo();
            expect(harness.shapes.has('img')).toBe(false);

            harness.manager.redo();
            // Восстановление Image невозможно — запись пропущена
            expect(harness.shapes.has('img')).toBe(false);
            expect(get(canRedo)).toBe(false);
        });

        it('undo создания обычной фигуры и redo работают штатно', () => {
            const harness = makeHarness();

            harness.manager.run('create-square', () => harness.shapes.set('sq', makeShape({ id: 'sq' })));
            harness.manager.undo();
            expect(harness.shapes.has('sq')).toBe(false);

            harness.manager.redo();
            expect(harness.shapes.has('sq')).toBe(true);
        });
    });

    describe('лимит истории', () => {
        it('вытесняет самые старые записи при переполнении', () => {
            const harness = makeHarness();

            for (let i = 0; i < HISTORY_LIMIT + 1; i++) {
                const id = `s${i}`;
                harness.manager.run(`create-${id}`, () => harness.shapes.set(id, makeShape({ id })));
            }

            // Самая первая запись вытеснена: после 25 undo остаётся первая фигура
            for (let i = 0; i < HISTORY_LIMIT; i++) {
                expect(get(canUndo)).toBe(true);
                harness.manager.undo();
            }

            expect(get(canUndo)).toBe(false);
            expect([...harness.shapes.keys()]).toEqual(['s0']);
        });
    });

    describe('reset', () => {
        it('очищает стек и dead-идентификаторы', () => {
            const harness = makeHarness();

            harness.manager.run('create-image', () => {
                harness.shapes.set('img', makeShape({ id: 'img', type: 'image', img: 'img-id' }));
            });
            harness.manager.undo();
            // Redo создания Image доступен указателем, но будет пропущен (dead)
            expect(get(canRedo)).toBe(true);

            harness.manager.reset();

            expect(get(canUndo)).toBe(false);
            expect(get(canRedo)).toBe(false);
        });
    });

    describe('runAsync', () => {
        it('записывает дифф после завершения промиса', async () => {
            const harness = makeHarness();

            await harness.manager.runAsync('create-image', async () => {
                harness.shapes.set('img', makeShape({ id: 'img', type: 'image', img: 'img-id' }));
            });

            expect(get(canUndo)).toBe(true);
            harness.manager.undo();
            expect(harness.shapes.has('img')).toBe(false);
        });

        it('не записывает no-op', async () => {
            const harness = makeHarness([makeShape()]);

            await harness.manager.runAsync('noop', async () => {
                harness.shapes.set('s1', makeShape());
            });

            expect(get(canUndo)).toBe(false);
        });

        it('выстраивает параллельные действия в очередь', async () => {
            const harness = makeHarness();
            const order: string[] = [];

            const first = harness.manager.runAsync('first', async () => {
                await new Promise((resolve) => {
                    setTimeout(resolve, 20);
                });
                order.push('first-body');
                harness.shapes.set('s1', makeShape({ id: 's1' }));
            });
            const second = harness.manager.runAsync('second', async () => {
                order.push('second-body');
                harness.shapes.set('s2', makeShape({ id: 's2' }));
            });

            await Promise.all([first, second]);
            expect(order).toEqual(['first-body', 'second-body']);

            // Обе записи в истории: undo снимает сначала вторую
            harness.manager.undo();
            expect(harness.shapes.has('s2')).toBe(false);
            harness.manager.undo();
            expect(harness.shapes.has('s1')).toBe(false);
        });

        it('ошибка действия не блокирует очередь', async () => {
            const harness = makeHarness();

            const failing = harness.manager.runAsync('failing', async () => {
                throw new Error('boom');
            });
            await expect(failing).rejects.toThrow('boom');

            await harness.manager.runAsync('next', async () => {
                harness.shapes.set('s1', makeShape({ id: 's1' }));
            });

            expect(get(canUndo)).toBe(true);
            harness.manager.undo();
            expect(harness.shapes.has('s1')).toBe(false);
        });
    });

    describe('model-based проверка (seeded fuzz)', () => {
        // Эталонная модель — стек полных снапшотов состояния. Сверяется с
        // дифф-записями менеджера на случайных последовательностях мутаций
        // и undo/redo. Инвалидация и dead-image в fuzz не участвуют:
        // они покрыты табличными тестами выше.

        function mulberry32(seed: number): () => number {
            let state = seed;
            return () => {
                state |= 0;
                state = (state + 0x6d2b79f5) | 0;
                let t = Math.imul(state ^ (state >>> 15), 1 | state);
                t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
                return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
            };
        }

        class Model {
            shapes = new Map<string, ShapeElement>();
            conns = new Map<string, ConnectionElement>();
            private undoStack: string[] = [];
            private redoStack: string[] = [];

            serialize(): string {
                const shapes = [...this.shapes.values()].sort((a, b) => a.id.localeCompare(b.id));
                const conns = [...this.conns.values()].sort((a, b) => connKey(a).localeCompare(connKey(b)));
                return JSON.stringify({ shapes, conns });
            }

            private restore(serialized: string) {
                const parsed = JSON.parse(serialized) as {
                    shapes: ShapeElement[];
                    conns: ConnectionElement[];
                };
                this.shapes = new Map(parsed.shapes.map((s) => [s.id, { ...s }]));
                this.conns = new Map(parsed.conns.map((c) => [connKey(c), { ...c }]));
            }

            mutate(action: () => void): void {
                const before = this.serialize();
                action();
                const after = this.serialize();
                if (before === after) return;

                this.undoStack.push(before);
                if (this.undoStack.length > HISTORY_LIMIT) {
                    this.undoStack.shift();
                }
                this.redoStack = [];
            }

            undo(): boolean {
                if (this.undoStack.length === 0) return false;
                this.redoStack.push(this.serialize());
                this.restore(this.undoStack.pop()!);
                return true;
            }

            redo(): boolean {
                if (this.redoStack.length === 0) return false;
                this.undoStack.push(this.serialize());
                this.restore(this.redoStack.pop()!);
                return true;
            }

            get canUndo(): boolean {
                return this.undoStack.length > 0;
            }

            get canRedo(): boolean {
                return this.redoStack.length > 0;
            }
        }

        const STEPS = 400;

        it.each([1, 42, 1337, 2026])('последовательность с seed %i совпадает с моделью', (seed) => {
            const random = mulberry32(seed);
            const harness = makeHarness();
            const model = new Model();
            let nextId = 0;

            const shapeIds = () => [...harness.shapes.keys()];
            const connKeys = () => [...harness.conns.keys()];

            const mutations: Array<() => void> = [
                // Создание фигуры
                () => {
                    const id = `s${nextId++}`;
                    harness.manager.run('create', () => {
                        const shape = makeShape({ id, left: random() * 100 });
                        harness.shapes.set(id, shape);
                        model.mutate(() => model.shapes.set(id, shape));
                    });
                },
                // Изменение фигуры
                () => {
                    const ids = shapeIds();
                    if (ids.length === 0) return;
                    const id = ids[Math.floor(random() * ids.length)]!;
                    harness.manager.run('update', () => {
                        const shape = makeShape({ id, left: random() * 100 });
                        harness.shapes.set(id, shape);
                        model.mutate(() => model.shapes.set(id, shape));
                    });
                },
                // Удаление фигуры вместе со связями
                () => {
                    const ids = shapeIds();
                    if (ids.length === 0) return;
                    const id = ids[Math.floor(random() * ids.length)]!;
                    const linked = [...harness.conns.values()].filter(
                        (c) => c.fromShapeId === id || c.toShapeId === id,
                    );
                    harness.manager.run('delete', () => {
                        harness.shapes.delete(id);
                        linked.forEach((c) => harness.conns.delete(connKey(c)));
                        model.mutate(() => {
                            model.shapes.delete(id);
                            linked.forEach((c) => model.conns.delete(connKey(c)));
                        });
                    });
                },
                // Создание связи
                () => {
                    const ids = shapeIds();
                    if (ids.length < 2) return;
                    const from = ids[Math.floor(random() * ids.length)]!;
                    const to = ids[Math.floor(random() * ids.length)]!;
                    if (from === to || harness.conns.has(connKey({ fromShapeId: from, toShapeId: to }))) return;
                    const conn = makeConn(from, to);
                    harness.manager.run('add-connection', () => {
                        harness.conns.set(connKey(conn), conn);
                        model.mutate(() => model.conns.set(connKey(conn), conn));
                    });
                },
                // Удаление связи
                () => {
                    const keys = connKeys();
                    if (keys.length === 0) return;
                    const key = keys[Math.floor(random() * keys.length)]!;
                    harness.manager.run('remove-connection', () => {
                        harness.conns.delete(key);
                        model.mutate(() => model.conns.delete(key));
                    });
                },
                // No-op изменение
                () => {
                    const ids = shapeIds();
                    if (ids.length === 0) return;
                    const id = ids[Math.floor(random() * ids.length)]!;
                    const current = harness.shapes.get(id)!;
                    harness.manager.run('noop', () => {
                        harness.shapes.set(id, current);
                        model.mutate(() => model.shapes.set(id, current));
                    });
                },
            ];

            for (let step = 0; step < STEPS; step++) {
                const roll = random();

                if (roll < 0.55) {
                    mutations[Math.floor(random() * mutations.length)]!();
                } else if (roll < 0.8) {
                    harness.manager.undo();
                    model.undo();
                } else {
                    harness.manager.redo();
                    model.redo();
                }

                expect(snapshotState(harness)).toBe(model.serialize());
                expect(get(canUndo)).toBe(model.canUndo);
                expect(get(canRedo)).toBe(model.canRedo);
            }
        });
    });
});
