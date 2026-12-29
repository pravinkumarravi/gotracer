import { router } from '@inertiajs/react';
import { Plus, Trash2 } from 'lucide-react';
import * as React from 'react';
import { toast } from 'sonner';

import { AppShell } from '@/components/layout/AppShell';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { ApiError, apiRequest } from '@/lib/api';
import { can } from '@/lib/auth';
import { deviceSchema } from '@/lib/fleetSchemas';
import { formatSpeed, formatUTCDateTime } from '@/lib/units';
import type { AppSharedProps, GroupDTO } from '@/types';
import type { DeviceDTO } from '@/types/fleet';

interface Props extends AppSharedProps {
    devices: DeviceDTO[];
    total: number;
    groups: GroupDTO[];
    filters: { q: string; status: string };
}

const CATEGORIES = [
    'default',
    'car',
    'truck',
    'van',
    'bus',
    'motorcycle',
    'bicycle',
    'trailer',
    'boat',
    'person',
    'animal',
    'machinery',
];

function statusBadgeVariant(status: DeviceDTO['status']): 'success' | 'secondary' | 'outline' {
    if (status === 'online') {
        return 'success';
    }
    if (status === 'offline') {
        return 'secondary';
    }
    return 'outline';
}

export default function DevicesIndex({ appName, version, auth, devices, total, groups, filters }: Props) {
    const user = auth?.user;
    const speedUnit = user?.speed_unit || 'kph';
    const tz = user?.timezone || 'UTC';
    const [q, setQ] = React.useState(filters.q || '');
    const [status, setStatus] = React.useState(filters.status || '');
    const [createOpen, setCreateOpen] = React.useState(false);
    const [submitting, setSubmitting] = React.useState(false);
    const [formError, setFormError] = React.useState<string | null>(null);
    const [form, setForm] = React.useState({
        name: '',
        unique_id: '',
        group_id: '',
        category: 'car',
        model: '',
    });

    const groupNames = React.useMemo(() => new Map(groups.map((g) => [g.id, g.name])), [groups]);

    const applyFilter = (e: React.FormEvent) => {
        e.preventDefault();
        router.get('/devices', { q, status }, { preserveState: true });
    };

    const onCreate = async (e: React.FormEvent) => {
        e.preventDefault();
        setFormError(null);
        const parsed = deviceSchema.safeParse(form);
        if (!parsed.success) {
            setFormError(parsed.error.issues[0]?.message ?? 'Invalid device fields.');
            return;
        }
        setSubmitting(true);
        try {
            await apiRequest('/api/v1/devices', {
                method: 'POST',
                body: JSON.stringify({
                    name: form.name,
                    unique_id: form.unique_id,
                    group_id: form.group_id || null,
                    category: form.category,
                    model: form.model,
                }),
            });
            setCreateOpen(false);
            setForm({ name: '', unique_id: '', group_id: '', category: 'car', model: '' });
            toast.success('Device created.');
            router.reload();
        } catch (err) {
            setFormError(err instanceof ApiError ? err.message : 'Unable to create device.');
        } finally {
            setSubmitting(false);
        }
    };

    const onDelete = async (id: string) => {
        try {
            await apiRequest(`/api/v1/devices/${id}`, { method: 'DELETE' });
            toast.success('Device deleted.');
            router.reload();
        } catch (err) {
            toast.error(err instanceof ApiError ? err.message : 'Unable to delete device.');
        }
    };

    return (
        <AppShell appName={appName || 'Traccar Go'} version={version} user={user}>
            <div className="mx-auto max-w-6xl space-y-6">
                <div className="flex items-center justify-between gap-4">
                    <div>
                        <h1 className="text-xl font-semibold tracking-tight">Devices</h1>
                        <p className="text-sm text-muted-foreground">{total} visible GPS devices.</p>
                    </div>
                    {can(user, 'devices:write') ? (
                        <Button onClick={() => setCreateOpen(true)} data-testid="create-device-open">
                            <Plus className="h-4 w-4" />
                            <span>Add device</span>
                        </Button>
                    ) : null}
                </div>

                <Card>
                    <CardHeader>
                        <div className="flex flex-wrap items-center justify-between gap-3">
                            <CardTitle>Fleet Directory</CardTitle>
                            <form onSubmit={applyFilter} className="flex items-center gap-2">
                                <Input
                                    value={q}
                                    onChange={(e) => setQ(e.target.value)}
                                    placeholder="Search name or IMEI"
                                    className="w-52"
                                />
                                <Select
                                    value={status || '__all__'}
                                    onValueChange={(v) => setStatus(v === '__all__' ? '' : v)}
                                >
                                    <SelectTrigger className="w-32" aria-label="Filter by status">
                                        <SelectValue placeholder="All status" />
                                    </SelectTrigger>
                                    <SelectContent>
                                        <SelectItem value="__all__">All status</SelectItem>
                                        <SelectItem value="online">online</SelectItem>
                                        <SelectItem value="offline">offline</SelectItem>
                                        <SelectItem value="unknown">unknown</SelectItem>
                                    </SelectContent>
                                </Select>
                                <Button type="submit" variant="outline" size="sm">
                                    Filter
                                </Button>
                            </form>
                        </div>
                    </CardHeader>
                    <CardContent>
                        {devices.length === 0 ? (
                            <p className="py-6 text-center text-sm text-muted-foreground">No devices found.</p>
                        ) : (
                            <Table>
                                <TableHeader>
                                    <TableRow>
                                        <TableHead>Name</TableHead>
                                        <TableHead>Unique ID</TableHead>
                                        <TableHead>Group</TableHead>
                                        <TableHead>Status</TableHead>
                                        <TableHead>Speed</TableHead>
                                        <TableHead>Last update</TableHead>
                                        <TableHead className="text-right">Actions</TableHead>
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {devices.map((d) => (
                                        <TableRow key={d.id}>
                                            <TableCell className="font-medium">
                                                {d.name}
                                                <span className="ml-2 text-xs text-muted-foreground">{d.category}</span>
                                            </TableCell>
                                            <TableCell>
                                                <code className="rounded bg-muted px-1.5 py-0.5 text-xs">
                                                    {d.unique_id}
                                                </code>
                                            </TableCell>
                                            <TableCell>
                                                {d.group_id ? groupNames.get(d.group_id) || '—' : '—'}
                                            </TableCell>
                                            <TableCell>
                                                <Badge variant={statusBadgeVariant(d.status)}>{d.status}</Badge>
                                            </TableCell>
                                            <TableCell>
                                                {d.latest_position
                                                    ? formatSpeed(d.latest_position.speed_kph, speedUnit)
                                                    : '—'}
                                            </TableCell>
                                            <TableCell className="text-xs text-muted-foreground">
                                                {formatUTCDateTime(d.last_update || d.latest_position?.fix_time, tz)}
                                            </TableCell>
                                            <TableCell className="text-right">
                                                {can(user, 'devices:write') ? (
                                                    <Button
                                                        variant="ghost"
                                                        size="sm"
                                                        onClick={() => void onDelete(d.id)}
                                                    >
                                                        <Trash2 className="h-4 w-4 text-destructive" />
                                                    </Button>
                                                ) : null}
                                            </TableCell>
                                        </TableRow>
                                    ))}
                                </TableBody>
                            </Table>
                        )}
                    </CardContent>
                </Card>

                <Dialog open={createOpen} onOpenChange={setCreateOpen} title="Add GPS Device">
                    <form onSubmit={(e) => void onCreate(e)} className="space-y-4">
                        {formError ? (
                            <div
                                role="alert"
                                data-testid="device-form-error"
                                className="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm text-destructive"
                            >
                                {formError}
                            </div>
                        ) : null}
                        <div className="space-y-1.5">
                            <Label htmlFor="device-name">Name</Label>
                            <Input
                                id="device-name"
                                value={form.name}
                                onChange={(e) => setForm({ ...form, name: e.target.value })}
                                required
                            />
                        </div>
                        <div className="space-y-1.5">
                            <Label htmlFor="device-unique-id">Unique ID (IMEI)</Label>
                            <Input
                                id="device-unique-id"
                                value={form.unique_id}
                                onChange={(e) => setForm({ ...form, unique_id: e.target.value })}
                                placeholder="860000000000099"
                                required
                            />
                        </div>
                        <div className="grid gap-4 sm:grid-cols-2">
                            <div className="space-y-1.5">
                                <Label htmlFor="device-category">Category</Label>
                                <Select
                                    value={form.category}
                                    onValueChange={(v) => setForm({ ...form, category: v })}
                                >
                                    <SelectTrigger id="device-category">
                                        <SelectValue placeholder="Select category" />
                                    </SelectTrigger>
                                    <SelectContent>
                                        {CATEGORIES.map((c) => (
                                            <SelectItem key={c} value={c}>
                                                {c}
                                            </SelectItem>
                                        ))}
                                    </SelectContent>
                                </Select>
                            </div>
                            <div className="space-y-1.5">
                                <Label htmlFor="device-group">Group</Label>
                                <Select
                                    value={form.group_id || '__none__'}
                                    onValueChange={(v) => setForm({ ...form, group_id: v === '__none__' ? '' : v })}
                                >
                                    <SelectTrigger id="device-group">
                                        <SelectValue placeholder="None" />
                                    </SelectTrigger>
                                    <SelectContent>
                                        <SelectItem value="__none__">None</SelectItem>
                                        {groups.map((g) => (
                                            <SelectItem key={g.id} value={g.id}>
                                                {g.name}
                                            </SelectItem>
                                        ))}
                                    </SelectContent>
                                </Select>
                            </div>
                        </div>
                        <div className="space-y-1.5">
                            <Label htmlFor="device-model">Model (optional)</Label>
                            <Input
                                id="device-model"
                                value={form.model}
                                onChange={(e) => setForm({ ...form, model: e.target.value })}
                            />
                        </div>
                        <div className="flex justify-end gap-2">
                            <Button type="button" variant="outline" onClick={() => setCreateOpen(false)}>
                                Cancel
                            </Button>
                            <Button type="submit" disabled={submitting} data-testid="create-device-submit">
                                {submitting ? 'Saving...' : 'Create'}
                            </Button>
                        </div>
                    </form>
                </Dialog>
            </div>
        </AppShell>
    );
}
