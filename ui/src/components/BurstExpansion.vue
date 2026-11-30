<template>
  <transition name="burst-expansion">
    <div
      v-if="modelValue"
      class="burst-expansion"
      role="dialog"
      aria-modal="true"
      aria-label="Burst sequence"
      @click.self="close"
    >
      <div class="burst-header">
        <div class="burst-heading">
          <span class="burst-title">Burst</span>
          <span class="burst-count">{{ count }} frames</span>
        </div>
        <button type="button" class="burst-close" @click="close">Close</button>
      </div>

      <div v-if="loading" class="burst-message">Loading frames…</div>
      <div v-else-if="error" class="burst-message burst-error">
        Unable to load this burst.
      </div>
      <div v-else class="burst-grid">
        <figure v-for="frame in frames" :key="frame.id" class="burst-frame">
          <a
            class="burst-preview"
            :href="previewUrl(frame)"
            target="_blank"
            rel="noopener"
          >
            <img
              :src="thumbUrl(frame)"
              :alt="frame.file_name"
              :style="{ aspectRatio: aspectRatio(frame) }"
              loading="lazy"
            />
          </a>
          <figcaption class="burst-caption">
            <span class="burst-name">{{ frame.file_name }}</span>
            <a :href="downloadUrl(frame)" download class="burst-download">
              Download
            </a>
          </figcaption>
        </figure>
      </div>
    </div>
  </transition>
</template>

<script setup>
import { computed } from 'vue';
import { useEventListener } from '@vueuse/core';
import { useApi, getPreviewUrl, getDownloadUrl } from '../api';

const props = defineProps({
  modelValue: Boolean,
  fileId: Number,
  memberCount: Number,
});

const emit = defineEmits(['update:modelValue']);

const { items: frames, isValidating: loading, error } = useApi(
  () => props.modelValue && props.fileId ? `/files/${props.fileId}/sequence` : null
);

const count = computed(() => {
  return frames.value?.length || props.memberCount || 0;
});

function close() {
  emit('update:modelValue', false);
}

useEventListener(window, 'keydown', (event) => {
  if (event.key === 'Escape' && props.modelValue) {
    close();
  }
});

function thumbUrl(frame) {
  return getPreviewUrl(frame.id, frame.file_name, { w: 800 });
}

function previewUrl(frame) {
  return getPreviewUrl(frame.id, frame.file_name, { w: 2000 });
}

function downloadUrl(frame) {
  return getDownloadUrl(frame.id, frame.file_name);
}

function aspectRatio(frame) {
  if (!frame.width || !frame.height) return undefined;
  return `${frame.width} / ${frame.height}`;
}
</script>

<style scoped>
.burst-expansion {
  position: fixed;
  top: 64px;
  right: 0;
  bottom: 0;
  left: 0;
  z-index: 9;
  overflow-y: auto;
  overscroll-behavior: contain;
  background: var(--mdc-theme-background);
  color: var(--mdc-theme-text-primary-on-background);
  animation: burst-expand-in 160ms ease-out;
}

.burst-header {
  position: sticky;
  top: 0;
  z-index: 1;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 16px;
  background: var(--mdc-theme-background);
  border-bottom: 1px solid rgba(127, 127, 127, 0.18);
}

.burst-heading {
  display: flex;
  align-items: baseline;
  gap: 10px;
  min-width: 0;
}

.burst-title {
  font-size: 17px;
  font-weight: 600;
}

.burst-count {
  color: var(--mdc-theme-text-secondary-on-background);
  font-size: 13px;
}

.burst-close {
  padding: 6px 14px;
  border: 1px solid rgba(127, 127, 127, 0.35);
  border-radius: 999px;
  background: transparent;
  color: inherit;
  font: inherit;
  font-size: 13px;
  cursor: pointer;
}

.burst-grid {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  gap: 8px;
  padding: 8px;
  padding-bottom: 24px;
}

.burst-frame {
  flex: 0 1 auto;
  max-width: 100%;
  margin: 0;
}

.burst-preview {
  display: block;
  overflow: hidden;
  background: #111;
}

.burst-preview img {
  display: block;
  height: 180px;
  width: auto;
  max-width: 100%;
  object-fit: contain;
}

.burst-caption {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 5px 2px 8px;
  font-size: 12px;
}

.burst-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.burst-download {
  flex: 0 0 auto;
  color: var(--mdc-theme-primary);
  text-decoration: none;
}

.burst-message {
  padding: 48px 16px;
  text-align: center;
  color: var(--mdc-theme-text-secondary-on-background);
}

.burst-error {
  color: var(--mdc-theme-error);
}

@keyframes burst-expand-in {
  from {
    opacity: 0;
    transform: scale(0.99);
  }
  to {
    opacity: 1;
    transform: scale(1);
  }
}

.burst-expansion-leave-active {
  transition: opacity 120ms ease-in;
}

.burst-expansion-leave-to {
  opacity: 0;
}

@media (max-width: 600px) {
  .burst-expansion {
    top: 56px;
  }

  .burst-grid {
    gap: 4px;
    padding: 4px;
  }

  .burst-preview img {
    height: 128px;
  }
}
</style>
