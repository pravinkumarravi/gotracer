import { Send } from 'lucide-react';
import * as React from 'react';
import { toast } from 'sonner';

import { AppShell } from '@/components/layout/AppShell';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { ApiError, apiRequest } from '@/lib/api';
import { can } from '@/lib/auth';
import { formatUTCDateTime } from '@/lib/units';
import type { AppSharedProps } from '@/types';
import type { DeviceDTO } from '@/types/fleet';
import type { CommandDTO } from '@/types/reports';

interface Props extends AppSharedProps {
    devices: DeviceDTO[];
    commands: CommandDTO[];
}

export default function CommandsIndex({ appName, version, auth, devices, commands: initialCommands }: Props) {
    const user = auth?.user;
    const tz = user?.timezone || 'UTC';
    const [commands, setCommands] = React.useState<CommandDTO[]>(initialCommands);
    const [deviceId, setDeviceId] = React.useState(devices[0]?.id ?? '');
    const [type, setType] = React.useState('positionSingle');
    const [sending, setSending] = React.useState(false);

    const sendCommand = async (e: React.FormEvent) => {
        e.preventDefault();
        if (!deviceId) {
            return;
        }
        setSending(true);
        try {
            const created = await apiRequest<CommandDTO>('/api/v1/commands', {
                method: 'POST',
                body: JSON.stringify({ device_id: deviceId, type }),
            });
            setCommands((prev) => [created, ...prev]);
            toast.success('Command queued for dispatch.');
        } catch (err) {
            toast.error(err instanceof ApiError ? err.message : 'Unable to send command.');
        } finally {
            setSending(false);
        }
    };

    return (
        <AppShell appName={appName || 'Traccar Go'} version={version} user={user}>
            <div className="mx-auto max-w-5xl space-y-6">
                <div>
                    <h1 className="text-xl font-semibold tracking-tight">Device Commands</h1>
                    <p className="text-sm text-muted-foreground">
                        Queue and audit outbound commands relayed to active tracker sessions.
                    </p>
                </div>

                {can(user, 'commands:send') ? (
                    <Card>
                        <CardHeader>
                            <CardTitle>Send Command</CardTitle>
                        </CardHeader>
                        <CardContent>
                            <form className="flex flex-wrap items-end gap-4" onSubmit={(e) => void sendCommand(e)}>
                                <div className="min-w-56 space-y-1.5">
                                    <Label htmlFor="cmd-device">Device</Label>
                                    <Select value={deviceId} onValueChange={setDeviceId} disabled={devices.length === 0}>
                                        <SelectTrigger id="cmd-device">
                                            <SelectValue placeholder="Select device" />
                                        </SelectTrigger>
                                        <SelectContent>
                                            {devices.map((d) => (
                                                <SelectItem key={d.id} value={d.id}>
                                                    {d.name}
                                                </SelectItem>
                                            ))}
                                        </SelectContent>
                                    </Select>
                                </div>
                                <div className="min-w-48 space-y-1.5">
                                    <Label htmlFor="cmd-type">Command Type</Label>
                                    <Select value={type} onValueChange={setType}>
                                        <SelectTrigger id="cmd-type">
                                            <SelectValue placeholder="Select command" />
                                        </SelectTrigger>
                                        <SelectContent>
                                            <SelectItem value="positionSingle">Request Position</SelectItem>
                                            <SelectItem value="engineStop">Engine Stop</SelectItem>
                                            <SelectItem value="engineResume">Engine Resume</SelectItem>
                                        </SelectContent>
                                    </Select>
                                </div>
                                <Button type="submit" disabled={sending || !deviceId}>
                                    <Send className="h-4 w-4" />
                                    <span>{sending ? 'Sending...' : 'Send Command'}</span>
                                </Button>
                            </form>
                        </CardContent>
                    </Card>
                ) : null}

                <Card>
                    <CardHeader>
                        <CardTitle>Command History</CardTitle>
                    </CardHeader>
                    <CardContent>
                        {commands.length === 0 ? (
                            <p className="py-6 text-center text-sm text-muted-foreground">No commands sent yet.</p>
                        ) : (
                            <Table>
                                <TableHeader>
                                    <TableRow>
                                        <TableHead>Time</TableHead>
                                        <TableHead>Type</TableHead>
                                        <TableHead>Device</TableHead>
                                        <TableHead>Status</TableHead>
                                        <TableHead>Error</TableHead>
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {commands.map((c) => (
                                        <TableRow key={c.id}>
                                            <TableCell className="text-xs text-muted-foreground">
                                                {formatUTCDateTime(c.created_at, tz)}
                                            </TableCell>
                                            <TableCell>
                                                <Badge variant="outline">{c.type}</Badge>
                                            </TableCell>
                                            <TableCell className="text-xs">{c.device_id.slice(0, 8)}…</TableCell>
                                            <TableCell>
                                                <Badge
                                                    variant={
                                                        c.status === 'sent' || c.status === 'acked'
                                                            ? 'success'
                                                            : 'secondary'
                                                    }
                                                >
                                                    {c.status}
                                                </Badge>
                                            </TableCell>
                                            <TableCell className="text-xs text-muted-foreground">
                                                {c.error_message || '—'}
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
