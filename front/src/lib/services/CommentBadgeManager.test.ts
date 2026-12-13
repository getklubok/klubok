import { describe, it, expect, vi, beforeEach } from 'vitest';
import { CommentBadgeManager, type CommentBadgeManagerDependencies } from './CommentBadgeManager';
import { themeStore } from '../stores/theme';
import { darkenColor } from '../utils/color';
import {
    COMMENT_BADGE_READ_FILL,
    COMMENT_BADGE_READ_TEXT,
    COMMENT_BADGE_UNREAD_FILL,
    COMMENT_BADGE_UNREAD_TEXT,
} from '../constants';

vi.mock('fabric/es', () => {
    class MockObject {
        set = vi.fn((keyOrProps: unknown, value?: unknown) => {
            const self = this as Record<string, unknown>;
            if (typeof keyOrProps === 'string') {
                self[keyOrProps] = value;
            } else if (keyOrProps && typeof keyOrProps === 'object') {
                Object.assign(self, keyOrProps);
            }
        });
        constructor(options: Record<string, unknown> = {}) {
            Object.assign(this, options);
        }
    }
    class MockGroup extends MockObject {
        items: MockObject[];
        constructor(items: MockObject[] = [], options: Record<string, unknown> = {}) {
            super(options);
            this.items = items;
        }
        getObjects() {
            return this.items;
        }
    }
    class MockText extends MockObject {
        constructor(
            public text: string,
            options: Record<string, unknown> = {},
        ) {
            super(options);
        }
    }
    return {
        Canvas: class {},
        Group: MockGroup,
        Circle: MockObject,
        Ellipse: MockObject,
        Rect: MockObject,
        Polygon: MockObject,
        Triangle: MockObject,
        Polyline: MockObject,
        Point: class {},
        FabricObject: MockObject,
        FabricImage: MockObject,
        FabricText: MockText,
        IText: MockText,
        util: {},
    };
});
function makeDeps(overrides: Partial<CommentBadgeManagerDependencies> = {}): CommentBadgeManagerDependencies {
    return {
        createBadge: vi.fn().mockReturnValue(makeBadge()),
        ...overrides,
    };
}

function makeCanvas() {
    return {
        add: vi.fn(),
        remove: vi.fn(),
        requestRenderAll: vi.fn(),
    } as unknown as import('fabric/es').Canvas;
}

function makeObj(fill: string) {
    const obj = {
        fill,
        sourceFill: undefined as string | undefined,
        // applyThemeColor пишет цвет как obj.set('fill', …), а не объектом опций
        set: vi.fn((keyOrProps: unknown, value?: unknown) => {
            if (keyOrProps === 'fill') {
                obj.fill = value as string;
            } else if (typeof keyOrProps === 'object' && keyOrProps !== null && 'fill' in keyOrProps) {
                obj.fill = (keyOrProps as { fill: string }).fill;
            }
        }),
    };

    return obj;
}

function makeBadge(options: { unread?: boolean } = {}) {
    const unread = options.unread ?? false;

    const textObj = makeObj(unread ? COMMENT_BADGE_UNREAD_TEXT : COMMENT_BADGE_READ_TEXT);
    const circleObj = makeObj(unread ? COMMENT_BADGE_UNREAD_FILL : COMMENT_BADGE_READ_FILL);

    return {
        selectable: true,
        evented: true,
        set: vi.fn(),
        getObjects: () => [circleObj, textObj],
        circleObj,
        textObj,
    } as unknown as import('fabric/es').Group & {
        circleObj: ReturnType<typeof makeObj>;
        textObj: ReturnType<typeof makeObj> & { text: string };
    };
}

function makeShape(name = 'shape-1') {
    return {
        name,
        getCenterPoint: () => ({ x: 100, y: 100 }),
        getBoundingRect: () => ({ left: 50, top: 50, width: 100, height: 100 }),
        getObjects: () => [{ type: 'rect' }],
    } as unknown as import('fabric/es').Group;
}

