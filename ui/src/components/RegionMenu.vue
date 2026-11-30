<template>
  <ui-card
    class="region"
    v-if="region && region.data"
    :style="{ width: menuWidth + 'px' }"
    :class="{ contracted: !expanded }"
  >
    <ui-card-media v-if="expanded">
      <img
        v-if="hdrPreviewUrl"
        class="viewer hdr-viewer"
        :src="hdrPreviewUrl"
        :style="{ height: imageHeight + 'px' }"
      />
      <tile-viewer
        v-else
        class="viewer"
        ref="viewer"
        :scene="scene"
        :view="region.bounds"
        :viewport="viewport"
        :tileSize="tileSize"
        :style="{ height: imageHeight + 'px' }"
      ></tile-viewer>
      <ui-card-media-content>
        <div class="id pill">{{ region.data.id }}</div>
        <div class="filename">
          {{ region.data.filename }}
        </div>
        <div
          v-if="region.data.hdr"
          class="hdr pill"
          :class="{ continuous: region.data.hdr.kind === 'continuous' }"
        >
          {{ sequenceLabel }}
        </div>
      </ui-card-media-content>
    </ui-card-media>


    <ui-card-actions class="actions">
      <div v-if="region.data.hdr && !expanded" class="hdr-summary">
        {{ sequenceLabel }}
      </div>
      <ui-nav class="nav">
        <ui-nav-item
          :href="fileUrl"
          target="_blank"
          @click="$emit('close')"
        >
          Open Image in New Tab
        </ui-nav-item>
        <ui-nav-item
          :href="downloadUrl"
          target="_blank"
          @click="$emit('close')"
        >
          Download
        </ui-nav-item>
        <ui-nav-item
          v-if="hdrPreviewUrl"
          :href="hdrPreviewUrl"
          target="_blank"
          @click="$emit('close')"
        >
          Open HDR Preview
        </ui-nav-item>
        <ui-nav-item
          v-if="hdrJpegUrl"
          :href="hdrJpegUrl"
          target="_blank"
          @click="$emit('close')"
        >
          Download HDR JPEG
        </ui-nav-item>
        <ui-nav-item
          v-if="hdrTiffUrl"
          :href="hdrTiffUrl"
          target="_blank"
          @click="$emit('close')"
        >
          Download HDR TIFF (16-bit)
        </ui-nav-item>
        <ui-nav-item
          v-if="region.data.hdr && region.data.hdr.member_count > 1"
          :href="bracketDownloadUrl"
          target="_blank"
          @click="$emit('close')"
        >
          {{ bracketDownloadLabel }}
        </ui-nav-item>
        <ui-item
          v-if="frameViewLink"
          class="routerlink"
        >
          <router-link :to="frameViewLink" @click="$emit('close')">
            View all {{ region.data.hdr.member_count }} frames
          </router-link>
        </ui-item>
        <ui-item
          v-else-if="region.data.hdr && region.data.hdr.member_count > 1"
          @click="showSequence = true"
        >
          View all {{ region.data.hdr.member_count }} frames
        </ui-item>
        <ui-nav-item
          v-if="region.data.hdr && region.data.hdr.merged_dng"
          :href="mergedDngUrl"
          target="_blank"
          @click="$emit('close')"
        >
          Download merged DNG (desktop)
        </ui-nav-item>
        <ui-nav-item
          v-if="albumUrl"
          :href="albumUrl"
          target="_blank"
          @click="$emit('close')"
        >
          Open Image in Album
        </ui-nav-item>
        <ui-item @click="copyImage()">
          Copy Image
        </ui-item>
        <ui-item @click="copyImageLink()">
          Copy Image Link
        </ui-item>
        <ui-item
          class="routerlink"
        >
          <router-link :to="similarImagesLink" @click="$emit('close')">
            Find Similar Images
          </router-link>
        </ui-item>
        <ui-item
          class="routerlink"
          v-if="region.data.face_id"
        >
          <router-link :to="similarFacesLink" @click="$emit('close')">
            Find Similar Faces
          </router-link>
        </ui-item>
      </ui-nav>
      <div v-if="expanded" class="thumbnails">
        <a
          v-for="thumb in region.data?.thumbnails"
          :key="thumb.name"
          class="thumbnail"
          :href="getThumbnailUrl(region.data.id, thumb.name, thumb.filename)"
          target="_blank"
        >
          {{ thumb.width }}
        </a>
      </div>
      <expand-button
        :expanded="expanded"
        @click="expanded = !expanded"
      ></expand-button>
    </ui-card-actions>
    <!-- <pre>{{ region }}</pre> -->
  </ui-card>
  <sequence-dialog
    v-model="showSequence"
    :file-id="region?.data?.id"
    :kind="region?.data?.hdr?.kind"
    :member-count="region?.data?.hdr?.member_count"
  ></sequence-dialog>
