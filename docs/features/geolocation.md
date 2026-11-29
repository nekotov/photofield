# Reverse Geolocation

Local, embedded reverse geolocation using the custom-built [tinygpkg package].

* Supports ~50 thousand places
* Powered by https://www.geoboundaries.org/
* Adds only 16MB to build (uncompressed)
* Only supports photos with GPS coordinates in the EXIF data
* Supported in the [Timeline] and [Flex] views
* Photos without GPS can be geotagged non-destructively from GPX, KML, KMZ,
  or GeoJSON tracks, see [Track Geotagging](geotagging.md)

[Timeline]: layouts.md#timeline
[Flex]: layouts.md#flex

[tinygpkg package]: https://github.com/SmilyOrg/tinygpkg