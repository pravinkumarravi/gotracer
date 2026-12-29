import { useForm } from '@inertiajs/react';
import * as React from 'react';

import { AppShell } from '@/components/layout/AppShell';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import type { AppSharedProps } from '@/types';

function getTimezones(): string[] {
    try {
        if (typeof Intl !== 'undefined' && typeof Intl.supportedValuesOf === 'function') {
            return Intl.supportedValuesOf('timeZone');
        }
    } catch {
        // Fallback below.
    }
    return ['UTC', 'America/New_York', 'Europe/London', 'Asia/Kolkata', 'Asia/Singapore'];
}

export default function Profile({ appName, version, auth, flash }: AppSharedProps) {
    const user = auth?.user;
    const timezones = React.useMemo(() => getTimezones(), []);
    const form = useForm({
        name: user?.name || '',
        timezone: user?.timezone || 'UTC',
        distance_unit: user?.distance_unit || 'km',
        speed_unit: user?.speed_unit || 'kph',
    });

    const onSubmit = (e: React.FormEvent) => {
        e.preventDefault();
        form.put('/settings/profile');
    };

    return (
        <AppShell appName={appName || 'Traccar Go'} version={version} user={user}>
            <div className="mx-auto max-w-2xl space-y-6">
                <div>
                    <h1 className="text-xl font-semibold tracking-tight">Profile Settings</h1>
                    <p className="text-sm text-muted-foreground">
                        Manage display name, timezone, and unit preferences.
                    </p>
                </div>

                <Card>
                    <CardHeader>
                        <CardTitle>Account</CardTitle>
                        <CardDescription>{user?.organization_name}</CardDescription>
                    </CardHeader>
                    <CardContent>
                        {flash?.success ? (
                            <div className="mb-4 rounded-md border border-emerald-200 bg-emerald-50 px-3 py-2 text-sm text-emerald-800 dark:border-emerald-900 dark:bg-emerald-950 dark:text-emerald-300">
                                {flash.success}
                            </div>
                        ) : null}
                        <form onSubmit={onSubmit} className="space-y-4">
                            <div className="space-y-1.5">
                                <Label htmlFor="name">Name</Label>
                                <Input
                                    id="name"
                                    value={form.data.name}
                                    onChange={(e) => form.setData('name', e.target.value)}
                                    required
                                />
                                {form.errors.name ? (
                                    <p className="text-xs text-destructive">{form.errors.name}</p>
                                ) : null}
                            </div>

                            <div className="space-y-1.5">
                                <Label htmlFor="timezone">Timezone</Label>
                                <Select
                                    value={form.data.timezone}
                                    onValueChange={(v) => form.setData('timezone', v)}
                                >
                                    <SelectTrigger id="timezone">
                                        <SelectValue placeholder="Select timezone" />
                                    </SelectTrigger>
                                    <SelectContent>
                                        {timezones.map((tz) => (
                                            <SelectItem key={tz} value={tz}>
                                                {tz}
                                            </SelectItem>
                                        ))}
                                    </SelectContent>
                                </Select>
                            </div>

                            <div className="grid gap-4 sm:grid-cols-2">
                                <div className="space-y-1.5">
                                    <Label htmlFor="distance_unit">Distance unit</Label>
                                    <Select
                                        value={form.data.distance_unit}
                                        onValueChange={(v) =>
                                            form.setData('distance_unit', v as 'km' | 'mi' | 'nmi')
                                        }
                                    >
                                        <SelectTrigger id="distance_unit">
                                            <SelectValue placeholder="Select distance unit" />
                                        </SelectTrigger>
                                        <SelectContent>
                                            <SelectItem value="km">Kilometers (km)</SelectItem>
                                            <SelectItem value="mi">Miles (mi)</SelectItem>
                                            <SelectItem value="nmi">Nautical miles (nmi)</SelectItem>
                                        </SelectContent>
                                    </Select>
                                </div>
                                <div className="space-y-1.5">
                                    <Label htmlFor="speed_unit">Speed unit</Label>
                                    <Select
                                        value={form.data.speed_unit}
                                        onValueChange={(v) =>
                                            form.setData('speed_unit', v as 'kph' | 'mph' | 'kn')
                                        }
                                    >
                                        <SelectTrigger id="speed_unit">
                                            <SelectValue placeholder="Select speed unit" />
                                        </SelectTrigger>
                                        <SelectContent>
                                            <SelectItem value="kph">km/h (kph)</SelectItem>
                                            <SelectItem value="mph">mph</SelectItem>
                                            <SelectItem value="kn">knots (kn)</SelectItem>
                                        </SelectContent>
                                    </Select>
                                </div>
                            </div>

                            <Button type="submit" disabled={form.processing}>
                                {form.processing ? 'Saving...' : 'Save changes'}
                            </Button>
                        </form>
                    </CardContent>
                </Card>
            </div>
        </AppShell>
    );
}
