import { describe, it, expect } from 'vitest';
import {
    mapShapeToApi,
    mapShapeFromApi,
    mapConnectionToApi,
    mapConnectionFromApi,
    mapTypeToApi,
    mapShapeJsonToApi,
} from './mapper';
import type { ShapeElement, ConnectionElement } from '../stores';
import type { DiagramShape, DiagramConnection } from '../ApiSpec';
import type { ShapeJson } from '../types';

const baseShape: ShapeElement = {
    id: '01ABC',
    type: 'square',
    left: 10,
    top: 20,
    width: 100,
    height: 60,
    fill: '#FF0000',
    stroke: '#000000',
    strokeWidth: 2,
    scaleX: 1.5,
    scaleY: 0.5,
    text: 'hello',
    textAlign: 'center',
    order: 'a1',
};

const baseApi: DiagramShape = {
    id: '01ABC',
    tp: 'S',
    l: 10,
    t: 20,
    w: 100,
    h: 60,
    sx: 1.5,
    sy: 0.5,
    fc: '#FF0000',
    sc: '#000000',
    txt: 'hello',
    ta: 'center',
    o: 'a1',
};

describe('mapper', () => {
    it.each<{ type: string; tp: 'S' | 'E' | 'D' | 'B' | 'T' | 'I' }>([
        { type: 'square', tp: 'S' },
        { type: 'ellipse', tp: 'E' },
        { type: 'diamond', tp: 'D' },
        { type: 'box', tp: 'B' },
        { type: 'text', tp: 'T' },
        { type: 'image', tp: 'I' },
    ])('mapTypeToApi: $type → $tp и mapShapeToApi/FromApi используют маппинг', ({ type, tp }) => {
        expect(mapTypeToApi(type)).toBe(tp);

        const shape = { ...baseShape, type, textAlign: undefined } as ShapeElement;
        const api = mapShapeToApi(shape);
        expect(api).toMatchObject({
            id: '01ABC',
            tp,
            l: 10,
            t: 20,
            w: 100,
            h: 60,
            sx: 1.5,
            sy: 0.5,
            fc: '#FF0000',
            sc: '#000000',
            txt: type === 'image' ? 'i' : 'hello',
            ta: 'center',
            o: 'a1',
        });
        if (type === 'image') expect(api.txt).toBe('i');
        if (type !== 'image') expect(api).not.toHaveProperty('img');

        const mapped = mapShapeFromApi({ ...api, ta: undefined });
        expect(mapped).toMatchObject({
            id: '01ABC',
            type,
            left: 10,
            top: 20,
            width: 100,
            height: 60,
            fill: '#FF0000',
            stroke: '#000000',
            strokeWidth: 1,
            scaleX: 1.5,
            scaleY: 0.5,
            text: type === 'image' ? 'i' : 'hello',
            textAlign: 'center',
            order: 'a1',
        });
        if (type === 'ellipse') expect(mapped).toMatchObject({ rx: 50, ry: 30 });
        if (type === 'image') expect(mapped).toMatchObject({ img: '' });
        else expect(mapped).not.toHaveProperty('img');
    });

    it('mapShapeToApi: image отправляет только img без preview и подставляет текст', () => {
        const shape: ShapeElement = {
            ...baseShape,
            type: 'image',
            text: '',
            img: '01IMAGE',
            pv: 'data:image/jpeg;base64,AAAA',
        };

        const result = mapShapeToApi(shape);

        expect(result).toMatchObject({ tp: 'I', txt: 'i', img: '01IMAGE' });
        expect(result.pv).toBeUndefined();
    });

    it('mapShapeToApi/FromApi/Json: textAlign right сохраняется, неизвестный тип бросает ошибку', () => {
        const shape = { ...baseShape, textAlign: 'right' as const };
        expect(mapShapeToApi(shape).ta).toBe('right');
        expect(mapShapeFromApi({ ...baseApi, ta: 'right' }).textAlign).toBe('right');
        expect(
            mapShapeJsonToApi('new-id', { ...(baseShape as unknown as ShapeJson), id: 1, textAlign: 'right' }).ta,
        ).toBe('right');

        expect(() => mapShapeToApi({ ...baseShape, type: 'unknown' as ShapeElement['type'] })).toThrow(
            'Unknown shape type',
        );
        expect(() => mapTypeToApi('unknown')).toThrow('Unknown shape type');
        expect(() => mapShapeFromApi({ ...baseApi, tp: 'X' as DiagramShape['tp'] })).toThrow('Unknown shape type');
        expect(() =>
            mapShapeJsonToApi('new-id', {
                ...(baseShape as unknown as ShapeJson),
                type: 'unknown' as ShapeJson['type'],
            }),
        ).toThrow('Unknown shape type');
    });

    it('mapShapeFromApi: image с pv сохраняет preview, из image без pv получается пустой img', () => {
        const withPreview = mapShapeFromApi({ ...baseApi, tp: 'I', img: '01IMAGE', pv: 'pv-data' });
        expect(withPreview).toMatchObject({ type: 'image', img: '01IMAGE', pv: 'pv-data' });

        const withoutPreview = mapShapeFromApi({ ...baseApi, tp: 'I' });
        expect(withoutPreview).toMatchObject({ type: 'image', img: '' });
        expect(withoutPreview).not.toHaveProperty('pv');
    });

    it('mapShapeJsonToApi: переносит поля и подставляет scale=1, textAlign=center', () => {
        const shapeJson: ShapeJson = {
            id: 1,
            type: 'ellipse',
            left: 30,
            top: 40,
            width: 100,
            height: 80,
            fill: '#00FF00',
            stroke: '#111111',
            text: 'world',
            order: 'o1',
            rx: 50,
            ry: 40,
        };

        expect(mapShapeJsonToApi('newId456', shapeJson)).toEqual({
            id: 'newId456',
            tp: 'E',
            l: 30,
            t: 40,
            w: 100,
            h: 80,
            sx: 1,
            sy: 1,
            fc: '#00FF00',
            sc: '#111111',
            txt: 'world',
            ta: 'center',
            o: 'o1',
        });
    });

    it('маппит связи в обе стороны', () => {
        const conn: ConnectionElement = { fromShapeId: 'AAA', toShapeId: 'BBB' };
        const api: DiagramConnection = { fid: 'AAA', tid: 'BBB' };

        expect(mapConnectionToApi(conn)).toEqual(api);
        expect(mapConnectionFromApi(api)).toEqual(conn);
    });
});
