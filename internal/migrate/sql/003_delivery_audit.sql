CREATE TABLE outbox_jobs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    kind TEXT NOT NULL,
    aggregate_id INTEGER NOT NULL,
    payload_json TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('pending', 'leased', 'completed', 'retry', 'dead')),
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    available_at INTEGER NOT NULL,
    lease_owner TEXT NOT NULL DEFAULT '',
    lease_until INTEGER,
    last_error TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE(kind, aggregate_id)
);

CREATE INDEX idx_outbox_claim ON outbox_jobs(status, available_at, lease_until, id);

CREATE TABLE audit_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    actor_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
    action TEXT NOT NULL,
    object_type TEXT NOT NULL,
    object_id TEXT NOT NULL,
    result TEXT NOT NULL CHECK (result IN ('success', 'failure', 'denied')),
    request_id TEXT NOT NULL,
    metadata_json TEXT NOT NULL DEFAULT '{}',
    created_at INTEGER NOT NULL
);

CREATE INDEX idx_audit_object ON audit_events(object_type, object_id, created_at DESC);
CREATE INDEX idx_audit_actor ON audit_events(actor_id, created_at DESC);
CREATE INDEX idx_audit_request ON audit_events(request_id);

CREATE TABLE idempotency_keys (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    actor_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    key TEXT NOT NULL,
    method TEXT NOT NULL,
    path TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    status_code INTEGER NOT NULL CHECK (status_code BETWEEN 100 AND 599),
    response_json TEXT NOT NULL,
    expires_at INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    UNIQUE(actor_id, key)
);

CREATE INDEX idx_idempotency_expiration ON idempotency_keys(expires_at);

CREATE TRIGGER trg_sensor_conduit_catchment_insert
BEFORE INSERT ON sensors
WHEN NEW.conduit_id IS NOT NULL
BEGIN
    SELECT CASE WHEN NOT EXISTS (
        SELECT 1 FROM conduits
        WHERE id = NEW.conduit_id AND catchment_id = NEW.catchment_id
    ) THEN RAISE(ABORT, 'sensor conduit and catchment mismatch') END;
END;

CREATE TRIGGER trg_sensor_conduit_catchment_update
BEFORE UPDATE OF conduit_id, catchment_id ON sensors
WHEN NEW.conduit_id IS NOT NULL
BEGIN
    SELECT CASE WHEN NOT EXISTS (
        SELECT 1 FROM conduits
        WHERE id = NEW.conduit_id AND catchment_id = NEW.catchment_id
    ) THEN RAISE(ABORT, 'sensor conduit and catchment mismatch') END;
END;

CREATE TRIGGER trg_assignment_plan_step_insert
BEFORE INSERT ON assignments
BEGIN
    SELECT CASE WHEN NOT EXISTS (
        SELECT 1 FROM plan_steps
        WHERE id = NEW.step_id AND plan_id = NEW.plan_id
    ) THEN RAISE(ABORT, 'assignment step and plan mismatch') END;
END;
