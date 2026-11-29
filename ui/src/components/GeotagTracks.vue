<template>
  <div class="geotag-tracks">
    <p class="hint">
      Location tracks (GPX, KML, KMZ, or GeoJSON) are stored separately from
      your photos. Matching only writes derived coordinates to the cache
      database and never modifies originals.
    </p>
    <p v-if="exifWrite === false" class="warning">
      ExifTool is not available. Downloads will fall back to the original
      file without embedded GPS metadata.
    </p>

    <div class="upload">
      <input
        ref="fileInput"
        type="file"
        accept=".gpx,.kml,.kmz,.geojson,.json,application/gpx+xml,application/vnd.google-earth.kml+xml,application/geo+json"
        @change="onFile"
      />
      <ui-button
        raised
        :disabled="!selectedFile || uploading"
        @click="upload"
      >
        Upload
      </ui-button>
    </div>

    <div v-if="error" class="error">{{ error }}</div>
    <div v-if="message" class="message">{{ message }}</div>

    <div class="actions">
      <ui-button
        raised
        :disabled="!tracks?.length || matching"
        @click="matchAll"
      >
        Match all
      </ui-button>
      <ui-button :disabled="matching" @click="refresh">
        Refresh
      </ui-button>
      <span v-if="matching" class="matching">Matching…</span>
    </div>

    <div v-if="!tracks?.length" class="empty">
      No tracks yet. Drop a <code>.gpx</code>, <code>.kml</code>,
      <code>.kmz</code>, or <code>.geojson</code> file into the configured
      directory or upload one above.
    </div>

    <div v-else class="tracks">
      <div v-for="track in tracks" :key="track.id" class="track">
        <div class="track-main">
          <div class="track-name">{{ track.name || track.filename }}</div>
          <div class="track-meta">
            {{ track.filename }} · {{ track.point_count }} points
            <span v-if="!track.timed_point_count"> · no timestamps, cannot match</span>
          </div>
          <div class="track-meta">{{ dateRange(track) }}</div>
          <div class="track-meta">
            {{ track.matched_count }} matched photo{{ track.matched_count == 1 ? "" : "s" }}
          </div>
        </div>
        <div class="track-actions">
          <ui-button
            :disabled="matching || !track.timed_point_count"
            @click="matchTrack(track)"
          >
            Match
          </ui-button>
          <ui-icon-button
            icon="delete"
            title="Delete track"
            :disabled="matching"
            @click="removeTrack(track)"
          >
          </ui-icon-button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, ref } from 'vue';
import dateFormat from 'date-fns/format';
import dateParseISO from 'date-fns/parseISO';
import { useEventBus } from '@vueuse/core';
import {
  deleteGeotagTrack,
  get,
  matchAllGeotagTracks,
  matchGeotagTrack,
  uploadGeotagTrack,
  useApi,
} from '../api';

const { items: tracks, itemsMutate: refresh } = useApi(() => "/geotag/tracks");
const { data: capabilities } = useApi(() => "/capabilities");
const exifWrite = computed(() => capabilities.value?.geotag?.exif_write);

const fileInput = ref(null);
const selectedFile = ref(null);
const uploading = ref(false);
const matching = ref(false);
const error = ref("");
const message = ref("");
const recreateEvent = useEventBus("recreate-scene");
const tracksChangedEvent = useEventBus("geotag-tracks-changed");
let disposed = false;

function onFile(event) {
  selectedFile.value = event.target.files?.[0] || null;
  error.value = "";
}

async function fileToBase64(file) {
  const bytes = new Uint8Array(await file.arrayBuffer());
  let binary = "";
  const chunkSize = 0x8000;
  for (let offset = 0; offset < bytes.length; offset += chunkSize) {
    const chunk = bytes.subarray(offset, offset + chunkSize);
    binary += String.fromCharCode.apply(null, chunk);
  }
  return btoa(binary);
}

