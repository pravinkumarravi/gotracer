export interface PositionPointDTO {
    id: number;
    device_id: string;
    fix_time: string;
    latitude: number;
    longitude: number;
    altitude_m: number;
    speed_kph: number;
    course: number;
    valid: boolean;
    address?: string;
}

export interface TripDTO {
    device_id: string;
    start_time: string;
    end_time: string;
    duration_sec: number;
    distance_m: number;
    avg_speed_kph: number;
    max_speed_kph: number;
    start_address?: string;
    end_address?: string;
}

export interface StopDTO {
    device_id: string;
    start_time: string;
    end_time: string;
    duration_sec: number;
    latitude: number;
    longitude: number;
    address?: string;
}

export interface SummaryDTO {
    device_id: string;
    device_name?: string;
    distance_m: number;
    max_speed_kph: number;
    avg_speed_kph: number;
    engine_hours_ms: number;
    overspeed_count: number;
    events_count: number;
    points_count: number;
}

export interface CommandDTO {
    id: string;
    organization_id: string;
    device_id: string;
    type: string;
    text_channel: boolean;
    status: 'pending' | 'queued' | 'sent' | 'acked' | 'failed' | 'expired';
    attempts: number;
    error_message: string;
    sent_at: string | null;
    acked_at: string | null;
    expires_at: string | null;
    created_at: string;
}
