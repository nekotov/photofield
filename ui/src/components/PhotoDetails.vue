<template>
  <div class="photo-details" ref="container">
    <div class="background swipeable" ref="background"></div>
    <div class="bar swipeable">
      <ui-icon-button
        icon="close"
        outlined
        @click="$emit('close')"
      >
      </ui-icon-button>
      <h2
        :class="$tt('headline5')"
      >
        Info
      </h2>
    </div>
    <dl class="contents" v-if="photo">
      <tags
        v-if="tagsSupported"
        :tags="tags"
        :loading="loading"
        @add="addTag($event)"
        @remove="removeTag($event)"
      ></tags>
      <div v-if="faces.length > 0" class="faces-section">
        <div class="faces-label">
          <ui-icon class="faces-icon" outlined>face</ui-icon>
          <span class="faces-count">{{ faces.length }} face{{ faces.length === 1 ? '' : 's' }}</span>
        </div>
        <div class="faces-grid">
          <router-link
            v-for="face in faces"
            :key="face.id"
            :to="{
              name: 'collection',
              query: {
                search: `face:${face.id} t:0.5`,
              }
            }"
          >
            <img
              class="face-crop"
              :src="getFacePreviewUrl(face)"
              :width="FACES_IMAGE_HEIGHT"
              :height="FACES_IMAGE_HEIGHT"
            />
          </router-link>
        </div>
      </div>
      <detail-item
        icon="today"
        class="swipeable"
        :loading="loading"
        :title="date"
        :subtitles="[time, timezone]"
      ></detail-item>
      <detail-item
        icon="photo"
        class="swipeable"
        :loading="loading"
        :title="photo.filename"
        :subtitles="[megapixels, dimensions]"
        outlined
      ></detail-item>
      <detail-item
        v-if="photo.hdr"
        :icon="photo.hdr.kind === 'continuous' ? 'burst_mode' : 'hdr_on'"
        class="swipeable"
        :loading="loading"
        :title="groupTitle"
        :subtitles="groupSubtitles"
        outlined
      ></detail-item>
      <detail-item
        v-if="photo.author"
        icon="person"
        class="swipeable"
        :loading="loading"
        :title="photo.author"
        :subtitles="['Author']"
        outlined
      ></detail-item>
      <detail-item
        v-if="photo.license"
        icon="copyright"
        class="swipeable"
        :loading="loading"
        :title="photo.license"
        :subtitles="['License']"
        outlined
      ></detail-item>
      <detail-item
        v-if="photo.location"
        icon="room"
        class="swipeable"
        :loading="loading"
        :title="photo.location"
        outlined
      ></detail-item>
      <div class="photo-actions">
        <a
          v-if="downloadUrl"
          class="photo-action"
          :href="downloadUrl"
          download
        >
          Download image
        </a>
        <template v-if="photo.hdr">
          <a
            v-if="hdrPreviewUrl"
            class="photo-action"
            :href="hdrPreviewUrl"
            target="_blank"
          >
            Open HDR preview
          </a>
          <a
            v-if="hdrJpegUrl"
            class="photo-action"
            :href="hdrJpegUrl"
            download
          >
            Download HDR JPEG
          </a>
          <a
            v-if="hdrTiffUrl"
            class="photo-action"
            :href="hdrTiffUrl"
            download
          >
            Download HDR TIFF (16-bit)
          </a>
          <a
            v-if="bracketDownloadUrl"
            class="photo-action"
            :href="bracketDownloadUrl"
            download
          >
            {{ bracketDownloadLabel }}
          </a>
          <button
            v-if="photo.hdr.member_count > 1"
            type="button"
            class="photo-action"
            @click="onViewFrames"
          >
            View all {{ photo.hdr.member_count }} frames
          </button>
          <a
            v-if="mergedDngUrl"
            class="photo-action"
            :href="mergedDngUrl"
            download
          >
            Download merged DNG (desktop)
          </a>
        </template>
      </div>
      <Map
        v-if="geoview"
        :loading="loading"
        class="map"
        :geoview="geoview"
      ></Map>
    </dl>
    <sequence-dialog
      v-model="showSequence"
      :file-id="photo?.id"
      :kind="photo?.hdr?.kind"
      :member-count="photo?.hdr?.member_count"
    ></sequence-dialog>
  </div>
