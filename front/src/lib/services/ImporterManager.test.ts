// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { ImporterManager } from './ImporterManager';
import type { DiagramJson, ShapeJson } from '../types';

const { mockUlid, mockApi, mockLogger, mockAlert } = vi.hoisted(() => ({
    mockUlid: vi.fn(),
    mockApi: {
        diagramService: {
            diagramImport: vi.fn(),
        },
    },
    mockLogger: {
        mustError: vi.fn(),
    },
    mockAlert: vi.fn(),
}));

vi.mock('ulid', () => ({
    ulid: mockUlid,
}));

vi.mock('../Api', () => ({
    api: mockApi,
}));

vi.mock('./logger', () => ({
    default: mockLogger,
}));

vi.mock('../utils/alert', () => ({
    alert: mockAlert,
}));

function makeFile(content: string): File {
    return new File([content], 'test.klubok', { type: 'application/json' });
}

function makeValidDiagramJson(overrides: Partial<DiagramJson> = {}): DiagramJson {
    return {
        source: 'https://github.com/getklubok/klubok',
        type: 'klubok',
        version: 1,
        title: 'Test Diagram',
        shapes: [
            {
                id: 1,
                type: 'square',
                left: 0,
                top: 0,
                width: 100,
                height: 100,
                fill: '#fff',
                stroke: '#000',
                text: '',
                order: '',
            },
            {
                id: 2,
                type: 'ellipse',
                left: 200,
                top: 0,
                width: 80,
                height: 80,
                fill: '#000',
                stroke: '#fff',
                text: 'Hello',
                order: '1',
            },
        ],
        connections: [[1, 2]],
        ...overrides,
    };
}

function makeShapeJson(overrides: Partial<ShapeJson> = {}): ShapeJson {
    return {
        id: 1,
        type: 'square',
        left: 0,
        top: 0,
        width: 100,
        height: 100,
        fill: '#fff',
        stroke: '#000',
        text: '',
        order: '',
        ...overrides,
    };
}

