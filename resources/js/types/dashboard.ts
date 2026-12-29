import type { DeviceDTO, GeofenceDTO } from '@/types/fleet';

export interface DashboardKPIsDTO {
    total_devices: number;
    active_devices: number;
    group_count: number;
    online_count: number;
    offline_count: number;
    unknown_count: number;
    moving_count: number;
    idle_count: number;
    unacked_events_count: number;
    distance_today_m: number;
    geofence_count: number;
    pending_commands: number;
    unknown_device_count: number;
}

export interface DashboardEventBucketDTO {
    bucket_time: string;
    label: string;
    total: number;
    geofence: number;
    alerts: number;
    status: number;
}

export interface DashboardDistanceBucketDTO {
    bucket_time: string;
    label: string;
    distance_m: number;
}

export interface DashboardEventRowDTO {
    id: number;
    device_id: string;
    device_name: string;
    type: string;
    event_time: string;
    acknowledged_at: string | null;
}

export interface DashboardMaintenanceRowDTO {
    device_id: string;
    device_name: string;
    maintenance_id: string;
    maintenance_name: string;
    type: string;
    current_value: number;
    next_due_value: number;
    remaining: number;
    status: 'overdue' | 'due_soon' | 'ok';
}

export interface DashboardCommandRowDTO {
    id: string;
    device_id: string;
    device_name: string;
    type: string;
    status: string;
    created_at: string;
    sent_at: string | null;
    acked_at: string | null;
}

export interface DashboardUnknownDeviceRowDTO {
    unique_id: string;
    protocol: string;
    last_ip: string;
    packet_count: number;
    last_seen_at: string;
}

export interface DashboardPayloadDTO {
    kpis: DashboardKPIsDTO;
    events_24h: DashboardEventBucketDTO[];
    events_7d: DashboardEventBucketDTO[];
    distance_7d: DashboardDistanceBucketDTO[];
    unacked_events: DashboardEventRowDTO[];
    devices: DeviceDTO[];
    driver_names: Record<string, string>;
    geofences: GeofenceDTO[];
    maintenances_due: DashboardMaintenanceRowDTO[];
    recent_commands: DashboardCommandRowDTO[];
    unknown_devices: DashboardUnknownDeviceRowDTO[];
    can_see_unknown: boolean;
    server_time: string;
}