</template>

<script setup>
import { useEventBus, useSwipe } from '@vueuse/core';
import dateFormat from 'date-fns/format';
import dateParseISO from 'date-fns/parseISO';
import { computed, ref, toRefs } from 'vue';
import { useRegion, useRegionTags } from '../use';
import DetailItem from './DetailItem.vue';
import Map from './Map.vue';
import Tags from './Tags.vue';
import SequenceDialog from './SequenceDialog.vue';
import { useApi, getPreviewUrl, getDownloadUrl, getBracketDownloadUrl, getMergedDngUrl, getHdrTiffUrl, getHdrJpegUrl } from '../api';

const FACES_IMAGE_HEIGHT = 72; // px, display size of each face crop
const FACES_BUFFER = 1.2;      // matches server-side faceBuffer in faces.go

const props = defineProps({
  scene: Object,
  regionId: String,
});

const emit = defineEmits([
  'close',
]);

const {
  scene,
  regionId,
} = toRefs(props);

const { data: capabilities } = useApi(() => "/capabilities");
const tagsSupported = computed(() => capabilities.value?.tags?.supported);

const background = ref(null);
const container = ref(null);
const showSequence = ref(false);
const expandBurstBus = useEventBus('expand-burst');

const onViewFrames = () => {
  const group = photo.value?.hdr;
  if (group?.kind === 'continuous' && photo.value?.id) {
    expandBurstBus.emit({
      fileId: photo.value.id,
      memberCount: group.member_count,
    });
    return;
  }
  showSequence.value = true;
};

useSwipe(container, {
  onSwipeEnd(event, direction) {
    if (direction != "down") return;
    if (!event.target.closest('.swipeable')) {
      return;
    }
    emit("close");
  },
});

const {
  region,
  mutate: updateRegion,
  loading,
} = useRegion({ scene, id: regionId })

const {
  tags,
  add: addTag,
  remove: removeTag,
} = useRegionTags({ region, updateRegion });

const createdAt = computed(() => {
  const at = region.value?.data?.created_at;
  if (!at) return null;
  return dateParseISO(at);
});

const photo = computed(() => {
  return region.value?.data;
});

const faces = computed(() => {
  return photo.value?.faces ?? [];
});

function getFacePreviewUrl(face) {
  if (!photo.value?.id) return '';
  const cropSize = Math.round(Math.max(face.w, face.h) * FACES_BUFFER);
  const cropX = Math.max(0, Math.round(face.x + face.w * 0.5 - cropSize * 0.5));
  const cropY = Math.max(0, Math.round(face.y + face.h * 0.5 - cropSize * 0.5));
  return getPreviewUrl(photo.value.id, 'face.jpg', {
    w: FACES_IMAGE_HEIGHT,
    h: FACES_IMAGE_HEIGHT,
    crop_x: cropX,
    crop_y: cropY,
    crop_w: cropSize,
    crop_h: cropSize,
  });
}

const date = computed(() => {
  if (!createdAt.value) return "";
  return dateFormat(createdAt.value, "MMM d, yyyy");
});

const time = computed(() => {
  if (!createdAt.value) return "";
  return dateFormat(createdAt.value, "EEE, h:mm aa");
});

const timezone = computed(() => {
  if (!createdAt.value) return "";
  return dateFormat(createdAt.value, "OOOO");
});

const megapixels = computed(() => {
  const width = photo.value?.width;
  const height = photo.value?.height;
  if (!width || !height) return "";
  return (width * height / 1e6).toFixed(1) + " MP";
});

const dimensions = computed(() => {
  const width = photo.value?.width;
  const height = photo.value?.height;
  if (!width || !height) return "";
  return width + " × " + height;
});

const geoview = computed(() => {
  if (!photo.value?.latlng) return null;
  return [
    photo.value.latlng.lng,
    photo.value.latlng.lat,
    12,
  ];
});

