import { Link, router } from '@inertiajs/react';
import {
    Activity,
    BarChart3,
    BellRing,
    FolderTree,
    IdCard,
    KeyRound,
    LayoutDashboard,
    LogOut,
    Map,
    Moon,
    Radio,
    Settings,
    Shapes,
    Shield,
    Sun,
    Terminal,
    Users,
    Wrench,
} from 'lucide-react';
import * as React from 'react';

import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Separator } from '@/components/ui/separator';
import { can } from '@/lib/auth';
import { cn } from '@/lib/utils';
import type { AuthUserDTO } from '@/types';

const THEME_KEY = 'traccar-go-theme';

export interface AppShellProps {
    appName: string;
    version?: string;
    user?: AuthUserDTO | null;
    children: React.ReactNode;
}

export function AppShell({ appName, version, user, children }: AppShellProps) {
    const [sidebarOpen, setSidebarOpen] = React.useState(true);
    const [dark, setDark] = React.useState<boolean>(() => {
        if (typeof window === 'undefined') {
            return false;
        }
        return window.localStorage.getItem(THEME_KEY) === 'dark';
    });

    React.useEffect(() => {
        document.documentElement.classList.toggle('dark', dark);
        window.localStorage.setItem(THEME_KEY, dark ? 'dark' : 'light');
    }, [dark]);

    return (
        <div className="flex min-h-screen flex-col bg-background text-foreground">
            <header className="flex h-14 items-center justify-between border-b border-border px-4">
                <div className="flex items-center gap-3">
                    <Button
                        variant="ghost"
                        size="icon"
                        aria-label="Toggle navigation"
                        aria-expanded={sidebarOpen}
                        data-testid="toggle-sidebar"
                        onClick={() => setSidebarOpen((open) => !open)}
                        className="group"
                    >
                        <span className="relative flex h-4 w-4 flex-col items-center justify-center" aria-hidden="true">
                            <span
                                className={cn(
                                    'absolute h-[1.75px] w-4 rounded-full bg-current transition-all duration-300 ease-in-out motion-reduce:transition-none',
                                    sidebarOpen
                                        ? 'translate-y-0 rotate-45'
                                        : '-translate-y-[5px] rotate-0 group-hover:w-3.5',
                                )}
                            />
                            <span
                                className={cn(
                                    'absolute h-[1.75px] w-4 rounded-full bg-current transition-all duration-200 ease-in-out motion-reduce:transition-none',
                                    sidebarOpen ? 'scale-x-0 opacity-0' : 'scale-x-100 opacity-100',
                                )}
                            />
                            <span
                                className={cn(
                                    'absolute h-[1.75px] w-4 rounded-full bg-current transition-all duration-300 ease-in-out motion-reduce:transition-none',
                                    sidebarOpen
                                        ? 'translate-y-0 -rotate-45'
                                        : 'translate-y-[5px] rotate-0 group-hover:w-3.5',
                                )}
                            />
                        </span>
                    </Button>
                    <Link href="/" className="text-sm font-semibold tracking-tight hover:underline">
                        {appName}
                    </Link>
                    {version ? <Badge variant="secondary">v{version}</Badge> : null}
                </div>

                <div className="flex items-center gap-2">
                    {user ? (
                        <>
                            <span className="hidden text-xs text-muted-foreground sm:inline" data-testid="current-user">
                                {user.name} · {user.role}
                            </span>
                            <Button
                                variant="ghost"
                                size="sm"
                                data-testid="logout-button"
                                onClick={() => router.post('/logout')}
                            >
                                <LogOut className="h-4 w-4" />
                                <span className="hidden sm:inline">Sign out</span>
                            </Button>
                        </>
                    ) : (
                        <Link
                            href="/login"
                            className="rounded-md px-3 py-1.5 text-sm font-medium hover:bg-accent"
                            data-testid="login-link"
                        >
                            Sign in
                        </Link>
                    )}

                    <Button
                        variant="outline"
                        size="sm"
                        aria-label={dark ? 'Switch to light theme' : 'Switch to dark theme'}
                        data-testid="theme-toggle"
                        onClick={() => setDark((prev) => !prev)}
                    >
                        {dark ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
                        <span className="hidden sm:inline">{dark ? 'Light' : 'Dark'}</span>
                    </Button>
                </div>
            </header>

            <div className="flex flex-1">
                <aside
                    aria-label="Main navigation"
                    className={cn(
                        'shrink-0 border-r border-border bg-card transition-all duration-150',
                        sidebarOpen ? 'w-60 p-3' : 'w-0 overflow-hidden border-r-0 p-0',
                    )}
                >
                    <nav className="flex flex-col gap-1">
                        {user ? (
                            <Link
                                href="/"
                                className="flex items-center gap-2.5 rounded-md px-3 py-2 text-sm hover:bg-accent"
                            >
                                <LayoutDashboard className="h-4 w-4" />
                                <span>Dashboard</span>
                            </Link>
                        ) : null}

                        {user && can(user, 'devices:read') ? (
                            <Link
                                href="/map"
                                className="flex items-center gap-2.5 rounded-md px-3 py-2 text-sm hover:bg-accent"
                            >
                                <Map className="h-4 w-4" />
                                <span>Live Map</span>
                            </Link>
                        ) : (
                            <div
                                aria-disabled="true"
                                className="flex items-center justify-between rounded-md px-3 py-2 text-sm text-muted-foreground opacity-70"
                            >
                                <span className="flex items-center gap-2.5">
                                    <Map className="h-4 w-4" />
                                    <span>Live Map</span>
                                </span>
                                <span className="text-[11px]">Sign in</span>
                            </div>
                        )}

                        {user && can(user, 'devices:read') ? (
                            <Link
                                href="/devices"
                                className="flex items-center gap-2.5 rounded-md px-3 py-2 text-sm hover:bg-accent"
                            >
                                <Radio className="h-4 w-4" />
                                <span>Devices</span>
                            </Link>
                        ) : (
                            <div
                                aria-disabled="true"
                                className="flex items-center justify-between rounded-md px-3 py-2 text-sm text-muted-foreground opacity-70"
                            >
                                <span className="flex items-center gap-2.5">
                                    <Radio className="h-4 w-4" />
                                    <span>Devices</span>
                                </span>
                                <span className="text-[11px]">Step 03</span>
                            </div>
                        )}

                        {user && can(user, 'geofences:read') ? (
                            <Link
                                href="/geofences"
                                className="flex items-center gap-2.5 rounded-md px-3 py-2 text-sm hover:bg-accent"
                            >
                                <Shapes className="h-4 w-4" />
                                <span>Geofences</span>
                            </Link>
                        ) : (
                            <div
                                aria-disabled="true"
                                className="flex items-center justify-between rounded-md px-3 py-2 text-sm text-muted-foreground opacity-70"
                            >
                                <span className="flex items-center gap-2.5">
                                    <Shapes className="h-4 w-4" />
                                    <span>Geofences</span>
                                </span>
                                <span className="text-[11px]">Step 03</span>
                            </div>
                        )}

                        {user && can(user, 'drivers:read') ? (
                            <Link
                                href="/drivers"
                                className="flex items-center gap-2.5 rounded-md px-3 py-2 text-sm hover:bg-accent"
                            >
                                <IdCard className="h-4 w-4" />
                                <span>Drivers</span>
                            </Link>
                        ) : null}

                        {user && can(user, 'maintenances:read') ? (
                            <Link
                                href="/maintenances"
                                className="flex items-center gap-2.5 rounded-md px-3 py-2 text-sm hover:bg-accent"
                            >
                                <Wrench className="h-4 w-4" />
                                <span>Maintenances</span>
                            </Link>
                        ) : null}

                        {user && can(user, 'events:read') ? (
                            <Link
                                href="/events"
                                className="flex items-center gap-2.5 rounded-md px-3 py-2 text-sm hover:bg-accent"
                            >
                                <Activity className="h-4 w-4" />
                                <span>Events</span>
                            </Link>
                        ) : null}

                        {user && can(user, 'notifications:read') ? (
                            <Link
                                href="/alerts"
                                className="flex items-center gap-2.5 rounded-md px-3 py-2 text-sm hover:bg-accent"
                            >
                                <BellRing className="h-4 w-4" />
                                <span>Alerts</span>
                            </Link>
                        ) : null}

                        {user && can(user, 'reports:read') ? (
                            <Link
                                href="/reports"
                                className="flex items-center gap-2.5 rounded-md px-3 py-2 text-sm hover:bg-accent"
                            >
                                <BarChart3 className="h-4 w-4" />
                                <span>Reports</span>
                            </Link>
                        ) : null}

                        {user && can(user, 'commands:read') ? (
                            <Link
                                href="/commands"
                                className="flex items-center gap-2.5 rounded-md px-3 py-2 text-sm hover:bg-accent"
                            >
                                <Terminal className="h-4 w-4" />
                                <span>Commands</span>
                            </Link>
                        ) : null}
                    </nav>

                    {user ? (
                        <>
                            <Separator className="my-3" />
                            <p className="mb-1 px-3 text-[11px] font-medium uppercase tracking-wider text-muted-foreground">
                                Settings
                            </p>
                            <nav className="flex flex-col gap-1">
                                <Link
                                    href="/settings/profile"
                                    className="flex items-center gap-2.5 rounded-md px-3 py-2 text-sm hover:bg-accent"
                                >
                                    <Settings className="h-4 w-4" />
                                    <span>Profile</span>
                                </Link>
                                <Link
                                    href="/settings/security"
                                    className="flex items-center gap-2.5 rounded-md px-3 py-2 text-sm hover:bg-accent"
                                >
                                    <Shield className="h-4 w-4" />
                                    <span>Security</span>
                                </Link>
                                <Link
                                    href="/settings/tokens"
                                    className="flex items-center gap-2.5 rounded-md px-3 py-2 text-sm hover:bg-accent"
                                >
                                    <KeyRound className="h-4 w-4" />
                                    <span>API Tokens</span>
                                </Link>
                            </nav>

                            {can(user, 'users:read') || can(user, 'groups:read') ? (
                                <>
                                    <Separator className="my-3" />
                                    <p className="mb-1 px-3 text-[11px] font-medium uppercase tracking-wider text-muted-foreground">
                                        Admin
                                    </p>
                                    <nav className="flex flex-col gap-1" data-testid="admin-nav">
                                        {can(user, 'users:read') ? (
                                            <Link
                                                href="/admin/users"
                                                className="flex items-center gap-2.5 rounded-md px-3 py-2 text-sm hover:bg-accent"
                                            >
                                                <Users className="h-4 w-4" />
                                                <span>Users</span>
                                            </Link>
                                        ) : null}
                                        {can(user, 'groups:read') ? (
                                            <Link
                                                href="/admin/groups"
                                                className="flex items-center gap-2.5 rounded-md px-3 py-2 text-sm hover:bg-accent"
                                            >
                                                <FolderTree className="h-4 w-4" />
                                                <span>Groups</span>
                                            </Link>
                                        ) : null}
                                    </nav>
                                </>
                            ) : null}
                        </>
                    ) : (
                        <>
                            <Separator className="my-3" />
                            <p className="px-3 text-xs text-muted-foreground">
                                Sign in to access fleet management and settings.
                            </p>
                        </>
                    )}
                </aside>

                <main className="min-w-0 flex-1 p-6">{children}</main>
            </div>
        </div>
    );
}
