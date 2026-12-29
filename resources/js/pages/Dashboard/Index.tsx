import { Link, router } from '@inertiajs/react';
import {
    Activity,
    AlertTriangle,
    ArrowRight,
    CheckCircle2,
    Gauge,
    MapPin,
    Navigation,
    Radio,
    Route,
    Terminal,
    WifiOff,
    Wrench,
} from 'lucide-react';
import * as React from 'react';
import {
    Bar,
    BarChart,
    CartesianGrid,
    Cell,
    Pie,
    PieChart,
    ResponsiveContainer,
    Tooltip,
    XAxis,
    YAxis,
} from 'recharts';
import { toast } from 'sonner';

import { AppShell } from '@/components/layout/AppShell';
import { ErrorBoundary } from '@/components/layout/ErrorBoundary';
import { MapCanvas } from '@/components/map/MapCanvas';
import { Badge } from '@/components/ui/badge';
import { Button, buttonVariants } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { ApiError, apiRequest } from '@/lib/api';
import { can } from '@/lib/auth';
import { formatDistance, formatSpeed, formatUTCDateTime } from '@/lib/units';
import type { AppSharedProps, HealthReport } from '@/types';
import type { DashboardEventRowDTO, DashboardPayloadDTO } from '@/types/dashboard';

interface Props extends AppSharedProps {
    dashboard: DashboardPayloadDTO;
    map_style_url: string;
    laravelVersion?: string;
}

const STATUS_COLORS = {
    online: '#16a34a',
    offline: '#dc2626',
    unknown: '#64748b',
};

function statusBadgeVariant(status: string): 'success' | 'destructive' | 'secondary' | 'outline' {
    switch (status) {
        case 'online':
        case 'acked':
        case 'ok':
            return 'success';
        case 'offline':
        case 'failed':
        case 'expired':
        case 'overdue':
            return 'destructive';
        case 'due_soon':
        case 'pending':
        case 'queued':
        case 'sent':
            return 'outline';
        default:
            return 'secondary';
    }
}

function eventLabel(type: string): string {
    return type
        .replace(/([A-Z])/g, ' $1')
        .replace(/^./, (c) => c.toUpperCase())
        .trim();
}

