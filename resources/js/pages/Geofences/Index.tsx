import { router } from '@inertiajs/react';
import { Plus, Trash2 } from 'lucide-react';
import * as React from 'react';
import { toast } from 'sonner';

import { AppShell } from '@/components/layout/AppShell';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select } from '@/components/ui/select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { ApiError, apiRequest } from '@/lib/api';
import { can } from '@/lib/auth';
import { geofenceSchema } from '@/lib/fleetSchemas';
import { formatDistance } from '@/lib/units';
import type { AppSharedProps } from '@/types';
import type { GeofenceDTO } from '@/types/fleet';

interface Props extends AppSharedProps {
    geofences: GeofenceDTO[];
}

const EXAMPLES: Record<'circle' | 'polygon' | 'linestring', string> = {
    circle: '{"type":"Point","coordinates":[80.2707,13.0827]}',
    polygon:
        '{"type":"Polygon","coordinates":[[[80.26,13.07],[80.28,13.07],[80.28,13.09],[80.26,13.09],[80.26,13.07]]]}',
    linestring: '{"type":"LineString","coordinates":[[80.22,13.02],[80.25,13.05],[80.28,13.08]]}',
};

export default function GeofencesIndex({ appName, version, auth, geofences }: Props) {
    const user = auth?.user;
    const distanceUnit = user?.distance_unit || 'km';
    const [createOpen, setCreateOpen] = React.useState(false);
    const [submitting, setSubmitting] = React.useState(false);
    const [formError, setFormError] = React.useState<string | null>(null);
    const [form, setForm] = React.useState({
        name: '',
        description: '',
        area_type: 'circle' as 'circle' | 'polygon' | 'linestring',
        geojson: EXAMPLES.circle,
        radius_m: '500',
    });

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
            await apiRequest('/api/v1/geofences', {
                method: 'POST',
                body: JSON.stringify({
                    name: form.name,
                    description: form.description,
                    area_type: form.area_type,
                    geometry: JSON.parse(form.geojson) as unknown,
                    radius_m: form.area_type === 'polygon' ? null : Number(form.radius_m),
                }),
            });
            setCreateOpen(false);
            setForm({ name: '', description: '', area_type: 'circle', geojson: EXAMPLES.circle, radius_m: '500' });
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
            toast.success('Geofence deleted.');
            router.reload();
        } catch (err) {
            toast.error(err instanceof ApiError ? err.message : 'Unable to delete geofence.');
        }
    };

    return (
        <AppShell appName={appName || 'Traccar Go'} version={version} user={user}>
            <div className="mx-auto max-w-5xl space-y-6">
                <div className="flex items-center justify-between gap-4">
                    <div>
                        <h1 className="text-xl font-semibold tracking-tight">Geofences</h1>
                        <p className="text-sm text-muted-foreground">
                            PostGIS circle, polygon, and corridor boundaries. Interactive map drawing arrives in Step
                            08.
                        </p>
                    </div>
                    {can(user, 'geofences:write') ? (
                        <Button onClick={() => setCreateOpen(true)} data-testid="create-geofence-open">
                            <Plus className="h-4 w-4" />
                            <span>New geofence</span>
                        </Button>
                    ) : null}
                </div>

                <Card>
                    <CardHeader>
                        <CardTitle>Configured Zones</CardTitle>
                        <CardDescription>{geofences.length} geofences</CardDescription>
                    </CardHeader>
                    <CardContent>
                        {geofences.length === 0 ? (
                            <p className="py-6 text-center text-sm text-muted-foreground">No geofences yet.</p>
                        ) : (
                            <Table>
                                <TableHeader>
                                    <TableRow>
                                        <TableHead>Name</TableHead>
                                        <TableHead>Type</TableHead>
                                        <TableHead>Radius</TableHead>
                                        <TableHead>Description</TableHead>
                                        <TableHead className="text-right">Action</TableHead>
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {geofences.map((g) => (
                                        <TableRow key={g.id}>
                                            <TableCell className="font-medium">{g.name}</TableCell>
                                            <TableCell>
                                                <Badge variant="outline">{g.area_type}</Badge>
                                            </TableCell>
                                            <TableCell>
                                                {g.radius_m ? formatDistance(g.radius_m, distanceUnit) : '—'}
                                            </TableCell>
                                            <TableCell className="text-muted-foreground">
                                                {g.description || '—'}
                                            </TableCell>
                                            <TableCell className="text-right">
                                                {can(user, 'geofences:write') ? (
                                                    <Button
                                                        variant="ghost"
                                                        size="sm"
                                                        onClick={() => void onDelete(g.id)}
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

                <Dialog open={createOpen} onOpenChange={setCreateOpen} title="Create Geofence">
                    <form onSubmit={(e) => void onCreate(e)} className="space-y-4">
                        {formError ? (
                            <div
                                role="alert"
                                data-testid="geofence-form-error"
                                className="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm text-destructive"
                            >
                                {formError}
                            </div>
                        ) : null}
                        <div className="space-y-1.5">
                            <Label htmlFor="gf-name">Name</Label>
                            <Input
                                id="gf-name"
                                value={form.name}
                                onChange={(e) => setForm({ ...form, name: e.target.value })}
                                required
                            />
                        </div>
                        <div className="grid gap-4 sm:grid-cols-2">
                            <div className="space-y-1.5">
                                <Label htmlFor="gf-type">Area Type</Label>
                                <Select
                                    id="gf-type"
                                    value={form.area_type}
                                    onChange={(e) => {
                                        const nextType = e.target.value as 'circle' | 'polygon' | 'linestring';
                                        setForm({
                                            ...form,
                                            area_type: nextType,
                                            geojson: EXAMPLES[nextType],
                                            radius_m: nextType === 'polygon' ? '' : form.radius_m || '500',
                                        });
                                    }}
                                >
                                    <option value="circle">circle</option>
                                    <option value="polygon">polygon</option>
                                    <option value="linestring">linestring</option>
                                </Select>
                            </div>
                            {form.area_type !== 'polygon' ? (
                                <div className="space-y-1.5">
                                    <Label htmlFor="gf-radius">Radius (meters)</Label>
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
                        </div>
                        <div className="space-y-1.5">
                            <Label htmlFor="gf-geojson">GeoJSON Geometry ([longitude, latitude])</Label>
                            <textarea
                                id="gf-geojson"
                                rows={4}
                                value={form.geojson}
                                onChange={(e) => setForm({ ...form, geojson: e.target.value })}
                                className="w-full rounded-md border border-border bg-background p-2 font-mono text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                                required
                            />
                        </div>
                        <div className="space-y-1.5">
                            <Label htmlFor="gf-desc">Description</Label>
                            <Input
                                id="gf-desc"
                                value={form.description}
                                onChange={(e) => setForm({ ...form, description: e.target.value })}
                            />
                        </div>
                        <div className="flex justify-end gap-2">
                            <Button type="button" variant="outline" onClick={() => setCreateOpen(false)}>
                                Cancel
                            </Button>
                            <Button type="submit" disabled={submitting} data-testid="create-geofence-submit">
                                {submitting ? 'Saving...' : 'Create'}
                            </Button>
                        </div>
                    </form>
                </Dialog>
            </div>
        </AppShell>
    );
}
