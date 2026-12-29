export interface LatestPositionDTO {
    device_id: string;
    organization_id: string;
    position_id: number;
    protocol: string;
    fix_time: string;
    server_time: string;
    valid: boolean;
    latitude: number;
    longitude: number;
    altitude_m: number;
    speed_kph: number;
    course: number;
    address: string | null;
    attributes: Record<string, unknown>;
    updated_at: string;
}

export interface DeviceDTO {
    id: string;
    organization_id: string;
    group_id: string | null;
    current_driver_id: string | null;
    calendar_id: string | null;
    name: string;
    unique_id: string;
    status: 'online' | 'offline' | 'unknown';
    last_update: string | null;
    protocol_hint: string;
    category: string;
    model: string;
    phone: string;
    contact: string;
    expiration_time: string | null;
    disabled_at: string | null;
    attributes: Record<string, unknown>;
    created_at: string;
    updated_at: string;
    latest_position?: LatestPositionDTO | null;
}

export interface GeofenceDTO {
    id: string;
    organization_id: string;
    calendar_id: string | null;
    name: string;
    description: string;
    area_type: 'circle' | 'polygon' | 'linestring';
    geometry: {
        type: 'Point' | 'Polygon' | 'LineString';
        coordinates: unknown;
    };
    radius_m: number | null;
    attributes: Record<string, unknown>;
    created_at: string;
    updated_at: string;
}

export interface DriverDTO {
    id: string;
    organization_id: string;
    name: string;
    unique_id: string;
    phone: string;
    license_number: string;
    created_at: string;
    updated_at: string;
}

export interface MaintenanceDTO {
    id: string;
    organization_id: string;
    name: string;
    type: 'totalDistance' | 'odometer' | 'hours';
    start_value: number;
    period_value: number;
    created_at: string;
    updated_at: string;
}

export interface EventDTO {
    id: number;
    organization_id: string;
    device_id: string;
    type: string;
    event_time: string;
    position_id: number | null;
    geofence_id: string | null;
    maintenance_id: string | null;
    attributes: Record<string, unknown>;
    acknowledged_at: string | null;
    acknowledged_by: string | null;
    created_at: string;
}

export interface CursorPage<T> {
    data: T[];
    next_cursor: string | null;
}
