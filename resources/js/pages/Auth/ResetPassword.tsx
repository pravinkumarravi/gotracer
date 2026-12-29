import { Link, useForm } from '@inertiajs/react';
import * as React from 'react';

import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { resetPasswordSchema } from '@/lib/authSchemas';

interface Props {
    token: string;
}

export default function ResetPassword({ token }: Props) {
    const form = useForm({
        token,
        password: '',
        password_confirmation: '',
    });
    const [clientError, setClientError] = React.useState<string | null>(null);

    const onSubmit = (e: React.FormEvent) => {
        e.preventDefault();
        setClientError(null);
        const parsed = resetPasswordSchema.safeParse(form.data);
        if (!parsed.success) {
            setClientError(parsed.error.issues[0]?.message ?? 'Invalid password.');
            return;
        }
        form.post('/reset-password');
    };

    const serverErr = form.errors.token || form.errors.password || form.errors.password_confirmation;

    return (
        <div className="flex min-h-screen items-center justify-center bg-background p-4">
            <Card className="w-full max-w-md">
                <CardHeader>
                    <CardTitle>Reset password</CardTitle>
                    <CardDescription>Choose a new password of at least 12 characters.</CardDescription>
                </CardHeader>
                <CardContent>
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
                            <Label htmlFor="password_confirmation">Confirm password</Label>
                            <Input
                                id="password_confirmation"
                                type="password"
                                value={form.data.password_confirmation}
                                onChange={(e) => form.setData('password_confirmation', e.target.value)}
                                required
                            />
                        </div>
                        <Button type="submit" className="w-full" disabled={form.processing}>
                            {form.processing ? 'Resetting...' : 'Reset password'}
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
