import {
    Canvas as FabricCanvas,
    Group as FabricGroup,
    Circle as FabricCircle,
    FabricText,
    type FabricObject,
} from 'fabric/es';
import { get } from 'svelte/store';
import { fabricManager } from './FabricManager';
import { resolvedThemeStore } from '../stores/theme';
import {
    COMMENT_BADGE_READ_FILL,
    COMMENT_BADGE_READ_TEXT,
    COMMENT_BADGE_UNREAD_FILL,
    COMMENT_BADGE_UNREAD_TEXT,
} from '../constants';

export interface CommentBadgeManagerDependencies {
    createBadge: (count: number, unread: boolean) => FabricGroup;
}

const defaultDeps: CommentBadgeManagerDependencies = {
    createBadge(count: number, unread: boolean) {
        const radius = count > 9 ? 10 : 8;
        const fill = unread ? COMMENT_BADGE_UNREAD_FILL : COMMENT_BADGE_READ_FILL;
        const textFill = unread ? COMMENT_BADGE_UNREAD_TEXT : COMMENT_BADGE_READ_TEXT;

        return new FabricGroup(
            [
                new FabricCircle({
                    radius: radius,
                    fill: fill,
                    stroke: 'white',
                    strokeWidth: 1.5,
                }),
                new FabricText(count.toString(), {
                    fontSize: count > 9 ? 8 : 10,
                    fill: textFill,
                    fontWeight: 'bold',
                    fontFamily: 'Arial',
                }),
            ],
            {
                originX: 'center',
                originY: 'center',
                selectable: false,
                evented: false,
            },
        );
    },
};

interface BadgeState {
    badge: FabricGroup;
    total: number;
    unread: boolean;
}

export class CommentBadgeManager {
    private canvas: FabricCanvas | null = null;
    private badges: Map<string, BadgeState> = new Map();
    private readonly deps: CommentBadgeManagerDependencies;

    constructor(deps: CommentBadgeManagerDependencies = defaultDeps) {
        this.deps = deps;
    }

    public setCanvas(canvas: FabricCanvas) {
        this.canvas = canvas;
        this.badges = new Map(); // shapeId -> badge
    }

    /** Первичная загрузка: общее число и наличие непрочитанных. */
    public set(shape: FabricGroup, total: number, unread: boolean) {
        this.apply(shape, total, unread);
    }

    /** Новый комментарий: unread=true — чужой (подсветить), false — свой. */
    public increment(shape: FabricGroup, unread: boolean) {
        const state = this.state(shape);
        this.apply(shape, (state?.total ?? 0) + 1, (state?.unread ?? false) || unread);
    }

    /** Тред прочитан: подсветка снимается, общее число остаётся. */
    public markRead(shape: FabricGroup) {
        const state = this.state(shape);
        if (!state) return;

        this.apply(shape, state.total, false);
    }

    public updatePosition(shape: FabricGroup) {
        if (!this.canvas) return;
        if (!shape.name) return;

        const badge = this.badges.get(shape.name);

        if (badge) {
            this.updateBadgePosition(shape, badge.badge);
            this.canvas.requestRenderAll();
        }
    }

    public remove(shape: FabricGroup) {
        if (!this.canvas) return;
        if (!shape.name) return;

        const state = this.badges.get(shape.name);
        if (state) {
            this.canvas.remove(state.badge);
            this.badges.delete(shape.name);
        }
    }

    private state(shape: FabricGroup): BadgeState | null {
        if (!shape.name) return null;

        return this.badges.get(shape.name) ?? null;
    }

    private apply(shape: FabricGroup, total: number, unread: boolean) {
        if (!this.canvas) return;
        if (!shape.name) return;

        const state = this.badges.get(shape.name);
        if (state) {
            state.total = total;
            state.unread = unread;

            const textObj = state.badge.getObjects()[1] as FabricText;
            textObj.set({ text: total.toString() });

            this.applyLook(state.badge, unread);
        } else {
            const badge = this.deps.createBadge(total, unread);

            badge.selectable = false;
            badge.evented = false;

            this.applyLook(badge, unread);
            this.updateBadgePosition(shape, badge);

            this.canvas.add(badge);
            this.badges.set(shape.name, { badge, total, unread });
        }

        this.canvas.requestRenderAll();
    }

    /**
     * Янтарная подсветка непрочитанных. Цвета задаются как светлые исходники
     * (sourceFill), поэтому recolorAll() и смена темы работают как для остальных
     * объектов канваса.
     */
    private applyLook(badge: FabricGroup, unread: boolean) {
        const isDark = get(resolvedThemeStore) === 'dark';
        const objects = badge.getObjects();

        this.applyFill(objects[0], unread ? COMMENT_BADGE_UNREAD_FILL : COMMENT_BADGE_READ_FILL, isDark);
        this.applyFill(objects[1], unread ? COMMENT_BADGE_UNREAD_TEXT : COMMENT_BADGE_READ_TEXT, isDark);
    }

    private applyFill(obj: FabricObject, color: string, isDark: boolean) {
        obj.sourceFill = color;
        fabricManager.applyThemeColor(obj, isDark);
    }

    private updateBadgePosition(group: FabricGroup, badge: FabricGroup) {
        const center = group.getCenterPoint();
        const boundingRect = group.getBoundingRect();

        let offsetX: number = boundingRect.width / 2 - 10;
        let offsetY: number = -boundingRect.height / 2 + 10;

        if (group.getObjects()[0].type === 'rect') {
            offsetX += 20;
            offsetY -= 20;
        }

        badge.set({
            left: center.x + offsetX,
            top: center.y + offsetY,
        });
    }
}

export const commentBadgeManager = new CommentBadgeManager();
