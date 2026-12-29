export type Role = 'owner' | 'admin' | 'manager' | 'operator' | 'viewer';

export interface HealthCheckResult {
    status: 'ok' | 'fail';
    latency_ms: number;
    error?: string;
}

export interface HealthReport {
    status: 'ok' | 'degraded';
    timestamp: string;
    checks?: Record<string, HealthCheckResult>;
}

export interface AuthUserDTO {
    id: string;
    organization_id: string;
    organization_name: string;
    name: string;
    email: string;
    role: Role;
    timezone: string;
    distance_unit: 'km' | 'mi' | 'nmi';
    speed_unit: 'kph' | 'mph' | 'kn';
    permissions: string[];
}

export interface UserRowDTO {
    id: string;
    organization_id: string;
    name: string;
    email: string;
    role: Role;
    disabled_at: string | null;
    last_login_at: string | null;
    created_at: string;
}

export interface ApiTokenDTO {
    id: string;
    name: string;
    token_prefix: string;
    scopes: string[];
    last_used_at: string | null;
    expires_at: string | null;
    revoked_at: string | null;
    created_at: string;
}

export interface GroupDTO {
    id: string;
    parent_id: string | null;
    name: string;
    description: string;
    children?: GroupDTO[];
}

export interface AppSharedProps {
    name?: string;
    appName?: string;
    status?: string | null;
    mapStyleUrl?: string;
    version?: string;
    auth?: { user: AuthUserDTO | null };
    flash?: {
        success?: string | null;
        error?: string | null;
        newToken?: string | null;
    };
    features?: {
        registrationEnabled: boolean;
    };
}
