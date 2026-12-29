import { useForm } from '@inertiajs/react';
import * as React from 'react';

import { AppShell } from '@/components/layout/AppShell';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { passwordChangeSchema } from '@/lib/authSchemas';
import type { AppSharedProps } from '@/types';

export default function Security({ appName, version, auth, flash }: AppSharedProps) {
    const form = useForm({
        current_password: '',
        password: '',
        password_confirmation: '',
    });
    const [clientError, setClientError] = React.useState<string | null>(null);

    const onSubmit = (e: React.FormEvent) => {
        e.preventDefault();
        setClientError(null);
        const parsed = passwordChangeSchema.safeParse(form.data);
        if (!parsed.success) {
            setClientError(parsed.error.issues[0]?.message ?? 'Invalid password fields.');
            return;
        }
        form.put('/settings/password', {
            onSuccess: () => form.reset(),
        });
    };

    const serverErr = form.errors.current_password || form.errors.password || form.errors.password_confirmation;

    return (
        <AppShell appName={appName || 'Traccar Go'} version={version} user={auth?.user}>
            <div className="mx-auto max-w-2xl space-y-6">
                <div>
                    <h1 className="text-xl font-semibold tracking-tight">Security Settings</h1>
                    <p className="text-sm text-muted-foreground">
                        Changing your password signs out all other active browser sessions.
                    </p>
                </div>

                <Card>
                    <CardHeader>
                        <CardTitle>Change Password</CardTitle>
                        <CardDescription>Minimum 12 characters required.</CardDescription>
                    </CardHeader>
                    <CardContent>
                        {flash?.success ? (
                            <div className="mb-4 rounded-md border border-emerald-200 bg-emerald-50 px-3 py-2 text-sm text-emerald-800 dark:border-emerald-900 dark:bg-emerald-950 dark:text-emerald-300">
                                {flash.success}
                            </div>
                        ) : null}
                        {clientError || serverErr ? (
                            <div
                                role="alert"
                                className="mb-4 rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm text-destructive"
                            >
                                {clientError || serverErr}
                            </div>
                        ) : null}
                        <form onSubmit={onSubmit} className="space-y-4">
                            <div className="space-y-1.5">
                                <Label htmlFor="current_password">Current password</Label>
                                <Input
                                    id="current_password"
                                    type="password"
                                    value={form.data.current_password}
                                    onChange={(e) => form.setData('current_password', e.target.value)}
                                    required
                                />
                            </div>
                            <div className="space-y-1.5">
                                <Label htmlFor="password">New password</Label>
                                <Input
                                    id="password"
                                    type="password"
                                    value={form.data.password}
                                    onChange={(e) => form.setData('password', e.target.value)}
                                    required
                                />
                            </div>
                            <div className="space-y-1.5">
                                <Label htmlFor="password_confirmation">Confirm new password</Label>
                                <Input
                                    id="password_confirmation"
                                    type="password"
                                    value={form.data.password_confirmation}
                                    onChange={(e) => form.setData('password_confirmation', e.target.value)}
                                    required
                                />
                            </div>
                            <Button type="submit" disabled={form.processing}>
                                {form.processing ? 'Updating...' : 'Update password'}
                            </Button>
                        </form>
                    </CardContent>
                </Card>
            </div>
        </AppShell>
    );
}
