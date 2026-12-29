import { describe, expect, it } from 'vitest';

import { appendTrailPoint, circleToPolygon, geofencesToFeatureCollection, haversineMeters } from '@/lib/geojson';
import type { GeofenceDTO } from '@/types/fleet';

describe('geojson helpers', () => {
    it('approximates a circle geofence as a closed polygon ring', () => {
        const coords = circleToPolygon(80.2707, 13.0827, 500, 32);
        expect(coords).toHaveLength(1);
        expect(coords[0]).toHaveLength(33);
        expect(coords[0][0][0]).toBeCloseTo(coords[0][32][0], 5);
        expect(coords[0][0][1]).toBeCloseTo(coords[0][32][1], 5);
    });

    it('converts geofence DTOs to a FeatureCollection', () => {
        const gf: GeofenceDTO = {
            id: 'gf-1',
            organization_id: 'org-1',
            calendar_id: null,
            name: 'Depot',
            description: '',
            area_type: 'circle',
            geometry: { type: 'Point', coordinates: [80.2707, 13.0827] },
            radius_m: 300,
            attributes: {},
            created_at: '2026-12-29T00:00:00Z',
            updated_at: '2026-12-29T00:00:00Z',
        };
        const fc = geofencesToFeatureCollection([gf]);
        expect(fc.type).toBe('FeatureCollection');
        expect(fc.features).toHaveLength(1);
        expect(fc.features[0].geometry.type).toBe('Polygon');
    });

    it('caps followed device trail points in memory at maxPoints', () => {
        let trail: [number, number][] = [];
        for (let i = 0; i < 75; i++) {
            trail = appendTrailPoint(trail, 80 + i * 0.001, 13 + i * 0.001, 50);
        }
        expect(trail).toHaveLength(50);
        expect(trail[0][0]).toBeCloseTo(80.025, 5);
    });

    it('computes realistic haversine distance for circle radius drawing', () => {
        const d = haversineMeters(13.0827, 80.2707, 13.0827, 80.2757);
        expect(d).toBeGreaterThan(500);
        expect(d).toBeLessThan(600);
    });
});
