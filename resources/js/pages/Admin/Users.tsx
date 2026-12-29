import { router, useForm } from '@inertiajs/react';
import { Plus } from 'lucide-react';
import * as React from 'react';

import { AppShell } from '@/components/layout/AppShell';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { can } from '@/lib/auth';
import type { AppSharedProps, GroupDTO, Role, UserRowDTO } from '@/types';

interface Props extends AppSharedProps {
    users: UserRowDTO[];
    total: number;
    groups: GroupDTO[];
    filters: { search: string; role: string };
}

const ALL_ROLES: Role[] = ['owner', 'admin', 'manager', 'operator', 'viewer'];

export default function Users({ appName, version, auth, flash, users, total, groups, filters }: Props) {
    const currentUser = auth?.user;
    const assignableRoles = currentUser?.role === 'owner' ? ALL_ROLES : ALL_ROLES.filter((r) => r !== 'owner');
    const [search, setSearch] = React.useState(filters.search || '');
    const [roleFilter, setRoleFilter] = React.useState(filters.role || '');
    const [createOpen, setCreateOpen] = React.useState(false);

    const form = useForm<{ name: string; email: string; password: string; role: Role; group_ids: string[] }>({
        name: '',
        email: '',
        password: '',
        role: 'viewer',
        group_ids: [],
    });

    const applyFilters = (e: React.FormEvent) => {
        e.preventDefault();
        router.get('/admin/users', { search, role: roleFilter }, { preserveState: true });
    };

    const toggleGroup = (gid: string) => {
        const exists = form.data.group_ids.includes(gid);
        form.setData(
            'group_ids',
            exists ? form.data.group_ids.filter((id) => id !== gid) : [...form.data.group_ids, gid],
        );
    };

    const onCreate = (e: React.FormEvent) => {
        e.preventDefault();
        form.post('/admin/users', {
            onSuccess: () => {
                setCreateOpen(false);
                form.reset();
            },
        });
    };

    return (
        <AppShell appName={appName || 'Traccar Go'} version={version} user={currentUser}>
            <div className="mx-auto max-w-6xl space-y-6">
                <div className="flex items-center justify-between gap-4">
                    <div>
                        <h1 className="text-xl font-semibold tracking-tight">Users</h1>
                        <p className="text-sm text-muted-foreground">{total} total accounts in your organization.</p>
                    </div>
                    {can(currentUser, 'users:create') ? (
                        <Button onClick={() => setCreateOpen(true)} data-testid="create-user-open">
                            <Plus className="h-4 w-4" />
                            <span>Add user</span>
                        </Button>
                    ) : null}
                </div>

                {flash?.error ? (
                    <div
                        role="alert"
                        className="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm text-destructive"
                    >
                        {flash.error}
                    </div>
                ) : null}
                {flash?.success ? (
                    <div className="rounded-md border border-emerald-200 bg-emerald-50 px-3 py-2 text-sm text-emerald-800 dark:border-emerald-900 dark:bg-emerald-950 dark:text-emerald-300">
                        {flash.success}
                    </div>
                ) : null}

                <Card>
                    <CardHeader>
                        <div className="flex flex-wrap items-center justify-between gap-3">
                            <CardTitle>Directory</CardTitle>
                            <form onSubmit={applyFilters} className="flex items-center gap-2">
                                <Input
                                    value={search}
                                    onChange={(e) => setSearch(e.target.value)}
                                    placeholder="Search name or email"
                                    className="w-52"
                                />
                                <Select
                                    value={roleFilter || '__all__'}
                                    onValueChange={(v) => setRoleFilter(v === '__all__' ? '' : v)}
                                >
                                    <SelectTrigger className="w-36" aria-label="Filter by role">
                                        <SelectValue placeholder="All roles" />
                                    </SelectTrigger>
                                    <SelectContent>
                                        <SelectItem value="__all__">All roles</SelectItem>
                                        {ALL_ROLES.map((r) => (
                                            <SelectItem key={r} value={r}>
                                                {r}
                                            </SelectItem>
                                        ))}
                                    </SelectContent>
                                </Select>
                                <Button type="submit" variant="outline" size="sm">
                                    Filter
                                </Button>
                            </form>
                        </div>
                    </CardHeader>
                    <CardContent>
                        {users.length === 0 ? (
                            <p className="py-6 text-center text-sm text-muted-foreground">No users found.</p>
                        ) : (
                            <Table>
                                <TableHeader>
                                    <TableRow>
                                        <TableHead>Name</TableHead>
                                        <TableHead>Email</TableHead>
                                        <TableHead>Role</TableHead>
                                        <TableHead>Status</TableHead>
                                        <TableHead className="text-right">Actions</TableHead>
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {users.map((u) => (
                                        <TableRow key={u.id}>
                                            <TableCell className="font-medium">{u.name}</TableCell>
                                            <TableCell className="text-muted-foreground">{u.email}</TableCell>
                                            <TableCell>
                                                <Badge variant="outline">{u.role}</Badge>
                                            </TableCell>
                                            <TableCell>
                                                {u.disabled_at ? (
                                                    <Badge variant="destructive">Disabled</Badge>
                                                ) : (
                                                    <Badge variant="success">Active</Badge>
                                                )}
                                            </TableCell>
                                            <TableCell className="text-right">
                                                {can(currentUser, 'users:disable') && u.id !== currentUser?.id ? (
                                                    u.disabled_at ? (
                                                        <Button
                                                            variant="outline"
                                                            size="sm"
                                                            onClick={() => router.post(`/admin/users/${u.id}/enable`)}
                                                        >
                                                            Enable
                                                        </Button>
                                                    ) : (
                                                        <Button
                                                            variant="outline"
                                                            size="sm"
                                                            onClick={() => router.post(`/admin/users/${u.id}/disable`)}
                                                        >
                                                            Disable
                                                        </Button>
                                                    )
                                                ) : null}
                                            </TableCell>
                                        </TableRow>
                                    ))}
                                </TableBody>
                            </Table>
                        )}
                    </CardContent>
                </Card>

                <Dialog open={createOpen} onOpenChange={setCreateOpen} title="Add User">
                    <form onSubmit={onCreate} className="space-y-4">
                        {form.errors.email || form.errors.password ? (
                            <div className="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm text-destructive">
                                {form.errors.email || form.errors.password}
                            </div>
                        ) : null}
                        <div className="space-y-1.5">
                            <Label htmlFor="user-name">Name</Label>
                            <Input
                                id="user-name"
                                value={form.data.name}
                                onChange={(e) => form.setData('name', e.target.value)}
                                required
                            />
                        </div>
                        <div className="space-y-1.5">
                            <Label htmlFor="user-email">Email</Label>
                            <Input
                                id="user-email"
                                type="email"
                                value={form.data.email}
                                onChange={(e) => form.setData('email', e.target.value)}
                                required
                            />
                        </div>
                        <div className="space-y-1.5">
                            <Label htmlFor="user-password">Password (min 12 characters)</Label>
                            <Input
                                id="user-password"
                                type="password"
                                value={form.data.password}
                                onChange={(e) => form.setData('password', e.target.value)}
                                required
                            />
                        </div>
                        <div className="space-y-1.5">
                            <Label htmlFor="user-role">Role</Label>
                            <Select
                                value={form.data.role}
                                onValueChange={(v) => form.setData('role', v as Role)}
                            >
                                <SelectTrigger id="user-role">
                                    <SelectValue placeholder="Select role" />
                                </SelectTrigger>
                                <SelectContent>
                                    {assignableRoles.map((r) => (
                                        <SelectItem key={r} value={r}>
                                            {r}
                                        </SelectItem>
                                    ))}
                                </SelectContent>
                            </Select>
                        </div>
                        {groups.length > 0 ? (
                            <div className="space-y-2">
                                <Label>Assigned Groups</Label>
                                <div className="grid grid-cols-2 gap-2">
                                    {groups.map((g) => (
                                        <label key={g.id} className="flex items-center gap-2 text-sm">
                                            <Checkbox
                                                checked={form.data.group_ids.includes(g.id)}
                                                onChange={() => toggleGroup(g.id)}
                                            />
                                            <span>{g.name}</span>
                                        </label>
                                    ))}
                                </div>
                            </div>
                        ) : null}
                        <div className="flex justify-end gap-2">
                            <Button type="button" variant="outline" onClick={() => setCreateOpen(false)}>
                                Cancel
                            </Button>
                            <Button type="submit" disabled={form.processing}>
                                Create user
                            </Button>
                        </div>
                    </form>
                </Dialog>
            </div>
        </AppShell>
    );
}
