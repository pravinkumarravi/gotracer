import { router } from '@inertiajs/react';
import {
    Layers,
    Loader2,
    LocateFixed,
    MapPin,
    PenTool,
    Plus,
    Search,
    Trash2,
    Undo2,
    X,
} from 'lucide-react';
import * as React from 'react';
import { toast } from 'sonner';

import { AppShell } from '@/components/layout/AppShell';
import { ErrorBoundary } from '@/components/layout/ErrorBoundary';
import { type DraftGeometrySpec, GeofenceStudioMap } from '@/components/map/GeofenceStudioMap';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { ApiError, apiRequest } from '@/lib/api';
import { can } from '@/lib/auth';
import { geofenceSchema } from '@/lib/fleetSchemas';
import { geofencesToFeatureCollection, haversineMeters } from '@/lib/geojson';
import { formatDistance } from '@/lib/units';
import type { AppSharedProps } from '@/types';
import type { GeofenceDTO } from '@/types/fleet';

interface Props extends AppSharedProps {
    geofences: GeofenceDTO[];
    map_style_url?: string;
}

interface BoundaryResult {
    name: string;
    display_name: string;
    category: string;
    type: string;
    addresstype: string;
    lat: number;
    lon: number;
    bbox: [number, number, number, number];
    geometry: {
        type: 'Polygon';
        coordinates: number[][][];
    };
    vertex_count: number;
    simplified: boolean;
}

type BuilderMode = 'draw' | 'pick' | 'search';
type BoundaryLevel = 'area' | 'city' | 'district' | 'state';

const DEFAULT_CENTER: [number, number] = [80.2707, 13.0827];
const DEFAULT_CIRCLE_JSON = JSON.stringify({ type: 'Point', coordinates: DEFAULT_CENTER });
const EMPTY_DRAFT: DraftGeometrySpec = { areaType: 'circle', geometry: null, radiusM: null, vertices: [] };

