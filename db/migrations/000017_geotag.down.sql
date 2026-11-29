DROP INDEX idx_infos_derived_gpx_track;

ALTER TABLE infos DROP COLUMN derived_gpx_at_unix;
ALTER TABLE infos DROP COLUMN derived_gpx_track_id;
ALTER TABLE infos DROP COLUMN derived_elevation;
ALTER TABLE infos DROP COLUMN derived_longitude;
ALTER TABLE infos DROP COLUMN derived_latitude;