describe('ImporterManager', () => {
    let manager: ImporterManager;
    let originalLocation: Location;

    beforeEach(() => {
        vi.clearAllMocks();
        manager = new ImporterManager();

        originalLocation = window.location;
        delete (window as unknown as { location: unknown }).location;
        (window as unknown as { location: { hash: string } }).location = { hash: '' } as Location;

        mockUlid.mockReturnValue('new-id-1');
    });

    afterEach(() => {
        (window as unknown as { location: Location }).location = originalLocation;
    });

    describe('fromFile', () => {
        it('успешно импортирует валидный файл', async () => {
            const diagramData = makeValidDiagramJson();
            const file = makeFile(JSON.stringify(diagramData));

            mockUlid.mockReturnValueOnce('ulid-1').mockReturnValueOnce('ulid-2');
            mockApi.diagramService.diagramImport.mockResolvedValue({
                diagram: { id: 'diag-1' },
            });

            await manager.fromFile(file);

            expect(mockApi.diagramService.diagramImport).toHaveBeenCalledWith({
                title: 'Test Diagram',
                shapes: [
                    {
                        id: 'ulid-1',
                        tp: 'S',
                        l: 0,
                        t: 0,
                        sx: 1,
                        sy: 1,
                        w: 100,
                        h: 100,
                        fc: '#fff',
                        sc: '#000',
                        txt: '',
                        ta: 'center',
                        o: '',
                    },
                    {
                        id: 'ulid-2',
                        tp: 'E',
                        l: 200,
                        t: 0,
                        sx: 1,
                        sy: 1,
                        w: 80,
                        h: 80,
                        fc: '#000',
                        sc: '#fff',
                        txt: 'Hello',
                        ta: 'center',
                        o: '1',
                    },
                ],
                connections: [{ fid: 'ulid-1', tid: 'ulid-2' }],
            });
            expect(window.location.hash).toBe('/diagrams/diag-1');
        });

        it('ждёт завершения запроса импорта', async () => {
            let resolveImport!: (value: unknown) => void;
            mockApi.diagramService.diagramImport.mockReturnValue(
                new Promise((resolve) => {
                    resolveImport = resolve;
                }),
            );
            const file = makeFile(JSON.stringify(makeValidDiagramJson()));

            let settled = false;
            const fromFilePromise = manager.fromFile(file).then(() => {
                settled = true;
            });

            // FileReader асинхронен: дожидаемся, пока запрос уйдёт на сервер
            await vi.waitFor(() => expect(mockApi.diagramService.diagramImport).toHaveBeenCalled());
            expect(settled).toBe(false);
            expect(window.location.hash).toBe('');

            resolveImport({ diagram: { id: 'diag-1' } });
            await fromFilePromise;

            expect(settled).toBe(true);
            expect(window.location.hash).toBe('/diagrams/diag-1');
        });

        it('выбрасывает ошибку при невалидном source', async () => {
            const diagramData = makeValidDiagramJson({ source: 'invalid' });
            const file = makeFile(JSON.stringify(diagramData));

            await expect(manager.fromFile(file)).rejects.toThrow('Invalid file format');
            expect(mockLogger.mustError).toHaveBeenCalled();
        });

        it('выбрасывает ошибку при невалидном type', async () => {
            const diagramData = makeValidDiagramJson({ type: 'invalid' });
            const file = makeFile(JSON.stringify(diagramData));

            await expect(manager.fromFile(file)).rejects.toThrow('Invalid file format');
            expect(mockLogger.mustError).toHaveBeenCalled();
        });

        it('выбрасывает ошибку при невалидном JSON', async () => {
            const file = makeFile('invalid json');

            await expect(manager.fromFile(file)).rejects.toThrow();
            expect(mockLogger.mustError).toHaveBeenCalled();
        });

        it('отклоняет промис при ошибке чтения файла', async () => {
            const readSpy = vi.spyOn(FileReader.prototype, 'readAsText').mockImplementation(function (
                this: FileReader,
            ) {
                this.onerror?.(new ProgressEvent('error') as ProgressEvent<FileReader>);
            });

            try {
                await expect(manager.fromFile(makeFile('{}'))).rejects.toThrow('Failed to read file');
            } finally {
                readSpy.mockRestore();
            }
        });
    });

    describe('importData', () => {
        it('создаёт новые ID для фигур через ulid', async () => {
            const diagramData = makeValidDiagramJson({
                shapes: [makeShapeJson({ id: 1 }), makeShapeJson({ id: 2 })],
            });
            const file = makeFile(JSON.stringify(diagramData));

            mockUlid.mockReturnValueOnce('ulid-1').mockReturnValueOnce('ulid-2');
            mockApi.diagramService.diagramImport.mockResolvedValue({
                diagram: { id: 'diag-1' },
            });

            await manager.fromFile(file);

            expect(mockUlid).toHaveBeenCalledTimes(2);
            const request = mockApi.diagramService.diagramImport.mock.calls[0][0];
            expect(request.shapes.map((shape: { id: string }) => shape.id)).toEqual(['ulid-1', 'ulid-2']);
        });

        it('маппит соединения с использованием ID map', async () => {
            const diagramData = makeValidDiagramJson({
                shapes: [makeShapeJson({ id: 10 }), makeShapeJson({ id: 20 })],
                connections: [[10, 20]],
            });
            const file = makeFile(JSON.stringify(diagramData));

            mockUlid.mockReturnValueOnce('new-10').mockReturnValueOnce('new-20');
            mockApi.diagramService.diagramImport.mockResolvedValue({
                diagram: { id: 'diag-1' },
            });

            await manager.fromFile(file);

            expect(mockApi.diagramService.diagramImport).toHaveBeenCalledWith(
                expect.objectContaining({
                    connections: [{ fid: 'new-10', tid: 'new-20' }],
                }),
            );
        });

        it('пропускает соединения с отсутствующими ID в карте', async () => {
            const diagramData = makeValidDiagramJson({
                shapes: [makeShapeJson({ id: 1 })],
                connections: [[1, 999]],
            });
            const file = makeFile(JSON.stringify(diagramData));

            mockApi.diagramService.diagramImport.mockResolvedValue({
                diagram: { id: 'diag-1' },
            });

            await manager.fromFile(file);

            expect(mockApi.diagramService.diagramImport).toHaveBeenCalledWith(
                expect.objectContaining({
                    connections: [],
                }),
            );
        });

        it('работает без фигур', async () => {
            const diagramData = makeValidDiagramJson({ shapes: [], connections: [] });
            const file = makeFile(JSON.stringify(diagramData));

            mockApi.diagramService.diagramImport.mockResolvedValue({
                diagram: { id: 'diag-1' },
            });

            await manager.fromFile(file);

            expect(mockApi.diagramService.diagramImport).toHaveBeenCalledWith({
                title: 'Test Diagram',
                shapes: [],
                connections: [],
            });
        });

        it('работает без соединений', async () => {
            const diagramData = makeValidDiagramJson({ connections: [] });
            const file = makeFile(JSON.stringify(diagramData));

            mockApi.diagramService.diagramImport.mockResolvedValue({
                diagram: { id: 'diag-1' },
            });

            await manager.fromFile(file);

            expect(mockApi.diagramService.diagramImport).toHaveBeenCalledWith(
                expect.objectContaining({
                    connections: [],
                }),
            );
        });

        it.each<{ name: string; data: DiagramJson }>([
            {
                name: 'отсутствуют shapes и connections',
                data: (() => {
                    const data = makeValidDiagramJson();
                    delete (data as Partial<DiagramJson>).shapes;
                    delete (data as Partial<DiagramJson>).connections;
                    return data;
                })(),
            },
            {
                name: 'shapes и connections — не массивы',
                data: makeValidDiagramJson({
                    shapes: {} as unknown as ShapeJson[],
                    connections: 'bad' as unknown as [number, number][],
                }),
            },
        ])('$name — импортирует с пустыми массивами', async ({ data }) => {
            mockApi.diagramService.diagramImport.mockResolvedValue({
                diagram: { id: 'diag-1' },
            });

            await manager.fromFile(makeFile(JSON.stringify(data)));

            expect(mockApi.diagramService.diagramImport).toHaveBeenCalledWith({
                title: 'Test Diagram',
                shapes: [],
                connections: [],
            });
        });

        it('показывает alert при ошибке API', async () => {
            const diagramData = makeValidDiagramJson();
            const file = makeFile(JSON.stringify(diagramData));

            mockApi.diagramService.diagramImport.mockRejectedValue({
                response: { data: { message: 'Import failed' } },
            });

            await manager.fromFile(file);

            expect(mockAlert).toHaveBeenCalledWith({
                title: 'Ошибка импортирования диаграммы',
                message: 'Import failed',
                type: 'error',
            });
        });

        it('использует message из Error при ошибке API без response.data', async () => {
            const diagramData = makeValidDiagramJson();
            const file = makeFile(JSON.stringify(diagramData));

            mockApi.diagramService.diagramImport.mockRejectedValue(new Error('Network error'));

            await manager.fromFile(file);

            expect(mockAlert).toHaveBeenCalledWith({
                title: 'Ошибка импортирования диаграммы',
                message: 'Network error',
                type: 'error',
            });
        });

        it('при ошибке API резолвится, показывает alert и не меняет hash', async () => {
            const diagramData = makeValidDiagramJson();
            const file = makeFile(JSON.stringify(diagramData));

            mockApi.diagramService.diagramImport.mockRejectedValue(new Error('error'));

            await expect(manager.fromFile(file)).resolves.toBeUndefined();

            expect(mockAlert).toHaveBeenCalledWith({
                title: 'Ошибка импортирования диаграммы',
                message: 'error',
                type: 'error',
            });
            expect(window.location.hash).toBe('');
        });
    });
});
