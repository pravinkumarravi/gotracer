import { Link, useForm } from '@inertiajs/react';
import * as React from 'react';

import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { forgotPasswordSchema } from '@/lib/authSchemas';
import type { AppSharedProps } from '@/types';

export default function ForgotPassword({ flash }: AppSharedProps) {
    const form = useForm({ email: '' });
    const [clientError, setClientError] = React.useState<string | null>(null);

    const onSubmit = (e: React.FormEvent) => {
        e.preventDefault();
        setClientError(null);
        const parsed = forgotPasswordSchema.safeParse(form.data);
        if (!parsed.success) {
            setClientError(parsed.error.issues[0]?.message ?? 'Enter a valid email.');
            return;
        }
        form.post('/forgot-password');
    };

    return (
        <div className="flex min-h-screen items-center justify-center bg-background p-4">
            <Card className="w-full max-w-md">
                <CardHeader>
                    <CardTitle>Forgot password</CardTitle>
                    <CardDescription>
                        Enter your email and we&apos;ll send a reset link if an account exists.
                    </CardDescription>
                </CardHeader>
                <CardContent>
                    {flash?.success ? (
                        <div className="mb-4 rounded-md border border-emerald-200 bg-emerald-50 px-3 py-2 text-sm text-emerald-800 dark:border-emerald-900 dark:bg-emerald-950 dark:text-emerald-300">
                            {flash.success}
                        </div>
                    ) : null}
                    {clientError ? (
                        <div
                            role="alert"
                            className="mb-4 rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm text-destructive"
                        >
                            {clientError}
                        </div>
                    ) : null}
                    <form onSubmit={onSubmit} className="space-y-4">
                        <div className="space-y-1.5">
                            <Label htmlFor="email">Email</Label>
                            <Input
                                id="email"
                                type="email"
                                value={form.data.email}
                                onChange={(e) => form.setData('email', e.target.value)}
                                required
                            />
                        </div>
                        <Button type="submit" className="w-full" disabled={form.processing}>
                            {form.processing ? 'Sending...' : 'Send reset link'}
                        </Button>
                    </form>
                    <p className="mt-4 text-center text-sm">
                        <Link href="/login" className="text-muted-foreground hover:underline">
                            Back to sign in
                        </Link>
                    </p>
                </CardContent>
            </Card>
        </div>
    );
}
