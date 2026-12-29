package migrations

import (
	"context"

	"go.laravel.com/db"
)

func createNotificationsAndRules(ctx context.Context) error {
	_, err := db.From(ctx).Pool().ExecContext(ctx, `
CREATE TABLE notification_rules (
    id                 UUID             PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id    UUID             NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name               VARCHAR(120)     NOT NULL,
    type               VARCHAR(48)      NOT NULL,
    enabled            BOOLEAN          NOT NULL DEFAULT TRUE,
    calendar_id        UUID             NULL REFERENCES calendars(id) ON DELETE SET NULL,
    device_id          UUID             NULL REFERENCES devices(id) ON DELETE CASCADE,
    group_id           UUID             NULL REFERENCES groups(id) ON DELETE CASCADE,
    geofence_id        UUID             NULL REFERENCES geofences(id) ON DELETE CASCADE,
    speed_limit_kph    DOUBLE PRECISION NULL CHECK (speed_limit_kph IS NULL OR speed_limit_kph > 0),
    channels           JSONB            NOT NULL DEFAULT '["web"]'::jsonb,
    recipients         JSONB            NOT NULL DEFAULT '[]'::jsonb,
    webhook_url        TEXT             NOT NULL DEFAULT '',
    webhook_secret_enc TEXT             NOT NULL DEFAULT '',
    cooldown_seconds   INTEGER          NOT NULL DEFAULT 300 CHECK (cooldown_seconds >= 0 AND cooldown_seconds <= 86400),
    attributes         JSONB            NOT NULL DEFAULT '{}'::jsonb,
    created_at         TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ      NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_notification_rules_org_type ON notification_rules (organization_id, type) WHERE enabled = TRUE;
CREATE INDEX idx_notification_rules_org_device ON notification_rules (organization_id, device_id) WHERE device_id IS NOT NULL;
CREATE INDEX idx_notification_rules_org_group ON notification_rules (organization_id, group_id) WHERE group_id IS NOT NULL;

CREATE TRIGGER trg_notification_rules_updated_at
    BEFORE UPDATE ON notification_rules
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE notification_deliveries (
    id              BIGSERIAL    PRIMARY KEY,
    organization_id UUID         NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    event_id        BIGINT       NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    rule_id         UUID         NOT NULL REFERENCES notification_rules(id) ON DELETE CASCADE,
    channel         VARCHAR(24)  NOT NULL CHECK (channel IN ('email', 'webhook', 'web')),
    status          VARCHAR(24)  NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'sent', 'failed', 'skipped')),
    attempts        INTEGER      NOT NULL DEFAULT 0,
    next_retry_at   TIMESTAMPTZ  NULL,
    last_error      TEXT         NOT NULL DEFAULT '',
    response_code   INTEGER      NULL,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_notification_deliveries_org_created ON notification_deliveries (organization_id, created_at DESC, id DESC);
CREATE INDEX idx_notification_deliveries_retry ON notification_deliveries (status, next_retry_at) WHERE status IN ('pending', 'failed');

CREATE TRIGGER trg_notification_deliveries_updated_at
    BEFORE UPDATE ON notification_deliveries
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
`)
	return err
}
