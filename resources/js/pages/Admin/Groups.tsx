import { router, useForm } from '@inertiajs/react';
import { FolderTree, Plus, Trash2 } from 'lucide-react';
import * as React from 'react';

import { AppShell } from '@/components/layout/AppShell';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { can } from '@/lib/auth';
import type { AppSharedProps, GroupDTO } from '@/types';

interface Props extends AppSharedProps {
    groups: GroupDTO[];
}

interface FlatGroup {
    group: GroupDTO;
    depth: number;
}

function flattenGroups(groups: GroupDTO[]): FlatGroup[] {
    const byParent = new Map<string | null, GroupDTO[]>();
    for (const g of groups) {
        const key = g.parent_id ?? null;
        const list = byParent.get(key) ?? [];
        list.push(g);
        byParent.set(key, list);
    }

    const out: FlatGroup[] = [];
    const visit = (parentId: string | null, depth: number) => {
        const children = byParent.get(parentId) ?? [];
        for (const child of children) {
            out.push({ group: child, depth });
            visit(child.id, depth + 1);
        }
    };
    visit(null, 0);
    return out;
}

export default function Groups({ appName, version, auth, flash, groups }: Props) {
    const currentUser = auth?.user;
    const flat = React.useMemo(() => flattenGroups(groups), [groups]);
    const [createOpen, setCreateOpen] = React.useState(false);

    const form = useForm({ name: '', description: '', parent_id: '' });

    const onCreate = (e: React.FormEvent) => {
        e.preventDefault();
        form.post('/admin/groups', {
            onSuccess: () => {
                setCreateOpen(false);
                form.reset();
            },
        });
    };

    return (
        <AppShell appName={appName || 'Traccar Go'} version={version} user={currentUser}>
            <div className="mx-auto max-w-4xl space-y-6">
                <div className="flex items-center justify-between gap-4">
                    <div>
                        <h1 className="text-xl font-semibold tracking-tight">Fleet Groups</h1>
                        <p className="text-sm text-muted-foreground">Hierarchical folders controlling fleet access.</p>
                    </div>
                    {can(currentUser, 'groups:manage') ? (
                        <Button onClick={() => setCreateOpen(true)} data-testid="create-group-open">
                            <Plus className="h-4 w-4" />
                            <span>New group</span>
                        </Button>
                    ) : null}
                </div>

                {flash?.success ? (
                    <div className="rounded-md border border-emerald-200 bg-emerald-50 px-3 py-2 text-sm text-emerald-800 dark:border-emerald-900 dark:bg-emerald-950 dark:text-emerald-300">
                        {flash.success}
                    </div>
                ) : null}

                <Card>
                    <CardHeader>
                        <CardTitle>Group Tree</CardTitle>
                    </CardHeader>
                    <CardContent>
                        {flat.length === 0 ? (
                            <p className="py-6 text-center text-sm text-muted-foreground">No groups yet.</p>
                        ) : (
                            <ul className="divide-y divide-border">
                                {flat.map(({ group, depth }) => (
                                    <li
                                        key={group.id}
                                        className="flex items-center justify-between py-2.5 text-sm"
                                        style={{ paddingLeft: `${depth * 20}px` }}
                                    >
                                        <div className="flex items-center gap-2">
                                            <FolderTree className="h-4 w-4 text-muted-foreground" />
                                            <div>
                                                <p className="font-medium">{group.name}</p>
                                                {group.description ? (
                                                    <p className="text-xs text-muted-foreground">{group.description}</p>
                                                ) : null}
                                            </div>
                                        </div>
                                        {can(currentUser, 'groups:manage') ? (
                                            <Button
                                                variant="ghost"
                                                size="sm"
                                                onClick={() => router.delete(`/admin/groups/${group.id}`)}
                                            >
                                                <Trash2 className="h-4 w-4 text-destructive" />
                                                <span>Delete</span>
                                            </Button>
                                        ) : null}
                                    </li>
                                ))}
                            </ul>
                        )}
                    </CardContent>
                </Card>

                <Dialog open={createOpen} onOpenChange={setCreateOpen} title="Create Group">
                    <form onSubmit={onCreate} className="space-y-4">
                        {form.errors.name || form.errors.parent_id ? (
                            <div className="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm text-destructive">
                                {form.errors.name || form.errors.parent_id}
                            </div>
                        ) : null}
                        <div className="space-y-1.5">
                            <Label htmlFor="group-name">Name</Label>
                            <Input
                                id="group-name"
                                value={form.data.name}
                                onChange={(e) => form.setData('name', e.target.value)}
                                required
                            />
                        </div>
                        <div className="space-y-1.5">
                            <Label htmlFor="group-parent">Parent group (optional)</Label>
                            <Select
                                value={form.data.parent_id || '__none__'}
                                onValueChange={(v) => form.setData('parent_id', v === '__none__' ? '' : v)}
                            >
                                <SelectTrigger id="group-parent">
                                    <SelectValue placeholder="None (root)" />
                                </SelectTrigger>
                                <SelectContent>
                                    <SelectItem value="__none__">None (root)</SelectItem>
                                    {groups.map((g) => (
                                        <SelectItem key={g.id} value={g.id}>
                                            {g.name}
                                        </SelectItem>
                                    ))}
                                </SelectContent>
                            </Select>
                        </div>
                        <div className="space-y-1.5">
                            <Label htmlFor="group-desc">Description</Label>
                            <Input
                                id="group-desc"
                                value={form.data.description}
                                onChange={(e) => form.setData('description', e.target.value)}
                            />
                        </div>
                        <div className="flex justify-end gap-2">
                            <Button type="button" variant="outline" onClick={() => setCreateOpen(false)}>
                                Cancel
                            </Button>
                            <Button type="submit" disabled={form.processing}>
                                Create
                            </Button>
                        </div>
                    </form>
                </Dialog>
            </div>
        </AppShell>
    );
}
