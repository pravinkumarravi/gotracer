import {
    type GeoJSONSource,
    LngLatBounds,
    Map as MapLibreMap,
    type MapMouseEvent,
    Marker,
    NavigationControl,
    setWorkerUrl,
} from 'maplibre-gl';
import 'maplibre-gl/dist/maplibre-gl.css';
import maplibreWorkerUrl from 'maplibre-gl/dist/maplibre-gl-worker.mjs?url';
import * as React from 'react';

import { circleToPolygon, geofencesToFeatureCollection } from '@/lib/geojson';
import type { GeofenceDTO } from '@/types/fleet';

if (typeof window !== 'undefined') {
    setWorkerUrl(maplibreWorkerUrl);
}

export interface DraftGeometrySpec {
    areaType: 'circle' | 'polygon' | 'linestring';
    geometry: {
        type: 'Point' | 'Polygon' | 'LineString';
        coordinates: unknown;
    } | null;
    radiusM: number | null;
    vertices: [number, number][];
}

export interface GeofenceStudioMapProps {
    styleUrl: string;
    geofences: GeofenceDTO[];
    selectedId: string | null;
    interactiveMode: 'browse' | 'draw' | 'pick';
    draft: DraftGeometrySpec;
    pickedPin: [number, number] | null;
    fitTarget: { bbox?: [number, number, number, number]; geometry?: unknown; signal: number } | null;
    onSelectGeofence: (id: string) => void;
    onMapClick: (lon: number, lat: number) => void;
}

function extendBoundsWithCoords(bounds: LngLatBounds, coords: unknown): void {
    if (!Array.isArray(coords) || coords.length === 0) {
        return;
    }
    if (typeof coords[0] === 'number' && typeof coords[1] === 'number') {
        bounds.extend([coords[0], coords[1]]);
        return;
    }
    for (const item of coords) {
        extendBoundsWithCoords(bounds, item);
    }
}

function detectStyleTextFont(map: MapLibreMap): string[] {
    try {
        const layers = map.getStyle()?.layers ?? [];
        for (const layer of layers) {
            if (layer.type === 'symbol' && 'layout' in layer && layer.layout && 'text-font' in layer.layout) {
                const tf = (layer.layout as Record<string, unknown>)['text-font'];
                if (Array.isArray(tf) && typeof tf[0] === 'string') {
                    return tf as string[];
                }
            }
        }
    } catch {
        // Fallback below
    }
    return ['Noto Sans Regular'];
}

function ensureLayers(map: MapLibreMap): void {
    const labelFont = detectStyleTextFont(map);
    if (!map.getSource('gf-existing')) {
        map.addSource('gf-existing', {
            type: 'geojson',
            data: { type: 'FeatureCollection', features: [] },
        });
    }
    if (!map.getLayer('gf-existing-fill')) {
        map.addLayer({
            id: 'gf-existing-fill',
            type: 'fill',
            source: 'gf-existing',
            filter: ['==', ['geometry-type'], 'Polygon'],
            paint: {
                'fill-color': ['case', ['get', 'selected'], '#16a34a', '#2563eb'],
                'fill-opacity': ['case', ['get', 'selected'], 0.25, 0.14],
            },
        });
    }
    if (!map.getLayer('gf-existing-line')) {
        map.addLayer({
            id: 'gf-existing-line',
            type: 'line',
            source: 'gf-existing',
            paint: {
                'line-color': ['case', ['get', 'selected'], '#15803d', '#2563eb'],
                'line-width': ['case', ['get', 'selected'], 3, 2],
            },
        });
    }
    if (!map.getLayer('gf-existing-labels')) {
        map.addLayer({
            id: 'gf-existing-labels',
            type: 'symbol',
            source: 'gf-existing',
            layout: {
                'text-field': ['get', 'name'],
                'text-font': labelFont,
                'text-size': 12,
                'text-offset': [0, 0],
            },
            paint: {
                'text-color': '#1e3a8a',
                'text-halo-color': '#ffffff',
                'text-halo-width': 1.5,
            },
        });
    }

    if (!map.getSource('gf-draft')) {
        map.addSource('gf-draft', {
            type: 'geojson',
            data: { type: 'FeatureCollection', features: [] },
        });
    }
    if (!map.getLayer('gf-draft-fill')) {
        map.addLayer({
            id: 'gf-draft-fill',
            type: 'fill',
            source: 'gf-draft',
            filter: ['==', ['geometry-type'], 'Polygon'],
            paint: {
                'fill-color': '#9333ea',
                'fill-opacity': 0.2,
            },
        });
    }
    if (!map.getLayer('gf-draft-line')) {
        map.addLayer({
            id: 'gf-draft-line',
            type: 'line',
            source: 'gf-draft',
            paint: {
                'line-color': '#7e22ce',
                'line-width': 2.5,
                'line-dasharray': [2, 1.5],
            },
        });
    }
    if (!map.getLayer('gf-draft-points')) {
        map.addLayer({
            id: 'gf-draft-points',
            type: 'circle',
            source: 'gf-draft',
            filter: ['==', ['geometry-type'], 'Point'],
            paint: {
                'circle-radius': 5,
                'circle-color': '#9333ea',
                'circle-stroke-color': '#ffffff',
                'circle-stroke-width': 2,
            },
        });
    }
}

