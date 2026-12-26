// @vitest-environment jsdom
import { describe, it, expect, vi } from 'vitest';

vi.mock('fabric/es', () => {
    class MockFabricGroup {
        name?: string;
        left = 0;
        top = 0;
        width = 0;
        height = 0;
        scaleX = 1;
        scaleY = 1;
        controls?: Record<string, unknown>;
        constructor(
            public items: unknown[],
            opts: { name?: string } = {},
        ) {
            this.name = opts.name;
            const first = items[0] as Record<string, unknown> | undefined;
            this.left = (first?.left as number | undefined) ?? 0;
            this.top = (first?.top as number | undefined) ?? 0;
            this.width = (first?.width as number | undefined) ?? 0;
            this.height = (first?.height as number | undefined) ?? 0;
            this.scaleX = (first?.scaleX as number | undefined) ?? 1;
            this.scaleY = (first?.scaleY as number | undefined) ?? 1;
        }
        set(props: Record<string, unknown>) {
            Object.assign(this, props);
        }
    }
    return {
        Canvas: class {},
        Group: MockFabricGroup,
        FabricObject: class {},
        IText: class {
            set() {}
        },
    };
});
vi.mock('./ShapeStoreManager', () => ({ shapeStoreManager: { getById: vi.fn(), update: vi.fn() } }));
vi.mock('./HistoryManager', () => ({ historyManager: { run: vi.fn((_name: string, fn: () => unknown) => fn()) } }));
import { TextEditorManager, type TextEditorManagerDependencies } from './TextEditorManager';
import { calcBoxLine, calcBoxText } from '../utils/calcBox';
import { shapeStoreManager } from './ShapeStoreManager';
import { historyManager } from './HistoryManager';
import type { ShapeElement } from '../stores';

function makeShape(overrides: Partial<ShapeElement> = {}): ShapeElement {
    return {
        id: 'shape-1',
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
        text: 'Текст',
        order: '',
        ...overrides,
    };
}

function makeDeps(overrides: Partial<TextEditorManagerDependencies> = {}): TextEditorManagerDependencies {
    return {
        getById: () => undefined,
        update: vi.fn(),
        runHistory: (_name, fn) => fn(),
        ...overrides,
    };
}

function makeCanvas() {
    return {
        setActiveObject: vi.fn(),
        remove: vi.fn(),
        add: vi.fn(),
        insertAt: vi.fn(),
        getObjects: vi.fn(() => []),
        requestRenderAll: vi.fn(),
    } as unknown as import('fabric/es').Canvas;
}

function makeGroupItems() {
    const rect = { type: 'rect' } as unknown as import('fabric/es').FabricObject;
    const text = {
        type: 'i-text',
        enterEditing: vi.fn(),
        selectAll: vi.fn(),
        text: 'hello',
        set: vi.fn(),
        on: vi.fn(),
    } as unknown as import('fabric/es').IText;
    return [rect, text] as [import('fabric/es').FabricObject, import('fabric/es').IText];
}

function makeGroup(name = 'grp-1', items?: import('fabric/es').FabricObject[]) {
    const groupItems = items ?? makeGroupItems();
    return {
        name,
        type: 'group',
        getObjects: () => groupItems,
        _objects: groupItems,
    } as unknown as import('fabric/es').Group;
}

