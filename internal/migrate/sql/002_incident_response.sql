CREATE TABLE incidents (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    catchment_id INTEGER NOT NULL REFERENCES catchments(id) ON DELETE RESTRICT,
    trigger_reading_id INTEGER NOT NULL REFERENCES sensor_readings(id) ON DELETE RESTRICT,
    code TEXT NOT NULL UNIQUE,
    severity TEXT NOT NULL CHECK (severity IN ('advisory', 'warning', 'critical')),
    status TEXT NOT NULL CHECK (status IN ('detected', 'acknowledged', 'responding', 'resolved', 'closed')),
    summary TEXT NOT NULL,
    acknowledged_by INTEGER REFERENCES users(id) ON DELETE RESTRICT,
    acknowledged_at INTEGER,
    resolved_at INTEGER,
    closed_at INTEGER,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE UNIQUE INDEX uq_incidents_open_catchment ON incidents(catchment_id)
WHERE status IN ('detected', 'acknowledged', 'responding');
CREATE INDEX idx_incidents_filter ON incidents(status, severity, created_at DESC);
CREATE INDEX idx_incidents_catchment_updated ON incidents(catchment_id, updated_at DESC);

CREATE TABLE response_plans (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    incident_id INTEGER NOT NULL REFERENCES incidents(id) ON DELETE RESTRICT,
    name TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('draft', 'active', 'completed', 'cancelled')),
    min_severity TEXT NOT NULL CHECK (min_severity IN ('advisory', 'warning', 'critical')),
    created_by INTEGER NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    activated_by INTEGER REFERENCES users(id) ON DELETE RESTRICT,
    activated_at INTEGER,
    completed_at INTEGER,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE UNIQUE INDEX uq_active_plan_incident ON response_plans(incident_id)
WHERE status = 'active';
CREATE INDEX idx_plans_incident ON response_plans(incident_id, status, created_at DESC);

CREATE TABLE plan_steps (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    plan_id INTEGER NOT NULL REFERENCES response_plans(id) ON DELETE CASCADE,
    position INTEGER NOT NULL CHECK (position > 0),
    name TEXT NOT NULL,
    mandatory INTEGER NOT NULL CHECK (mandatory IN (0, 1)),
    requires_crew INTEGER NOT NULL CHECK (requires_crew IN (0, 1)),
    status TEXT NOT NULL CHECK (status IN ('pending', 'in_progress', 'completed', 'skipped')),
    started_at INTEGER,
    completed_at INTEGER,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0),
    UNIQUE(plan_id, position)
);

CREATE INDEX idx_steps_plan_status ON plan_steps(plan_id, status, position);

CREATE TABLE crews (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    code TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    home_catchment_id INTEGER NOT NULL REFERENCES catchments(id) ON DELETE RESTRICT,
    capabilities_json TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('available', 'assigned', 'deployed', 'released')),
    current_plan_id INTEGER REFERENCES response_plans(id) ON DELETE RESTRICT,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE INDEX idx_crews_availability ON crews(status, home_catchment_id, code);

CREATE TABLE assignments (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    plan_id INTEGER NOT NULL REFERENCES response_plans(id) ON DELETE RESTRICT,
    step_id INTEGER NOT NULL REFERENCES plan_steps(id) ON DELETE RESTRICT,
    crew_id INTEGER NOT NULL REFERENCES crews(id) ON DELETE RESTRICT,
    status TEXT NOT NULL CHECK (status IN ('reserved', 'deployed', 'released')),
    reserved_at INTEGER NOT NULL,
    deployed_at INTEGER,
    released_at INTEGER,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0),
    UNIQUE(plan_id, step_id)
);

CREATE UNIQUE INDEX uq_crew_live_assignment ON assignments(crew_id)
WHERE status IN ('reserved', 'deployed');
CREATE INDEX idx_assignments_plan ON assignments(plan_id, status, step_id);

CREATE TABLE pump_commands (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    incident_id INTEGER NOT NULL REFERENCES incidents(id) ON DELETE RESTRICT,
    conduit_id INTEGER NOT NULL REFERENCES conduits(id) ON DELETE RESTRICT,
    target_level_mm REAL NOT NULL CHECK (target_level_mm >= 0 AND target_level_mm <= 5000),
    reason TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('pending', 'approved', 'dispatched', 'succeeded', 'failed', 'cancelled')),
    requested_by INTEGER NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    approved_by INTEGER REFERENCES users(id) ON DELETE RESTRICT,
    effective_until INTEGER NOT NULL,
    dispatch_attempts INTEGER NOT NULL DEFAULT 0 CHECK (dispatch_attempts >= 0),
    last_error TEXT NOT NULL DEFAULT '',
    version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE INDEX idx_pump_commands_incident ON pump_commands(incident_id, status, created_at DESC);
CREATE INDEX idx_pump_commands_dispatch ON pump_commands(status, effective_until);
