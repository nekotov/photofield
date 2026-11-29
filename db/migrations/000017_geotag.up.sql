ALTER TABLE infos ADD COLUMN derived_latitude REAL;
ALTER TABLE infos ADD COLUMN derived_longitude REAL;
ALTER TABLE infos ADD COLUMN derived_elevation REAL;
ALTER TABLE infos ADD COLUMN derived_gpx_track_id TEXT;
ALTER TABLE infos ADD COLUMN derived_gpx_at_unix INTEGER;

CREATE INDEX idx_infos_derived_gpx_track ON infos(derived_gpx_track_id);