describe('TextEditorManager', () => {
    describe('startEditing', () => {
        it('возвращает false если canvas не задан', () => {
            const deps = makeDeps();
            const manager = new TextEditorManager(deps);

            const result = manager.startEditing(makeGroup());

            expect(result).toBe(false);
        });

        it('возвращает false если group не group type', () => {
            const deps = makeDeps();
            const manager = new TextEditorManager(deps);
            manager.setCanvas(makeCanvas());

            const group = makeGroup();
            group.type = 'rect';

            expect(manager.startEditing(group)).toBe(false);
        });

        it('возвращает false для группы без name', () => {
            const deps = makeDeps();
            const manager = new TextEditorManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);

            expect(manager.startEditing(makeGroup(''))).toBe(false);
            expect(manager.isEditing).toBe(false);
            expect(canvas.remove).not.toHaveBeenCalled();
        });

        it('вызывает setActiveObject и enterEditing на тексте', () => {
            const deps = makeDeps();
            const manager = new TextEditorManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            const items = makeGroupItems();
            const group = makeGroup('grp-1', items);

            manager.startEditing(group);

            expect(canvas.setActiveObject).toHaveBeenCalledWith(items[1]);
            expect(items[1].enterEditing).toHaveBeenCalled();
            expect(items[1].selectAll).toHaveBeenCalled();
        });

        it('удаляет группу и добавляет объекты на canvas', () => {
            const deps = makeDeps();
            const manager = new TextEditorManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            const items = makeGroupItems();
            const group = makeGroup('grp-1', items);

            manager.startEditing(group);

            expect(canvas.remove).toHaveBeenCalledWith(group);
            expect(canvas.add).toHaveBeenCalledTimes(2);
            expect(canvas.add).toHaveBeenCalledWith(items[0]);
            expect(canvas.add).toHaveBeenCalledWith(items[1]);
        });

        it('возвращает true при успехе', () => {
            const deps = makeDeps();
            const manager = new TextEditorManager(deps);
            manager.setCanvas(makeCanvas());

            expect(manager.startEditing(makeGroup())).toBe(true);
        });

        it('возвращает false для image и не начинает редактирование', () => {
            const deps = makeDeps();
            const manager = new TextEditorManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            const items = makeGroupItems();
            const group = Object.assign(makeGroup('grp-1', items), { shapeType: 'image' });

            expect(manager.startEditing(group)).toBe(false);
            expect(manager.isEditing).toBe(false);
            expect(canvas.setActiveObject).not.toHaveBeenCalled();
            expect(canvas.remove).not.toHaveBeenCalled();
            expect(items[1].enterEditing).not.toHaveBeenCalled();
        });

        it('isEditing становится true после startEditing и false после finishEditing', () => {
            const deps = makeDeps();
            const manager = new TextEditorManager(deps);
            manager.setCanvas(makeCanvas());

            expect(manager.isEditing).toBe(false);
            manager.startEditing(makeGroup());
            expect(manager.isEditing).toBe(true);
            manager.finishEditing();
            expect(manager.isEditing).toBe(false);
        });

        it('при изменении числа строк box пересчитывает разделитель, позицию текста и рендерит', () => {
            const deps = makeDeps();
            const manager = new TextEditorManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);

            const rect = { type: 'rect' } as unknown as import('fabric/es').FabricObject;
            const requestRenderAll = vi.fn();
            const text = {
                type: 'i-text',
                enterEditing: vi.fn(),
                selectAll: vi.fn(),
                text: 'hello',
                width: 40,
                height: 20,
                scaleX: 1,
                set: vi.fn(),
                on: vi.fn(),
                canvas: { requestRenderAll },
            };
            const separator = { type: 'polyline', set: vi.fn() };
            const items = [rect, text, separator];
            const group = {
                name: 'grp-box',
                type: 'group',
                shapeType: 'box',
                width: 200,
                height: 120,
                left: 0,
                top: 0,
                scaleX: 1,
                scaleY: 1,
                controls: {},
                _objects: items,
                getObjects: () => items,
            } as unknown as import('fabric/es').Group;

            manager.startEditing(group);

            expect(text.on).toHaveBeenCalledWith('changed', expect.any(Function));
            const handler = text.on.mock.calls[0][1] as () => void;
            text.text = 'line1\nline2';
            handler();

            expect(separator.set).toHaveBeenCalledWith({
                points: calcBoxLine(200, 120, 'line1\nline2'),
            });
            expect(text.set).toHaveBeenCalledWith({ top: calcBoxText(120, 20) });
            expect(text.set).toHaveBeenCalledWith({ textAlign: 'center', left: 0 });
            expect(requestRenderAll).toHaveBeenCalled();
        });

        it('при той же длине текста не пересчитывает разделитель, но применяет выравнивание', () => {
            const deps = makeDeps({
                getById: () => makeShape({ id: 'grp-box', type: 'box', width: 200, textAlign: 'right' }),
            });
            const manager = new TextEditorManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);

            const rect = { type: 'rect' } as unknown as import('fabric/es').FabricObject;
            const requestRenderAll = vi.fn();
            const text = {
                type: 'i-text',
                enterEditing: vi.fn(),
                selectAll: vi.fn(),
                text: 'hello',
                width: 40,
                height: 20,
                scaleX: 1,
                set: vi.fn(),
                on: vi.fn(),
                canvas: { requestRenderAll },
            };
            const separator = { type: 'polyline', set: vi.fn() };
            const items = [rect, text, separator];
            const group = {
                name: 'grp-box',
                type: 'group',
                shapeType: 'box',
                width: 200,
                height: 120,
                left: 0,
                top: 0,
                scaleX: 1,
                scaleY: 1,
                controls: {},
                _objects: items,
                getObjects: () => items,
            } as unknown as import('fabric/es').Group;

            manager.startEditing(group);
            const handler = text.on.mock.calls[0][1] as () => void;
            text.text = 'world';
            handler();

            expect(separator.set).not.toHaveBeenCalled();
            expect(text.set).toHaveBeenCalledWith({ textAlign: 'right', left: 70 });
            expect(requestRenderAll).toHaveBeenCalled();
        });

        it('для не-box при изменении числа строк ставит текст на top 0 и применяет выравнивание', () => {
            const deps = makeDeps({
                getById: () => makeShape({ id: 'grp-text', type: 'text', width: 200, textAlign: 'right' }),
            });
            const manager = new TextEditorManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);

            const rect = { type: 'rect' } as unknown as import('fabric/es').FabricObject;
            const requestRenderAll = vi.fn();
            const text = {
                type: 'i-text',
                enterEditing: vi.fn(),
                selectAll: vi.fn(),
                text: 'hello',
                width: 40,
                height: 20,
                scaleX: 1,
                set: vi.fn(),
                on: vi.fn(),
                canvas: { requestRenderAll },
            };
            const items = [rect, text];
            const group = {
                name: 'grp-text',
                type: 'group',
                shapeType: 'text',
                width: 200,
                height: 120,
                left: 0,
                top: 0,
                scaleX: 1,
                scaleY: 1,
                controls: {},
                _objects: items,
                getObjects: () => items,
            } as unknown as import('fabric/es').Group;

            manager.startEditing(group);
            const handler = text.on.mock.calls[0][1] as () => void;
            text.text = 'line1\nline2';
            handler();

            expect(text.set).toHaveBeenCalledWith({ top: 0 });
            expect(text.set).toHaveBeenCalledWith({ textAlign: 'right', left: 80 });
            expect(requestRenderAll).toHaveBeenCalled();
        });
    });

    describe('finishEditing', () => {
        it('ничего не делает если canvas не задан', () => {
            const deps = makeDeps();
            const manager = new TextEditorManager(deps);

            manager.finishEditing();

            expect(deps.update).not.toHaveBeenCalled();
        });

        it('ничего не делает если editing не начат', () => {
            const deps = makeDeps();
            const manager = new TextEditorManager(deps);
            manager.setCanvas(makeCanvas());

            manager.finishEditing();

            expect(deps.update).not.toHaveBeenCalled();
        });

        it('вызывает update для shape если shape и fabricGroup существуют', () => {
            const shape = makeShape({
                id: 's1',
                text: 'old',
                fabricGroup: {} as ShapeElement['fabricGroup'],
            });
            const deps = makeDeps({
                getById: () => shape,
                update: vi.fn(),
            });
            const manager = new TextEditorManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            const items = makeGroupItems();
            const group = makeGroup('s1', items);

            manager.startEditing(group);
            manager.finishEditing();

            expect(deps.update).toHaveBeenCalledWith(expect.objectContaining({ id: 's1', text: 'hello' }));
        });

        it('подставляет дефолтный текст при пустой строке', () => {
            const shape = makeShape({
                id: 's1',
                text: 'old',
                fabricGroup: {} as ShapeElement['fabricGroup'],
            });
            const deps = makeDeps({
                getById: () => shape,
                update: vi.fn(),
            });
            const manager = new TextEditorManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            const items = makeGroupItems();
            items[1].text = '';
            const group = makeGroup('s1', items);

            manager.startEditing(group);
            manager.finishEditing();

            expect(deps.update).toHaveBeenCalledWith(expect.objectContaining({ id: 's1', text: 'Текст' }));
        });

        it('подставляет дефолтный текст если текст состоит только из пробелов', () => {
            const shape = makeShape({
                id: 's1',
                text: 'old',
                fabricGroup: {} as ShapeElement['fabricGroup'],
            });
            const deps = makeDeps({
                getById: () => shape,
                update: vi.fn(),
            });
            const manager = new TextEditorManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            const items = makeGroupItems();
            items[1].text = '   ';
            const group = makeGroup('s1', items);

            manager.startEditing(group);
            manager.finishEditing();

            expect(deps.update).toHaveBeenCalledWith(expect.objectContaining({ id: 's1', text: 'Текст' }));
        });

        it('обрезает пробелы по краям текста', () => {
            const shape = makeShape({
                id: 's1',
                text: 'old',
                fabricGroup: {} as ShapeElement['fabricGroup'],
            });
            const deps = makeDeps({
                getById: () => shape,
                update: vi.fn(),
            });
            const manager = new TextEditorManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            const items = makeGroupItems();
            items[1].text = '  hello  ';
            const group = makeGroup('s1', items);

            manager.startEditing(group);
            manager.finishEditing();

            expect(deps.update).toHaveBeenCalledWith(expect.objectContaining({ id: 's1', text: 'hello' }));
        });

        it('не вызывает update если fabricGroup отсутствует', () => {
            const shape = makeShape({ id: 's1' }); // нет fabricGroup
            const deps = makeDeps({
                getById: () => shape,
                update: vi.fn(),
            });
            const manager = new TextEditorManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            const items = makeGroupItems();
            const group = makeGroup('s1', items);

            manager.startEditing(group);
            manager.finishEditing();

            expect(deps.update).not.toHaveBeenCalled();
        });

        it('сбрасывает состояние после finishEditing', () => {
            const deps = makeDeps();
            const manager = new TextEditorManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            const items = makeGroupItems();
            const group = makeGroup('grp-1', items);

            manager.startEditing(group);
            manager.finishEditing();

            vi.clearAllMocks();
            manager.finishEditing();

            expect(canvas.add).not.toHaveBeenCalled();
        });

        it('возвращает группу на исходную позицию в z-order после редактирования', () => {
            const deps = makeDeps();
            const manager = new TextEditorManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            const items = makeGroupItems();
            const group = makeGroup('grp-1', items);
            const under = { name: 'under' } as unknown as import('fabric/es').FabricObject;
            const over = { name: 'over' } as unknown as import('fabric/es').FabricObject;
            vi.mocked(canvas.getObjects).mockReturnValue([under, group, over]);

            manager.startEditing(group);
            manager.finishEditing();

            expect(canvas.insertAt).toHaveBeenCalledWith(
                1,
                expect.objectContaining({ name: 'grp-1', order: undefined }),
            );
            expect(canvas.add).not.toHaveBeenCalledWith(expect.objectContaining({ name: 'grp-1' }));
        });

        it('переносит shapeType, order и цвета контролов в новую группу', () => {
            const deps = makeDeps();
            const manager = new TextEditorManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            const items = makeGroupItems();
            const group = makeGroup('grp-1', items);
            Object.assign(group, {
                shapeType: 'box',
                order: 'a1',
                borderColor: '#333',
                cornerColor: '#333',
                cornerStrokeColor: '#333',
            });

            manager.startEditing(group);
            manager.finishEditing();

            expect(canvas.add).toHaveBeenCalledWith(
                expect.objectContaining({
                    name: 'grp-1',
                    shapeType: 'box',
                    order: 'a1',
                    borderColor: '#333',
                    cornerColor: '#333',
                    cornerStrokeColor: '#333',
                }),
            );
        });

        it('переносит геометрию и controls, сохраняет всю фигуру через историю text-edit и удаляет items', () => {
            const items = makeGroupItems();
            Object.assign(items[0], { left: 10, top: 20, width: 120, height: 80, scaleX: 1, scaleY: 1 });
            items[1].text = 'hello';
            const controls = { ml: {} } as unknown as import('fabric/es').Group['controls'];
            const group = makeGroup('s1', items);
            Object.assign(group, {
                left: 10,
                top: 20,
                width: 120,
                height: 80,
                scaleX: 1,
                scaleY: 1,
                controls,
                shapeType: 'box',
                order: 'a1',
                borderColor: '#333',
                cornerColor: '#333',
                cornerStrokeColor: '#333',
            });
            const shape = makeShape({
                id: 's1',
                type: 'box',
                text: 'old',
                order: 'a1',
                fabricGroup: group,
            });
            const update = vi.fn();
            const runHistoryMock = vi.fn();
            const runHistory: TextEditorManagerDependencies['runHistory'] = (name, fn) => {
                runHistoryMock(name, fn);
                return fn();
            };
            const deps = makeDeps({
                getById: () => shape,
                update,
                runHistory,
            });
            const manager = new TextEditorManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);

            manager.startEditing(group);
            manager.finishEditing();

            expect(runHistoryMock).toHaveBeenCalledWith('text-edit', expect.any(Function));
            expect(update).toHaveBeenCalledTimes(1);
            const updatedShape = update.mock.calls[0][0] as ShapeElement;
            const newGroup = updatedShape.fabricGroup!;
            expect(updatedShape).toEqual({
                ...shape,
                left: 10,
                top: 20,
                width: 120,
                height: 80,
                scaleX: 1,
                scaleY: 1,
                text: 'hello',
                fabricGroup: newGroup,
            });
            expect(newGroup.name).toBe('s1');
            expect(newGroup.controls).toBe(controls);
            expect(newGroup).toMatchObject({
                shapeType: 'box',
                order: 'a1',
                borderColor: '#333',
                cornerColor: '#333',
                cornerStrokeColor: '#333',
            });
            expect(canvas.remove).toHaveBeenCalledWith(items[0]);
            expect(canvas.remove).toHaveBeenCalledWith(items[1]);
        });
    });
    describe('defaultDeps и защитные ветки', () => {
        it('smoke: использует shapeStoreManager и historyManager по умолчанию', () => {
            vi.clearAllMocks();
            vi.mocked(shapeStoreManager.getById).mockReturnValue(
                makeShape({ id: 's1', text: 'old', fabricGroup: {} as ShapeElement['fabricGroup'] }),
            );
            const manager = new TextEditorManager();
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            const group = makeGroup('s1', makeGroupItems());

            manager.startEditing(group);
            expect(shapeStoreManager.getById).toHaveBeenCalledWith('s1');

            manager.finishEditing();
            expect(historyManager.run).toHaveBeenCalledWith('text-edit', expect.any(Function));
            expect(shapeStoreManager.update).toHaveBeenCalledWith(expect.objectContaining({ id: 's1', text: 'hello' }));
        });

        it('обработчик изменений поддерживает пустой текст и box-пересчёт', () => {
            const deps = makeDeps({
                getById: () => makeShape({ id: 'grp-box', type: 'box', width: 200, textAlign: 'center' }),
            });
            const manager = new TextEditorManager(deps);
            manager.setCanvas(makeCanvas());
            const rect = { type: 'rect' } as unknown as import('fabric/es').FabricObject;
            const requestRenderAll = vi.fn();
            const text = {
                type: 'i-text',
                enterEditing: vi.fn(),
                selectAll: vi.fn(),
                text: 'a\nb',
                width: 40,
                height: 20,
                scaleX: 1,
                set: vi.fn(),
                on: vi.fn(),
                canvas: { requestRenderAll },
            };
            const separator = { type: 'polyline', set: vi.fn() };
            const items = [rect, text, separator];
            const group = {
                name: 'grp-box',
                type: 'group',
                shapeType: 'box',
                width: 200,
                height: 120,
                left: 0,
                top: 0,
                scaleX: 1,
                scaleY: 1,
                controls: {},
                _objects: items,
                getObjects: () => items,
            } as unknown as import('fabric/es').Group;

            manager.startEditing(group);
            const handler = text.on.mock.calls[0][1] as () => void;
            text.text = '';
            handler();

            expect(separator.set).toHaveBeenCalledWith({ points: calcBoxLine(200, 120, '') });
            expect(text.set).toHaveBeenCalledWith({ top: calcBoxText(120, 20) });
            expect(requestRenderAll).toHaveBeenCalled();
        });

        it('использует fallback пустого name и не падает без groupParams', () => {
            const getById = vi.fn().mockReturnValue(undefined);
            const manager = new TextEditorManager(makeDeps({ getById }));
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            let reads = 0;
            const items = makeGroupItems();
            const group = {
                type: 'group',
                shapeType: 'square',
                left: 0,
                top: 0,
                width: 100,
                height: 100,
                scaleX: 1,
                scaleY: 1,
                controls: {},
                _objects: items,
                getObjects: () => items,
            } as unknown as import('fabric/es').Group;
            Object.defineProperty(group, 'name', {
                get: () => (++reads <= 2 ? 'grp-1' : ''),
            });

            expect(manager.startEditing(group)).toBe(true);
            expect(getById).toHaveBeenCalledWith('');
            expect(manager.isEditing).toBe(true);
        });

        it('finishEditing без groupParams добавляет группу без переноса параметров', () => {
            const deps = makeDeps();
            const manager = new TextEditorManager(deps);
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            manager.startEditing(makeGroup('grp-1', makeGroupItems()));
            (manager as unknown as { groupParams: unknown }).groupParams = null;

            manager.finishEditing();

            expect(canvas.add).toHaveBeenCalled();
            expect(manager.isEditing).toBe(false);
        });

        it('finishEditing не падает, если groupItems сброшены', () => {
            const manager = new TextEditorManager(makeDeps());
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            manager.startEditing(makeGroup('grp-1', makeGroupItems()));
            (manager as unknown as { groupItems: unknown }).groupItems = null;
            vi.mocked(canvas.add).mockClear();

            expect(() => manager.finishEditing()).not.toThrow();
            expect(canvas.add).not.toHaveBeenCalled();
        });

        it('finishEditing ничего не делает без имени группы', () => {
            const manager = new TextEditorManager(makeDeps());
            const canvas = makeCanvas();
            manager.setCanvas(canvas);
            manager.startEditing(makeGroup('grp-1', makeGroupItems()));
            (manager as unknown as { groupName: string | null }).groupName = null;
            vi.mocked(canvas.add).mockClear();

            expect(() => manager.finishEditing()).not.toThrow();
            expect(canvas.add).not.toHaveBeenCalled();
        });
    });
});
