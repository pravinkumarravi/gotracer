import { Download, Pause, Play } from 'lucide-react';
import * as React from 'react';
import { toast } from 'sonner';

import { AppShell } from '@/components/layout/AppShell';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { ApiError, apiRequest } from '@/lib/api';
import { formatCoord, formatDistance, formatSpeed, formatUTCDateTime } from '@/lib/units';
import type { AppSharedProps } from '@/types';
import type { DeviceDTO, EventDTO } from '@/types/fleet';
import type { PositionPointDTO, StopDTO, SummaryDTO, TripDTO } from '@/types/reports';

interface Props extends AppSharedProps {
    devices: DeviceDTO[];
}

type Tab = 'route' | 'trips' | 'stops' | 'summary' | 'events';

export default function ReportsIndex({ appName, version, auth, devices }: Props) {
    const user = auth?.user;
    const tz = user?.timezone || 'UTC';
    const [tab, setTab] = React.useState<Tab>('route');
    const [deviceId, setDeviceId] = React.useState(devices[0]?.id ?? '');
    const [loading, setLoading] = React.useState(false);

    const [route, setRoute] = React.useState<PositionPointDTO[]>([]);
    const [trips, setTrips] = React.useState<TripDTO[]>([]);
    const [stops, setStops] = React.useState<StopDTO[]>([]);
    const [summaries, setSummaries] = React.useState<SummaryDTO[]>([]);
    const [events, setEvents] = React.useState<EventDTO[]>([]);

    // Replay scrubber state
    const [playing, setPlaying] = React.useState(false);
    const [replayIdx, setReplayIdx] = React.useState(0);
    const [replaySpeed, setReplaySpeed] = React.useState(1);

    React.useEffect(() => {
        if (!playing || route.length === 0) {
            return;
        }
        const timer = window.setInterval(
            () => {
                setReplayIdx((prev) => {
                    if (prev + 1 >= route.length) {
                        setPlaying(false);
                        return prev;
                    }
                    return prev + 1;
                });
            },
            Math.max(100, 1000 / replaySpeed),
        );
        return () => window.clearInterval(timer);
    }, [playing, replaySpeed, route.length]);

    const runReport = async () => {
        if (!deviceId) {
            toast.error('Select a device first.');
            return;
        }
        setLoading(true);
        setPlaying(false);
        setReplayIdx(0);
        try {
            const qs = `device_id=${encodeURIComponent(deviceId)}`;
            if (tab === 'route') {
                const res = await apiRequest<{ data: PositionPointDTO[] }>(`/api/v1/reports/route?${qs}`);
                setRoute(res.data || []);
            } else if (tab === 'trips') {
                const res = await apiRequest<{ data: TripDTO[] }>(`/api/v1/reports/trips?${qs}`);
                setTrips(res.data || []);
            } else if (tab === 'stops') {
                const res = await apiRequest<{ data: StopDTO[] }>(`/api/v1/reports/stops?${qs}`);
                setStops(res.data || []);
            } else if (tab === 'summary') {
                const res = await apiRequest<{ data: SummaryDTO[] }>(`/api/v1/reports/summary?${qs}`);
                setSummaries(res.data || []);
            } else {
                const res = await apiRequest<{ data: EventDTO[] }>(`/api/v1/reports/events?${qs}`);
                setEvents(res.data || []);
            }
        } catch (err) {
            toast.error(err instanceof ApiError ? err.message : 'Failed to load report.');
        } finally {
            setLoading(false);
        }
    };

    const currentPoint = route[replayIdx] ?? null;

    return (
        <AppShell appName={appName || 'Traccar Go'} version={version} user={user}>
            <div className="mx-auto max-w-6xl space-y-6">
                <div className="flex flex-wrap items-center justify-between gap-3">
                    <div>
                        <h1 className="text-xl font-semibold tracking-tight">Reports & Replay</h1>
                        <p className="text-sm text-muted-foreground">
                            Route playback, trips/stops segmentation, summary totals, and CSV/XLSX exports.
                        </p>
                    </div>
                    {deviceId ? (
                        <div className="flex flex-wrap gap-2">
                            <a
                                href={`/api/v1/reports/route.csv?device_id=${encodeURIComponent(deviceId)}`}
                                className="inline-flex h-8 items-center gap-1.5 rounded-md border border-input bg-background px-3 text-xs font-medium hover:bg-accent"
                            >
                                <Download className="h-3.5 w-3.5" />
                                Route CSV
                            </a>
                            <a
                                href={`/api/v1/reports/trips.csv?device_id=${encodeURIComponent(deviceId)}`}
                                className="inline-flex h-8 items-center gap-1.5 rounded-md border border-input bg-background px-3 text-xs font-medium hover:bg-accent"
                            >
                                <Download className="h-3.5 w-3.5" />
                                Trips CSV
                            </a>
                            <a
                                href={`/api/v1/reports/summary.xlsx?device_id=${encodeURIComponent(deviceId)}`}
                                className="inline-flex h-8 items-center gap-1.5 rounded-md border border-input bg-background px-3 text-xs font-medium hover:bg-accent"
                            >
                                <Download className="h-3.5 w-3.5" />
                                Summary XLSX
                            </a>
                        </div>
                    ) : null}
                </div>

                <Card>
                    <CardContent className="flex flex-wrap items-end gap-4 pt-6">
                        <div className="min-w-56 space-y-1.5">
                            <Label htmlFor="report-device">Device</Label>
                            <Select value={deviceId} onValueChange={setDeviceId} disabled={devices.length === 0}>
                                <SelectTrigger id="report-device">
                                    <SelectValue placeholder={devices.length === 0 ? 'No devices' : 'Select device'} />
                                </SelectTrigger>
                                <SelectContent>
                                    {devices.map((d) => (
                                        <SelectItem key={d.id} value={d.id}>
                                            {d.name}
                                        </SelectItem>
                                    ))}
                                </SelectContent>
                            </Select>
                        </div>

                        <div className="flex flex-wrap gap-1.5">
                            {(['route', 'trips', 'stops', 'summary', 'events'] as const).map((t) => (
                                <Button
                                    key={t}
                                    size="sm"
                                    variant={tab === t ? 'default' : 'outline'}
                                    onClick={() => setTab(t)}
                                >
                                    {t.charAt(0).toUpperCase() + t.slice(1)}
                                </Button>
                            ))}
                        </div>

                        <Button onClick={() => void runReport()} disabled={loading || !deviceId}>
                            {loading ? 'Loading...' : 'Generate'}
                        </Button>
                    </CardContent>
                </Card>

                {tab === 'route' && route.length > 0 ? (
                    <Card>
                        <CardHeader className="pb-3">
                            <CardTitle className="text-base">Route Replay Scrubber</CardTitle>
                        </CardHeader>
                        <CardContent className="space-y-3">
                            <div className="flex flex-wrap items-center gap-3">
                                <Button size="sm" variant="outline" onClick={() => setPlaying((p) => !p)}>
                                    {playing ? <Pause className="h-4 w-4" /> : <Play className="h-4 w-4" />}
                                    <span>{playing ? 'Pause' : 'Play'}</span>
                                </Button>
                                {[1, 2, 4, 8].map((s) => (
                                    <Button
                                        key={s}
                                        size="sm"
                                        variant={replaySpeed === s ? 'default' : 'ghost'}
                                        onClick={() => setReplaySpeed(s)}
                                    >
                                        {s}x
                                    </Button>
                                ))}
                                <input
                                    type="range"
                                    min={0}
                                    max={Math.max(0, route.length - 1)}
                                    value={replayIdx}
                                    onChange={(e) => setReplayIdx(Number(e.target.value))}
                                    className="flex-1"
                                    aria-label="Replay timeline"
                                />
                            </div>
                            {currentPoint ? (
                                <p className="text-xs text-muted-foreground">
                                    {formatUTCDateTime(currentPoint.fix_time, tz)} ·{' '}
                                    {formatCoord(currentPoint.latitude, 'lat')},{' '}
                                    {formatCoord(currentPoint.longitude, 'lon')} ·{' '}
                                    {formatSpeed(currentPoint.speed_kph, 'kph')}
                                </p>
                            ) : null}
                        </CardContent>
                    </Card>
                ) : null}

                <Card>
                    <CardHeader>
                        <CardTitle className="capitalize">{tab} Results</CardTitle>
                    </CardHeader>
                    <CardContent>
                        {tab === 'route' ? (
                            route.length === 0 ? (
                                <p className="py-6 text-center text-sm text-muted-foreground">
                                    Generate a report to view route points.
                                </p>
                            ) : (
                                <Table>
                                    <TableHeader>
                                        <TableRow>
                                            <TableHead>Time</TableHead>
                                            <TableHead>Coords</TableHead>
                                            <TableHead>Speed</TableHead>
                                            <TableHead>Address</TableHead>
                                        </TableRow>
                                    </TableHeader>
                                    <TableBody>
                                        {route.slice(0, 100).map((p) => (
                                            <TableRow key={p.id}>
                                                <TableCell className="text-xs">
                                                    {formatUTCDateTime(p.fix_time, tz)}
                                                </TableCell>
                                                <TableCell className="text-xs">
                                                    {formatCoord(p.latitude, 'lat')}, {formatCoord(p.longitude, 'lon')}
                                                </TableCell>
                                                <TableCell className="text-xs">
                                                    {formatSpeed(p.speed_kph, 'kph')}
                                                </TableCell>
                                                <TableCell className="text-xs text-muted-foreground">
                                                    {p.address || '—'}
                                                </TableCell>
                                            </TableRow>
                                        ))}
                                    </TableBody>
                                </Table>
                            )
                        ) : tab === 'trips' ? (
                            <Table>
                                <TableHeader>
                                    <TableRow>
                                        <TableHead>Start</TableHead>
                                        <TableHead>End</TableHead>
                                        <TableHead>Distance</TableHead>
                                        <TableHead>Max Speed</TableHead>
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {trips.map((t, i) => (
                                        <TableRow key={i}>
                                            <TableCell className="text-xs">
                                                {formatUTCDateTime(t.start_time, tz)}
                                            </TableCell>
                                            <TableCell className="text-xs">
                                                {formatUTCDateTime(t.end_time, tz)}
                                            </TableCell>
                                            <TableCell className="text-xs">
                                                {formatDistance(t.distance_m, 'km')}
                                            </TableCell>
                                            <TableCell className="text-xs">
                                                {formatSpeed(t.max_speed_kph, 'kph')}
                                            </TableCell>
                                        </TableRow>
                                    ))}
                                </TableBody>
                            </Table>
                        ) : tab === 'stops' ? (
                            <Table>
                                <TableHeader>
                                    <TableRow>
                                        <TableHead>Start</TableHead>
                                        <TableHead>End</TableHead>
                                        <TableHead>Duration (s)</TableHead>
                                        <TableHead>Location</TableHead>
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {stops.map((s, i) => (
                                        <TableRow key={i}>
                                            <TableCell className="text-xs">
                                                {formatUTCDateTime(s.start_time, tz)}
                                            </TableCell>
                                            <TableCell className="text-xs">
                                                {formatUTCDateTime(s.end_time, tz)}
                                            </TableCell>
                                            <TableCell className="text-xs">{s.duration_sec}</TableCell>
                                            <TableCell className="text-xs">
                                                {formatCoord(s.latitude, 'lat')}, {formatCoord(s.longitude, 'lon')}
                                            </TableCell>
                                        </TableRow>
                                    ))}
                                </TableBody>
                            </Table>
                        ) : tab === 'summary' ? (
                            <Table>
                                <TableHeader>
                                    <TableRow>
                                        <TableHead>Device</TableHead>
                                        <TableHead>Distance</TableHead>
                                        <TableHead>Avg / Max Speed</TableHead>
                                        <TableHead>Events</TableHead>
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {summaries.map((s) => (
                                        <TableRow key={s.device_id}>
                                            <TableCell className="text-xs font-medium">
                                                {s.device_name || s.device_id}
                                            </TableCell>
                                            <TableCell className="text-xs">
                                                {formatDistance(s.distance_m, 'km')}
                                            </TableCell>
                                            <TableCell className="text-xs">
                                                {formatSpeed(s.avg_speed_kph, 'kph')} /{' '}
                                                {formatSpeed(s.max_speed_kph, 'kph')}
                                            </TableCell>
                                            <TableCell className="text-xs">
                                                {s.events_count} ({s.overspeed_count} overspeed)
                                            </TableCell>
                                        </TableRow>
                                    ))}
                                </TableBody>
                            </Table>
                        ) : (
                            <Table>
                                <TableHeader>
                                    <TableRow>
                                        <TableHead>Time</TableHead>
                                        <TableHead>Type</TableHead>
                                        <TableHead>Acked</TableHead>
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {events.map((ev) => (
                                        <TableRow key={ev.id}>
                                            <TableCell className="text-xs">
                                                {formatUTCDateTime(ev.event_time, tz)}
                                            </TableCell>
                                            <TableCell className="text-xs">{ev.type}</TableCell>
                                            <TableCell className="text-xs">
                                                {ev.acknowledged_at ? 'Yes' : 'No'}
                                            </TableCell>
                                        </TableRow>
                                    ))}
                                </TableBody>
                            </Table>
                        )}
                    </CardContent>
                </Card>
            </div>
        </AppShell>
    );
}
