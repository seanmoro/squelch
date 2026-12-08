-- +migrate Up
-- Proposed RID → apparatus labels from transcript co-occurrence (Admin review inbox).
CREATE TABLE IF NOT EXISTS unit_alias_proposals (
    id                    INTEGER PRIMARY KEY AUTOINCREMENT,
    system_id             INTEGER NOT NULL REFERENCES systems(id) ON DELETE CASCADE,
    unit_id               INTEGER NOT NULL,
    label                 TEXT    NOT NULL,
    n                     INTEGER NOT NULL DEFAULT 0,
    w                     REAL    NOT NULL DEFAULT 0,
    share                 REAL    NOT NULL DEFAULT 0,
    n_alt                 INTEGER NOT NULL DEFAULT 0,
    confidence            REAL    NOT NULL DEFAULT 0,
    status                TEXT    NOT NULL,
    example_call_ids_json TEXT    NOT NULL DEFAULT '[]',
    generated_at          INTEGER NOT NULL,
    decided_at            INTEGER,
    UNIQUE (system_id, unit_id, label)
);

CREATE INDEX IF NOT EXISTS idx_unit_alias_proposals_system_status
    ON unit_alias_proposals (system_id, status);

-- +migrate Down
DROP INDEX IF EXISTS idx_unit_alias_proposals_system_status;
DROP TABLE IF EXISTS unit_alias_proposals;
