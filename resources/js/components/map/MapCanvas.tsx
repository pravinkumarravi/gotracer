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

import { geofencesToFeatureCollection } from '@/lib/geojson';
import type { DeviceDTO, GeofenceDTO } from '@/types/fleet';

if (typeof window !== 'undefined') {
    setWorkerUrl(maplibreWorkerUrl);
}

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

interface MarkerEntry {
    marker: Marker;
    inner: HTMLDivElement;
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

function ensureOverlaySourcesAndLayers(map: MapLibreMap): void {
    if (!map.getSource('geofences')) {
        map.addSource('geofences', {
            type: 'geojson',
            data: { type: 'FeatureCollection', features: [] },
        });
    }
    if (!map.getLayer('geofences-fill')) {
        map.addLayer({
            id: 'geofences-fill',
            type: 'fill',
            source: 'geofences',
            filter: ['==', ['geometry-type'], 'Polygon'],
            paint: { 'fill-color': '#2563eb', 'fill-opacity': 0.16 },
        });
    }
    if (!map.getLayer('geofences-outline')) {
        map.addLayer({
            id: 'geofences-outline',
            type: 'line',
            source: 'geofences',
            paint: { 'line-color': '#2563eb', 'line-width': 2 },
        });
    }

    if (!map.getSource('trail')) {
        map.addSource('trail', {
            type: 'geojson',
            data: { type: 'FeatureCollection', features: [] },
        });
    }
    if (!map.getLayer('trail-line')) {
        map.addLayer({
            id: 'trail-line',
            type: 'line',
            source: 'trail',
            paint: { 'line-color': '#f59e0b', 'line-width': 3 },
        });
    }

    if (!map.getSource('draft-geofence')) {
        map.addSource('draft-geofence', {
            type: 'geojson',
            data: { type: 'FeatureCollection', features: [] },
        });
    }
    if (!map.getLayer('draft-line')) {
        map.addLayer({
            id: 'draft-line',
            type: 'line',
            source: 'draft-geofence',
            paint: { 'line-color': '#9333ea', 'line-width': 2, 'line-dasharray': [2, 2] },
        });
    }
    if (!map.getLayer('draft-points')) {
        map.addLayer({
            id: 'draft-points',
            type: 'circle',
            source: 'draft-geofence',
            filter: ['==', ['geometry-type'], 'Point'],
            paint: { 'circle-radius': 5, 'circle-color': '#9333ea' },
        });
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
    const activeStyleRef = React.useRef<string>(styleUrl);
    const markersRef = React.useRef<Map<string, MarkerEntry>>(new Map());
    const drawModeRef = React.useRef<DrawMode>(drawMode);
    const onDrawClickRef = React.useRef(onDrawClick);
    const onSelectDeviceRef = React.useRef(onSelectDevice);
    const [styleReady, setStyleReady] = React.useState(false);

    drawModeRef.current = drawMode;
    onDrawClickRef.current = onDrawClick;
    onSelectDeviceRef.current = onSelectDevice;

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
            ensureOverlaySourcesAndLayers(map);
            setStyleReady(true);
        };

        map.on('style.load', handleStyleLoad);
        map.on('error', (evt) => {
            console.warn('MapLibre error:', evt.error?.message || evt);
        });
        map.on('click', (e: MapMouseEvent) => {
            if (drawModeRef.current !== 'none') {
                onDrawClickRef.current(e.lngLat.lng, e.lngLat.lat);
            }
        });

        const resizeObserver =
            typeof ResizeObserver !== 'undefined'
                ? new ResizeObserver(() => {
                      map.resize();
                  })
                : null;
        resizeObserver?.observe(container);

        mapRef.current = map;
        return () => {
            resizeObserver?.disconnect();
            map.off('style.load', handleStyleLoad);
            markersRef.current.forEach((entry) => entry.marker.remove());
            markersRef.current.clear();
            map.remove();
            mapRef.current = null;
            setStyleReady(false);
        };
    }, []);

    // Switch basemap style without recreating the map or dropping markers.
    React.useEffect(() => {
        const map = mapRef.current;
        if (!map || styleUrl === activeStyleRef.current) {
            return;
        }
        activeStyleRef.current = styleUrl;
        setStyleReady(false);
        map.setStyle(styleUrl);
    }, [styleUrl]);

    // Sync geofence overlays
    React.useEffect(() => {
        const map = mapRef.current;
        if (!map || !styleReady) {
            return;
        }
        const src = map.getSource('geofences') as GeoJSONSource | undefined;
        if (src) {
            void src.setData(geofencesToFeatureCollection(geofences) as never);
        }
    }, [geofences, styleReady]);

    // Sync followed device breadcrumb trail
    React.useEffect(() => {
        const map = mapRef.current;
        if (!map || !styleReady) {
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
    }, [trail, styleReady]);

    // Sync interactive drawing draft
    React.useEffect(() => {
        const map = mapRef.current;
        if (!map || !styleReady) {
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
    }, [drawPoints, styleReady]);

    // Sync heading-rotated device markers without overwriting MapLibre's positioning transform.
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
            let entry = markersRef.current.get(dev.id);
            if (!entry) {
                const el = document.createElement('button');
                el.type = 'button';
                el.setAttribute('aria-label', dev.name);
                el.className = 'cursor-pointer border-0 bg-transparent p-0 focus:outline-none';
                const inner = document.createElement('div');
                inner.className =
                    'flex h-7 w-7 items-center justify-center rounded-full border-2 border-white shadow-md transition-transform';
                inner.innerHTML =
                    '<svg width="14" height="14" viewBox="0 0 24 24" fill="white" aria-hidden="true"><path d="M12 2L4.5 20.29l.71.71L12 18l6.79 3 .71-.71z"/></svg>';
                el.appendChild(inner);
                el.addEventListener('click', (evt) => {
                    evt.stopPropagation();
                    onSelectDeviceRef.current(dev.id);
                });
                const marker = new Marker({ element: el, anchor: 'center' })
                    .setLngLat([lp.longitude, lp.latitude])
                    .addTo(map);
                entry = { marker, inner };
                markersRef.current.set(dev.id, entry);
            } else {
                entry.marker.setLngLat([lp.longitude, lp.latitude]);
            }
            entry.inner.style.backgroundColor = statusColor(dev.status);
            entry.inner.style.transform = `scale(${selected ? 1.2 : 1}) rotate(${lp.course || 0}deg)`;
            entry.inner.style.boxShadow = selected
                ? '0 0 0 3px rgba(37, 99, 235, 0.35), 0 4px 10px rgba(0, 0, 0, 0.25)'
                : '';
            entry.marker.getElement().style.zIndex = selected ? '10' : '1';
        }
        for (const [id, entry] of markersRef.current.entries()) {
            if (!activeIds.has(id)) {
                entry.marker.remove();
                markersRef.current.delete(id);
            }
        }

        if (followSelected && selectedDeviceId) {
            const sel = devices.find((d) => d.id === selectedDeviceId);
            if (sel?.latest_position) {
                map.easeTo({ center: [sel.latest_position.longitude, sel.latest_position.latitude], duration: 300 });
            }
        }
    }, [devices, selectedDeviceId, followSelected]);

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
