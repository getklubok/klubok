// @vitest-environment jsdom
import { describe, it, expect, vi } from 'vitest';
import { ControlsManager, type ControlsManagerDependencies } from './ControlsManager';
import { FabricObject, type Transform, type TPointerEvent } from 'fabric/es';
import { canvasManager } from './CanvasManager';

function makeDeps(overrides: Partial<ControlsManagerDependencies> = {}): ControlsManagerDependencies {
    return {
        removeConnection: vi.fn().mockReturnValue(true),
        ...overrides,
    };
}

function makeFabricObj() {
    const obj = new FabricObject();
    obj.controls = {} as FabricObject['controls'];
    return obj;
}

describe('ControlsManager', () => {
    describe('setConnectionBaseControl', () => {
        it('удаляет 8 контролов и блокирует движение', () => {
            const manager = new ControlsManager(makeDeps());
            const obj = makeFabricObj();
            for (const name of ['mtr', 'ml', 'mr', 'mb', 'mt', 'tl', 'tr', 'bl', 'br']) {
                obj.controls[name] = {} as FabricObject['controls'][string];
            }

            manager.setConnectionBaseControl(obj);

            expect(Object.keys(obj.controls)).toEqual([]);
            expect(obj.lockMovementX).toBe(true);
            expect(obj.lockMovementY).toBe(true);
            expect(obj.hasBorders).toBe(true);
        });
    });

    describe('addConnectionDeleteControl', () => {
        it('добавляет connectionDeleteControl к объекту', () => {
            const deps = makeDeps();
            const manager = new ControlsManager(deps);
            const obj = makeFabricObj();

            manager.addConnectionDeleteControl(obj);

            expect(obj.controls.connectionDeleteControl).toBeDefined();
            expect(obj.controls.connectionDeleteControl.mouseUpHandler).toBeInstanceOf(Function);
            expect(obj.controls.connectionDeleteControl).toMatchObject({
                x: 0.5,
                y: -0.5,
                offsetX: 24,
                offsetY: -24,
                cursorStyle: 'pointer',
            });
        });

        it.each([true, false])('mouseUpHandler удаляет связь и возвращает %s', (expected) => {
            const removeConnection = vi.fn().mockReturnValue(expected);
            const manager = new ControlsManager({ removeConnection });
            const obj = makeFabricObj();
            manager.addConnectionDeleteControl(obj);

            const target = new FabricObject();
            const result = obj.controls.connectionDeleteControl.mouseUpHandler!(
                {} as TPointerEvent,
                { target } as Transform,
                0,
                0,
            );

            expect(removeConnection).toHaveBeenCalledWith(target);
            expect(result).toBe(expected);
        });
        it('render рисует иконку с сохранением/восстановлением контекста и поворотом', () => {
            const manager = new ControlsManager(makeDeps());
            const obj = makeFabricObj();
            obj.angle = 90;
            manager.addConnectionDeleteControl(obj);

            const ctx = {
                save: vi.fn(),
                translate: vi.fn(),
                rotate: vi.fn(),
                drawImage: vi.fn(),
                restore: vi.fn(),
            };

            obj.controls.connectionDeleteControl.render(ctx as unknown as CanvasRenderingContext2D, 10, 20, {}, obj);

            expect(ctx.save).toHaveBeenCalledTimes(1);
            expect(ctx.translate).toHaveBeenCalledWith(10, 20);
            expect(ctx.rotate).toHaveBeenCalledWith(Math.PI / 2);
            expect(ctx.drawImage).toHaveBeenCalledWith(expect.any(HTMLImageElement), -12, -12, 24, 24);
            expect(ctx.restore).toHaveBeenCalledTimes(1);
        });

        it('defaultDeps.removeConnection вызывает canvasManager.removeConnectionByObject', () => {
            const spy = vi.spyOn(canvasManager, 'removeConnectionByObject').mockReturnValue(true);
            const manager = new ControlsManager();
            const obj = makeFabricObj();
            manager.addConnectionDeleteControl(obj);
            const target = new FabricObject();

            const result = obj.controls.connectionDeleteControl.mouseUpHandler!(
                {} as TPointerEvent,
                { target } as Transform,
                0,
                0,
            );

            expect(spy).toHaveBeenCalledWith(target);
            expect(result).toBe(true);
        });
    });
});