export default function DashboardIndex({ appName, name, laravelVersion, auth, dashboard, map_style_url }: Props) {
    const displayName = appName || name || 'Traccar Go';
    const user = auth?.user;
    const tz = user?.timezone || 'UTC';
    const speedUnit = user?.speed_unit || 'kph';
    const distUnit = user?.distance_unit || 'km';
    const distDivisor = distUnit === 'mi' ? 1609.344 : distUnit === 'nmi' ? 1852.0 : 1000.0;

    const [eventRange, setEventRange] = React.useState<'24h' | '7d'>('24h');
    const [fleetFilter, setFleetFilter] = React.useState<'all' | 'moving' | 'offline'>('all');
    const [opsTab, setOpsTab] = React.useState<'maintenance' | 'commands' | 'unknown'>('maintenance');
    const [unackedEvents, setUnackedEvents] = React.useState<DashboardEventRowDTO[]>(dashboard.unacked_events);
    const [unackedCount, setUnackedCount] = React.useState<number>(dashboard.kpis.unacked_events_count);
    const [healthStatus, setHealthStatus] = React.useState<'checking' | 'ok' | 'degraded'>('checking');
    const [fitSignal, setFitSignal] = React.useState(0);

    React.useEffect(() => {
        setFitSignal(1);
    }, []);

    React.useEffect(() => {
        if (!can(user, 'audit:read')) {
            return;
        }
        let active = true;
        fetch('/health/ready', { headers: { Accept: 'application/json' } })
            .then(async (res) => {
                const body = (await res.json()) as HealthReport;
                if (active) {
                    setHealthStatus(body.status === 'ok' ? 'ok' : 'degraded');
                }
            })
            .catch(() => {
                if (active) {
                    setHealthStatus('degraded');
                }
            });
        return () => {
            active = false;
        };
    }, [user]);

    const { kpis } = dashboard;
    const onlinePct = kpis.active_devices > 0 ? Math.round((kpis.online_count / kpis.active_devices) * 100) : 0;

    const statusPieData = React.useMemo(
        () =>
            [
                { name: 'Online', value: kpis.online_count, color: STATUS_COLORS.online },
                { name: 'Offline', value: kpis.offline_count, color: STATUS_COLORS.offline },
                { name: 'Unknown', value: kpis.unknown_count, color: STATUS_COLORS.unknown },
            ].filter((d) => d.value > 0),
        [kpis.online_count, kpis.offline_count, kpis.unknown_count],
    );

    const eventSeries = eventRange === '24h' ? dashboard.events_24h : dashboard.events_7d;

    const distanceSeries = React.useMemo(
        () =>
            dashboard.distance_7d.map((b) => ({
                label: b.label,
                distance: Number((b.distance_m / distDivisor).toFixed(2)),
            })),
        [dashboard.distance_7d, distDivisor],
    );

    const filteredDevices = React.useMemo(() => {
        const list = dashboard.devices.filter((d) => {
            if (fleetFilter === 'moving') {
                return (d.latest_position?.speed_kph ?? 0) > 0.5;
            }
            if (fleetFilter === 'offline') {
                return d.status === 'offline' || d.status === 'unknown';
            }
            return true;
        });
        return [...list]
            .sort((a, b) => {
                const rank = (s: string) => (s === 'offline' ? 0 : s === 'unknown' ? 1 : 2);
                return rank(a.status) - rank(b.status) || a.name.localeCompare(b.name);
            })
            .slice(0, 8);
    }, [dashboard.devices, fleetFilter]);

    const handleAcknowledge = async (ev: DashboardEventRowDTO) => {
        try {
            await apiRequest(`/api/v1/events/${ev.id}/acknowledge`, { method: 'POST' });
            setUnackedEvents((prev) => prev.filter((item) => item.id !== ev.id));
            setUnackedCount((c) => Math.max(0, c - 1));
            toast.success('Alert acknowledged.');
        } catch (err) {
            toast.error(err instanceof ApiError ? err.message : 'Unable to acknowledge alert.');
        }
    };

    const handleOpenDeviceOnMap = React.useCallback(() => {
        router.visit('/map');
    }, []);

    const noopDraw = React.useCallback(() => {}, []);

    const totalEventsInRange = eventSeries.reduce((sum, b) => sum + b.total, 0);
    const totalDist7d = dashboard.distance_7d.reduce((sum, b) => sum + b.distance_m, 0);

    return (
        <AppShell appName={displayName} version={laravelVersion} user={user}>
            <div className="mx-auto flex max-w-[1440px] flex-col gap-6">
                {/* Page Header */}
                <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
                    <div>
                        <div className="flex items-center gap-2.5">
                            <h1 className="text-2xl font-semibold tracking-tight">Fleet Dashboard</h1>
                            {can(user, 'audit:read') && healthStatus !== 'checking' ? (
                                <Badge
                                    variant={healthStatus === 'ok' ? 'success' : 'destructive'}
                                    data-testid="system-health-pill"
                                >
                                    <Activity className="mr-1 h-3 w-3" />
                                    {healthStatus === 'ok' ? 'Systems Healthy' : 'Health Degraded'}
                                </Badge>
                            ) : null}
                        </div>
                        <p className="mt-1 text-sm text-muted-foreground">
                            {user?.organization_name ? `${user.organization_name} · ` : ''}
                            Updated {formatUTCDateTime(dashboard.server_time, tz)}
                        </p>
                    </div>
                    <div className="flex items-center gap-2">
                        {can(user, 'devices:read') ? (
                            <Link href="/map" className={buttonVariants({ size: 'sm' })}>
                                <MapPin className="h-4 w-4" />
                                <span>Open Live Map</span>
                            </Link>
                        ) : null}
                        {can(user, 'reports:read') ? (
                            <Link href="/reports" className={buttonVariants({ variant: 'outline', size: 'sm' })}>
                                <Route className="h-4 w-4" />
                                <span>Reports</span>
                            </Link>
                        ) : null}
                    </div>
                </div>

                {/* KPI Cards */}
                <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-6" data-testid="dashboard-kpis">
                    <Link href="/devices" className="group block">
                        <Card className="h-full transition-colors group-hover:border-primary/40">
                            <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
                                <CardTitle className="text-xs font-medium text-muted-foreground">Total Fleet</CardTitle>
                                <Radio className="h-4 w-4 text-muted-foreground" />
                            </CardHeader>
                            <CardContent>
                                <div className="text-2xl font-bold">{kpis.active_devices}</div>
                                <p className="mt-1 text-xs text-muted-foreground">
                                    {kpis.group_count} {kpis.group_count === 1 ? 'group' : 'groups'}
                                    {kpis.geofence_count > 0 ? ` · ${kpis.geofence_count} fences` : ''}
                                </p>
                            </CardContent>
                        </Card>
                    </Link>

                    <Link href="/map" className="group block">
                        <Card className="h-full transition-colors group-hover:border-primary/40">
                            <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
                                <CardTitle className="text-xs font-medium text-muted-foreground">Online Now</CardTitle>
                                <span className="h-2.5 w-2.5 rounded-full bg-emerald-500" />
                            </CardHeader>
                            <CardContent>
                                <div className="text-2xl font-bold">{kpis.online_count}</div>
                                <p className="mt-1 text-xs text-muted-foreground">{onlinePct}% of active fleet</p>
                            </CardContent>
                        </Card>
                    </Link>

                    <Link href="/map" className="group block">
                        <Card className="h-full transition-colors group-hover:border-primary/40">
                            <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
                                <CardTitle className="text-xs font-medium text-muted-foreground">
                                    Moving / Idle
                                </CardTitle>
                                <Navigation className="h-4 w-4 text-muted-foreground" />
                            </CardHeader>
                            <CardContent>
                                <div className="text-2xl font-bold">
                                    {kpis.moving_count} <span className="text-base text-muted-foreground">/ {kpis.idle_count}</span>
                                </div>
                                <p className="mt-1 text-xs text-muted-foreground">Speed &gt; 0 vs IGN on</p>
                            </CardContent>
                        </Card>
                    </Link>

                    <Link href="/devices" className="group block">
                        <Card className="h-full transition-colors group-hover:border-primary/40">
                            <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
                                <CardTitle className="text-xs font-medium text-muted-foreground">
                                    Offline / Unknown
                                </CardTitle>
                                <WifiOff className="h-4 w-4 text-muted-foreground" />
                            </CardHeader>
                            <CardContent>
                                <div className="text-2xl font-bold">{kpis.offline_count + kpis.unknown_count}</div>
                                <p className="mt-1 text-xs text-muted-foreground">
                                    {kpis.offline_count} offline · {kpis.unknown_count} unknown
                                </p>
                            </CardContent>
                        </Card>
                    </Link>

                    <Link href="/events" className="group block">
                        <Card className="h-full transition-colors group-hover:border-primary/40">
                            <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
                                <CardTitle className="text-xs font-medium text-muted-foreground">
                                    Open Alerts
                                </CardTitle>
                                <AlertTriangle
                                    className={`h-4 w-4 ${unackedCount > 0 ? 'text-amber-500' : 'text-muted-foreground'}`}
                                />
                            </CardHeader>
                            <CardContent>
                                <div className="text-2xl font-bold">{unackedCount}</div>
                                <p className="mt-1 text-xs text-muted-foreground">Unacknowledged events</p>
                            </CardContent>
                        </Card>
                    </Link>

                    <Link href="/reports" className="group block">
                        <Card className="h-full transition-colors group-hover:border-primary/40">
                            <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
                                <CardTitle className="text-xs font-medium text-muted-foreground">
                                    Distance Today
                                </CardTitle>
                                <Gauge className="h-4 w-4 text-muted-foreground" />
                            </CardHeader>
                            <CardContent>
                                <div className="text-2xl font-bold">{formatDistance(kpis.distance_today_m, distUnit)}</div>
                                <p className="mt-1 text-xs text-muted-foreground">
                                    7d total: {formatDistance(totalDist7d, distUnit)}
                                </p>
                            </CardContent>
                        </Card>
                    </Link>
                </div>

                {/* Charts Row 1: Fleet Status Donut + Events Over Time */}
                <div className="grid gap-4 lg:grid-cols-3">
                    <Card>
                        <CardHeader className="pb-2">
                            <CardTitle className="text-base">Fleet Status</CardTitle>
                            <CardDescription>Live breakdown across active vehicles</CardDescription>
                        </CardHeader>
                        <CardContent>
                            {kpis.active_devices === 0 ? (
                                <div className="flex h-52 items-center justify-center text-sm text-muted-foreground">
                                    No active devices yet.
                                </div>
                            ) : (
                                <div className="flex flex-col items-center gap-4">
                                    <div className="relative h-48 w-full">
                                        <ResponsiveContainer width="100%" height="100%">
                                            <PieChart>
                                                <Pie
                                                    data={statusPieData}
                                                    dataKey="value"
                                                    nameKey="name"
                                                    cx="50%"
                                                    cy="50%"
                                                    innerRadius={56}
                                                    outerRadius={80}
                                                    paddingAngle={2}
                                                    strokeWidth={0}
                                                >
                                                    {statusPieData.map((entry) => (
                                                        <Cell key={entry.name} fill={entry.color} />
                                                    ))}
                                                </Pie>
                                                <Tooltip
                                                    contentStyle={{
                                                        backgroundColor: 'var(--card)',
                                                        borderColor: 'var(--border)',
                                                        borderRadius: '0.5rem',
                                                        fontSize: '12px',
                                                    }}
                                                />
                                            </PieChart>
                                        </ResponsiveContainer>
                                        <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center">
                                            <span className="text-2xl font-bold">{kpis.active_devices}</span>
                                            <span className="text-[11px] text-muted-foreground">Active</span>
                                        </div>
                                    </div>
                                    <div className="flex w-full justify-around border-t border-border pt-3 text-xs">
                                        <div className="flex items-center gap-1.5">
                                            <span className="h-2.5 w-2.5 rounded-full bg-emerald-600" />
                                            <span className="text-muted-foreground">Online</span>
                                            <span className="font-semibold">{kpis.online_count}</span>
                                        </div>
                                        <div className="flex items-center gap-1.5">
                                            <span className="h-2.5 w-2.5 rounded-full bg-red-600" />
                                            <span className="text-muted-foreground">Offline</span>
                                            <span className="font-semibold">{kpis.offline_count}</span>
                                        </div>
                                        <div className="flex items-center gap-1.5">
                                            <span className="h-2.5 w-2.5 rounded-full bg-slate-500" />
                                            <span className="text-muted-foreground">Unknown</span>
                                            <span className="font-semibold">{kpis.unknown_count}</span>
                                        </div>
                                    </div>
                                </div>
                            )}
                        </CardContent>
                    </Card>

                    <Card className="lg:col-span-2">
                        <CardHeader className="flex flex-row items-start justify-between gap-2 pb-2">
                            <div>
                                <CardTitle className="text-base">Events &amp; Alerts Activity</CardTitle>
                                <CardDescription>
                                    {totalEventsInRange} {totalEventsInRange === 1 ? 'event' : 'events'} in the last{' '}
                                    {eventRange === '24h' ? '24 hours' : '7 days'} (UTC)
                                </CardDescription>
                            </div>
                            <div className="flex rounded-md border border-border p-0.5">
                                <button
                                    type="button"
                                    onClick={() => setEventRange('24h')}
                                    className={`rounded px-2.5 py-1 text-xs font-medium transition-colors ${
                                        eventRange === '24h'
                                            ? 'bg-primary text-primary-foreground'
                                            : 'text-muted-foreground hover:text-foreground'
                                    }`}
                                >
                                    24h
                                </button>
                                <button
                                    type="button"
                                    onClick={() => setEventRange('7d')}
                                    className={`rounded px-2.5 py-1 text-xs font-medium transition-colors ${
                                        eventRange === '7d'
                                            ? 'bg-primary text-primary-foreground'
                                            : 'text-muted-foreground hover:text-foreground'
                                    }`}
                                >
                                    7d
                                </button>
                            </div>
                        </CardHeader>
                        <CardContent>
                            <div className="h-60 w-full">
                                <ResponsiveContainer width="100%" height="100%">
                                    <BarChart data={eventSeries} margin={{ top: 8, right: 8, left: -16, bottom: 0 }}>
                                        <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" vertical={false} />
                                        <XAxis
                                            dataKey="label"
                                            tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
                                            tickLine={false}
                                            axisLine={false}
                                            minTickGap={16}
                                        />
                                        <YAxis
                                            allowDecimals={false}
                                            tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
                                            tickLine={false}
                                            axisLine={false}
                                        />
                                        <Tooltip
                                            contentStyle={{
                                                backgroundColor: 'var(--card)',
                                                borderColor: 'var(--border)',
                                                borderRadius: '0.5rem',
                                                fontSize: '12px',
                                            }}
                                        />
                                        <Bar dataKey="alerts" name="Alerts" stackId="a" fill="#dc2626" radius={[0, 0, 0, 0]} />
                                        <Bar
                                            dataKey="geofence"
                                            name="Geofence"
                                            stackId="a"
                                            fill="#2563eb"
                                            radius={[0, 0, 0, 0]}
                                        />
                                        <Bar dataKey="status" name="Status" stackId="a" fill="#64748b" radius={[3, 3, 0, 0]} />
                                    </BarChart>
                                </ResponsiveContainer>
                            </div>
                        </CardContent>
                    </Card>
                </div>

                {/* Row 2: Distance 7d + Live Mini-Map */}
                <div className="grid gap-4 lg:grid-cols-2">
                    <Card>
                        <CardHeader className="pb-2">
                            <CardTitle className="text-base">Distance Traveled (Last 7 Days)</CardTitle>
                            <CardDescription>Daily fleet distance in {distUnit}</CardDescription>
                        </CardHeader>
                        <CardContent>
                            <div className="h-[280px] w-full">
                                <ResponsiveContainer width="100%" height="100%">
                                    <BarChart data={distanceSeries} margin={{ top: 8, right: 8, left: -10, bottom: 0 }}>
                                        <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" vertical={false} />
                                        <XAxis
                                            dataKey="label"
                                            tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
                                            tickLine={false}
                                            axisLine={false}
                                        />
                                        <YAxis
                                            tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
                                            tickLine={false}
                                            axisLine={false}
                                        />
                                        <Tooltip
                                            formatter={(value) => [`${Number(value ?? 0).toFixed(2)} ${distUnit}`, 'Distance']}
                                            contentStyle={{
                                                backgroundColor: 'var(--card)',
                                                borderColor: 'var(--border)',
                                                borderRadius: '0.5rem',
                                                fontSize: '12px',
                                            }}
                                        />
                                        <Bar dataKey="distance" name={`Distance (${distUnit})`} fill="#2563eb" radius={[4, 4, 0, 0]} />
                                    </BarChart>
                                </ResponsiveContainer>
                            </div>
                        </CardContent>
                    </Card>

                    <Card className="overflow-hidden">
                        <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
                            <div>
                                <CardTitle className="flex items-center gap-2 text-base">
                                    <MapPin className="h-4 w-4" />
                                    Live Fleet Map
                                </CardTitle>
                                <CardDescription>
                                    {dashboard.devices.filter((d) => d.latest_position).length} positioned devices ·{' '}
                                    {dashboard.geofences.length} geofences
                                </CardDescription>
                            </div>
                            <Link href="/map" className={buttonVariants({ variant: 'outline', size: 'sm' })}>
                                <span>Full Map</span>
                                <ArrowRight className="h-3.5 w-3.5" />
                            </Link>
                        </CardHeader>
                        <CardContent className="p-0">
                            <div className="relative h-[280px] w-full border-t border-border">
                                <div className="absolute inset-0">
                                    <ErrorBoundary>
                                        <MapCanvas
                                            styleUrl={map_style_url}
                                            devices={dashboard.devices}
                                            geofences={dashboard.geofences}
                                            selectedDeviceId={null}
                                            followSelected={false}
                                            trail={[]}
                                            drawMode="none"
                                            drawPoints={[]}
                                            fitFleetSignal={fitSignal}
                                            onSelectDevice={handleOpenDeviceOnMap}
                                            onDrawClick={noopDraw}
                                        />
                                    </ErrorBoundary>
                                </div>
                            </div>
                        </CardContent>
                    </Card>
                </div>

                {/* Operational Tables Row 1: Unacknowledged Alerts + Live Fleet Snapshot */}
                <div className="grid gap-4 xl:grid-cols-5">
                    <Card className="xl:col-span-2">
                        <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-3">
                            <div>
                                <CardTitle className="text-base">Recent Unacknowledged Alerts</CardTitle>
                                <CardDescription>{unackedCount} waiting for review</CardDescription>
                            </div>
                            <Link href="/events" className={buttonVariants({ variant: 'ghost', size: 'sm' })}>
                                <span>View all</span>
                                <ArrowRight className="h-3.5 w-3.5" />
                            </Link>
                        </CardHeader>
                        <CardContent className="p-0">
                            {unackedEvents.length === 0 ? (
                                <div className="flex flex-col items-center justify-center gap-1 py-10 text-center text-sm text-muted-foreground">
                                    <CheckCircle2 className="h-5 w-5 text-emerald-500" />
                                    <span>All alerts are acknowledged.</span>
                                </div>
                            ) : (
                                <Table>
                                    <TableHeader>
                                        <TableRow>
                                            <TableHead>Event</TableHead>
                                            <TableHead>Device</TableHead>
                                            <TableHead>Time</TableHead>
                                            <TableHead className="text-right">Action</TableHead>
                                        </TableRow>
                                    </TableHeader>
                                    <TableBody>
                                        {unackedEvents.map((ev) => (
                                            <TableRow key={ev.id}>
                                                <TableCell>
                                                    <Badge variant="outline">{eventLabel(ev.type)}</Badge>
                                                </TableCell>
                                                <TableCell className="font-medium">{ev.device_name}</TableCell>
                                                <TableCell className="text-xs text-muted-foreground">
                                                    {formatUTCDateTime(ev.event_time, tz)}
                                                </TableCell>
                                                <TableCell className="text-right">
                                                    {can(user, 'events:acknowledge') ? (
                                                        <Button
                                                            size="sm"
                                                            variant="outline"
                                                            onClick={() => void handleAcknowledge(ev)}
                                                        >
                                                            Ack
                                                        </Button>
                                                    ) : (
                                                        <Link href="/map" className="text-xs text-primary hover:underline">
                                                            View
                                                        </Link>
                                                    )}
                                                </TableCell>
                                            </TableRow>
                                        ))}
                                    </TableBody>
                                </Table>
                            )}
                        </CardContent>
                    </Card>

                    <Card className="xl:col-span-3">
                        <CardHeader className="flex flex-col gap-3 pb-3 sm:flex-row sm:items-center sm:justify-between">
                            <div>
                                <CardTitle className="text-base">Live Fleet Snapshot</CardTitle>
                                <CardDescription>Offline &amp; attention-needed vehicles appear first</CardDescription>
                            </div>
                            <div className="flex rounded-md border border-border p-0.5">
                                {(['all', 'moving', 'offline'] as const).map((tab) => (
                                    <button
                                        key={tab}
                                        type="button"
                                        onClick={() => setFleetFilter(tab)}
                                        className={`rounded px-2.5 py-1 text-xs font-medium capitalize transition-colors ${
                                            fleetFilter === tab
                                                ? 'bg-primary text-primary-foreground'
                                                : 'text-muted-foreground hover:text-foreground'
                                        }`}
                                    >
                                        {tab}
                                    </button>
                                ))}
                            </div>
                        </CardHeader>
                        <CardContent className="p-0">
                            {filteredDevices.length === 0 ? (
                                <div className="py-10 text-center text-sm text-muted-foreground">
                                    No devices match this filter.
                                </div>
                            ) : (
                                <Table>
                                    <TableHeader>
                                        <TableRow>
                                            <TableHead>Device</TableHead>
                                            <TableHead>Driver</TableHead>
                                            <TableHead>Status</TableHead>
                                            <TableHead>Speed</TableHead>
                                            <TableHead>Last Update</TableHead>
                                            <TableHead className="text-right">Action</TableHead>
                                        </TableRow>
                                    </TableHeader>
                                    <TableBody>
                                        {filteredDevices.map((d) => {
                                            const driverName = d.current_driver_id
                                                ? dashboard.driver_names[d.current_driver_id] || '—'
                                                : '—';
                                            return (
                                                <TableRow key={d.id}>
                                                    <TableCell className="font-medium">{d.name}</TableCell>
                                                    <TableCell className="text-xs text-muted-foreground">
                                                        {driverName}
                                                    </TableCell>
                                                    <TableCell>
                                                        <Badge variant={statusBadgeVariant(d.status)}>{d.status}</Badge>
                                                    </TableCell>
                                                    <TableCell className="text-xs">
                                                        {d.latest_position
                                                            ? formatSpeed(d.latest_position.speed_kph, speedUnit)
                                                            : '—'}
                                                    </TableCell>
                                                    <TableCell className="text-xs text-muted-foreground">
                                                        {formatUTCDateTime(d.latest_position?.fix_time || d.last_update, tz)}
                                                    </TableCell>
                                                    <TableCell className="text-right">
                                                        <Link href="/map" className="text-xs font-medium text-primary hover:underline">
                                                            Track →
                                                        </Link>
                                                    </TableCell>
                                                </TableRow>
                                            );
                                        })}
                                    </TableBody>
                                </Table>
                            )}
                        </CardContent>
                    </Card>
                </div>

                {/* Operational Tabs: Maintenance Due / Recent Commands / Unknown Trackers */}
                <Card>
                    <CardHeader className="flex flex-col gap-3 pb-3 sm:flex-row sm:items-center sm:justify-between">
                        <div>
                            <CardTitle className="text-base">Operations Queue</CardTitle>
                            <CardDescription>Maintenance schedules, outbound commands, and unregistered trackers</CardDescription>
                        </div>
                        <div className="flex flex-wrap gap-1 rounded-md border border-border p-0.5">
                            <button
                                type="button"
                                onClick={() => setOpsTab('maintenance')}
                                className={`flex items-center gap-1.5 rounded px-2.5 py-1 text-xs font-medium transition-colors ${
                                    opsTab === 'maintenance'
                                        ? 'bg-primary text-primary-foreground'
                                        : 'text-muted-foreground hover:text-foreground'
                                }`}
                            >
                                <Wrench className="h-3.5 w-3.5" />
                                <span>Maintenance ({dashboard.maintenances_due.length})</span>
                            </button>
                            <button
                                type="button"
                                onClick={() => setOpsTab('commands')}
                                className={`flex items-center gap-1.5 rounded px-2.5 py-1 text-xs font-medium transition-colors ${
                                    opsTab === 'commands'
                                        ? 'bg-primary text-primary-foreground'
                                        : 'text-muted-foreground hover:text-foreground'
                                }`}
                            >
                                <Terminal className="h-3.5 w-3.5" />
                                <span>Commands ({kpis.pending_commands} pending)</span>
                            </button>
                            {dashboard.can_see_unknown ? (
                                <button
                                    type="button"
                                    onClick={() => setOpsTab('unknown')}
                                    className={`flex items-center gap-1.5 rounded px-2.5 py-1 text-xs font-medium transition-colors ${
                                        opsTab === 'unknown'
                                            ? 'bg-primary text-primary-foreground'
                                            : 'text-muted-foreground hover:text-foreground'
                                    }`}
                                >
                                    <Radio className="h-3.5 w-3.5" />
                                    <span>Unknown Trackers ({kpis.unknown_device_count})</span>
                                </button>
                            ) : null}
                        </div>
                    </CardHeader>
                    <CardContent className="p-0">
                        {opsTab === 'maintenance' ? (
                            dashboard.maintenances_due.length === 0 ? (
                                <div className="py-8 text-center text-sm text-muted-foreground">
                                    No maintenance rules assigned to devices yet.{' '}
                                    <Link href="/maintenances" className="text-primary hover:underline">
                                        Configure maintenance
                                    </Link>
                                </div>
                            ) : (
                                <Table>
                                    <TableHeader>
                                        <TableRow>
                                            <TableHead>Device</TableHead>
                                            <TableHead>Rule</TableHead>
                                            <TableHead>Type</TableHead>
                                            <TableHead>Current</TableHead>
                                            <TableHead>Next Due</TableHead>
                                            <TableHead>Status</TableHead>
                                        </TableRow>
                                    </TableHeader>
                                    <TableBody>
                                        {dashboard.maintenances_due.map((m) => (
                                            <TableRow key={`${m.device_id}-${m.maintenance_id}`}>
                                                <TableCell className="font-medium">{m.device_name}</TableCell>
                                                <TableCell>{m.maintenance_name}</TableCell>
                                                <TableCell className="text-xs text-muted-foreground">{m.type}</TableCell>
                                                <TableCell className="text-xs">{m.current_value.toFixed(1)}</TableCell>
                                                <TableCell className="text-xs">{m.next_due_value.toFixed(1)}</TableCell>
                                                <TableCell>
                                                    <Badge variant={statusBadgeVariant(m.status)}>
                                                        {m.status.replace('_', ' ')}
                                                    </Badge>
                                                </TableCell>
                                            </TableRow>
                                        ))}
                                    </TableBody>
                                </Table>
                            )
                        ) : null}

                        {opsTab === 'commands' ? (
                            dashboard.recent_commands.length === 0 ? (
                                <div className="py-8 text-center text-sm text-muted-foreground">
                                    No outbound commands queued yet.{' '}
                                    <Link href="/commands" className="text-primary hover:underline">
                                        Open commands
                                    </Link>
                                </div>
                            ) : (
                                <Table>
                                    <TableHeader>
                                        <TableRow>
                                            <TableHead>Device</TableHead>
                                            <TableHead>Command</TableHead>
                                            <TableHead>Status</TableHead>
                                            <TableHead>Created</TableHead>
                                            <TableHead>Sent</TableHead>
                                        </TableRow>
                                    </TableHeader>
                                    <TableBody>
                                        {dashboard.recent_commands.map((c) => (
                                            <TableRow key={c.id}>
                                                <TableCell className="font-medium">{c.device_name}</TableCell>
                                                <TableCell className="font-mono text-xs">{c.type}</TableCell>
                                                <TableCell>
                                                    <Badge variant={statusBadgeVariant(c.status)}>{c.status}</Badge>
                                                </TableCell>
                                                <TableCell className="text-xs text-muted-foreground">
                                                    {formatUTCDateTime(c.created_at, tz)}
                                                </TableCell>
                                                <TableCell className="text-xs text-muted-foreground">
                                                    {formatUTCDateTime(c.sent_at, tz)}
                                                </TableCell>
                                            </TableRow>
                                        ))}
                                    </TableBody>
                                </Table>
                            )
                        ) : null}

                        {opsTab === 'unknown' && dashboard.can_see_unknown ? (
                            dashboard.unknown_devices.length === 0 ? (
                                <div className="py-8 text-center text-sm text-muted-foreground">
                                    No unregistered trackers detected.
                                </div>
                            ) : (
                                <Table>
                                    <TableHeader>
                                        <TableRow>
                                            <TableHead>IMEI / Unique ID</TableHead>
                                            <TableHead>Protocol</TableHead>
                                            <TableHead>Last IP</TableHead>
                                            <TableHead>Packets</TableHead>
                                            <TableHead>Last Seen</TableHead>
                                        </TableRow>
                                    </TableHeader>
                                    <TableBody>
                                        {dashboard.unknown_devices.map((u) => (
                                            <TableRow key={u.unique_id}>
                                                <TableCell className="font-mono text-xs">{u.unique_id}</TableCell>
                                                <TableCell>
                                                    <Badge variant="outline">{u.protocol}</Badge>
                                                </TableCell>
                                                <TableCell className="text-xs text-muted-foreground">
                                                    {u.last_ip || '—'}
                                                </TableCell>
                                                <TableCell className="text-xs">{u.packet_count}</TableCell>
                                                <TableCell className="text-xs text-muted-foreground">
                                                    {formatUTCDateTime(u.last_seen_at, tz)}
                                                </TableCell>
                                            </TableRow>
                                        ))}
                                    </TableBody>
                                </Table>
                            )
                        ) : null}
                    </CardContent>
                </Card>
            </div>
        </AppShell>
    );
}
