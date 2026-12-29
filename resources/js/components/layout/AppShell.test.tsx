import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it } from 'vitest';

import type { AuthUserDTO } from '@/types';

import { AppShell } from './AppShell';

const ownerUser: AuthUserDTO = {
    id: 'u1',
    organization_id: 'o1',
    organization_name: 'Demo Fleet',
    name: 'Fleet Owner',
    email: 'admin@traccar-go.local',
    role: 'owner',
    timezone: 'UTC',
    distance_unit: 'km',
    speed_unit: 'kph',
    permissions: ['users:read', 'groups:read', 'devices:read', 'reports:read', 'commands:read'],
};

const viewerUser: AuthUserDTO = {
    ...ownerUser,
    id: 'u2',
    name: 'Viewer User',
    role: 'viewer',
    permissions: ['devices:read'],
};

describe('AppShell', () => {
    beforeEach(() => {
        window.localStorage.clear();
        document.documentElement.classList.remove('dark');
    });

    it('renders app name, guest login link, and hides Settings/Admin when signed out', () => {
        render(
            <AppShell appName="Traccar Go" version="0.7.0">
                <div>Shell body</div>
            </AppShell>,
        );

        expect(screen.getByText('Traccar Go')).toBeInTheDocument();
        expect(screen.getByText('v0.7.0')).toBeInTheDocument();
        expect(screen.getByText('Live Map')).toBeInTheDocument();
        expect(screen.getByText('Devices')).toBeInTheDocument();
        expect(screen.getByText('Geofences')).toBeInTheDocument();
        expect(screen.queryByText('Reports')).not.toBeInTheDocument();
        expect(screen.getByTestId('login-link')).toBeInTheDocument();
        expect(screen.queryByTestId('admin-nav')).not.toBeInTheDocument();
        expect(screen.getByText('Shell body')).toBeInTheDocument();
    });

    it('shows Settings and Admin links for authorized users and hides Admin for viewers', () => {
        const { rerender } = render(
            <AppShell appName="Traccar Go" user={ownerUser}>
                <div>Owner body</div>
            </AppShell>,
        );

        expect(screen.getByText('Settings')).toBeInTheDocument();
        expect(screen.getByText('Reports')).toBeInTheDocument();
        expect(screen.getByText('Commands')).toBeInTheDocument();
        expect(screen.getByTestId('admin-nav')).toBeInTheDocument();
        expect(screen.getByText('Users')).toBeInTheDocument();
        expect(screen.getByText('Groups')).toBeInTheDocument();

        rerender(
            <AppShell appName="Traccar Go" user={viewerUser}>
                <div>Viewer body</div>
            </AppShell>,
        );

        expect(screen.getByText('Settings')).toBeInTheDocument();
        expect(screen.queryByTestId('admin-nav')).not.toBeInTheDocument();
    });

    it('toggles dark mode and persists preference to localStorage', () => {
        render(
            <AppShell appName="Traccar Go">
                <div>Content</div>
            </AppShell>,
        );

        const toggle = screen.getByTestId('theme-toggle');
        fireEvent.click(toggle);

        expect(document.documentElement.classList.contains('dark')).toBe(true);
        expect(window.localStorage.getItem('traccar-go-theme')).toBe('dark');

        fireEvent.click(toggle);
        expect(document.documentElement.classList.contains('dark')).toBe(false);
        expect(window.localStorage.getItem('traccar-go-theme')).toBe('light');
    });
});
