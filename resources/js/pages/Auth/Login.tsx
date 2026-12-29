import { Link, useForm } from '@inertiajs/react';
import * as React from 'react';

import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { loginSchema } from '@/lib/authSchemas';
import type { AppSharedProps } from '@/types';

export default function Login({ appName, features, flash }: AppSharedProps) {
    const form = useForm({ email: '', password: '', remember: false });
    const [clientError, setClientError] = React.useState<string | null>(null);

    const onSubmit = (e: React.FormEvent) => {
        e.preventDefault();
        setClientError(null);
        const parsed = loginSchema.safeParse(form.data);
        if (!parsed.success) {
            setClientError(parsed.error.issues[0]?.message ?? 'Invalid login input.');
            return;
        }
        form.post('/login');
    };

    return (
        <div className="flex min-h-screen items-center justify-center bg-background p-4">
            <Card className="w-full max-w-md">
                <CardHeader>
                    <CardTitle>{appName || 'Traccar Go'}</CardTitle>
                    <CardDescription>Sign in to manage your fleet.</CardDescription>
                </CardHeader>
                <CardContent>
                    {flash?.success ? (
                        <div className="mb-4 rounded-md border border-emerald-200 bg-emerald-50 px-3 py-2 text-sm text-emerald-800 dark:border-emerald-900 dark:bg-emerald-950 dark:text-emerald-300">
                            {flash.success}
                        </div>
                    ) : null}
                    {clientError || form.errors.email ? (
                        <div
                            role="alert"
                            data-testid="login-error"
                            className="mb-4 rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm text-destructive"
                        >
                            {clientError || form.errors.email}
                        </div>
                    ) : null}

                    <form onSubmit={onSubmit} className="space-y-4">
                        <div className="space-y-1.5">
                            <Label htmlFor="email">Email</Label>
                            <Input
                                id="email"
                                type="email"
                                autoComplete="email"
                                value={form.data.email}
                                onChange={(e) => form.setData('email', e.target.value)}
                                required
                            />
                        </div>

                        <div className="space-y-1.5">
                            <Label htmlFor="password">Password</Label>
                            <Input
                                id="password"
                                type="password"
                                autoComplete="current-password"
                                value={form.data.password}
                                onChange={(e) => form.setData('password', e.target.value)}
                                required
                            />
                        </div>

                        <div className="flex items-center justify-between text-sm">
                            <label className="flex items-center gap-2">
                                <Checkbox
                                    checked={form.data.remember}
                                    onChange={(e) => form.setData('remember', e.target.checked)}
                                />
                                <span>Remember me</span>
                            </label>
                            <Link href="/forgot-password" className="text-muted-foreground hover:underline">
                                Forgot password?
                            </Link>
                        </div>

                        <Button type="submit" className="w-full" disabled={form.processing} data-testid="login-submit">
                            {form.processing ? 'Signing in...' : 'Sign in'}
                        </Button>
                    </form>

                    {features?.registrationEnabled ? (
                        <p className="mt-4 text-center text-sm text-muted-foreground">
                            Need an organization?{' '}
                            <Link href="/register" className="font-medium text-foreground hover:underline">
                                Create account
                            </Link>
                        </p>
                    ) : null}
                </CardContent>
            </Card>
        </div>
    );
}
