export interface NotificationRuleDTO {
    id: string;
    organization_id: string;
    name: string;
    type: string;
    enabled: boolean;
    calendar_id?: string | null;
    device_id?: string | null;
    group_id?: string | null;
    geofence_id?: string | null;
    speed_limit_kph?: number | null;
    channels: string[];
    recipients: string[];
    webhook_url: string;
    has_webhook_secret: boolean;
    cooldown_seconds: number;
    created_at: string;
    updated_at: string;
}

export interface NotificationDeliveryDTO {
    id: number;
    organization_id: string;
    event_id: number;
    rule_id: string;
    channel: 'email' | 'webhook' | 'web';
    status: 'pending' | 'sent' | 'failed' | 'skipped';
    attempts: number;
    last_error: string;
    response_code?: number | null;
    created_at: string;
}
