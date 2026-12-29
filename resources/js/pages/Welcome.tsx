import { Activity, MapPin } from 'lucide-react';
import * as React from 'react';

import { AppShell } from '@/components/layout/AppShell';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import type { AppSharedProps, HealthReport } from '@/types';

interface Props extends AppSharedProps {
    laravelVersion: string;
}

type LoadState = { kind: 'loading' } | { kind: 'ready'; report: HealthReport } | { kind: 'error'; message: string };

export default function Welcome({ appName, name, laravelVersion, mapStyleUrl, auth }: Props) {
    const displayName = appName || name || 'Traccar Go';
    const [health, setHealth] = React.useState<LoadState>({ kind: 'loading' });

    React.useEffect(() => {
        let active = true;
        fetch('/health/ready', { headers: { Accept: 'application/json' } })
            .then(async (res) => {
                const body = (await res.json()) as HealthReport;
                if (active) {
                    setHealth({ kind: 'ready', report: body });
                }
            })
            .catch(() => {
                if (active) {
                    setHealth({ kind: 'error', message: 'Unable to reach /health/ready' });
                }
            });
        return () => {
            active = false;
        };
    }, []);

    return (
        <AppShell appName={displayName} version={laravelVersion} user={auth?.user}>
            <div className="mx-auto flex max-w-4xl flex-col gap-6">
                <div>
                    <h1 className="text-2xl font-semibold tracking-tight">{displayName}</h1>
                    <p className="mt-1 text-sm text-muted-foreground">
                        Base Laravel Go + Inertia v3 + Tailwind v4 shell. Step 01 readiness checks appear below.
                    </p>
                </div>

                <Card>
                    <CardHeader className="flex flex-row items-center justify-between space-y-0">
                        <div>
                            <CardTitle className="flex items-center gap-2">
                                <Activity className="h-4 w-4" />
                                Dependency Readiness
                            </CardTitle>
                            <CardDescription>Live probe from /health/ready</CardDescription>
                        </div>
                        <span data-testid="health-status">
                            {health.kind === 'loading' ? <Badge variant="secondary">Checking...</Badge> : null}
                            {health.kind === 'ready' ? (
                                <Badge variant={health.report.status === 'ok' ? 'success' : 'destructive'}>
                                    {health.report.status}
                                </Badge>
                            ) : null}
                            {health.kind === 'error' ? <Badge variant="destructive">unavailable</Badge> : null}
                        </span>
                    </CardHeader>
                    <CardContent>
                        {health.kind === 'ready' && health.report.checks ? (
                            <div className="grid gap-3 sm:grid-cols-2">
                                {Object.entries(health.report.checks).map(([key, check]) => (
                                    <div
                                        key={key}
                                        className="flex items-center justify-between rounded-md border border-border px-3 py-2 text-sm"
                                    >
                                        <span className="font-medium capitalize">{key}</span>
                                        <div className="flex items-center gap-2">
                                            <span className="text-xs text-muted-foreground">{check.latency_ms} ms</span>
                                            <Badge variant={check.status === 'ok' ? 'success' : 'destructive'}>
                                                {check.status}
                                            </Badge>
                                        </div>
                                    </div>
                                ))}
                            </div>
                        ) : null}
                        {health.kind === 'error' ? <p className="text-sm text-destructive">{health.message}</p> : null}
                    </CardContent>
                </Card>

                <Card>
                    <CardHeader>
                        <CardTitle className="flex items-center gap-2">
                            <MapPin className="h-4 w-4" />
                            Live Fleet Map
                        </CardTitle>
                        <CardDescription>
                            MapLibre GL JS will mount here in Microstep 08 using style:{' '}
                            <code className="rounded bg-muted px-1 py-0.5 text-xs">
                                {mapStyleUrl || 'https://demotiles.maplibre.org/style.json'}
                            </code>
                        </CardDescription>
                    </CardHeader>
                    <CardContent>
                        <div className="flex h-48 items-center justify-center rounded-md border border-dashed border-border bg-muted/40 text-sm text-muted-foreground">
                            Empty map canvas placeholder (Step 08)
                        </div>
                    </CardContent>
                </Card>
            </div>
        </AppShell>
    );
}