async function upload() {
  if (!selectedFile.value) return;
  uploading.value = true;
  error.value = "";
  message.value = "";
  try {
    const content = await fileToBase64(selectedFile.value);
    const track = await uploadGeotagTrack(selectedFile.value.name, content);
    selectedFile.value = null;
    if (fileInput.value) fileInput.value.value = "";
    await refresh();
    tracksChangedEvent.emit();
    message.value = `Track "${track.name || track.filename}" uploaded.`;
    if (track.timed_point_count) {
      message.value += " Use Match to apply it to photos.";
    }
  } catch (e) {
    error.value = e.message || "Upload failed";
  } finally {
    uploading.value = false;
  }
}

async function matchTrack(track) {
  await startMatch(() => matchGeotagTrack(track.id, {}));
}

async function matchAll() {
  await startMatch(() => matchAllGeotagTracks({}));
}

async function startMatch(start) {
  error.value = "";
  message.value = "";
  try {
    await start();
  } catch (e) {
    // A 409 means a match task is already running. statusText can be empty
    // over HTTP/2, so check the task list instead of matching on the message.
    try {
      const tasks = await get("/tasks?type=GEOTAG_MATCH");
      if (tasks.items?.length) {
        await waitForMatch();
        return;
      }
    } catch {
      // Fall through to showing the original error.
    }
    error.value = e.message || "Unable to start matching";
    return;
  }
  await waitForMatch();
}

async function waitForMatch() {
  matching.value = true;
  try {
    while (!disposed) {
      await new Promise(resolve => setTimeout(resolve, 1000));
      const tasks = await get("/tasks?type=GEOTAG_MATCH");
      if (!tasks.items?.length) break;
    }
    if (!disposed) {
      await refresh();
      tracksChangedEvent.emit();
      recreateEvent.emit();
      message.value = "Matching finished.";
    }
  } finally {
    matching.value = false;
  }
}

async function removeTrack(track) {
  if (!confirm(`Delete track "${track.name || track.filename}"? Coordinates matched from this track will be cleared from photos.`)) {
    return;
  }
  error.value = "";
  message.value = "";
  try {
    await deleteGeotagTrack(track.id);
    await refresh();
    tracksChangedEvent.emit();
    recreateEvent.emit();
    message.value = "Track deleted.";
  } catch (e) {
    error.value = e.message || "Unable to delete track";
  }
}

function dateRange(track) {
  if (!track.start && !track.end) return "No timestamps";
  const start = track.start ? dateFormat(dateParseISO(track.start), "MMM d, yyyy HH:mm") : "?";
  const end = track.end ? dateFormat(dateParseISO(track.end), "MMM d, yyyy HH:mm") : "?";
  return `${start} → ${end}`;
}

onBeforeUnmount(() => {
  disposed = true;
});
</script>

<style scoped>
.geotag-tracks {
  min-width: min(720px, 90vw);
  max-width: 900px;
}

.hint {
  opacity: 0.75;
  font-size: 0.9em;
}

.upload {
  display: flex;
  gap: 12px;
  align-items: center;
  margin-bottom: 12px;
}

.actions {
  display: flex;
  gap: 12px;
  align-items: center;
  margin: 16px 0;
}

.matching {
  opacity: 0.7;
}

.warning {
  color: #8a5a00;
  margin: 8px 0;
}

.error {
  color: #b00020;
  margin: 8px 0;
}

.message {
  color: #1b5e20;
  margin: 8px 0;
}

.empty {
  opacity: 0.7;
  margin: 24px 0;
}

.tracks {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.track {
  display: flex;
  gap: 12px;
  align-items: center;
  padding: 10px;
  border: 1px solid rgba(128, 128, 128, 0.3);
  border-radius: 8px;
}

.track-main {
  flex: 1;
  min-width: 0;
}

.track-name {
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.track-meta {
  font-size: 0.85em;
  opacity: 0.75;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.track-actions {
  display: flex;
  gap: 4px;
  align-items: center;
  flex-shrink: 0;
}
</style>
