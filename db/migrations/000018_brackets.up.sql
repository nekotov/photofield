CREATE TABLE IF NOT EXISTS bracket_meta (
    file_id INTEGER PRIMARY KEY,
    camera_model TEXT,
    release_mode TEXT,
    sequence_number INTEGER,
    sequence_length INTEGER,
    shot_number INTEGER,
    exposure_compensation REAL,
    exposure_time REAL,
    f_number REAL,
    iso REAL,
    in_camera_hdr INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS bracket_groups (
    file_id INTEGER PRIMARY KEY,
    group_id TEXT NOT NULL,
    leader_id INTEGER NOT NULL,
    member_index INTEGER NOT NULL,
    member_count INTEGER NOT NULL,
    ev REAL,
    complete INTEGER NOT NULL DEFAULT 1,
    kind TEXT NOT NULL DEFAULT 'bracket',
    updated_at_unix INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS bracket_groups_group_id_idx
ON bracket_groups (group_id);

CREATE INDEX IF NOT EXISTS bracket_groups_leader_id_idx
ON bracket_groups (leader_id);
