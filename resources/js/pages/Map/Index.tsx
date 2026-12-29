import { Bell, CheckCircle2, Crosshair, Layers, LocateFixed, Search, Shapes } from 'lucide-react';
import * as React from 'react';
import { toast } from 'sonner';

import { AppShell } from '@/components/layout/AppShell';
import { ErrorBoundary } from '@/components/layout/ErrorBoundary';
import { type DrawMode, MapCanvas } from '@/components/map/MapCanvas';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { ApiError, apiRequest } from '@/lib/api';
import { can } from '@/lib/auth';
import { appendTrailPoint, haversineMeters } from '@/lib/geojson';
import { formatCoord, formatSpeed, formatUTCDateTime } from '@/lib/units';
import type { AppSharedProps, GroupDTO } from '@/types';
import type { DeviceDTO, EventDTO, GeofenceDTO } from '@/types/fleet';

interface Props extends AppSharedProps {
    devices: DeviceDTO[];
    groups: GroupDTO[];
    geofences: GeofenceDTO[];
    unacked_events_count: number;
    recent_events: EventDTO[];
    map_style_url: string;
}

export default function MapIndex({
    appName,
    version,
    auth,
    devices: initialDevices,
    groups,
    geofences: initialGeofences,
    unacked_events_count: initialUnacked,
    recent_events: initialEvents,
    map_style_url,
}: Props) {
    const user = auth?.user;
    const tz = user?.timezone || 'UTC';
    const [devices, setDevices] = React.useState<DeviceDTO[]>(initialDevices);
    const [geofences, setGeofences] = React.useState<GeofenceDTO[]>(initialGeofences);
    const [events, setEvents] = React.useState<EventDTO[]>(initialEvents);
    const [unackedCount, setUnackedCount] = React.useState(initialUnacked);
    const [connStatus, setConnStatus] = React.useState<'live' | 'reconnecting' | 'degraded'>('live');

    const [query, setQuery] = React.useState('');
    const [statusFilter, setStatusFilter] = React.useState<'all' | 'online' | 'offline' | 'unknown'>('all');
    const [groupFilter, setGroupFilter] = React.useState<string>('all');
    const [selectedId, setSelectedId] = React.useState<string | null>(initialDevices[0]?.id ?? null);
    const [follow, setFollow] = React.useState(false);
    const [fitSignal, setFitSignal] = React.useState(0);
    const [alertsOpen, setAlertsOpen] = React.useState(false);
    const [trail, setTrail] = React.useState<[number, number][]>([]);
    const [styleUrl, setStyleUrl] = React.useState(map_style_url);

    // Interactive geofence draw state
    const [drawMode, setDrawMode] = React.useState<DrawMode>('none');
    const [drawPoints, setDrawPoints] = React.useState<[number, number][]>([]);
    const [drawName, setDrawName] = React.useState('');

    // Fallback delta polling (degrades smoothly when Reverb WebSocket is unavailable).
    React.useEffect(() => {
        const timer = window.setInterval(async () => {
            try {
                const delta = await apiRequest<{ devices: DeviceDTO[]; unacked_events_count: number }>(
                    '/api/v1/map/delta',
                );
                setDevices(delta.devices || []);
                setUnackedCount(delta.unacked_events_count ?? 0);
                setConnStatus('live');
            } catch {
                setConnStatus('degraded');
            }
        }, 5000);
        return () => window.clearInterval(timer);
    }, []);

    // Track up to 50 trail points for the selected device.
    const selectedDevice = React.useMemo(() => devices.find((d) => d.id === selectedId) ?? null, [devices, selectedId]);

    React.useEffect(() => {
        setTrail([]);
    }, [selectedId]);

    React.useEffect(() => {
        const lp = selectedDevice?.latest_position;
        if (!lp) {
            return;
        }
        setTrail((prev) => appendTrailPoint(prev, lp.longitude, lp.latitude, 50));
    }, [selectedDevice?.latest_position?.latitude, selectedDevice?.latest_position?.longitude]);

    const filteredDevices = React.useMemo(() => {
        const q = query.trim().toLowerCase();
        return devices.filter((d) => {
            if (statusFilter !== 'all' && d.status !== statusFilter) {
                return false;
            }
            if (groupFilter !== 'all' && d.group_id !== groupFilter) {
                return false;
            }
            if (q && !d.name.toLowerCase().includes(q) && !d.unique_id.toLowerCase().includes(q)) {
                return false;
            }
            return true;
        });
    }, [devices, query, statusFilter, groupFilter]);

    const handleDrawClick = (lon: number, lat: number) => {
        if (drawMode === 'circle') {
            setDrawPoints((prev) => (prev.length >= 2 ? [[lon, lat]] : [...prev, [lon, lat]]));
            return;
        }
        setDrawPoints((prev) => [...prev, [lon, lat]]);
    };

    const saveDrawnGeofence = async () => {
        if (!drawName.trim()) {
            toast.error('Enter a geofence name first.');
            return;
        }
        let body: Record<string, unknown> | null = null;
        if (drawMode === 'circle' && drawPoints.length === 2) {
            const [c, edge] = drawPoints;
            const radius = Math.max(10, Math.round(haversineMeters(c[1], c[0], edge[1], edge[0])));
            body = {
                name: drawName.trim(),
                area_type: 'circle',
                geometry: { type: 'Point', coordinates: c },
                radius_m: radius,
            };
        } else if (drawMode === 'polygon' && drawPoints.length >= 3) {
            const ring = [...drawPoints, drawPoints[0]];
            body = {
                name: drawName.trim(),
                area_type: 'polygon',
                geometry: { type: 'Polygon', coordinates: [ring] },
            };
        } else if (drawMode === 'linestring' && drawPoints.length >= 2) {
            body = {
                name: drawName.trim(),
                area_type: 'linestring',
                geometry: { type: 'LineString', coordinates: drawPoints },
                radius_m: 100,
            };
        }
        if (!body) {
            toast.error('Click more points on the map before saving.');
            return;
        }
        try {
            const created = await apiRequest<GeofenceDTO>('/api/v1/geofences', {
                method: 'POST',
                body: JSON.stringify(body),
            });
            setGeofences((prev) => [...prev, created]);
            setDrawMode('none');
            setDrawPoints([]);
            setDrawName('');
            toast.success('Geofence created.');
        } catch (err) {
            toast.error(err instanceof ApiError ? err.message : 'Unable to save geofence.');
        }
    };

    const acknowledgeEvent = async (ev: EventDTO) => {
        try {
            const updated = await apiRequest<EventDTO>(`/api/v1/events/${ev.id}/acknowledge`, { method: 'POST' });
            setEvents((prev) => prev.map((x) => (x.id === ev.id ? updated : x)));
            setUnackedCount((c) => Math.max(0, c - 1));
            toast.success('Alert acknowledged.');
        } catch (err) {
            toast.error(err instanceof ApiError ? err.message : 'Unable to acknowledge alert.');
        }
    };

    return (
        <AppShell appName={appName || 'Traccar Go'} version={version} user={user}>
            <div className="flex h-[calc(100vh-6.5rem)] min-h-[540px] flex-col gap-3 md:flex-row">
                {/* Fleet Drawer */}
                <aside className="flex w-full shrink-0 flex-col gap-3 overflow-y-auto rounded-lg border border-border bg-card p-3 md:w-80">
                    <div className="flex items-center justify-between">
                        <h1 className="text-sm font-semibold">Live Fleet ({filteredDevices.length})</h1>
                        <Badge
                            variant={connStatus === 'live' ? 'success' : 'secondary'}
                            data-testid="connection-status"
                        >
                            {connStatus}
                        </Badge>
                    </div>

                    <div className="relative">
                        <Search className="absolute top-2.5 left-2.5 h-4 w-4 text-muted-foreground" />
                        <Input
                            className="pl-8"
                            placeholder="Search devices..."
                            value={query}
                            onChange={(e) => setQuery(e.target.value)}
                            data-testid="map-search"
                        />
                    </div>

                    <div className="flex gap-2">
                        <Select
                            value={statusFilter}
                            onValueChange={(v) => setStatusFilter(v as typeof statusFilter)}
                        >
                            <SelectTrigger aria-label="Status filter" className="h-8 text-xs">
                                <SelectValue placeholder="All Status" />
                            </SelectTrigger>
                            <SelectContent>
                                <SelectItem value="all">All Status</SelectItem>
                                <SelectItem value="online">Online</SelectItem>
                                <SelectItem value="offline">Offline</SelectItem>
                                <SelectItem value="unknown">Unknown</SelectItem>
                            </SelectContent>
                        </Select>
                        <Select value={groupFilter} onValueChange={setGroupFilter}>
                            <SelectTrigger aria-label="Group filter" className="h-8 text-xs">
                                <SelectValue placeholder="All Groups" />
                            </SelectTrigger>
                            <SelectContent>
                                <SelectItem value="all">All Groups</SelectItem>
                                {groups.map((g) => (
                                    <SelectItem key={g.id} value={g.id}>
                                        {g.name}
                                    </SelectItem>
                                ))}
                            </SelectContent>
                        </Select>
                    </div>

                    <div className="flex flex-col gap-1.5">
                        {filteredDevices.length === 0 ? (
                            <p className="py-4 text-center text-xs text-muted-foreground">No matching devices.</p>
                        ) : (
                            filteredDevices.map((d) => {
                                const active = d.id === selectedId;
                                const ignition = d.latest_position?.attributes?.ignition === true;
                                return (
                                    <button
                                        key={d.id}
                                        type="button"
                                        onClick={() => setSelectedId(d.id)}
                                        className={`rounded-md border p-2 text-left text-xs transition-colors ${
                                            active ? 'border-primary bg-accent' : 'border-border hover:bg-accent/50'
                                        }`}
                                    >
                                        <div className="flex items-center justify-between gap-2">
                                            <span className="truncate font-medium">{d.name}</span>
                                            <Badge variant={d.status === 'online' ? 'success' : 'secondary'}>
                                                {d.status}
                                            </Badge>
                                        </div>
                                        <div className="mt-1 flex items-center justify-between text-[11px] text-muted-foreground">
                                            <span>
                                                {d.latest_position
                                                    ? formatSpeed(d.latest_position.speed_kph, 'kph')
                                                    : 'No fix'}
                                            </span>
                                            <span>{ignition ? 'IGN ON' : 'IGN OFF'}</span>
                                        </div>
                                    </button>
                                );
                            })
                        )}
                    </div>
                </aside>

                {/* Main Map Area */}
                <div className="relative min-h-[480px] min-w-0 flex-1 overflow-hidden rounded-lg border border-border">
                    <div className="absolute top-3 left-3 z-10 flex flex-wrap items-center gap-2">
                        <Button size="sm" variant="secondary" onClick={() => setFitSignal((n) => n + 1)}>
                            <LocateFixed className="h-4 w-4" />
                            <span>Fit Fleet</span>
                        </Button>
                        <Button
                            size="sm"
                            variant={follow ? 'default' : 'secondary'}
                            onClick={() => setFollow((f) => !f)}
                        >
                            <Crosshair className="h-4 w-4" />
                            <span>{follow ? 'Following' : 'Follow'}</span>
                        </Button>
                        <Button
                            size="sm"
                            variant="secondary"
                            title={`Switch map style (current: ${styleUrl})`}
                            onClick={() =>
                                setStyleUrl((u) => {
                                    const liberty = 'https://tiles.openfreemap.org/styles/liberty';
                                    const positron = 'https://tiles.openfreemap.org/styles/positron';
                                    if (u === liberty) {
                                        return positron;
                                    }
                                    if (u === map_style_url) {
                                        return liberty;
                                    }
                                    return map_style_url;
                                })
                            }
                        >
                            <Layers className="h-4 w-4" />
                            <span>Style</span>
                        </Button>
                        {can(user, 'geofences:write') ? (
                            <Button
                                size="sm"
                                variant={drawMode === 'none' ? 'secondary' : 'default'}
                                onClick={() => {
                                    setDrawPoints([]);
                                    setDrawMode((m) => (m === 'none' ? 'polygon' : 'none'));
                                }}
                            >
                                <Shapes className="h-4 w-4" />
                                <span>{drawMode === 'none' ? 'Draw Geofence' : 'Cancel Draw'}</span>
                            </Button>
                        ) : null}
                        <Button
                            size="sm"
                            variant="secondary"
                            onClick={() => setAlertsOpen((o) => !o)}
                            data-testid="alerts-bell"
                        >
                            <Bell className="h-4 w-4" />
                            <span>Alerts ({unackedCount})</span>
                        </Button>
                    </div>

                    {drawMode !== 'none' ? (
                        <Card className="absolute top-14 left-3 z-10 w-72 shadow-lg">
                            <CardContent className="space-y-2 p-3">
                                <div className="flex gap-1">
                                    {(['circle', 'polygon', 'linestring'] as const).map((m) => (
                                        <Button
                                            key={m}
                                            size="sm"
                                            variant={drawMode === m ? 'default' : 'outline'}
                                            onClick={() => {
                                                setDrawMode(m);
                                                setDrawPoints([]);
                                            }}
                                        >
                                            {m}
                                        </Button>
                                    ))}
                                </div>
                                <Input
                                    placeholder="Geofence name"
                                    value={drawName}
                                    onChange={(e) => setDrawName(e.target.value)}
                                />
                                <p className="text-[11px] text-muted-foreground">
                                    Points: {drawPoints.length} — click the map to place vertices.
                                </p>
                                <Button size="sm" className="w-full" onClick={() => void saveDrawnGeofence()}>
                                    Save Geofence
                                </Button>
                            </CardContent>
                        </Card>
                    ) : null}

                    {alertsOpen ? (
                        <Card className="absolute top-14 right-3 z-10 max-h-96 w-80 overflow-y-auto shadow-lg">
                            <CardHeader className="p-3 pb-2">
                                <CardTitle className="text-sm">Live Alerts</CardTitle>
                            </CardHeader>
                            <CardContent className="space-y-2 p-3 pt-0">
                                {events.length === 0 ? (
                                    <p className="text-xs text-muted-foreground">No recent alerts.</p>
                                ) : (
                                    events.map((ev) => (
                                        <div key={ev.id} className="rounded-md border border-border p-2 text-xs">
                                            <div className="flex items-center justify-between">
                                                <Badge variant="outline">{ev.type}</Badge>
                                                <span className="text-[10px] text-muted-foreground">
                                                    {formatUTCDateTime(ev.event_time, tz)}
                                                </span>
                                            </div>
                                            <div className="mt-1.5 flex items-center justify-between">
                                                <Button
                                                    variant="ghost"
                                                    size="sm"
                                                    onClick={() => {
                                                        setSelectedId(ev.device_id);
                                                        setFollow(true);
                                                    }}
                                                >
                                                    Jump
                                                </Button>
                                                {!ev.acknowledged_at && can(user, 'events:acknowledge') ? (
                                                    <Button
                                                        variant="outline"
                                                        size="sm"
                                                        onClick={() => void acknowledgeEvent(ev)}
                                                    >
                                                        <CheckCircle2 className="h-3.5 w-3.5" />
                                                        <span>Ack</span>
                                                    </Button>
                                                ) : null}
                                            </div>
                                        </div>
                                    ))
                                )}
                            </CardContent>
                        </Card>
                    ) : null}

                    <div className="absolute inset-0">
                        <ErrorBoundary>
                            <MapCanvas
                                styleUrl={styleUrl}
                                devices={devices}
                                geofences={geofences}
                                selectedDeviceId={selectedId}
                                followSelected={follow}
                                trail={trail}
                                drawMode={drawMode}
                                drawPoints={drawPoints}
                                fitFleetSignal={fitSignal}
                                onSelectDevice={setSelectedId}
                                onDrawClick={handleDrawClick}
                            />
                        </ErrorBoundary>
                    </div>

                    {selectedDevice?.latest_position ? (
                        <Card className="absolute right-3 bottom-3 left-3 z-10 shadow-md md:right-auto md:w-80">
                            <CardContent className="grid grid-cols-2 gap-2 p-3 text-xs">
                                <div className="col-span-2 flex items-center justify-between">
                                    <span className="font-semibold">{selectedDevice.name}</span>
                                    <Badge variant={selectedDevice.status === 'online' ? 'success' : 'secondary'}>
                                        {selectedDevice.status}
                                    </Badge>
                                </div>
                                <div>
                                    <span className="text-muted-foreground">Speed: </span>
                                    {formatSpeed(selectedDevice.latest_position.speed_kph, 'kph')}
                                </div>
                                <div>
                                    <span className="text-muted-foreground">Course: </span>
                                    {selectedDevice.latest_position.course.toFixed(0)}°
                                </div>
                                <div className="col-span-2 text-muted-foreground">
                                    {formatCoord(selectedDevice.latest_position.latitude, 'lat')},{' '}
                                    {formatCoord(selectedDevice.latest_position.longitude, 'lon')}
                                </div>
                                {selectedDevice.latest_position.address ? (
                                    <div className="col-span-2 truncate text-muted-foreground">
                                        {selectedDevice.latest_position.address}
                                    </div>
                                ) : null}
                                <div className="col-span-2 text-[11px] text-muted-foreground">
                                    Updated {formatUTCDateTime(selectedDevice.latest_position.fix_time, tz)}
                                </div>
                            </CardContent>
                        </Card>
                    ) : null}
                </div>
            </div>
        </AppShell>
    );
}