const isHDRGroup = computed(() => {
  return photo.value?.hdr?.kind !== 'continuous';
});

const groupTitle = computed(() => {
  const group = photo.value?.hdr;
  if (!group) return '';
  if (group.kind === 'continuous') return 'Continuous sequence';
  if (group.kind === 'in-camera-hdr') return 'HDR (in-camera)';
  return 'HDR bracket';
});

const groupSubtitles = computed(() => {
  const group = photo.value?.hdr;
  if (!group) return [];
  const frames = group.member_count + (group.member_count === 1 ? ' frame' : ' frames');
  if (group.kind === 'continuous') {
    return [frames, 'continuous shooting'];
  }
  const subtitles = [frames, group.complete ? 'complete set' : 'incomplete set'];
  if (group.kind === 'bracket' && group.ev_span > 0) {
    const ev = Math.round(group.ev_span * 10) / 10;
    subtitles.push(`~+${ev} EV dynamic range`);
  }
  return subtitles;
});

const hdrPreviewUrl = computed(() => {
  if (!isHDRGroup.value || !photo.value?.hdr || !photo.value?.id) return null;
  return getPreviewUrl(photo.value.id, "hdr.jpg", { w: 1616, h: 1080 });
});

const downloadUrl = computed(() => {
  if (!photo.value?.id || !photo.value?.filename) return null;
  return getDownloadUrl(photo.value.id, photo.value.filename);
});

const hdrJpegUrl = computed(() => {
  if (!isHDRGroup.value || !photo.value?.hdr?.merged_dng || !photo.value?.id) return null;
  return getHdrJpegUrl(photo.value.id);
});

const hdrTiffUrl = computed(() => {
  if (!isHDRGroup.value || !photo.value?.hdr?.merged_dng || !photo.value?.id) return null;
  return getHdrTiffUrl(photo.value.id);
});

const bracketDownloadUrl = computed(() => {
  if (!photo.value?.hdr || !photo.value?.id) return null;
  if (photo.value.hdr.member_count < 2) return null;
  return getBracketDownloadUrl(photo.value.id);
});

const bracketDownloadLabel = computed(() => {
  if (!photo.value?.hdr) return '';
  if (photo.value.hdr.kind === 'continuous') {
    return `Download sequence (${photo.value.hdr.member_count} files)`;
  }
  return `Download all ${photo.value.hdr.member_count} frames`;
});

const mergedDngUrl = computed(() => {
  if (!isHDRGroup.value || !photo.value?.hdr?.merged_dng || !photo.value?.id) return null;
  return getMergedDngUrl(photo.value.id);
});

</script>

<style scoped>

.photo-details {
  background-color: var(--mdc-theme-background);
  max-width: 360px;
  max-height: 100%;
  overflow-y: auto;
  box-sizing: border-box;
  position: relative;
}

.swipeable, .swipeable * {
  overscroll-behavior: none;
  overscroll-behavior-block: none;
  overscroll-behavior-inline: none;
}

.background {
  position: absolute;
  width: 100%;
  height: 100%;
  z-index: -1;
}

.bar {
  padding: 8px;
  display: flex;
  flex-direction: row;
  align-items: center;
}

.bar > h2 {
  margin: 0;
}

.tags {
  padding: 0 18px;
  box-sizing: border-box;
}

.faces-section {
  padding: 12px 24px 16px;
}

.faces-label {
  display: flex;
  align-items: center;
  margin-bottom: 10px;
}

.faces-icon {
  width: 24px;
  height: 24px;
}

.faces-count {
  margin-left: 16px;
}

.faces-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.face-crop {
  border-radius: 4px;
  object-fit: cover;
  flex-shrink: 0;
  display: block;
}

.photo-actions {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px 24px 16px;
}

.photo-action {
  display: block;
  padding: 12px 16px;
  border-radius: 8px;
  background: var(--mdc-theme-primary, #6200ee);
  color: #fff;
  text-decoration: none;
  text-align: center;
  font-weight: 600;
  border: 0;
  font: inherit;
  cursor: pointer;
}

</style>