import {
    type GeoJSONSource,
    LngLatBounds,
    Map as MapLibreMap,
    type MapMouseEvent,
    Marker,
    NavigationControl,
} from 'maplibre-gl';
import 'maplibre-gl/dist/maplibre-gl.css';
import * as React from 'react';

import { geofencesToFeatureCollection } from '@/lib/geojson';
import type { DeviceDTO, GeofenceDTO } from '@/types/fleet';

export type DrawMode = 'none' | 'circle' | 'polygon' | 'linestring';

export interface MapCanvasProps {
    styleUrl: string;
    devices: DeviceDTO[];
    geofences: GeofenceDTO[];
    selectedDeviceId: string | null;
    followSelected: boolean;
    trail: [number, number][];
    drawMode: DrawMode;
    drawPoints: [number, number][];
    fitFleetSignal: number;
    onSelectDevice: (deviceId: string) => void;
    onDrawClick: (lon: number, lat: number) => void;
}

function statusColor(status: DeviceDTO['status']): string {
    switch (status) {
        case 'online':
            return '#16a34a';
        case 'offline':
            return '#dc2626';
        default:
            return '#64748b';
    }
}

export function MapCanvas({
    styleUrl,
    devices,
    geofences,
    selectedDeviceId,
    followSelected,
    trail,
    drawMode,
    drawPoints,
    fitFleetSignal,
    onSelectDevice,
    onDrawClick,
}: MapCanvasProps) {
    const containerRef = React.useRef<HTMLDivElement | null>(null);
    const mapRef = React.useRef<MapLibreMap | null>(null);
    const markersRef = React.useRef<Map<string, Marker>>(new Map());
    const drawModeRef = React.useRef<DrawMode>(drawMode);
    const onDrawClickRef = React.useRef(onDrawClick);

    drawModeRef.current = drawMode;
    onDrawClickRef.current = onDrawClick;

    React.useEffect(() => {
        if (!containerRef.current || mapRef.current) {
            return;
        }
        const map = new MapLibreMap({
            container: containerRef.current,
            style: styleUrl,
            center: [80.2707, 13.0827],
            zoom: 11,
        });
        map.addControl(new NavigationControl(), 'top-right');

        map.on('load', () => {
            map.addSource('geofences', {
                type: 'geojson',
                data: { type: 'FeatureCollection', features: [] },
            });
            map.addLayer({
                id: 'geofences-fill',
                type: 'fill',
                source: 'geofences',
                filter: ['==', ['geometry-type'], 'Polygon'],
                paint: { 'fill-color': '#2563eb', 'fill-opacity': 0.16 },
            });
            map.addLayer({
                id: 'geofences-outline',
                type: 'line',
                source: 'geofences',
                paint: { 'line-color': '#2563eb', 'line-width': 2 },
            });

            map.addSource('trail', {
                type: 'geojson',
                data: { type: 'FeatureCollection', features: [] },
            });
            map.addLayer({
                id: 'trail-line',
                type: 'line',
                source: 'trail',
                paint: { 'line-color': '#f59e0b', 'line-width': 3 },
            });

            map.addSource('draft-geofence', {
                type: 'geojson',
                data: { type: 'FeatureCollection', features: [] },
            });
            map.addLayer({
                id: 'draft-line',
                type: 'line',
                source: 'draft-geofence',
                paint: { 'line-color': '#9333ea', 'line-width': 2, 'line-dasharray': [2, 2] },
            });
            map.addLayer({
                id: 'draft-points',
                type: 'circle',
                source: 'draft-geofence',
                filter: ['==', ['geometry-type'], 'Point'],
                paint: { 'circle-radius': 5, 'circle-color': '#9333ea' },
            });
        });

        map.on('click', (e: MapMouseEvent) => {
            if (drawModeRef.current !== 'none') {
                onDrawClickRef.current(e.lngLat.lng, e.lngLat.lat);
            }
        });

        mapRef.current = map;
        return () => {
            markersRef.current.forEach((m) => m.remove());
            markersRef.current.clear();
            map.remove();
            mapRef.current = null;
        };
    }, [styleUrl]);

    // Sync geofence overlays
    React.useEffect(() => {
        const map = mapRef.current;
        if (!map || !map.isStyleLoaded()) {
            return;
        }
        const src = map.getSource('geofences') as GeoJSONSource | undefined;
        if (src) {
            void src.setData(geofencesToFeatureCollection(geofences) as never);
        }
    }, [geofences]);

    // Sync followed device breadcrumb trail
    React.useEffect(() => {
        const map = mapRef.current;
        if (!map || !map.isStyleLoaded()) {
            return;
        }
        const src = map.getSource('trail') as GeoJSONSource | undefined;
        if (src) {
            void src.setData({
                type: 'FeatureCollection',
                features:
                    trail.length >= 2
                        ? [{ type: 'Feature', properties: {}, geometry: { type: 'LineString', coordinates: trail } }]
                        : [],
            } as never);
        }
    }, [trail]);

    // Sync interactive drawing draft
    React.useEffect(() => {
        const map = mapRef.current;
        if (!map || !map.isStyleLoaded()) {
            return;
        }
        const src = map.getSource('draft-geofence') as GeoJSONSource | undefined;
        if (!src) {
            return;
        }
        const features: unknown[] = drawPoints.map((pt) => ({
            type: 'Feature',
            properties: {},
            geometry: { type: 'Point', coordinates: pt },
        }));
        if (drawPoints.length >= 2) {
            features.push({
                type: 'Feature',
                properties: {},
                geometry: { type: 'LineString', coordinates: drawPoints },
            });
        }
        void src.setData({ type: 'FeatureCollection', features } as never);
    }, [drawPoints]);

    // Sync heading-rotated device markers
    React.useEffect(() => {
        const map = mapRef.current;
        if (!map) {
            return;
        }
        const activeIds = new Set<string>();
        for (const dev of devices) {
            const lp = dev.latest_position;
            if (!lp) {
                continue;
            }
            activeIds.add(dev.id);
            const selected = dev.id === selectedDeviceId;
            let marker = markersRef.current.get(dev.id);
            if (!marker) {
                const el = document.createElement('button');
                el.type = 'button';
                el.setAttribute('aria-label', dev.name);
                el.className =
                    'flex h-7 w-7 items-center justify-center rounded-full border-2 border-white shadow-md transition-transform';
                el.innerHTML =
                    '<svg width="14" height="14" viewBox="0 0 24 24" fill="white"><path d="M12 2L4.5 20.29l.71.71L12 18l6.79 3 .71-.71z"/></svg>';
                el.addEventListener('click', (evt) => {
                    evt.stopPropagation();
                    onSelectDevice(dev.id);
                });
                marker = new Marker({ element: el }).setLngLat([lp.longitude, lp.latitude]).addTo(map);
                markersRef.current.set(dev.id, marker);
            } else {
                marker.setLngLat([lp.longitude, lp.latitude]);
            }
            const el = marker.getElement();
            el.style.backgroundColor = statusColor(dev.status);
            el.style.transform = `scale(${selected ? 1.2 : 1}) rotate(${lp.course || 0}deg)`;
            el.style.zIndex = selected ? '10' : '1';
        }
        for (const [id, marker] of markersRef.current.entries()) {
            if (!activeIds.has(id)) {
                marker.remove();
                markersRef.current.delete(id);
            }
        }

        if (followSelected && selectedDeviceId) {
            const sel = devices.find((d) => d.id === selectedDeviceId);
            if (sel?.latest_position) {
                map.easeTo({ center: [sel.latest_position.longitude, sel.latest_position.latitude], duration: 300 });
            }
        }
    }, [devices, selectedDeviceId, followSelected, onSelectDevice]);

    // Fit fleet bounds when requested
    React.useEffect(() => {
        const map = mapRef.current;
        if (!map || fitFleetSignal === 0) {
            return;
        }
        const bounds = new LngLatBounds();
        let count = 0;
        for (const d of devices) {
            if (d.latest_position) {
                bounds.extend([d.latest_position.longitude, d.latest_position.latitude]);
                count++;
            }
        }
        if (count > 0) {
            map.fitBounds(bounds, { padding: 60, maxZoom: 15 });
        }
    }, [fitFleetSignal, devices]);

    return (
        <div
            ref={containerRef}
            className="h-full w-full"
            data-testid="maplibre-canvas"
            style={{ cursor: drawMode === 'none' ? 'grab' : 'crosshair' }}
        />
    );
}