describe('CommentBadgeManager', () => {
    beforeEach(() => {
        themeStore.set('light');
    });

    describe('set', () => {
        it('ничего не делает если canvas не задан', () => {
            const deps = makeDeps();
            const manager = new CommentBadgeManager(deps);

            manager.set(makeShape(), 1, false);

            expect(deps.createBadge).not.toHaveBeenCalled();
        });

        it('ничего не делает если shape.name пустой', () => {
            const deps = makeDeps();
            const manager = new CommentBadgeManager(deps);
            manager.setCanvas(makeCanvas());
            const shape = { ...makeShape(), name: '' } as unknown as import('fabric/es').Group;

            manager.set(shape, 1, false);

            expect(deps.createBadge).not.toHaveBeenCalled();
        });

        it('создаёт badge с общим числом и признаком непрочитанных', () => {
            const badge = makeBadge();
            const deps = makeDeps({ createBadge: vi.fn().mockReturnValue(badge) });
            const manager = new CommentBadgeManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);

            manager.set(makeShape(), 4, true);

            expect(deps.createBadge).toHaveBeenCalledWith(4, true);
            expect(badge.selectable).toBe(false);
            expect(badge.evented).toBe(false);
            expect(canvas.add).toHaveBeenCalledWith(badge);
            expect(badge.circleObj.fill).toBe(COMMENT_BADGE_UNREAD_FILL);
            expect(badge.textObj.fill).toBe(COMMENT_BADGE_UNREAD_TEXT);
        });

        it('обновляет существующий badge: текст без пересоздания', () => {
            const badge = makeBadge();
            const deps = makeDeps({ createBadge: vi.fn().mockReturnValue(badge) });
            const manager = new CommentBadgeManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            const shape = makeShape();

            manager.set(shape, 3, false);
            manager.set(shape, 5, false);

            expect(deps.createBadge).toHaveBeenCalledTimes(1);
            expect(badge.textObj.set).toHaveBeenCalledWith({ text: '5' });
            expect(canvas.requestRenderAll).toHaveBeenCalled();
        });
    });

    describe('подсветка непрочитанных', () => {
        it('светлая тема: непрочитанный тред — янтарный фон и тёмный текст', () => {
            const badge = makeBadge();
            const deps = makeDeps({ createBadge: vi.fn().mockReturnValue(badge) });
            const manager = new CommentBadgeManager(deps);
            manager.setCanvas(makeCanvas());

            manager.set(makeShape(), 2, true);

            expect(badge.circleObj.fill).toBe(COMMENT_BADGE_UNREAD_FILL);
            expect(badge.textObj.fill).toBe(COMMENT_BADGE_UNREAD_TEXT);
        });

        it('светлая тема: прочитанный тред — тёмный фон и белый текст', () => {
            const badge = makeBadge({ unread: true });
            const deps = makeDeps({ createBadge: vi.fn().mockReturnValue(badge) });
            const manager = new CommentBadgeManager(deps);
            manager.setCanvas(makeCanvas());

            manager.set(makeShape(), 2, false);

            expect(badge.circleObj.fill).toBe(COMMENT_BADGE_READ_FILL);
            expect(badge.textObj.fill).toBe(COMMENT_BADGE_READ_TEXT);
        });

        it('тёмная тема: цвета пересчитываются от светлых исходников', () => {
            themeStore.set('dark');

            const badge = makeBadge();
            const deps = makeDeps({ createBadge: vi.fn().mockReturnValue(badge) });
            const manager = new CommentBadgeManager(deps);
            manager.setCanvas(makeCanvas());

            manager.set(makeShape(), 2, true);

            expect(badge.circleObj.fill).toBe(darkenColor(COMMENT_BADGE_UNREAD_FILL));
            expect(badge.textObj.fill).toBe(darkenColor(COMMENT_BADGE_UNREAD_TEXT));
        });

        it('markRead снимает подсветку и сохраняет общее число', () => {
            const badge = makeBadge({ unread: true });
            const deps = makeDeps({ createBadge: vi.fn().mockReturnValue(badge) });
            const manager = new CommentBadgeManager(deps);
            manager.setCanvas(makeCanvas());
            const shape = makeShape();

            manager.set(shape, 2, true);
            manager.markRead(shape);

            expect(badge.circleObj.fill).toBe(COMMENT_BADGE_READ_FILL);
            expect(badge.textObj.set).toHaveBeenCalledWith({ text: '2' });
            expect(deps.createBadge).toHaveBeenCalledTimes(1);
        });

        it('markRead ничего не делает если badge не создан', () => {
            const deps = makeDeps();
            const manager = new CommentBadgeManager(deps);
            manager.setCanvas(makeCanvas());

            manager.markRead(makeShape());

            expect(deps.createBadge).not.toHaveBeenCalled();
        });
    });

    describe('increment', () => {
        it('чужой комментарий увеличивает число и включает подсветку', () => {
            const badge = makeBadge();
            const deps = makeDeps({ createBadge: vi.fn().mockReturnValue(badge) });
            const manager = new CommentBadgeManager(deps);
            manager.setCanvas(makeCanvas());
            const shape = makeShape();

            manager.set(shape, 2, false);
            manager.increment(shape, true);

            expect(badge.textObj.set).toHaveBeenCalledWith({ text: '3' });
            expect(badge.circleObj.fill).toBe(COMMENT_BADGE_UNREAD_FILL);
        });

        it('свой комментарий увеличивает число без подсветки', () => {
            const badge = makeBadge();
            const deps = makeDeps({ createBadge: vi.fn().mockReturnValue(badge) });
            const manager = new CommentBadgeManager(deps);
            manager.setCanvas(makeCanvas());
            const shape = makeShape();

            manager.set(shape, 2, true);
            manager.increment(shape, false);

            expect(badge.textObj.set).toHaveBeenCalledWith({ text: '3' });
            expect(badge.circleObj.fill).toBe(COMMENT_BADGE_UNREAD_FILL);
        });

        it('создаёт badge если его ещё не было', () => {
            const badge = makeBadge();
            const deps = makeDeps({ createBadge: vi.fn().mockReturnValue(badge) });
            const manager = new CommentBadgeManager(deps);
            manager.setCanvas(makeCanvas());

            manager.increment(makeShape(), false);

            expect(deps.createBadge).toHaveBeenCalledWith(1, false);
        });
    });

    describe('updatePosition', () => {
        it('ничего не делает если canvas не задан', () => {
            const deps = makeDeps();
            const manager = new CommentBadgeManager(deps);
            const nameGetter = vi.fn(() => 'shape-1');
            const shape = {} as import('fabric/es').Group;
            Object.defineProperty(shape, 'name', { get: nameGetter });

            manager.updatePosition(shape);

            // Ранний возврат: до поиска badge по name дело не доходит
            expect(nameGetter).not.toHaveBeenCalled();
            expect(deps.createBadge).not.toHaveBeenCalled();
        });

        it('обновляет позицию badge если он существует', () => {
            const badge = makeBadge();
            const deps = makeDeps({ createBadge: vi.fn().mockReturnValue(badge) });
            const manager = new CommentBadgeManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            const shape = makeShape();

            manager.set(shape, 1, false);
            const badgeSet = badge.set as unknown as ReturnType<typeof vi.fn>;
            badgeSet.mockClear();

            manager.updatePosition(shape);

            // rect: offsetX = 100/2 - 10 + 20 = 60, offsetY = -100/2 + 10 - 20 = -60 → (160, 40)
            expect(badgeSet).toHaveBeenCalledTimes(1);
            expect(badgeSet).toHaveBeenCalledWith({ left: 160, top: 40 });
            expect(canvas.requestRenderAll).toHaveBeenCalled();
        });

        it('ничего не делает если badge не существует', () => {
            const deps = makeDeps();
            const manager = new CommentBadgeManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);

            manager.updatePosition(makeShape('unknown'));

            expect(canvas.requestRenderAll).not.toHaveBeenCalled();
        });
    });

    describe('remove', () => {
        it('ничего не делает если canvas не задан', () => {
            const deps = makeDeps();
            const manager = new CommentBadgeManager(deps);
            const nameGetter = vi.fn(() => 'shape-1');
            const shape = {} as import('fabric/es').Group;
            Object.defineProperty(shape, 'name', { get: nameGetter });

            manager.remove(shape);

            // Ранний возврат: до поиска badge по name дело не доходит
            expect(nameGetter).not.toHaveBeenCalled();
        });

        it('удаляет badge с canvas', () => {
            const badge = makeBadge();
            const deps = makeDeps({ createBadge: vi.fn().mockReturnValue(badge) });
            const manager = new CommentBadgeManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            const shape = makeShape();

            manager.set(shape, 1, false);
            manager.remove(shape);

            expect(canvas.remove).toHaveBeenCalledWith(badge);
        });

        it('ничего не делает если badge не существует', () => {
            const deps = makeDeps();
            const manager = new CommentBadgeManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);

            manager.remove(makeShape('unknown'));

            expect(canvas.remove).not.toHaveBeenCalled();
        });
    });

    describe('defaultDeps.createBadge', () => {
        it.each([
            { count: 9, radius: 8, fontSize: 10, text: '9' },
            { count: 10, radius: 10, fontSize: 8, text: '10' },
        ])(
            'count=$count задаёт радиус $radius, шрифт $fontSize, цвета и stroke',
            ({ count, radius, fontSize, text }) => {
                const manager = new CommentBadgeManager();
                const canvas = makeCanvas();
                manager.setCanvas(canvas);

                manager.set(makeShape(), count, false);

                const badge = vi.mocked(canvas.add).mock.calls[0][0] as unknown as {
                    originX: string;
                    originY: string;
                    selectable: boolean;
                    evented: boolean;
                    getObjects: () => Array<{
                        radius?: number;
                        fontSize?: number;
                        text?: string;
                        fill?: string;
                        stroke?: string;
                        strokeWidth?: number;
                    }>;
                };
                const [circle, label] = badge.getObjects();
                expect(circle).toMatchObject({
                    radius,
                    fill: COMMENT_BADGE_READ_FILL,
                    stroke: 'white',
                    strokeWidth: 1.5,
                });
                expect(label).toMatchObject({
                    text,
                    fontSize,
                    fill: COMMENT_BADGE_READ_TEXT,
                });
                expect(badge).toMatchObject({
                    originX: 'center',
                    originY: 'center',
                    selectable: false,
                    evented: false,
                });
            },
        );
    });

    describe('setCanvas', () => {
        it('сбрасывает badges при смене canvas', () => {
            const badge = makeBadge();
            const deps = makeDeps({ createBadge: vi.fn().mockReturnValue(badge) });
            const manager = new CommentBadgeManager(deps);
            const canvasA = makeCanvas();
            manager.setCanvas(canvasA);

            const shape = makeShape();
            manager.set(shape, 1, false);

            const canvasB = makeCanvas();
            manager.setCanvas(canvasB);

            // Карта badges очищена: remove не находит badge ни на одном canvas
            manager.remove(shape);
            expect(canvasA.remove).not.toHaveBeenCalled();
            expect(canvasB.remove).not.toHaveBeenCalled();

            // Повторный set создаёт badge заново
            manager.set(shape, 1, false);
            expect(deps.createBadge).toHaveBeenCalledTimes(2);
        });
    });
    describe('пустое имя и позиция не-rect', () => {
        it('updatePosition/remove/markRead игнорируют пустое имя', () => {
            const badge = makeBadge();
            const deps = makeDeps({ createBadge: vi.fn().mockReturnValue(badge) });
            const manager = new CommentBadgeManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            const emptyShape = makeShape('');

            manager.updatePosition(emptyShape);
            manager.remove(emptyShape);
            manager.markRead(emptyShape);

            expect(canvas.requestRenderAll).not.toHaveBeenCalled();
            expect(canvas.remove).not.toHaveBeenCalled();
            expect(deps.createBadge).not.toHaveBeenCalled();
        });

        it('updatePosition для не-rect группы не добавляет смещение rect', () => {
            const badge = makeBadge();
            const deps = makeDeps({ createBadge: vi.fn().mockReturnValue(badge) });
            const manager = new CommentBadgeManager(deps);
            manager.setCanvas(makeCanvas());
            const shape = {
                ...makeShape(),
                getObjects: () => [{ type: 'ellipse' }],
            } as unknown as import('fabric/es').Group;
            manager.set(shape, 1, false);
            const badgeSet = badge.set as unknown as ReturnType<typeof vi.fn>;
            badgeSet.mockClear();

            manager.updatePosition(shape);

            // ellipse: offsetX = 100/2 - 10 = 40, offsetY = -100/2 + 10 = -40 → (140, 60)
            expect(badgeSet).toHaveBeenCalledWith({ left: 140, top: 60 });
        });
    });
});
