import { router, useForm } from '@inertiajs/react';
import { Copy, Plus, Trash2 } from 'lucide-react';
import * as React from 'react';
import { toast } from 'sonner';

import { AppShell } from '@/components/layout/AppShell';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { createTokenSchema } from '@/lib/authSchemas';
import type { ApiTokenDTO, AppSharedProps } from '@/types';

interface Props extends AppSharedProps {
    tokens: ApiTokenDTO[];
    validScopes: string[];
}

export default function ApiTokens({ appName, version, auth, flash, tokens, validScopes }: Props) {
    const [createOpen, setCreateOpen] = React.useState(false);
    const [revealToken, setRevealToken] = React.useState<string | null>(flash?.newToken || null);
    const [clientError, setClientError] = React.useState<string | null>(null);

    const form = useForm<{ name: string; scopes: string[]; expires_at: string }>({
        name: '',
        scopes: ['devices:read'],
        expires_at: '',
    });

    React.useEffect(() => {
        if (flash?.newToken) {
            setRevealToken(flash.newToken);
        }
    }, [flash?.newToken]);

    const toggleScope = (scope: string) => {
        const exists = form.data.scopes.includes(scope);
        form.setData('scopes', exists ? form.data.scopes.filter((s) => s !== scope) : [...form.data.scopes, scope]);
    };

    const onCreate = (e: React.FormEvent) => {
        e.preventDefault();
        setClientError(null);
        const parsed = createTokenSchema.safeParse(form.data);
        if (!parsed.success) {
            setClientError(parsed.error.issues[0]?.message ?? 'Invalid token request.');
            return;
        }
        form.transform((data) => ({
            name: data.name,
            scopes: data.scopes,
            expires_at: data.expires_at ? new Date(data.expires_at).toISOString() : null,
        }));
        form.post('/settings/tokens', {
            onSuccess: () => {
                setCreateOpen(false);
                form.reset();
            },
        });
    };

    const copySecret = async () => {
        if (!revealToken) {
            return;
        }
        await navigator.clipboard.writeText(revealToken);
        toast.success('Token copied to clipboard.');
    };

    return (
        <AppShell appName={appName || 'Traccar Go'} version={version} user={auth?.user}>
            <div className="mx-auto max-w-5xl space-y-6">
                <div className="flex items-center justify-between gap-4">
                    <div>
                        <h1 className="text-xl font-semibold tracking-tight">API Tokens</h1>
                        <p className="text-sm text-muted-foreground">
                            Opaque bearer tokens stored only as SHA-256 hashes.
                        </p>
                    </div>
                    <Button onClick={() => setCreateOpen(true)} data-testid="create-token-open">
                        <Plus className="h-4 w-4" />
                        <span>Create token</span>
                    </Button>
                </div>

                <Card>
                    <CardHeader>
                        <CardTitle>Active &amp; Revoked Tokens</CardTitle>
                        <CardDescription>Only the non-secret prefix is retained after creation.</CardDescription>
                    </CardHeader>
                    <CardContent>
                        {tokens.length === 0 ? (
                            <p className="py-6 text-center text-sm text-muted-foreground">No API tokens created yet.</p>
                        ) : (
                            <Table>
                                <TableHeader>
                                    <TableRow>
                                        <TableHead>Name</TableHead>
                                        <TableHead>Prefix</TableHead>
                                        <TableHead>Scopes</TableHead>
                                        <TableHead>Status</TableHead>
                                        <TableHead>Last used</TableHead>
                                        <TableHead className="text-right">Action</TableHead>
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {tokens.map((tok) => (
                                        <TableRow key={tok.id}>
                                            <TableCell className="font-medium">{tok.name}</TableCell>
                                            <TableCell>
                                                <code className="rounded bg-muted px-1.5 py-0.5 text-xs">
                                                    {tok.token_prefix}
                                                </code>
                                            </TableCell>
                                            <TableCell>
                                                <div className="flex flex-wrap gap-1">
                                                    {tok.scopes.map((s) => (
                                                        <Badge key={s} variant="outline">
                                                            {s}
                                                        </Badge>
                                                    ))}
                                                </div>
                                            </TableCell>
                                            <TableCell>
                                                {tok.revoked_at ? (
                                                    <Badge variant="destructive">Revoked</Badge>
                                                ) : (
                                                    <Badge variant="success">Active</Badge>
                                                )}
                                            </TableCell>
                                            <TableCell className="text-xs text-muted-foreground">
                                                {tok.last_used_at ? tok.last_used_at : 'Never'}
                                            </TableCell>
                                            <TableCell className="text-right">
                                                {!tok.revoked_at ? (
                                                    <Button
                                                        variant="ghost"
                                                        size="sm"
                                                        onClick={() => router.delete(`/settings/tokens/${tok.id}`)}
                                                    >
                                                        <Trash2 className="h-4 w-4 text-destructive" />
                                                        <span>Revoke</span>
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

                <Dialog
                    open={createOpen}
                    onOpenChange={setCreateOpen}
                    title="Create API Token"
                    description="Choose a name and minimum scopes required."
                >
                    <form onSubmit={onCreate} className="space-y-4">
                        {clientError || form.errors.name || form.errors.scopes ? (
                            <div
                                role="alert"
                                className="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm text-destructive"
                            >
                                {clientError || form.errors.name || form.errors.scopes}
                            </div>
                        ) : null}
                        <div className="space-y-1.5">
                            <Label htmlFor="token-name">Name</Label>
                            <Input
                                id="token-name"
                                value={form.data.name}
                                onChange={(e) => form.setData('name', e.target.value)}
                                placeholder="e.g. CI Exporter"
                                required
                            />
                        </div>
                        <div className="space-y-2">
                            <Label>Scopes</Label>
                            <div className="grid grid-cols-2 gap-2">
                                {validScopes.map((scope) => (
                                    <label key={scope} className="flex items-center gap-2 text-sm">
                                        <Checkbox
                                            checked={form.data.scopes.includes(scope)}
                                            onChange={() => toggleScope(scope)}
                                        />
                                        <span>{scope}</span>
                                    </label>
                                ))}
                            </div>
                        </div>
                        <div className="space-y-1.5">
                            <Label htmlFor="token-expiry">Expiration (optional)</Label>
                            <Input
                                id="token-expiry"
                                type="date"
                                value={form.data.expires_at}
                                onChange={(e) => form.setData('expires_at', e.target.value)}
                            />
                        </div>
                        <div className="flex justify-end gap-2">
                            <Button type="button" variant="outline" onClick={() => setCreateOpen(false)}>
                                Cancel
                            </Button>
                            <Button type="submit" disabled={form.processing} data-testid="create-token-submit">
                                Create
                            </Button>
                        </div>
                    </form>
                </Dialog>

                <Dialog
                    open={!!revealToken}
                    onOpenChange={(open) => {
                        if (!open) {
                            setRevealToken(null);
                        }
                    }}
                    title="Copy Your New API Token"
                    description="This token will not be shown again."
                >
                    <div className="space-y-4">
                        <code
                            data-testid="new-token-plaintext"
                            className="block break-all rounded-md border border-border bg-muted p-3 text-xs"
                        >
                            {revealToken}
                        </code>
                        <div className="flex justify-end gap-2">
                            <Button variant="outline" onClick={() => void copySecret()}>
                                <Copy className="h-4 w-4" />
                                <span>Copy</span>
                            </Button>
                            <Button onClick={() => setRevealToken(null)}>Done</Button>
                        </div>
                    </div>
                </Dialog>
            </div>
        </AppShell>
    );
}