</template>

<script>
import { copyImageToClipboard } from 'copy-image-clipboard';

import TileViewer from './TileViewer.vue';
import ExpandButton from './ExpandButton.vue';
import SequenceDialog from './SequenceDialog.vue';
import { getBracketDownloadUrl, getDownloadUrl, getFileUrl, getHdrJpegUrl, getHdrTiffUrl, getMergedDngUrl, getPreviewUrl, getThumbnailUrl } from '../api';
import { computed, ref } from 'vue';
import { useViewport } from '../use';
import { useRoute } from 'vue-router';

export default {
  props: ["region", "scene", "flip", "tileSize"],
  emits: ["close", "search"],
  components: { TileViewer, ExpandButton, SequenceDialog },
  data() {
    return {
      menuWidth: 240,
      expanded: false,
      showSequence: false,
    }
  },
  setup(props) {
    const viewer = ref(null);
    const viewport = useViewport(viewer);
    const route = useRoute();
    const albumUrl = computed(() => {
      const fileId = props.region?.data?.id;
      if (!fileId) return null;
      const url = new URL(route.fullPath, window.location.origin);
      url.searchParams.set("f", fileId);
      url.searchParams.set("layout", "ALBUM");
      url.searchParams.delete("search");
      url.pathname = url.pathname.replace(/(.*\/collections\/[^/]+)\/.*$/, "$1");
      return url.toString();
    });
    const frameViewLink = computed(() => {
      const group = props.region?.data?.hdr;
      if (!group || group.kind !== 'continuous' || !group.group_id) return null;
      return {
        name: "collection",
        params: { collectionId: route.params.collectionId },
        query: {
          ...route.query,
          f: props.region?.data?.id,
          expand: group.group_id,
        },
      };
    });
    const similarImagesLink = computed(() => {
      const id = props.region?.data?.id;
      if (!id) return null;
      return {
        name: "collection",
        query: {
          ...route.query,
          search: `img:${id}`,
          sort: "-similarity",
          layout: "SIMILARITY",
        }
      };
    });
    const similarFacesLink = computed(() => {
      const faceId = props.region?.data?.face_id;
      if (!faceId) return null;
      return {
        name: "collection",
        query: {
          ...route.query,
          search: `face:${faceId} t:0.3`,
          sort: "-similarity",
        }
      };
    });
    
    return {
      viewer,
      viewport,
      albumUrl,
      frameViewLink,
      similarImagesLink,
      similarFacesLink,
    }
  },
  computed: {
    isHDRGroup() {
      const data = this.region?.data;
      return !!data?.hdr && data.hdr.kind !== 'continuous';
    },
    sequenceLabel() {
      const group = this.region?.data?.hdr;
      if (!group) return '';
      const frames = `${group.member_count} ${group.member_count === 1 ? 'frame' : 'frames'}`;
      if (group.kind === 'continuous') return `Continuous · ${frames}`;
      return `HDR · ${frames}`;
    },
    bracketDownloadLabel() {
      const group = this.region?.data?.hdr;
      if (!group) return '';
      if (group.kind === 'continuous') {
        return `Download sequence (${group.member_count} files)`;
      }
      return `Download HDR set (${group.member_count} files)`;
    },
    fileUrl() {
      const data = this.region?.data;
      if (!data || !data.id || !data.filename) return null;
      return getFileUrl(data.id, data.filename);
    },
    downloadUrl() {
      const data = this.region?.data;
      if (!data || !data.id || !data.filename) return null;
      return getDownloadUrl(data.id, data.filename);
    },
    bracketDownloadUrl() {
      const data = this.region?.data;
      if (!data || !data.id) return null;
      return getBracketDownloadUrl(data.id);
    },
    mergedDngUrl() {
      const data = this.region?.data;
      if (!this.isHDRGroup || !data?.id || !data.hdr?.merged_dng) return null;
      return getMergedDngUrl(data.id);
    },
    hdrJpegUrl() {
      const data = this.region?.data;
      if (!this.isHDRGroup || !data?.id || !data.hdr?.merged_dng) return null;
      return getHdrJpegUrl(data.id);
    },
    hdrTiffUrl() {
      const data = this.region?.data;
      if (!this.isHDRGroup || !data?.id || !data.hdr?.merged_dng) return null;
      return getHdrTiffUrl(data.id);
    },
    hdrPreviewUrl() {
      const data = this.region?.data;
      if (!this.isHDRGroup || !data?.id) return null;
      const thumbnail = data.thumbnails?.find((thumb) => thumb.name === "hdr");
      if (!thumbnail) return null;
      return getPreviewUrl(data.id, "hdr.jpg", { w: 1616, h: 1080 });
    },
    imageHeight() {
      const bounds = this.region?.bounds;
      if (!bounds || !bounds.w || !bounds.h) return 200;
      return Math.min(200, this.menuWidth/bounds.w*bounds.h);
    },
    fillBounds() {
      const bounds = this.region.bounds;
      const scale = 0.5;
      return {
        x: bounds.x + bounds.w * (0.5 - 0.5 * scale),
        y: bounds.y + bounds.h * (0.5 - 0.5 * scale),
        w: bounds.w * scale,
        h: bounds.h * scale,
      }
    }
  },
  methods: {
    getFileUrl,
    getThumbnailUrl,
    async copyImage() {
      const id = this.region?.data?.id;
      if (!id) return;
      await copyImageToClipboard(this.fileUrl);
      this.$emit("close");
    },
    async copyImageLink() {
      await navigator.clipboard.writeText(this.fileUrl);
      this.$emit("close");
    },
  }
};
</script>

