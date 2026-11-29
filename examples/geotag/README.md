# Track Geotagging Example

This example runs Photofield with a read-only photo mount and a writable data
directory for configuration, cache databases, and track files.

## Setup

1. Copy this directory somewhere and edit `docker-compose.yaml`, replacing
   `/path/to/your/photos` with the real photo path.

2. Create the data directory and configuration:

   ```sh
   mkdir -p photofield-data/gpx
   cp configuration.yaml photofield-data/configuration.yaml
   ```

3. Start Photofield:

   ```sh
   docker compose up -d
   ```

4. Copy `.gpx`, `.kml`, `.kmz`, or `.geojson` track files into
   `photofield-data/gpx/`. Open the **Location Tracks** dialog in the toolbar
   and click **Refresh**. Track files are filesystem-only; there is no web
   upload.

5. Click **Match all** (or **Match** next to a track). Photos without EXIF GPS
   whose timestamps fall inside the track are shown on the map and in the
   photo details.

6. Use **Download** in a photo's context menu to get a copy with GPS EXIF
   metadata embedded. The original photo is never changed.

## Notes

- Photos are mounted read-only. Matching only writes coordinates to the cache
  database.
- If your camera does not record a timezone, set `geotag.photo_timezone` to
  the timezone where the photos were taken if `auto` inference is ambiguous.
- Tracks without timestamps (KML `LineString`, plain GeoJSON) are stored and
  shown but cannot be matched.
- Deleting a track file from the track directory clears its matched
  coordinates from the cache database on the next refresh.