export function GeofenceStudioMap({
    styleUrl,
    geofences,
    selectedId,
    interactiveMode,
    draft,
    pickedPin,
    fitTarget,
    onSelectGeofence,
    onMapClick,
}: GeofenceStudioMapProps) {
    const containerRef = React.useRef<HTMLDivElement | null>(null);
    const mapRef = React.useRef<MapLibreMap | null>(null);
    const activeStyleRef = React.useRef<string>(styleUrl);
    const pinMarkerRef = React.useRef<Marker | null>(null);
    const modeRef = React.useRef(interactiveMode);
    const onMapClickRef = React.useRef(onMapClick);
    const onSelectRef = React.useRef(onSelectGeofence);
    const [styleReady, setStyleReady] = React.useState(false);

    modeRef.current = interactiveMode;
    onMapClickRef.current = onMapClick;
    onSelectRef.current = onSelectGeofence;

    React.useEffect(() => {
        const container = containerRef.current;
        if (!container || mapRef.current) {
            return;
        }
        const map = new MapLibreMap({
            container,
            style: activeStyleRef.current,
            center: [80.2707, 13.0827],
            zoom: 11,
            attributionControl: { compact: true },
        });
        map.addControl(new NavigationControl(), 'top-right');

        const handleStyleLoad = () => {
            ensureLayers(map);
            setStyleReady(true);
        };

        map.on('style.load', handleStyleLoad);
        map.on('error', (evt) => {
            console.warn('GeofenceStudioMap error:', evt.error?.message || evt);
        });
        map.on('click', (e: MapMouseEvent) => {
            if (modeRef.current !== 'browse') {
                onMapClickRef.current(e.lngLat.lng, e.lngLat.lat);
                return;
            }
            const features = map.queryRenderedFeatures(e.point, {
                layers: ['gf-existing-fill', 'gf-existing-line'],
            });
            const id = features[0]?.properties?.id;
            if (typeof id === 'string') {
                onSelectRef.current(id);
            }
        });

        const resizeObserver =
            typeof ResizeObserver !== 'undefined' ? new ResizeObserver(() => map.resize()) : null;
        resizeObserver?.observe(container);

        mapRef.current = map;
        return () => {
            resizeObserver?.disconnect();
            map.off('style.load', handleStyleLoad);
            pinMarkerRef.current?.remove();
            pinMarkerRef.current = null;
            map.remove();
            mapRef.current = null;
            setStyleReady(false);
        };
    }, []);

    // Switch style without losing state
    React.useEffect(() => {
        const map = mapRef.current;
        if (!map || styleUrl === activeStyleRef.current) {
            return;
        }
        activeStyleRef.current = styleUrl;
        setStyleReady(false);
        map.setStyle(styleUrl);
    }, [styleUrl]);

    // Sync existing geofences
    React.useEffect(() => {
        const map = mapRef.current;
        if (!map || !styleReady) {
            return;
        }
        const src = map.getSource('gf-existing') as GeoJSONSource | undefined;
        if (!src) {
            return;
        }
        const fc = geofencesToFeatureCollection(geofences);
        const enriched = {
            type: 'FeatureCollection',
            features: fc.features.map((f) => ({
                ...f,
                properties: {
                    ...f.properties,
                    selected: f.id === selectedId,
                },
            })),
        };
        void src.setData(enriched as never);
    }, [geofences, selectedId, styleReady]);

    // Sync draft overlay
    React.useEffect(() => {
        const map = mapRef.current;
        if (!map || !styleReady) {
            return;
        }
        const src = map.getSource('gf-draft') as GeoJSONSource | undefined;
        if (!src) {
            return;
        }
        const features: unknown[] = [];

        if (draft.geometry) {
            if (
                draft.areaType === 'circle' &&
                draft.radiusM &&
                draft.geometry.type === 'Point' &&
                Array.isArray(draft.geometry.coordinates)
            ) {
                const [lon, lat] = draft.geometry.coordinates as [number, number];
                features.push({
                    type: 'Feature',
                    properties: {},
                    geometry: { type: 'Polygon', coordinates: circleToPolygon(lon, lat, draft.radiusM, 64) },
                });
                features.push({
                    type: 'Feature',
                    properties: {},
                    geometry: { type: 'Point', coordinates: [lon, lat] },
                });
            } else {
                features.push({
                    type: 'Feature',
                    properties: {},
                    geometry: draft.geometry,
                });
            }
        }

        // Draw clicked vertex dots when drawing polygons / corridors
        for (const pt of draft.vertices) {
            features.push({
                type: 'Feature',
                properties: {},
                geometry: { type: 'Point', coordinates: pt },
            });
        }
        if (!draft.geometry && draft.vertices.length >= 2) {
            features.push({
                type: 'Feature',
                properties: {},
                geometry: { type: 'LineString', coordinates: draft.vertices },
            });
        }

        void src.setData({ type: 'FeatureCollection', features } as never);
    }, [draft, styleReady]);

    // Sync picked location pin
    React.useEffect(() => {
        const map = mapRef.current;
        if (!map) {
            return;
        }
        if (!pickedPin) {
            pinMarkerRef.current?.remove();
            pinMarkerRef.current = null;
            return;
        }
        if (!pinMarkerRef.current) {
            const el = document.createElement('div');
            el.className = 'h-4 w-4 rounded-full border-2 border-white bg-purple-600 shadow-md';
            pinMarkerRef.current = new Marker({ element: el, anchor: 'center' }).setLngLat(pickedPin).addTo(map);
        } else {
            pinMarkerRef.current.setLngLat(pickedPin);
        }
    }, [pickedPin]);

    // Fit map view when requested
    React.useEffect(() => {
        const map = mapRef.current;
        if (!map || !fitTarget || fitTarget.signal === 0) {
            return;
        }
        if (fitTarget.bbox && fitTarget.bbox.some((v) => v !== 0)) {
            const [w, s, e, n] = fitTarget.bbox;
            map.fitBounds(
                [
                    [w, s],
                    [e, n],
                ],
                { padding: 56, maxZoom: 15, duration: 500 },
            );
            return;
        }
        if (fitTarget.geometry && typeof fitTarget.geometry === 'object') {
            const bounds = new LngLatBounds();
            const geom = fitTarget.geometry as { type?: string; coordinates?: unknown };
            extendBoundsWithCoords(bounds, geom.coordinates);
            if (!bounds.isEmpty()) {
                map.fitBounds(bounds, { padding: 56, maxZoom: 15, duration: 500 });
            }
        }
    }, [fitTarget]);

    return (
        <div
            ref={containerRef}
            className="h-full w-full"
            data-testid="geofence-studio-map"
            style={{ cursor: interactiveMode === 'browse' ? 'grab' : 'crosshair' }}
        />
    );
}
