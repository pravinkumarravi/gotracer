import { describe, expect, it } from 'vitest';

import { deviceSchema, geofenceSchema } from '@/lib/fleetSchemas';
import { formatCoord, formatDistance, formatSpeed } from '@/lib/units';

describe('unit formatters', () => {
    it('formats speed in kph, mph, and knots', () => {
        expect(formatSpeed(100, 'kph')).toBe('100.0 kph');
        expect(formatSpeed(100, 'mph')).toBe('62.1 mph');
        expect(formatSpeed(100, 'kn')).toBe('54.0 kn');
    });

    it('formats distance in km, mi, and nmi', () => {
        expect(formatDistance(1500, 'km')).toBe('1.50 km');
        expect(formatDistance(1609.344, 'mi')).toBe('1.00 mi');
        expect(formatDistance(1852, 'nmi')).toBe('1.00 nmi');
    });

    it('formats coordinates with cardinal suffixes', () => {
        expect(formatCoord(13.0827, 'lat')).toBe('13.08270° N');
        expect(formatCoord(-80.2707, 'lon')).toBe('80.27070° W');
    });
});

describe('fleetSchemas', () => {
    it('validates device unique_id', () => {
        expect(
            deviceSchema.safeParse({ name: 'Truck 1', unique_id: '860000000000099', category: 'truck' }).success,
        ).toBe(true);
        expect(deviceSchema.safeParse({ name: 'Bad', unique_id: 'x', category: 'truck' }).success).toBe(false);
    });

    it('validates geofence JSON and radius rules', () => {
        expect(
            geofenceSchema.safeParse({
                name: 'Hub',
                area_type: 'circle',
                geojson: '{"type":"Point","coordinates":[80.2,13.0]}',
                radius_m: '500',
            }).success,
        ).toBe(true);
        expect(
            geofenceSchema.safeParse({
                name: 'Bad Circle',
                area_type: 'circle',
                geojson: '{"type":"Point","coordinates":[80.2,13.0]}',
                radius_m: '0',
            }).success,
        ).toBe(false);
        expect(
            geofenceSchema.safeParse({
                name: 'Bad JSON',
                area_type: 'polygon',
                geojson: '{broken',
            }).success,
        ).toBe(false);
    });
});