<style scoped>

.region {
  position: absolute;
  box-shadow: #ffffff54 0 0 17px 15px;
}

.thumbnails {
  display: flex;
  flex-wrap: wrap;
  padding: 0 12px;
}

.thumbnail {
  font-size: 0.8em;
  padding: 10px 6px;
  text-decoration: none;
  color: var(--mdc-theme-text-primary-on-background);
}

.filename {
  position: absolute;
  bottom: 0;
  margin: 0px;
  padding: 10px;
  width: calc(100% - 20px);
  color: white;
  background: linear-gradient(180deg, transparent, #0000007a);
}

.id {
  position: absolute;
  top: 8px;
  right: 8px;
}

.pill {
  background: rgba(0, 0, 0, 0.089);
  color: rgb(255, 255, 255);
  border-radius: 6px;
  padding: 2px 4px;
  font-size: 0.9em;
}

.id:hover {
  background: rgb(77, 77, 77);
  color: white;
}

.actions {
  flex-direction: column;
  align-items: flex-start;
  padding: 0;
}

.actions .nav {
  width: 100%;
}

.actions .nav :deep(.mdc-deprecated-list-item).routerlink {
  padding: 0;
}

.actions .nav :deep(.mdc-deprecated-list-item) > a {
  width: 100%;
  height: 100%;
  display: inline-flex;
  align-items: center;
  text-decoration: none;
  color: var(--mdc-theme-text-primary-on-background);
  padding: 0 16px;
}

.actions .icon {
  margin-left: auto;
  padding-left: 6px;
}

.link {
  width: 100%;
}

.viewer {
  width: 100%;
}

.hdr-viewer {
  display: block;
  object-fit: contain;
  background: #111;
}

.tiny {
  width: 48px;
  height: 48px;
  margin-right: 16px;
  border-top-left-radius: 6px;
  overflow: hidden;
}


.hdr {
  background: #ffb300;
  color: #1a1a1a;
  font-weight: 600;
}

.hdr.continuous {
  background: #7fc8ff;
}

.hdr-summary {
  padding: 8px 16px 0;
  font-weight: 600;
  color: #ffb300;
}
</style>