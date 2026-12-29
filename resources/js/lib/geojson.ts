import type { GeofenceDTO } from '@/types/fleet';

export interface GeoJSONFeature {
    type: 'Feature';
    id: string;
    geometry: {
        type: 'Point' | 'Polygon' | 'LineString';
        coordinates: unknown;
    };
    properties: Record<string, unknown>;
}

export interface GeoJSONFeatureCollection {
    type: 'FeatureCollection';
    features: GeoJSONFeature[];
}

export function circleToPolygon(lon: number, lat: number, radiusM: number, steps = 64): number[][][] {
    const earthRadiusM = 6371008.8;
    const angDist = Math.max(1, radiusM) / earthRadiusM;
    const latRad = (lat * Math.PI) / 180;
    const lonRad = (lon * Math.PI) / 180;
    const ring: number[][] = [];
    for (let i = 0; i <= steps; i++) {
        const bearing = (2 * Math.PI * i) / steps;
        const pLat = Math.asin(
            Math.sin(latRad) * Math.cos(angDist) + Math.cos(latRad) * Math.sin(angDist) * Math.cos(bearing),
        );
        const pLon =
            lonRad +
            Math.atan2(
                Math.sin(bearing) * Math.sin(angDist) * Math.cos(latRad),
                Math.cos(angDist) - Math.sin(latRad) * Math.sin(pLat),
            );
        ring.push([(pLon * 180) / Math.PI, (pLat * 180) / Math.PI]);
    }
    return [ring];
}

export function geofenceToFeature(gf: GeofenceDTO): GeoJSONFeature {
    if (gf.area_type === 'circle' && gf.radius_m && Array.isArray(gf.geometry.coordinates)) {
        const [lon, lat] = gf.geometry.coordinates as [number, number];
        return {
            type: 'Feature',
            id: gf.id,
            geometry: {
                type: 'Polygon',
                coordinates: circleToPolygon(lon, lat, gf.radius_m, 64),
            },
            properties: { id: gf.id, name: gf.name, area_type: gf.area_type, radius_m: gf.radius_m },
        };
    }
    return {
        type: 'Feature',
        id: gf.id,
        geometry: gf.geometry,
        properties: { id: gf.id, name: gf.name, area_type: gf.area_type, radius_m: gf.radius_m },
    };
}

export function geofencesToFeatureCollection(geofences: GeofenceDTO[]): GeoJSONFeatureCollection {
    return {
        type: 'FeatureCollection',
        features: geofences.map(geofenceToFeature),
    };
}

export function appendTrailPoint(
    trail: [number, number][],
    lon: number,
    lat: number,
    maxPoints = 50,
): [number, number][] {
    const last = trail[trail.length - 1];
    if (last && last[0] === lon && last[1] === lat) {
        return trail;
    }
    const next = [...trail, [lon, lat] as [number, number]];
    if (next.length > maxPoints) {
        return next.slice(next.length - maxPoints);
    }
    return next;
}

export function haversineMeters(lat1: number, lon1: number, lat2: number, lon2: number): number {
    const toRad = Math.PI / 180;
    const dLat = (lat2 - lat1) * toRad;
    const dLon = (lon2 - lon1) * toRad;
    const a = Math.sin(dLat / 2) ** 2 + Math.cos(lat1 * toRad) * Math.cos(lat2 * toRad) * Math.sin(dLon / 2) ** 2;
    return 2 * 6371008.8 * Math.asin(Math.sqrt(Math.min(1, a)));
}
