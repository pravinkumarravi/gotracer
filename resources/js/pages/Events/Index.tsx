import { CheckCircle2 } from 'lucide-react';
import * as React from 'react';
import { toast } from 'sonner';

import { AppShell } from '@/components/layout/AppShell';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { ApiError, apiRequest } from '@/lib/api';
import { can } from '@/lib/auth';
import { formatUTCDateTime } from '@/lib/units';
import type { AppSharedProps } from '@/types';
import type { CursorPage, EventDTO } from '@/types/fleet';

interface Props extends AppSharedProps {
    events: EventDTO[];
    nextCursor: string | null;
}

export default function EventsIndex({
    appName,
    version,
    auth,
    events: initialEvents,
    nextCursor: initialCursor,
}: Props) {
    const user = auth?.user;
    const tz = user?.timezone || 'UTC';
    const [events, setEvents] = React.useState<EventDTO[]>(initialEvents);
    const [cursor, setCursor] = React.useState<string | null>(initialCursor);
    const [loadingMore, setLoadingMore] = React.useState(false);
    const [selected, setSelected] = React.useState<number[]>([]);

    const acknowledge = async (id: number) => {
        try {
            const updated = await apiRequest<EventDTO>(`/api/v1/events/${id}/acknowledge`, { method: 'POST' });
            setEvents((prev) => prev.map((ev) => (ev.id === id ? updated : ev)));
            setSelected((prev) => prev.filter((item) => item !== id));
            toast.success('Event acknowledged.');
        } catch (err) {
            toast.error(err instanceof ApiError ? err.message : 'Unable to acknowledge event.');
        }
    };

    const acknowledgeSelected = async () => {
        if (selected.length === 0) {
            return;
        }
        try {
            await apiRequest('/api/v1/events/acknowledge-bulk', {
                method: 'POST',
                body: JSON.stringify({ ids: selected }),
            });
            const now = new Date().toISOString();
            setEvents((prev) => prev.map((ev) => (selected.includes(ev.id) ? { ...ev, acknowledged_at: now } : ev)));
            setSelected([]);
            toast.success('Selected events acknowledged.');
        } catch (err) {
            toast.error(err instanceof ApiError ? err.message : 'Unable to acknowledge selected events.');
        }
    };

    const toggleSelect = (id: number) => {
        setSelected((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
    };

    const loadMore = async () => {
        if (!cursor) {
            return;
        }
        setLoadingMore(true);
        try {
            const page = await apiRequest<CursorPage<EventDTO>>(
                `/api/v1/events?cursor=${encodeURIComponent(cursor)}&limit=50`,
            );
            setEvents((prev) => [...prev, ...page.data]);
            setCursor(page.next_cursor);
        } catch (err) {
            toast.error(err instanceof ApiError ? err.message : 'Unable to load more events.');
        } finally {
            setLoadingMore(false);
        }
    };

    return (
        <AppShell appName={appName || 'Traccar Go'} version={version} user={user}>
            <div className="mx-auto max-w-5xl space-y-6">
                <div>
                    <h1 className="text-xl font-semibold tracking-tight">Events</h1>
                    <p className="text-sm text-muted-foreground">Cursor-paginated fleet domain events.</p>
                </div>

                <Card>
                    <CardHeader className="flex flex-row items-center justify-between">
                        <CardTitle>Event Log</CardTitle>
                        {selected.length > 0 && can(user, 'events:acknowledge') ? (
                            <Button size="sm" onClick={() => void acknowledgeSelected()} data-testid="bulk-ack-btn">
                                <CheckCircle2 className="h-4 w-4" />
                                <span>Acknowledge Selected ({selected.length})</span>
                            </Button>
                        ) : null}
                    </CardHeader>
                    <CardContent>
                        {events.length === 0 ? (
                            <p className="py-6 text-center text-sm text-muted-foreground">No events recorded yet.</p>
                        ) : (
                            <>
                                <Table>
                                    <TableHeader>
                                        <TableRow>
                                            <TableHead className="w-8" />
                                            <TableHead>Time</TableHead>
                                            <TableHead>Type</TableHead>
                                            <TableHead>Device ID</TableHead>
                                            <TableHead>Status</TableHead>
                                            <TableHead className="text-right">Action</TableHead>
                                        </TableRow>
                                    </TableHeader>
                                    <TableBody>
                                        {events.map((ev) => (
                                            <TableRow key={ev.id}>
                                                <TableCell>
                                                    {!ev.acknowledged_at && can(user, 'events:acknowledge') ? (
                                                        <input
                                                            type="checkbox"
                                                            aria-label={`Select event ${ev.id}`}
                                                            checked={selected.includes(ev.id)}
                                                            onChange={() => toggleSelect(ev.id)}
                                                        />
                                                    ) : null}
                                                </TableCell>
                                                <TableCell className="text-xs text-muted-foreground">
                                                    {formatUTCDateTime(ev.event_time, tz)}
                                                </TableCell>
                                                <TableCell>
                                                    <Badge variant="outline">{ev.type}</Badge>
                                                </TableCell>
                                                <TableCell>
                                                    <code className="rounded bg-muted px-1.5 py-0.5 text-xs">
                                                        {ev.device_id.slice(0, 8)}…
                                                    </code>
                                                </TableCell>
                                                <TableCell>
                                                    {ev.acknowledged_at ? (
                                                        <Badge variant="success">Acknowledged</Badge>
                                                    ) : (
                                                        <Badge variant="secondary">Open</Badge>
                                                    )}
                                                </TableCell>
                                                <TableCell className="text-right">
                                                    {!ev.acknowledged_at && can(user, 'events:acknowledge') ? (
                                                        <Button
                                                            variant="outline"
                                                            size="sm"
                                                            onClick={() => void acknowledge(ev.id)}
                                                        >
                                                            <CheckCircle2 className="h-4 w-4" />
                                                            <span>Acknowledge</span>
                                                        </Button>
                                                    ) : null}
                                                </TableCell>
                                            </TableRow>
                                        ))}
                                    </TableBody>
                                </Table>
                                {cursor ? (
                                    <div className="mt-4 flex justify-center">
                                        <Button
                                            variant="outline"
                                            size="sm"
                                            disabled={loadingMore}
                                            onClick={() => void loadMore()}
                                        >
                                            {loadingMore ? 'Loading...' : 'Load more'}
                                        </Button>
                                    </div>
                                ) : null}
                            </>
                        )}
                    </CardContent>
                </Card>
            </div>
        </AppShell>
    );
}