export default function GeofencesIndex({ appName, version, auth, geofences, map_style_url }: Props) {
    const user = auth?.user;
    const distanceUnit = user?.distance_unit || 'km';
    const baseStyleUrl = map_style_url || 'https://tiles.openfreemap.org/styles/liberty';

    const [styleUrl, setStyleUrl] = React.useState(baseStyleUrl);
    const [listQuery, setListQuery] = React.useState('');
    const [selectedId, setSelectedId] = React.useState<string | null>(geofences[0]?.id ?? null);
    const [creating, setCreating] = React.useState(false);
    const [builderMode, setBuilderMode] = React.useState<BuilderMode>('draw');
    const [boundaryLevel, setBoundaryLevel] = React.useState<BoundaryLevel>('area');

    const [submitting, setSubmitting] = React.useState(false);
    const [formError, setFormError] = React.useState<string | null>(null);
    const [form, setForm] = React.useState({
        name: '',
        description: '',
        area_type: 'circle' as 'circle' | 'polygon' | 'linestring',
        geojson: DEFAULT_CIRCLE_JSON,
        radius_m: '500',
    });

    // Draw state
    const [drawVertices, setDrawVertices] = React.useState<[number, number][]>([]);

    // Boundary search / reverse pick state
    const [boundaryQuery, setBoundaryQuery] = React.useState('');
    const [boundaryLoading, setBoundaryLoading] = React.useState(false);
    const [boundaryResults, setBoundaryResults] = React.useState<BoundaryResult[]>([]);
    const [selectedBoundary, setSelectedBoundary] = React.useState<BoundaryResult | null>(null);
    const [pickedPin, setPickedPin] = React.useState<[number, number] | null>(null);

    // Map fit trigger
    const [fitTarget, setFitTarget] = React.useState<{
        bbox?: [number, number, number, number];
        geometry?: unknown;
        signal: number;
    } | null>(null);

    const triggerFit = React.useCallback((target: { bbox?: [number, number, number, number]; geometry?: unknown }) => {
        setFitTarget((prev) => ({ ...target, signal: (prev?.signal ?? 0) + 1 }));
    }, []);

    const openCreateStudio = (mode: BuilderMode = 'draw') => {
        setFormError(null);
        setSelectedBoundary(null);
        setPickedPin(null);
        setDrawVertices([]);
        setBoundaryResults([]);
        setForm({
            name: '',
            description: '',
            area_type: 'circle',
            geojson: DEFAULT_CIRCLE_JSON,
            radius_m: '500',
        });
        setBuilderMode(mode);
        setCreating(true);
    };

    const closeCreateStudio = () => {
        setCreating(false);
        setFormError(null);
        setPickedPin(null);
        setSelectedBoundary(null);
        setDrawVertices([]);
    };

    // Keep form.geojson synced when user draws vertices on the map
    const syncDrawVerticesToForm = (nextType: 'circle' | 'polygon' | 'linestring', verts: [number, number][]) => {
        setDrawVertices(verts);
        if (nextType === 'circle' && verts.length >= 1) {
            const center = verts[0];
            let radius = Number(form.radius_m) || 500;
            if (verts.length >= 2) {
                radius = Math.max(10, Math.round(haversineMeters(center[1], center[0], verts[1][1], verts[1][0])));
            }
            setForm((prev) => ({
                ...prev,
                area_type: 'circle',
                geojson: JSON.stringify({ type: 'Point', coordinates: [Number(center[0].toFixed(6)), Number(center[1].toFixed(6))] }),
                radius_m: String(radius),
            }));
        } else if (nextType === 'polygon' && verts.length >= 3) {
            const rounded = verts.map(([lo, la]) => [Number(lo.toFixed(6)), Number(la.toFixed(6))]);
            setForm((prev) => ({
                ...prev,
                area_type: 'polygon',
                geojson: JSON.stringify({ type: 'Polygon', coordinates: [[...rounded, rounded[0]]] }),
                radius_m: '',
            }));
        } else if (nextType === 'linestring' && verts.length >= 2) {
            const rounded = verts.map(([lo, la]) => [Number(lo.toFixed(6)), Number(la.toFixed(6))]);
            setForm((prev) => ({
                ...prev,
                area_type: 'linestring',
                geojson: JSON.stringify({ type: 'LineString', coordinates: rounded }),
                radius_m: prev.radius_m || '100',
            }));
        }
    };

    const applyBoundary = (b: BoundaryResult) => {
        setSelectedBoundary(b);
        setForm((prev) => ({
            ...prev,
            name: prev.name.trim() ? prev.name : b.name,
            description: prev.description.trim() ? prev.description : b.display_name,
            area_type: 'polygon',
            geojson: JSON.stringify(b.geometry),
            radius_m: '',
        }));
        setFormError(null);
        triggerFit({ bbox: b.bbox, geometry: b.geometry });
    };

    const handleBoundarySearch = async (e: React.FormEvent) => {
        e.preventDefault();
        const q = boundaryQuery.trim();
        if (q.length < 2) {
            toast.error('Enter at least 2 characters (e.g. Chennai, Coimbatore, Tamil Nadu).');
            return;
        }
        setBoundaryLoading(true);
        setFormError(null);
        try {
            const res = await apiRequest<{ data: BoundaryResult[] }>(
                `/api/v1/geofences/boundary/search?q=${encodeURIComponent(q)}`,
            );
            setBoundaryResults(res.data || []);
            if (!res.data || res.data.length === 0) {
                toast.info('No administrative polygon boundaries matched that search.');
            } else {
                applyBoundary(res.data[0]);
            }
        } catch (err) {
            setFormError(err instanceof ApiError ? err.message : 'Boundary search failed.');
        } finally {
            setBoundaryLoading(false);
        }
    };

    const handleMapClick = async (lon: number, lat: number) => {
        if (!creating) {
            return;
        }
        if (builderMode === 'draw') {
            if (form.area_type === 'circle') {
                const nextVerts: [number, number][] =
                    drawVertices.length >= 2 ? [[lon, lat]] : [...drawVertices, [lon, lat]];
                syncDrawVerticesToForm('circle', nextVerts);
            } else {
                syncDrawVerticesToForm(form.area_type, [...drawVertices, [lon, lat]]);
            }
            return;
        }
        if (builderMode === 'pick') {
            setPickedPin([lon, lat]);
            setBoundaryLoading(true);
            setFormError(null);
            try {
                const res = await apiRequest<{ data: BoundaryResult }>(
                    `/api/v1/geofences/boundary/reverse?lat=${encodeURIComponent(lat.toFixed(6))}&lon=${encodeURIComponent(lon.toFixed(6))}&level=${encodeURIComponent(boundaryLevel)}`,
                );
                applyBoundary(res.data);
                toast.success(`Selected ${boundaryLevel}: ${res.data.name}`);
            } catch (err) {
                setSelectedBoundary(null);
                setFormError(
                    err instanceof ApiError
                        ? err.message
                        : 'No administrative polygon found at this point for the selected level.',
                );
            } finally {
                setBoundaryLoading(false);
            }
        }
    };

    const draftPreview = React.useMemo<DraftGeometrySpec>(() => {
        if (!creating) {
            return EMPTY_DRAFT;
        }
        let parsedGeom: DraftGeometrySpec['geometry'] = null;
        try {
            const obj = JSON.parse(form.geojson) as DraftGeometrySpec['geometry'];
            if (obj && typeof obj === 'object' && 'type' in obj && 'coordinates' in obj) {
                parsedGeom = obj;
            }
        } catch {
            parsedGeom = null;
        }
        // While user has started clicking polygon/linestring points and hasn't finished yet, prefer raw vertices
        if (builderMode === 'draw' && form.area_type === 'polygon' && drawVertices.length > 0 && drawVertices.length < 3) {
            parsedGeom = null;
        }
        if (builderMode === 'draw' && form.area_type === 'linestring' && drawVertices.length > 0 && drawVertices.length < 2) {
            parsedGeom = null;
        }
        return {
            areaType: form.area_type,
            geometry: parsedGeom,
            radiusM: form.area_type === 'polygon' ? null : Number(form.radius_m) || 500,
            vertices: builderMode === 'draw' ? drawVertices : [],
        };
    }, [creating, builderMode, form.area_type, form.geojson, form.radius_m, drawVertices]);

    const onCreate = async (e: React.FormEvent) => {
        e.preventDefault();
        setFormError(null);
        const parsed = geofenceSchema.safeParse(form);
        if (!parsed.success) {
            setFormError(parsed.error.issues[0]?.message ?? 'Invalid geofence.');
            return;
        }
        setSubmitting(true);
        try {
            const created = await apiRequest<GeofenceDTO>('/api/v1/geofences', {
                method: 'POST',
                body: JSON.stringify({
                    name: form.name,
                    description: form.description,
                    area_type: form.area_type,
                    geometry: JSON.parse(form.geojson) as unknown,
                    radius_m: form.area_type === 'polygon' ? null : Number(form.radius_m),
                }),
            });
            setSelectedId(created.id);
            closeCreateStudio();
            toast.success('Geofence created.');
            router.reload();
        } catch (err) {
            setFormError(err instanceof ApiError ? err.message : 'Unable to create geofence.');
        } finally {
            setSubmitting(false);
        }
    };

    const onDelete = async (id: string) => {
        try {
            await apiRequest(`/api/v1/geofences/${id}`, { method: 'DELETE' });
            if (selectedId === id) {
                setSelectedId(null);
            }
            toast.success('Geofence deleted.');
            router.reload();
        } catch (err) {
            toast.error(err instanceof ApiError ? err.message : 'Unable to delete geofence.');
        }
    };

    const focusGeofence = (g: GeofenceDTO) => {
        setSelectedId(g.id);
        const fc = geofencesToFeatureCollection([g]);
        if (fc.features[0]) {
            triggerFit({ geometry: fc.features[0].geometry });
        }
    };

    const fitAllGeofences = () => {
        if (geofences.length === 0) {
            return;
        }
        const fc = geofencesToFeatureCollection(geofences);
        const coords = fc.features.map((f) => f.geometry.coordinates);
        triggerFit({ geometry: { type: 'GeometryCollection', coordinates: coords } });
    };

    const filteredGeofences = React.useMemo(() => {
        const q = listQuery.trim().toLowerCase();
        if (!q) {
            return geofences;
        }
        return geofences.filter(
            (g) => g.name.toLowerCase().includes(q) || g.description.toLowerCase().includes(q),
        );
    }, [geofences, listQuery]);

    const interactiveMode = creating && (builderMode === 'draw' || builderMode === 'pick') ? builderMode : 'browse';

    return (
        <AppShell appName={appName || 'Traccar Go'} version={version} user={user}>
            <div className="flex h-[calc(100vh-6.5rem)] min-h-[580px] flex-col gap-3 lg:flex-row">
                {/* Left Studio Panel */}
                <aside className="flex w-full shrink-0 flex-col overflow-hidden rounded-lg border border-border bg-card lg:w-[400px]">
                    <div className="flex items-center justify-between border-b border-border px-4 py-3">
                        <div>
                            <h1 className="text-base font-semibold tracking-tight">
                                {creating ? 'Create Geofence' : 'Geofences'}
                            </h1>
                            <p className="text-xs text-muted-foreground">
                                {creating
                                    ? 'Draw directly on the map or pick an area, district, or state'
                                    : `${geofences.length} configured zones`}
                            </p>
                        </div>
                        {creating ? (
                            <Button variant="ghost" size="icon" aria-label="Close builder" onClick={closeCreateStudio}>
                                <X className="h-4 w-4" />
                            </Button>
                        ) : can(user, 'geofences:write') ? (
                            <Button
                                size="sm"
                                onClick={() => openCreateStudio('draw')}
                                data-testid="create-geofence-open"
                            >
                                <Plus className="h-4 w-4" />
                                <span>New geofence</span>
                            </Button>
                        ) : null}
                    </div>

                    {creating ? (
                        <form
                            onSubmit={(e) => void onCreate(e)}
                            className="flex flex-1 flex-col gap-3 overflow-y-auto p-4"
                        >
                            {/* Creation Mode Switcher */}
                            <div className="grid grid-cols-3 gap-1 rounded-md border border-border bg-muted/40 p-1">
                                <button
                                    type="button"
                                    onClick={() => {
                                        setBuilderMode('draw');
                                        setPickedPin(null);
                                        setSelectedBoundary(null);
                                        setFormError(null);
                                    }}
                                    className={`flex items-center justify-center gap-1 rounded px-2 py-1.5 text-xs font-medium transition-colors ${
                                        builderMode === 'draw'
                                            ? 'bg-background text-foreground shadow-sm'
                                            : 'text-muted-foreground hover:text-foreground'
                                    }`}
                                >
                                    <PenTool className="h-3.5 w-3.5" />
                                    <span>Draw</span>
                                </button>
                                <button
                                    type="button"
                                    onClick={() => {
                                        setBuilderMode('pick');
                                        setDrawVertices([]);
                                        setFormError(null);
                                    }}
                                    data-testid="gf-mode-pick"
                                    className={`flex items-center justify-center gap-1 rounded px-2 py-1.5 text-xs font-medium transition-colors ${
                                        builderMode === 'pick'
                                            ? 'bg-background text-foreground shadow-sm'
                                            : 'text-muted-foreground hover:text-foreground'
                                    }`}
                                >
                                    <MapPin className="h-3.5 w-3.5" />
                                    <span>Pick Map</span>
                                </button>
                                <button
                                    type="button"
                                    onClick={() => {
                                        setBuilderMode('search');
                                        setDrawVertices([]);
                                        setPickedPin(null);
                                        setFormError(null);
                                    }}
                                    data-testid="gf-mode-search"
                                    className={`flex items-center justify-center gap-1 rounded px-2 py-1.5 text-xs font-medium transition-colors ${
                                        builderMode === 'search'
                                            ? 'bg-background text-foreground shadow-sm'
                                            : 'text-muted-foreground hover:text-foreground'
                                    }`}
                                >
                                    <Search className="h-3.5 w-3.5" />
                                    <span>Search</span>
                                </button>
                            </div>

                            {formError ? (
                                <div
                                    role="alert"
                                    data-testid="geofence-form-error"
                                    className="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive"
                                >
                                    {formError}
                                </div>
                            ) : null}

                            {/* Mode 1: Direct Drawing */}
                            {builderMode === 'draw' ? (
                                <div className="space-y-3 rounded-md border border-border bg-muted/20 p-3">
                                    <div className="grid grid-cols-3 gap-1.5">
                                        {(['circle', 'polygon', 'linestring'] as const).map((shape) => (
                                            <Button
                                                key={shape}
                                                type="button"
                                                size="sm"
                                                variant={form.area_type === shape ? 'default' : 'outline'}
                                                onClick={() => {
                                                    setDrawVertices([]);
                                                    setForm((prev) => ({
                                                        ...prev,
                                                        area_type: shape,
                                                        geojson: shape === 'circle' ? DEFAULT_CIRCLE_JSON : '',
                                                        radius_m: shape === 'polygon' ? '' : prev.radius_m || (shape === 'circle' ? '500' : '100'),
                                                    }));
                                                }}
                                            >
                                                {shape === 'linestring' ? 'Corridor' : shape.charAt(0).toUpperCase() + shape.slice(1)}
                                            </Button>
                                        ))}
                                    </div>
                                    <p className="text-[11px] text-muted-foreground">
                                        {form.area_type === 'circle'
                                            ? 'Click the map to place the center, then click again to set radius (or drag slider below).'
                                            : form.area_type === 'polygon'
                                              ? `Click vertices on the map to outline your zone (${drawVertices.length} placed, min 3).`
                                              : `Click points along a road or route (${drawVertices.length} placed, min 2).`}
                                    </p>
                                    {form.area_type !== 'polygon' ? (
                                        <div className="space-y-1.5">
                                            <div className="flex items-center justify-between text-xs">
                                                <Label htmlFor="gf-radius">
                                                    {form.area_type === 'circle' ? 'Radius (meters)' : 'Corridor width (m)'}
                                                </Label>
                                                <span className="font-mono text-muted-foreground">
                                                    {formatDistance(Number(form.radius_m) || 0, distanceUnit)}
                                                </span>
                                            </div>
                                            <input
                                                type="range"
                                                min={form.area_type === 'circle' ? 50 : 20}
                                                max={form.area_type === 'circle' ? 25000 : 2000}
                                                step={form.area_type === 'circle' ? 50 : 10}
                                                value={Math.min(
                                                    Number(form.radius_m) || 500,
                                                    form.area_type === 'circle' ? 25000 : 2000,
                                                )}
                                                onChange={(e) => setForm({ ...form, radius_m: e.target.value })}
                                                className="w-full accent-primary"
                                            />
                                            <Input
                                                id="gf-radius"
                                                type="number"
                                                min="1"
                                                value={form.radius_m}
                                                onChange={(e) => setForm({ ...form, radius_m: e.target.value })}
                                                required
                                            />
                                        </div>
                                    ) : null}
                                    <div className="flex gap-2">
                                        <Button
                                            type="button"
                                            size="sm"
                                            variant="outline"
                                            disabled={drawVertices.length === 0}
                                            onClick={() => syncDrawVerticesToForm(form.area_type, drawVertices.slice(0, -1))}
                                        >
                                            <Undo2 className="h-3.5 w-3.5" />
                                            <span>Undo</span>
                                        </Button>
                                        <Button
                                            type="button"
                                            size="sm"
                                            variant="outline"
                                            disabled={drawVertices.length === 0}
                                            onClick={() => {
                                                setDrawVertices([]);
                                                setForm((prev) => ({
                                                    ...prev,
                                                    geojson: prev.area_type === 'circle' ? DEFAULT_CIRCLE_JSON : '',
                                                }));
                                            }}
                                        >
                                            Clear
                                        </Button>
                                    </div>
                                </div>
                            ) : null}

                            {/* Mode 2: Pick Area / City / District / State directly from Map */}
                            {builderMode === 'pick' ? (
                                <div className="space-y-3 rounded-md border border-border bg-muted/20 p-3">
                                    <div className="space-y-1.5">
                                        <Label htmlFor="gf-level">Boundary Level</Label>
                                        <Select
                                            value={boundaryLevel}
                                            onValueChange={(v) => setBoundaryLevel(v as BoundaryLevel)}
                                        >
                                            <SelectTrigger id="gf-level">
                                                <SelectValue placeholder="Select boundary level" />
                                            </SelectTrigger>
                                            <SelectContent>
                                                <SelectItem value="area">Area / Suburb / Locality</SelectItem>
                                                <SelectItem value="city">City / Town</SelectItem>
                                                <SelectItem value="district">District / County</SelectItem>
                                                <SelectItem value="state">State / Province</SelectItem>
                                            </SelectContent>
                                        </Select>
                                    </div>
                                    <p className="text-[11px] text-muted-foreground">
                                        Click anywhere on the map to fetch the real OpenStreetMap administrative boundary for that{' '}
                                        <span className="font-medium text-foreground">{boundaryLevel}</span>.
                                    </p>
                                    {boundaryLoading ? (
                                        <div className="flex items-center gap-2 text-xs text-primary">
                                            <Loader2 className="h-3.5 w-3.5 animate-spin" />
                                            <span>Fetching {boundaryLevel} boundary...</span>
                                        </div>
                                    ) : null}
                                    {selectedBoundary ? (
                                        <div className="rounded-md border border-purple-500/30 bg-purple-500/5 p-2 text-xs">
                                            <div className="flex items-center justify-between gap-2">
                                                <span className="font-semibold">{selectedBoundary.name}</span>
                                                <Badge variant="outline">{selectedBoundary.addresstype || boundaryLevel}</Badge>
                                            </div>
                                            <p className="mt-1 line-clamp-2 text-[11px] text-muted-foreground">
                                                {selectedBoundary.display_name}
                                            </p>
                                            <p className="mt-1 text-[10px] text-muted-foreground">
                                                {selectedBoundary.vertex_count} vertices
                                                {selectedBoundary.simplified ? ' (auto-simplified for PostGIS)' : ''}
                                            </p>
                                        </div>
                                    ) : null}
                                </div>
                            ) : null}

                            {/* Mode 3: Search Area / City / District / State */}
                            {builderMode === 'search' ? (
                                <div className="space-y-3 rounded-md border border-border bg-muted/20 p-3">
                                    <div className="flex gap-1.5">
                                        <Input
                                            placeholder="e.g. T. Nagar, Chennai, Tamil Nadu"
                                            value={boundaryQuery}
                                            onChange={(e) => setBoundaryQuery(e.target.value)}
                                            onKeyDown={(e) => {
                                                if (e.key === 'Enter') {
                                                    void handleBoundarySearch(e);
                                                }
                                            }}
                                            data-testid="gf-boundary-search-input"
                                        />
                                        <Button
                                            type="button"
                                            size="sm"
                                            disabled={boundaryLoading}
                                            onClick={(e) => void handleBoundarySearch(e)}
                                            data-testid="gf-boundary-search-btn"
                                        >
                                            {boundaryLoading ? <Loader2 className="h-4 w-4 animate-spin" /> : 'Find'}
                                        </Button>
                                    </div>
                                    {boundaryResults.length > 0 ? (
                                        <div className="flex max-h-44 flex-col gap-1 overflow-y-auto">
                                            {boundaryResults.map((b, idx) => {
                                                const active = selectedBoundary?.display_name === b.display_name;
                                                return (
                                                    <button
                                                        key={`${b.name}-${idx}`}
                                                        type="button"
                                                        onClick={() => applyBoundary(b)}
                                                        className={`rounded-md border p-2 text-left text-xs transition-colors ${
                                                            active
                                                                ? 'border-purple-600 bg-purple-500/10'
                                                                : 'border-border bg-background hover:bg-accent'
                                                        }`}
                                                    >
                                                        <div className="flex items-center justify-between gap-2">
                                                            <span className="truncate font-medium">{b.name}</span>
                                                            <Badge variant="outline">{b.addresstype || b.type}</Badge>
                                                        </div>
                                                        <p className="mt-0.5 truncate text-[10px] text-muted-foreground">
                                                            {b.display_name} · {b.vertex_count} pts
                                                        </p>
                                                    </button>
                                                );
                                            })}
                                        </div>
                                    ) : (
                                        <p className="text-[11px] text-muted-foreground">
                                            Search any suburb, city, district, or state to import its real polygon boundary.
                                        </p>
                                    )}
                                </div>
                            ) : null}

                            {/* Metadata */}
                            <div className="space-y-1.5">
                                <Label htmlFor="gf-name">Name</Label>
                                <Input
                                    id="gf-name"
                                    placeholder="e.g. Chennai Depot, Anna Nagar Zone"
                                    value={form.name}
                                    onChange={(e) => setForm({ ...form, name: e.target.value })}
                                    required
                                />
                            </div>
                            <div className="space-y-1.5">
                                <Label htmlFor="gf-desc">Description</Label>
                                <Input
                                    id="gf-desc"
                                    placeholder="Optional notes"
                                    value={form.description}
                                    onChange={(e) => setForm({ ...form, description: e.target.value })}
                                />
                            </div>

                            <details className="rounded-md border border-border p-2 text-xs">
                                <summary className="cursor-pointer font-medium text-muted-foreground">
                                    Advanced GeoJSON
                                </summary>
                                <div className="mt-2 space-y-1.5">
                                    <Label htmlFor="gf-geojson">Geometry ([longitude, latitude])</Label>
                                    <textarea
                                        id="gf-geojson"
                                        rows={4}
                                        value={form.geojson}
                                        onChange={(e) => setForm({ ...form, geojson: e.target.value })}
                                        className="w-full rounded-md border border-border bg-background p-2 font-mono text-[11px]"
                                    />
                                </div>
                            </details>

                            <div className="mt-auto flex gap-2 pt-2">
                                <Button type="button" variant="outline" className="flex-1" onClick={closeCreateStudio}>
                                    Cancel
                                </Button>
                                <Button
                                    type="submit"
                                    className="flex-1"
                                    disabled={submitting}
                                    data-testid="create-geofence-submit"
                                >
                                    {submitting ? 'Saving...' : 'Create'}
                                </Button>
                            </div>
                        </form>
                    ) : (
                        <div className="flex flex-1 flex-col gap-3 overflow-hidden p-4">
                            <div className="relative">
                                <Search className="absolute top-2.5 left-2.5 h-4 w-4 text-muted-foreground" />
                                <Input
                                    className="pl-8"
                                    placeholder="Search configured zones..."
                                    value={listQuery}
                                    onChange={(e) => setListQuery(e.target.value)}
                                />
                            </div>

                            {can(user, 'geofences:write') ? (
                                <div className="grid grid-cols-3 gap-1.5">
                                    <Button size="sm" variant="outline" onClick={() => openCreateStudio('draw')}>
                                        <PenTool className="h-3.5 w-3.5" />
                                        <span>Draw</span>
                                    </Button>
                                    <Button size="sm" variant="outline" onClick={() => openCreateStudio('pick')}>
                                        <MapPin className="h-3.5 w-3.5" />
                                        <span>Pick Map</span>
                                    </Button>
                                    <Button size="sm" variant="outline" onClick={() => openCreateStudio('search')}>
                                        <Search className="h-3.5 w-3.5" />
                                        <span>Area/State</span>
                                    </Button>
                                </div>
                            ) : null}

                            <div className="flex flex-1 flex-col gap-1.5 overflow-y-auto pr-0.5">
                                {filteredGeofences.length === 0 ? (
                                    <p className="py-8 text-center text-sm text-muted-foreground">
                                        No geofences match your search.
                                    </p>
                                ) : (
                                    filteredGeofences.map((g) => {
                                        const active = g.id === selectedId;
                                        return (
                                            <div
                                                key={g.id}
                                                className={`flex items-start justify-between gap-2 rounded-md border p-2.5 text-xs transition-colors ${
                                                    active
                                                        ? 'border-emerald-600 bg-emerald-500/5'
                                                        : 'border-border hover:bg-accent/50'
                                                }`}
                                            >
                                                <button
                                                    type="button"
                                                    onClick={() => focusGeofence(g)}
                                                    className="min-w-0 flex-1 text-left"
                                                >
                                                    <div className="flex items-center gap-2">
                                                        <span className="truncate font-semibold">{g.name}</span>
                                                        <Badge variant="outline">{g.area_type}</Badge>
                                                    </div>
                                                    <p className="mt-1 truncate text-[11px] text-muted-foreground">
                                                        {g.radius_m
                                                            ? `${formatDistance(g.radius_m, distanceUnit)} · `
                                                            : ''}
                                                        {g.description || 'No description'}
                                                    </p>
                                                </button>
                                                {can(user, 'geofences:write') ? (
                                                    <Button
                                                        variant="ghost"
                                                        size="icon"
                                                        className="h-7 w-7 shrink-0"
                                                        aria-label={`Delete ${g.name}`}
                                                        onClick={() => void onDelete(g.id)}
                                                    >
                                                        <Trash2 className="h-3.5 w-3.5 text-destructive" />
                                                    </Button>
                                                ) : null}
                                            </div>
                                        );
                                    })
                                )}
                            </div>
                        </div>
                    )}
                </aside>

                {/* Right Interactive Map Area */}
                <div className="relative min-h-[460px] min-w-0 flex-1 overflow-hidden rounded-lg border border-border">
                    <div className="absolute top-3 left-3 z-10 flex flex-wrap items-center gap-2">
                        <Button size="sm" variant="secondary" onClick={fitAllGeofences} disabled={geofences.length === 0}>
                            <LocateFixed className="h-4 w-4" />
                            <span>Fit Zones</span>
                        </Button>
                        <Button
                            size="sm"
                            variant="secondary"
                            onClick={() =>
                                setStyleUrl((u) => {
                                    const liberty = 'https://tiles.openfreemap.org/styles/liberty';
                                    const positron = 'https://tiles.openfreemap.org/styles/positron';
                                    if (u === liberty) {
                                        return positron;
                                    }
                                    return baseStyleUrl === liberty ? liberty : baseStyleUrl;
                                })
                            }
                        >
                            <Layers className="h-4 w-4" />
                            <span>Style</span>
                        </Button>
                        {creating ? (
                            <Badge variant="default" className="bg-purple-600 text-white shadow-sm">
                                {builderMode === 'draw'
                                    ? `Drawing ${form.area_type} — click map`
                                    : builderMode === 'pick'
                                      ? `Pick ${boundaryLevel} — click map`
                                      : 'Previewing searched boundary'}
                            </Badge>
                        ) : null}
                    </div>

                    <div className="absolute inset-0">
                        <ErrorBoundary>
                            <GeofenceStudioMap
                                styleUrl={styleUrl}
                                geofences={geofences}
                                selectedId={selectedId}
                                interactiveMode={interactiveMode}
                                draft={draftPreview}
                                pickedPin={pickedPin}
                                fitTarget={fitTarget}
                                onSelectGeofence={setSelectedId}
                                onMapClick={(lon, lat) => void handleMapClick(lon, lat)}
                            />
                        </ErrorBoundary>
                    </div>
                </div>
            </div>
        </AppShell>
    );
}
