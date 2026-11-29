# GPX Geotagging

Photofield can import GPX tracks and use them to add location data to photos
that do not have GPS EXIF metadata. The feature is **non-destructive**:
original photos are never modified, and no files are written into photo
collections.

Derived coordinates are stored in the cache database and flow through the
existing map, timeline, flex, photo details, events, and MCP metadata. Deleting
a track clears the coordinates that were matched from it.

## Configuration

Enable the feature in `configuration.yaml`:

```yaml
geotag:
  enable: true

  # GPX files are stored here. Relative paths are relative to the
  # PHOTOFIELD_DATA_DIR.
  dir: gpx

  # Match new uploads automatically. Manual matching is always available.
  auto_match: false

  # Maximum gap between track points used for interpolation.
  max_time_gap: 15m

  # Reject matches implying an implausible speed between points.
  max_speed_kmh: 250

  # Timezone for photos without an EXIF timezone.
  photo_timezone: auto

  # Maximum GPX upload size.
  max_upload_size: 64Mi
```

See the [configuration reference](../configuration) for all options and
`examples/geotag/` in the repository for a complete Docker Compose and
configuration example.

## Importing Tracks

You can either:

- upload a `.gpx` file from the **GPX Tracks** dialog in the toolbar, or
- copy `.gpx` files into the configured directory
  (`<data dir>/gpx` by default).

Track IDs are content hashes, so uploading the same track twice does not
create duplicates. Tracks are drawn as blue lines in the Map layout.

## Matching

Matching uses the photo's capture time from EXIF metadata and interpolates a
position between the two surrounding track points. It applies these checks:

- photos with valid EXIF GPS coordinates are never changed
- interpolation is not performed across large gaps between track points
- interpolation is not performed across separate `<trkseg>` segments
- matches implying an implausible travel speed are rejected
- if several tracks match, the closest time bracket wins

Photos whose capture time is unknown are not matched.

### Timezones

GPX timestamps are expected to be UTC, while many cameras store local
wall-clock time without a timezone. The default `photo_timezone: auto` tries to infer one offset per
track by finding the offset that places the most photos inside the track. This
is usually correct for a trip, but ambiguous for very short tracks or a single
photo.

If automatic inference produces the wrong result, set an explicit value:

```yaml
geotag:
  photo_timezone: Europe/Kyiv
  # or:
  # photo_timezone: "+02:00"
  # photo_timezone: UTC
```

## Downloading with GPS EXIF

The photo context menu has a **Download** action. When a photo has coordinates
matched from a GPX track and no EXIF GPS, Photofield creates a temporary copy
with GPS EXIF tags using ExifTool and serves that copy as an attachment. The
original is only read.

- JPEG, PNG, HEIC, and TIFF are the primary supported formats.
- Unsupported formats fall back to the original file; the response includes an
  `X-Photofield-Geotag` header describing the result.
- If ExifTool is not available, downloads still work but contain the original
  file unchanged.

ExifTool is included in the official Docker image. See
[dependencies](../dependencies) for installing it manually.

## Deleting Tracks

Deleting a track removes its GPX file and clears coordinates matched from it.
The original photos are untouched.

## Limitations

- Tracks without `<time>` elements cannot be matched.
- Matching depends on a reasonably accurate camera clock.
- Automatic timezone inference can be ambiguous; use an explicit timezone when
  needed.
- Videos are not modified and fall back to the original download.
