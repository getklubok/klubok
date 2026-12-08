// @vitest-environment jsdom
import { describe, it, expect, vi } from 'vitest';
import { ControlsManager, type ControlsManagerDependencies } from './ControlsManager';
import { FabricObject, type Transform, type TPointerEvent } from 'fabric/es';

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
    describe('addConnectionDeleteControl', () => {
        it('добавляет connectionDeleteControl к объекту', () => {
            const deps = makeDeps();
            const manager = new ControlsManager(deps);
            const obj = makeFabricObj();

            manager.addConnectionDeleteControl(obj);

            expect(obj.controls.connectionDeleteControl).toBeDefined();
            expect(obj.controls.connectionDeleteControl.mouseUpHandler).toBeInstanceOf(Function);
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
    });
});
