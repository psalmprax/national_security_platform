-- Sharing incidents between deployments (internal/exchange): partner
-- deployments this one trusts, what it has sent them, what it received.
CREATE TABLE IF NOT EXISTS exchange_peers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code STRING NOT NULL UNIQUE,
    country STRING NOT NULL,
    name STRING NOT NULL,
    url STRING NOT NULL,
    public_key STRING NOT NULL,
    max_classification STRING NOT NULL DEFAULT 'CONFIDENTIAL',
    active BOOL NOT NULL DEFAULT true,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Messages to partners, kept until delivered (retried with backoff).
CREATE TABLE IF NOT EXISTS exchange_outbox (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    peer_id UUID NOT NULL REFERENCES exchange_peers(id) ON DELETE CASCADE,
    kind STRING NOT NULL CHECK (kind IN ('INCIDENT', 'ACK')),
    alert_id UUID REFERENCES alerts(id) ON DELETE SET NULL,
    payload JSONB NOT NULL,
    status STRING NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'SENT', 'FAILED')),
    attempts INT NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_error STRING,
    sent_at TIMESTAMPTZ,
    ack_status STRING,
    ack_note STRING,
    acked_at TIMESTAMPTZ,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    INDEX exchange_outbox_due (status, next_attempt_at),
    INDEX exchange_outbox_alert (alert_id)
);

-- Incidents partners shared with this deployment.
CREATE TABLE IF NOT EXISTS exchange_received (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    peer_id UUID NOT NULL REFERENCES exchange_peers(id) ON DELETE CASCADE,
    remote_id UUID NOT NULL,
    ref STRING NOT NULL,
    alert_type STRING NOT NULL,
    priority STRING NOT NULL,
    classification STRING NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL,
    location GEOMETRY(POINT, 4326),
    precision_m INT NOT NULL DEFAULT 0,
    place STRING,
    note STRING,
    status STRING NOT NULL DEFAULT 'NEW' CHECK (status IN ('NEW', 'ACKNOWLEDGED', 'CLOSED')),
    received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    acked_at TIMESTAMPTZ,
    acked_by UUID REFERENCES users(id) ON DELETE SET NULL,
    UNIQUE (peer_id, remote_id)
);

-- Who may share and who may manage partners, for the built-in roles that
-- exist; new installs get them from the role defaults in core-api.
INSERT INTO rbac_role_permissions (role_name, permission)
SELECT name, 'exchange.share' FROM rbac_roles WHERE name IN ('SYSTEM_ADMIN', 'SECURITY_OFFICER', 'TACTICAL_COMMAND', 'CYBER_ANALYST')
ON CONFLICT DO NOTHING;

INSERT INTO rbac_role_permissions (role_name, permission)
SELECT name, 'exchange.manage' FROM rbac_roles WHERE name IN ('SYSTEM_ADMIN', 'SECURITY_OFFICER')
ON CONFLICT DO NOTHING;
