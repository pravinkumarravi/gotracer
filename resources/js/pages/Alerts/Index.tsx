import { BellRing, Plus, Trash2 } from 'lucide-react';
import * as React from 'react';
import { toast } from 'sonner';

import { AppShell } from '@/components/layout/AppShell';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { ApiError, apiRequest } from '@/lib/api';
import { can } from '@/lib/auth';
import { formatUTCDateTime } from '@/lib/units';
import type { AppSharedProps } from '@/types';
import type { NotificationDeliveryDTO, NotificationRuleDTO } from '@/types/alerts';

interface Props extends AppSharedProps {
    rules: NotificationRuleDTO[];
    deliveries: NotificationDeliveryDTO[];
}

const RULE_TYPES = [
    'alarm',
    'overspeed',
    'geofenceEnter',
    'geofenceExit',
    'ignitionOn',
    'ignitionOff',
    'deviceMoving',
    'deviceStopped',
    'deviceOffline',
    'driverChanged',
    'maintenance',
];

export default function AlertsIndex({
    appName,
    version,
    auth,
    rules: initialRules,
    deliveries: initialDeliveries,
}: Props) {
    const user = auth?.user;
    const tz = user?.timezone || 'UTC';
    const canManage = can(user, 'notifications:manage');

    const [rules, setRules] = React.useState<NotificationRuleDTO[]>(initialRules);
    const [deliveries] = React.useState<NotificationDeliveryDTO[]>(initialDeliveries);
    const [name, setName] = React.useState('');
    const [type, setType] = React.useState('alarm');
    const [channel, setChannel] = React.useState<'web' | 'email' | 'webhook'>('web');
    const [recipient, setRecipient] = React.useState('');
    const [webhookURL, setWebhookURL] = React.useState('');
    const [cooldown, setCooldown] = React.useState('300');
    const [saving, setSaving] = React.useState(false);

    const createRule = async (e: React.FormEvent) => {
        e.preventDefault();
        if (!name.trim()) {
            toast.error('Rule name is required.');
            return;
        }
        setSaving(true);
        try {
            const created = await apiRequest<NotificationRuleDTO>('/api/v1/notification-rules', {
                method: 'POST',
                body: JSON.stringify({
                    name: name.trim(),
                    type,
                    channels: [channel],
                    recipients: channel === 'email' && recipient.trim() ? [recipient.trim()] : [],
                    webhook_url: channel === 'webhook' ? webhookURL.trim() : '',
                    cooldown_seconds: Number.parseInt(cooldown, 10) || 300,
                }),
            });
            setRules((prev) => [created, ...prev]);
            setName('');
            setRecipient('');
            setWebhookURL('');
            toast.success('Notification rule created.');
        } catch (err) {
            toast.error(err instanceof ApiError ? err.message : 'Unable to create notification rule.');
        } finally {
            setSaving(false);
        }
    };

    const toggleRule = async (rule: NotificationRuleDTO) => {
        try {
            const updated = await apiRequest<NotificationRuleDTO>(`/api/v1/notification-rules/${rule.id}`, {
                method: 'PATCH',
                body: JSON.stringify({ enabled: !rule.enabled }),
            });
            setRules((prev) => prev.map((r) => (r.id === rule.id ? updated : r)));
        } catch (err) {
            toast.error(err instanceof ApiError ? err.message : 'Unable to update rule.');
        }
    };

    const deleteRule = async (id: string) => {
        try {
            await apiRequest(`/api/v1/notification-rules/${id}`, { method: 'DELETE' });
            setRules((prev) => prev.filter((r) => r.id !== id));
            toast.success('Rule deleted.');
        } catch (err) {
            toast.error(err instanceof ApiError ? err.message : 'Unable to delete rule.');
        }
    };

    return (
        <AppShell appName={appName || 'Traccar Go'} version={version} user={user}>
            <div className="mx-auto max-w-5xl space-y-6">
                <div className="flex items-center gap-2">
                    <BellRing className="h-5 w-5 text-muted-foreground" />
                    <div>
                        <h1 className="text-xl font-semibold tracking-tight">Alerts & Notifications</h1>
                        <p className="text-sm text-muted-foreground">
                            Configure event rules, cooldowns, email recipients, and SSRF-safe signed webhooks.
                        </p>
                    </div>
                </div>

                {canManage ? (
                    <Card>
                        <CardHeader>
                            <CardTitle>Create Alert Rule</CardTitle>
                        </CardHeader>
                        <CardContent>
                            <form className="grid gap-4 md:grid-cols-3" onSubmit={(e) => void createRule(e)}>
                                <div className="space-y-1.5">
                                    <Label htmlFor="rule-name">Rule Name</Label>
                                    <Input
                                        id="rule-name"
                                        value={name}
                                        onChange={(e) => setName(e.target.value)}
                                        placeholder="SOS Alert"
                                        required
                                    />
                                </div>
                                <div className="space-y-1.5">
                                    <Label htmlFor="rule-type">Event Type</Label>
                                    <Select value={type} onValueChange={setType}>
                                        <SelectTrigger id="rule-type">
                                            <SelectValue placeholder="Select event type" />
                                        </SelectTrigger>
                                        <SelectContent>
                                            {RULE_TYPES.map((t) => (
                                                <SelectItem key={t} value={t}>
                                                    {t}
                                                </SelectItem>
                                            ))}
                                        </SelectContent>
                                    </Select>
                                </div>
                                <div className="space-y-1.5">
                                    <Label htmlFor="rule-channel">Channel</Label>
                                    <Select
                                        value={channel}
                                        onValueChange={(v) => setChannel(v as 'web' | 'email' | 'webhook')}
                                    >
                                        <SelectTrigger id="rule-channel">
                                            <SelectValue placeholder="Select channel" />
                                        </SelectTrigger>
                                        <SelectContent>
                                            <SelectItem value="web">In-App (Web)</SelectItem>
                                            <SelectItem value="email">Email (SMTP)</SelectItem>
                                            <SelectItem value="webhook">Webhook (HMAC)</SelectItem>
                                        </SelectContent>
                                    </Select>
                                </div>
                                {channel === 'email' ? (
                                    <div className="space-y-1.5 md:col-span-2">
                                        <Label htmlFor="rule-email">Recipient Email</Label>
                                        <Input
                                            id="rule-email"
                                            type="email"
                                            value={recipient}
                                            onChange={(e) => setRecipient(e.target.value)}
                                            placeholder="ops@example.com"
                                        />
                                    </div>
                                ) : null}
                                {channel === 'webhook' ? (
                                    <div className="space-y-1.5 md:col-span-2">
                                        <Label htmlFor="rule-webhook">Webhook URL</Label>
                                        <Input
                                            id="rule-webhook"
                                            type="url"
                                            value={webhookURL}
                                            onChange={(e) => setWebhookURL(e.target.value)}
                                            placeholder="https://example.com/hooks/traccar"
                                        />
                                    </div>
                                ) : null}
                                <div className="space-y-1.5">
                                    <Label htmlFor="rule-cooldown">Cooldown (sec)</Label>
                                    <Input
                                        id="rule-cooldown"
                                        type="number"
                                        min="0"
                                        max="86400"
                                        value={cooldown}
                                        onChange={(e) => setCooldown(e.target.value)}
                                    />
                                </div>
                                <div className="flex items-end">
                                    <Button type="submit" disabled={saving} data-testid="create-rule-btn">
                                        <Plus className="h-4 w-4" />
                                        <span>{saving ? 'Saving...' : 'Add Rule'}</span>
                                    </Button>
                                </div>
                            </form>
                        </CardContent>
                    </Card>
                ) : null}

                <Card>
                    <CardHeader>
                        <CardTitle>Notification Rules</CardTitle>
                    </CardHeader>
                    <CardContent>
                        {rules.length === 0 ? (
                            <p className="py-6 text-center text-sm text-muted-foreground">No alert rules configured.</p>
                        ) : (
                            <Table>
                                <TableHeader>
                                    <TableRow>
                                        <TableHead>Name</TableHead>
                                        <TableHead>Type</TableHead>
                                        <TableHead>Channels</TableHead>
                                        <TableHead>Cooldown</TableHead>
                                        <TableHead>Status</TableHead>
                                        <TableHead className="text-right">Actions</TableHead>
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {rules.map((r) => (
                                        <TableRow key={r.id}>
                                            <TableCell className="font-medium">{r.name}</TableCell>
                                            <TableCell>
                                                <Badge variant="outline">{r.type}</Badge>
                                            </TableCell>
                                            <TableCell className="text-xs text-muted-foreground">
                                                {(r.channels || []).join(', ')}
                                            </TableCell>
                                            <TableCell className="text-xs">{r.cooldown_seconds}s</TableCell>
                                            <TableCell>
                                                <Badge variant={r.enabled ? 'success' : 'secondary'}>
                                                    {r.enabled ? 'Enabled' : 'Paused'}
                                                </Badge>
                                            </TableCell>
                                            <TableCell className="text-right">
                                                {canManage ? (
                                                    <div className="inline-flex items-center gap-2">
                                                        <Button
                                                            variant="outline"
                                                            size="sm"
                                                            onClick={() => void toggleRule(r)}
                                                        >
                                                            {r.enabled ? 'Pause' : 'Enable'}
                                                        </Button>
                                                        <Button
                                                            variant="ghost"
                                                            size="icon"
                                                            aria-label={`Delete ${r.name}`}
                                                            onClick={() => void deleteRule(r.id)}
                                                        >
                                                            <Trash2 className="h-4 w-4" />
                                                        </Button>
                                                    </div>
                                                ) : null}
                                            </TableCell>
                                        </TableRow>
                                    ))}
                                </TableBody>
                            </Table>
                        )}
                    </CardContent>
                </Card>

                <Card>
                    <CardHeader>
                        <CardTitle>Recent Deliveries</CardTitle>
                    </CardHeader>
                    <CardContent>
                        {deliveries.length === 0 ? (
                            <p className="py-6 text-center text-sm text-muted-foreground">
                                No notification deliveries recorded yet.
                            </p>
                        ) : (
                            <Table>
                                <TableHeader>
                                    <TableRow>
                                        <TableHead>Time</TableHead>
                                        <TableHead>Channel</TableHead>
                                        <TableHead>Status</TableHead>
                                        <TableHead>HTTP</TableHead>
                                        <TableHead>Error</TableHead>
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {deliveries.map((d) => (
                                        <TableRow key={d.id}>
                                            <TableCell className="text-xs text-muted-foreground">
                                                {formatUTCDateTime(d.created_at, tz)}
                                            </TableCell>
                                            <TableCell>
                                                <Badge variant="outline">{d.channel}</Badge>
                                            </TableCell>
                                            <TableCell>
                                                <Badge variant={d.status === 'sent' ? 'success' : 'secondary'}>
                                                    {d.status}
                                                </Badge>
                                            </TableCell>
                                            <TableCell className="text-xs">{d.response_code ?? '—'}</TableCell>
                                            <TableCell className="text-xs text-muted-foreground">
                                                {d.last_error || '—'}
                                            </TableCell>
                                        </TableRow>
                                    ))}
                                </TableBody>
                            </Table>
                        )}
                    </CardContent>
                </Card>
            </div>
        </AppShell>
    );
}
