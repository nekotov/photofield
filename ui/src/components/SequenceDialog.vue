<template>
  <ui-dialog v-model="open" fullscreen maskClosable>
    <ui-dialog-title>{{ title }}</ui-dialog-title>
    <ui-dialog-content>
      <div v-if="loading" class="message">Loading frames…</div>
      <div v-else-if="error" class="message error">
        Unable to load this sequence.
      </div>
      <div v-else class="frames">
        <div
          v-for="frame in frames"
          :key="frame.id"
          class="frame"
        >
          <a :href="previewUrl(frame)" target="_blank" class="preview">
            <img
              :src="thumbUrl(frame)"
              :alt="frame.file_name"
              loading="lazy"
            />
            <span class="kind-badge">{{ kindLabel }}</span>
          </a>
          <div class="frame-name">{{ frame.file_name }}</div>
          <div class="frame-actions">
            <a :href="previewUrl(frame)" target="_blank">View</a>
            <a :href="downloadUrl(frame)" download>Download</a>
          </div>
        </div>
      </div>
    </ui-dialog-content>
    <ui-dialog-actions>
      <ui-button @click="open = false">Close</ui-button>
    </ui-dialog-actions>
  </ui-dialog>
</template>

<script setup>
import { computed } from 'vue';
import { useApi, getPreviewUrl, getDownloadUrl } from '../api';

const props = defineProps({
  modelValue: Boolean,
  fileId: Number,
  kind: String,
  memberCount: Number,
});

const emit = defineEmits(['update:modelValue']);

const open = computed({
  get: () => props.modelValue,
  set: (value) => emit('update:modelValue', value),
});

const { items: frames, isValidating: loading, error } = useApi(
  () => open.value && props.fileId ? `/files/${props.fileId}/sequence` : null
);

const kindLabel = computed(() => props.kind === 'continuous' ? 'Continuous' : 'HDR');

const title = computed(() => {
  const count = frames.value?.length || props.memberCount || 0;
  return `${kindLabel.value} · ${count} ${count === 1 ? 'frame' : 'frames'}`;
});

function thumbUrl(frame) {
  return getPreviewUrl(frame.id, frame.file_name, { w: 400, h: 400 });
}

function previewUrl(frame) {
  return getPreviewUrl(frame.id, frame.file_name, { w: 1600, h: 1600 });
}

function downloadUrl(frame) {
  return getDownloadUrl(frame.id, frame.file_name);
}
</script>

<style scoped>
.message {
  padding: 24px;
  text-align: center;
}

.message.error {
  color: var(--mdc-theme-error);
}

.frames {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
  gap: 16px;
}

.frame {
  min-width: 0;
}

.preview {
  position: relative;
  display: block;
  aspect-ratio: 1;
  overflow: hidden;
  border-radius: 8px;
  background: var(--mdc-theme-surface);
}

.preview img {
  width: 100%;
  height: 100%;
  object-fit: contain;
  display: block;
}

.kind-badge {
  position: absolute;
  top: 6px;
  left: 6px;
  padding: 2px 6px;
  border-radius: 4px;
  background: rgba(0, 0, 0, 0.65);
  color: white;
  font-size: 11px;
  font-weight: 600;
}

.frame-name {
  margin-top: 6px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13px;
}

.frame-actions {
  display: flex;
  gap: 12px;
  margin-top: 4px;
  font-size: 13px;
}

.frame-actions a {
  color: var(--mdc-theme-primary);
}
</style>
