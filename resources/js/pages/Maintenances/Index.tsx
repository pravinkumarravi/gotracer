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
import { maintenanceSchema } from '@/lib/fleetSchemas';
import { formatDistance } from '@/lib/units';
import type { AppSharedProps } from '@/types';
import type { MaintenanceDTO } from '@/types/fleet';

interface Props extends AppSharedProps {
    maintenances: MaintenanceDTO[];
}

export default function MaintenancesIndex({ appName, version, auth, maintenances }: Props) {
    const user = auth?.user;
    const distanceUnit = user?.distance_unit || 'km';
    const [createOpen, setCreateOpen] = React.useState(false);
    const [formError, setFormError] = React.useState<string | null>(null);
    const [form, setForm] = React.useState({
        name: '',
        type: 'totalDistance' as 'totalDistance' | 'odometer' | 'hours',
        start_value: '0',
        period_value: '10000000',
    });

    const onCreate = async (e: React.FormEvent) => {
        e.preventDefault();
        setFormError(null);
        const payload = {
            name: form.name,
            type: form.type,
            start_value: Number(form.start_value),
            period_value: Number(form.period_value),
        };
        const parsed = maintenanceSchema.safeParse(payload);
        if (!parsed.success) {
            setFormError(parsed.error.issues[0]?.message ?? 'Invalid maintenance fields.');
            return;
        }
        try {
            await apiRequest('/api/v1/maintenances', { method: 'POST', body: JSON.stringify(payload) });
            setCreateOpen(false);
            setForm({ name: '', type: 'totalDistance', start_value: '0', period_value: '10000000' });
            toast.success('Maintenance plan created.');
            router.reload();
        } catch (err) {
            setFormError(err instanceof ApiError ? err.message : 'Unable to create maintenance plan.');
        }
    };

    const onDelete = async (id: string) => {
        try {
            await apiRequest(`/api/v1/maintenances/${id}`, { method: 'DELETE' });
            toast.success('Maintenance plan deleted.');
            router.reload();
        } catch (err) {
            toast.error(err instanceof ApiError ? err.message : 'Unable to delete maintenance plan.');
        }
    };

    return (
        <AppShell appName={appName || 'Traccar Go'} version={version} user={user}>
            <div className="mx-auto max-w-5xl space-y-6">
                <div className="flex items-center justify-between gap-4">
                    <div>
                        <h1 className="text-xl font-semibold tracking-tight">Maintenances</h1>
                        <p className="text-sm text-muted-foreground">Distance (meters) and hours service schedules.</p>
                    </div>
                    {can(user, 'maintenances:write') ? (
                        <Button onClick={() => setCreateOpen(true)}>
                            <Plus className="h-4 w-4" />
                            <span>New plan</span>
                        </Button>
                    ) : null}
                </div>

                <Card>
                    <CardHeader>
                        <CardTitle>{maintenances.length} Plans</CardTitle>
                    </CardHeader>
                    <CardContent>
                        {maintenances.length === 0 ? (
                            <p className="py-6 text-center text-sm text-muted-foreground">No maintenance plans yet.</p>
                        ) : (
                            <Table>
                                <TableHeader>
                                    <TableRow>
                                        <TableHead>Name</TableHead>
                                        <TableHead>Type</TableHead>
                                        <TableHead>Start</TableHead>
                                        <TableHead>Interval</TableHead>
                                        <TableHead className="text-right">Action</TableHead>
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {maintenances.map((m) => (
                                        <TableRow key={m.id}>
                                            <TableCell className="font-medium">{m.name}</TableCell>
                                            <TableCell>
                                                <Badge variant="outline">{m.type}</Badge>
                                            </TableCell>
                                            <TableCell>
                                                {m.type === 'hours'
                                                    ? `${m.start_value} h`
                                                    : formatDistance(m.start_value, distanceUnit)}
                                            </TableCell>
                                            <TableCell>
                                                {m.type === 'hours'
                                                    ? `${m.period_value} h`
                                                    : formatDistance(m.period_value, distanceUnit)}
                                            </TableCell>
                                            <TableCell className="text-right">
                                                {can(user, 'maintenances:write') ? (
                                                    <Button
                                                        variant="ghost"
                                                        size="sm"
                                                        onClick={() => void onDelete(m.id)}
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

                <Dialog open={createOpen} onOpenChange={setCreateOpen} title="New Maintenance Plan">
                    <form onSubmit={(e) => void onCreate(e)} className="space-y-4">
                        {formError ? (
                            <div
                                role="alert"
                                className="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm text-destructive"
                            >
                                {formError}
                            </div>
                        ) : null}
                        <div className="space-y-1.5">
                            <Label htmlFor="maint-name">Name</Label>
                            <Input
                                id="maint-name"
                                value={form.name}
                                onChange={(e) => setForm({ ...form, name: e.target.value })}
                                required
                            />
                        </div>
                        <div className="space-y-1.5">
                            <Label htmlFor="maint-type">Metric</Label>
                            <Select
                                value={form.type}
                                onValueChange={(v) =>
                                    setForm({
                                        ...form,
                                        type: v as 'totalDistance' | 'odometer' | 'hours',
                                    })
                                }
                            >
                                <SelectTrigger id="maint-type">
                                    <SelectValue placeholder="Select metric" />
                                </SelectTrigger>
                                <SelectContent>
                                    <SelectItem value="totalDistance">totalDistance (meters)</SelectItem>
                                    <SelectItem value="odometer">odometer (meters)</SelectItem>
                                    <SelectItem value="hours">hours</SelectItem>
                                </SelectContent>
                            </Select>
                        </div>
                        <div className="grid gap-4 sm:grid-cols-2">
                            <div className="space-y-1.5">
                                <Label htmlFor="maint-start">Start value</Label>
                                <Input
                                    id="maint-start"
                                    type="number"
                                    min="0"
                                    value={form.start_value}
                                    onChange={(e) => setForm({ ...form, start_value: e.target.value })}
                                    required
                                />
                            </div>
                            <div className="space-y-1.5">
                                <Label htmlFor="maint-period">Period value</Label>
                                <Input
                                    id="maint-period"
                                    type="number"
                                    min="1"
                                    value={form.period_value}
                                    onChange={(e) => setForm({ ...form, period_value: e.target.value })}
                                    required
                                />
                            </div>
                        </div>
                        <div className="flex justify-end gap-2">
                            <Button type="button" variant="outline" onClick={() => setCreateOpen(false)}>
                                Cancel
                            </Button>
                            <Button type="submit">Create</Button>
                        </div>
                    </form>
                </Dialog>
            </div>
        </AppShell>
    );
}
