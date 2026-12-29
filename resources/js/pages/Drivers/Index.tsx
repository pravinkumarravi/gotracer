import { router } from '@inertiajs/react';
import { Plus, Trash2 } from 'lucide-react';
import * as React from 'react';
import { toast } from 'sonner';

import { AppShell } from '@/components/layout/AppShell';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { ApiError, apiRequest } from '@/lib/api';
import { can } from '@/lib/auth';
import { driverSchema } from '@/lib/fleetSchemas';
import type { AppSharedProps } from '@/types';
import type { DriverDTO } from '@/types/fleet';

interface Props extends AppSharedProps {
    drivers: DriverDTO[];
}

export default function DriversIndex({ appName, version, auth, drivers }: Props) {
    const user = auth?.user;
    const [createOpen, setCreateOpen] = React.useState(false);
    const [formError, setFormError] = React.useState<string | null>(null);
    const [form, setForm] = React.useState({ name: '', unique_id: '', phone: '', license_number: '' });

    const onCreate = async (e: React.FormEvent) => {
        e.preventDefault();
        setFormError(null);
        const parsed = driverSchema.safeParse(form);
        if (!parsed.success) {
            setFormError(parsed.error.issues[0]?.message ?? 'Invalid driver fields.');
            return;
        }
        try {
            await apiRequest('/api/v1/drivers', { method: 'POST', body: JSON.stringify(form) });
            setCreateOpen(false);
            setForm({ name: '', unique_id: '', phone: '', license_number: '' });
            toast.success('Driver created.');
            router.reload();
        } catch (err) {
            setFormError(err instanceof ApiError ? err.message : 'Unable to create driver.');
        }
    };

    const onDelete = async (id: string) => {
        try {
            await apiRequest(`/api/v1/drivers/${id}`, { method: 'DELETE' });
            toast.success('Driver deleted.');
            router.reload();
        } catch (err) {
            toast.error(err instanceof ApiError ? err.message : 'Unable to delete driver.');
        }
    };

    return (
        <AppShell appName={appName || 'Traccar Go'} version={version} user={user}>
            <div className="mx-auto max-w-5xl space-y-6">
                <div className="flex items-center justify-between gap-4">
                    <div>
                        <h1 className="text-xl font-semibold tracking-tight">Drivers</h1>
                        <p className="text-sm text-muted-foreground">RFID, iButton, and badge identifiers.</p>
                    </div>
                    {can(user, 'drivers:write') ? (
                        <Button onClick={() => setCreateOpen(true)} data-testid="create-driver-open">
                            <Plus className="h-4 w-4" />
                            <span>Add driver</span>
                        </Button>
                    ) : null}
                </div>

                <Card>
                    <CardHeader>
                        <CardTitle>{drivers.length} Drivers</CardTitle>
                    </CardHeader>
                    <CardContent>
                        {drivers.length === 0 ? (
                            <p className="py-6 text-center text-sm text-muted-foreground">No drivers yet.</p>
                        ) : (
                            <Table>
                                <TableHeader>
                                    <TableRow>
                                        <TableHead>Name</TableHead>
                                        <TableHead>Unique ID</TableHead>
                                        <TableHead>Phone</TableHead>
                                        <TableHead>License</TableHead>
                                        <TableHead className="text-right">Action</TableHead>
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {drivers.map((d) => (
                                        <TableRow key={d.id}>
                                            <TableCell className="font-medium">{d.name}</TableCell>
                                            <TableCell>
                                                <code className="rounded bg-muted px-1.5 py-0.5 text-xs">
                                                    {d.unique_id}
                                                </code>
                                            </TableCell>
                                            <TableCell>{d.phone || '—'}</TableCell>
                                            <TableCell>{d.license_number || '—'}</TableCell>
                                            <TableCell className="text-right">
                                                {can(user, 'drivers:write') ? (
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

                <Dialog open={createOpen} onOpenChange={setCreateOpen} title="Add Driver">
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
                            <Label htmlFor="driver-name">Name</Label>
                            <Input
                                id="driver-name"
                                value={form.name}
                                onChange={(e) => setForm({ ...form, name: e.target.value })}
                                required
                            />
                        </div>
                        <div className="space-y-1.5">
                            <Label htmlFor="driver-uid">RFID / Unique ID</Label>
                            <Input
                                id="driver-uid"
                                value={form.unique_id}
                                onChange={(e) => setForm({ ...form, unique_id: e.target.value })}
                                required
                            />
                        </div>
                        <div className="grid gap-4 sm:grid-cols-2">
                            <div className="space-y-1.5">
                                <Label htmlFor="driver-phone">Phone</Label>
                                <Input
                                    id="driver-phone"
                                    value={form.phone}
                                    onChange={(e) => setForm({ ...form, phone: e.target.value })}
                                />
                            </div>
                            <div className="space-y-1.5">
                                <Label htmlFor="driver-license">License number</Label>
                                <Input
                                    id="driver-license"
                                    value={form.license_number}
                                    onChange={(e) => setForm({ ...form, license_number: e.target.value })}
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
