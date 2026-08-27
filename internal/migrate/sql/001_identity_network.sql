CREATE TABLE users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT NOT NULL COLLATE NOCASE UNIQUE,
    password_hash TEXT NOT NULL,
    display_name TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('operator', 'commander')),
    active INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE sessions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    expires_at INTEGER NOT NULL,
    revoked_at INTEGER,
    created_at INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL
);

CREATE INDEX idx_sessions_user_active ON sessions(user_id, expires_at) WHERE revoked_at IS NULL;
CREATE INDEX idx_sessions_expiration ON sessions(expires_at, revoked_at);

CREATE TABLE catchments (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    code TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    area_square_km REAL NOT NULL CHECK (area_square_km > 0),
    warning_depth_mm REAL NOT NULL CHECK (warning_depth_mm > 0),
    critical_depth_mm REAL NOT NULL CHECK (critical_depth_mm > warning_depth_mm),
    timezone TEXT NOT NULL,
    active INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE conduits (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    catchment_id INTEGER NOT NULL REFERENCES catchments(id) ON DELETE RESTRICT,
    code TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    diameter_mm INTEGER NOT NULL CHECK (diameter_mm >= 100),
    capacity_lps REAL NOT NULL CHECK (capacity_lps > 0),
    pump_controlled INTEGER NOT NULL DEFAULT 0 CHECK (pump_controlled IN (0, 1)),
    active INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE INDEX idx_conduits_catchment ON conduits(catchment_id, active, code);

CREATE TABLE sensors (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    catchment_id INTEGER NOT NULL REFERENCES catchments(id) ON DELETE RESTRICT,
    conduit_id INTEGER REFERENCES conduits(id) ON DELETE RESTRICT,
    code TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('water_depth', 'flow', 'rainfall')),
    unit TEXT NOT NULL CHECK (unit IN ('mm', 'lps', 'mmh')),
    active INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    last_sequence INTEGER NOT NULL DEFAULT 0 CHECK (last_sequence >= 0),
    last_observed_at INTEGER,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE INDEX idx_sensors_catchment ON sensors(catchment_id, active, kind);
CREATE INDEX idx_sensors_conduit ON sensors(conduit_id) WHERE conduit_id IS NOT NULL;

CREATE TABLE sensor_readings (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    sensor_id INTEGER NOT NULL REFERENCES sensors(id) ON DELETE RESTRICT,
    sequence INTEGER NOT NULL CHECK (sequence > 0),
    value REAL NOT NULL CHECK (value >= 0),
    quality TEXT NOT NULL CHECK (quality IN ('good', 'suspect', 'invalid')),
    observed_at INTEGER NOT NULL,
    received_at INTEGER NOT NULL,
    request_id TEXT NOT NULL,
    UNIQUE(sensor_id, sequence)
);

CREATE INDEX idx_readings_sensor_observed ON sensor_readings(sensor_id, observed_at DESC);
CREATE INDEX idx_readings_observed ON sensor_readings(observed_at DESC);
