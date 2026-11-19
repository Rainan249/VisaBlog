<script setup lang="ts">
import { onMounted, ref, watch } from "vue";
import { adminApi, type ImageItem } from "../../lib/adminApi";

const props = defineProps<{ category: string }>();
/** 图片增删/移动后通知父级刷新分类树上的数量 */
const emit = defineEmits<{ changed: [] }>();

const images = ref<ImageItem[]>([]);
const loading = ref(false);
const uploading = ref(false);
const error = ref("");
const notice = ref("");
const fileInput = ref<HTMLInputElement | null>(null);
const folderInput = ref<HTMLInputElement | null>(null);
const IMAGE_RE = /\.(png|jpe?g|gif|webp|svg|bmp|avif)$/i;

/** silent=true 时不显示「加载中」，避免增删后整块网格闪一下 */
async function load(silent = false) {
  if (!silent) loading.value = true;
  error.value = "";
  try {
    const { images: list } = await adminApi.listImages(props.category);
    images.value = list;
  } catch (err) {
    error.value = (err as Error).message;
  } finally {
    if (!silent) loading.value = false;
  }
}

function pick() {
  fileInput.value?.click();
}

function pickFolder() {
  folderInput.value?.click();
}

async function onFiles(event: Event) {
  const input = event.target as HTMLInputElement;
  const selected = Array.from(input.files ?? []);
  input.value = "";
  if (selected.length === 0) return;
  if (!props.category) {
    error.value = "请先选择或新建一个分类；根目录图片不会显示在相册页";
    return;
  }

  const files = selected.filter((file) => IMAGE_RE.test(file.name));
  if (files.length === 0) {
    error.value = "没有找到图片文件";
    return;
  }

  uploading.value = true;
  error.value = "";
  notice.value = "";
  try {
    const { images: uploaded } = await adminApi.uploadImages(props.category, files);
    const ignored = selected.length - files.length;
    notice.value = `已上传 ${uploaded.length} 张` + (ignored ? `，忽略 ${ignored} 个非图片文件` : "");
    await load(true);
    emit("changed");
  } catch (err) {
    error.value = (err as Error).message;
  } finally {
    uploading.value = false;
  }
}

/* 拖拽排序 / 拖到左侧分类换位置 */
const dragFrom = ref<number | null>(null);
const dragPath = ref("");

function onDragStart(event: DragEvent, image: ImageItem, index: number) {
  dragFrom.value = index;
  dragPath.value = image.path;
  event.dataTransfer?.setData("text/plain", image.path);
  if (event.dataTransfer) event.dataTransfer.effectAllowed = "move";
}

function onDragOver(event: DragEvent) {
  event.preventDefault();
  if (event.dataTransfer) event.dataTransfer.dropEffect = "move";
}

async function onDrop(event: DragEvent, index: number) {
  event.preventDefault();
  const from = dragFrom.value;
  dragFrom.value = null;
  if (from === null || from === index) return;

  const list = [...images.value];
  const [moved] = list.splice(from, 1);
  list.splice(index, 0, moved);
  images.value = list;

  try {
    await adminApi.reorderImages(props.category, list.map((image) => image.name));
    notice.value = "顺序已保存";
  } catch (err) {
    error.value = (err as Error).message;
    await load();
  }
}

/** 由左侧分类树在 drop 时调用 */
async function moveTo(category: string) {
  const path = dragPath.value;
  dragPath.value = "";
  if (!path || !category || category === props.category) return;
  try {
    await adminApi.moveImage(path, category);
    notice.value = `已移动到 ${category}`;
    await load(true);
    emit("changed");
  } catch (err) {
    error.value = (err as Error).message;
  }
}

defineExpose({ moveTo });

/* 卡片右上角「⋯」菜单：点开后还要再确认一次才删除 */
const menuPath = ref("");
const menuConfirm = ref(false);
const menuStyle = ref({ top: "0px", left: "0px" });

function toggleMenu(image: ImageItem, event: MouseEvent) {
  if (menuPath.value === image.path) {
    closeMenu();
    return;
  }
  const rect = (event.currentTarget as HTMLElement).getBoundingClientRect();
  menuStyle.value = {
    top: `${rect.bottom + 4}px`,
    left: `${Math.max(8, rect.right - 140)}px`,
  };
  menuPath.value = image.path;
  menuConfirm.value = false;
}

function closeMenu() {
  menuPath.value = "";
  menuConfirm.value = false;
}

async function removeFromMenu() {
  const image = images.value.find((item) => item.path === menuPath.value);
  if (!image) return;
  if (!menuConfirm.value) {
    menuConfirm.value = true;
    return;
  }
  closeMenu();
  try {
    await adminApi.deleteImage(image.path);
    // 先从列表移除，再静默同步，避免整块网格闪一下
    images.value = images.value.filter((item) => item.path !== image.path);
    emit("changed");
    await load(true);
  } catch (err) {
    error.value = (err as Error).message;
  }
}

function formatSize(bytes: number) {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(0)} KB`;
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}

watch(
  () => props.category,
  () => {
    closeMenu();
    load();
  },
  { immediate: true }
);

onMounted(() => {
  // 文件夹选择是非标准属性，只能在运行时设置
  if (folderInput.value) {
    (folderInput.value as HTMLInputElement & { webkitdirectory: boolean }).webkitdirectory = true;
  }
});
</script>

<template>
  <div class="images">
    <div class="toolbar">
      <div class="toolbar-title">
        <h2>{{ category || "根目录" }}</h2>
        <span class="count">{{ images.length }} 张</span>
      </div>
      <div class="actions">
        <button class="btn" @click="load()">刷新</button>
        <button class="btn primary" :disabled="uploading || !category" @click="pick">
          {{ uploading ? "上传中…" : "上传图片" }}
        </button>
        <button class="btn" :disabled="uploading || !category" @click="pickFolder">上传文件夹</button>
        <input ref="fileInput" class="file" type="file" accept="image/*" multiple @change="onFiles" />
        <input ref="folderInput" class="file" type="file" multiple @change="onFiles" />
      </div>
    </div>

    <p v-if="error" class="alert error">{{ error }}</p>
    <p v-else-if="notice" class="alert ok">{{ notice }}</p>

    <p v-if="loading" class="hint">加载中…</p>
    <p v-else-if="images.length === 0" class="hint">
      {{ category ? "该分类下还没有图片，点击右上角上传" : "请先在左侧选择或新建一个分类" }}
    </p>

    <div v-else class="grid">
      <figure
        v-for="(image, index) in images"
        :key="image.path"
        class="card"
        :class="{ dragging: dragFrom === index }"
        @dragover="onDragOver"
        @drop="onDrop($event, index)"
      >
        <div
          class="thumb"
          draggable="true"
          @dragstart="onDragStart($event, image, index)"
          @dragend="dragFrom = null"
        >
          <img :src="image.url" :alt="image.name" loading="lazy" />
          <button
            class="card-more"
            type="button"
            title="图片操作"
            @click.stop="toggleMenu(image, $event)"
          >⋯</button>
        </div>
        <figcaption>
          <span class="name" :title="image.name">{{ image.name }}</span>
          <span class="meta">{{ formatSize(image.size) }}</span>
        </figcaption>
      </figure>
    </div>

    <div v-if="menuPath" class="menu-backdrop" @click="closeMenu"></div>
    <div v-if="menuPath" class="img-menu" :style="menuStyle">
      <button
        class="img-menu-item danger"
        :class="{ confirming: menuConfirm }"
        @click="removeFromMenu"
      >{{ menuConfirm ? "确认删除？" : "删除图片" }}</button>
    </div>
  </div>
</template>

<style scoped>
.images {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.toolbar-title {
  display: flex;
  align-items: baseline;
  gap: 10px;
}

h2 {
  margin: 0;
  font-size: 1.15rem;
  color: var(--text);
}

.count,
.hint {
  color: var(--text-tertiary);
  font-size: 0.85rem;
}

.actions {
  display: flex;
  gap: 8px;
}

.file {
  display: none;
}

.btn {
  padding: 7px 14px;
  border: 1px solid var(--border);
  border-radius: 8px;
  background: var(--card-bg);
  color: var(--text-secondary);
  font-size: 0.88rem;
}

.btn:hover {
  border-color: var(--accent);
  color: var(--accent);
}

.btn.primary {
  background: var(--accent);
  border-color: var(--accent);
  color: var(--bg);
}

.alert {
  margin: 0;
  padding: 8px 12px;
  border-radius: 8px;
  font-size: 0.88rem;
}

.alert.error {
  background: rgba(229, 72, 77, 0.1);
  color: #e5484d;
}

.alert.ok {
  background: rgba(46, 160, 67, 0.12);
  color: #2ea043;
}

.grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(190px, 1fr));
  gap: 14px;
}

.card {
  position: relative;
  margin: 0;
  border: 1px solid var(--border);
  border-radius: 10px;
  overflow: hidden;
  background: var(--card-bg);
  transition: border-color 0.15s, opacity 0.15s;
}

.card.dragging {
  opacity: 0.45;
}

.thumb {
  position: relative;
  aspect-ratio: 4 / 3;
  background: var(--bg-secondary);
  display: flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
  cursor: grab;
}

.card.dragging .thumb {
  cursor: grabbing;
}

.card-more {
  position: absolute;
  top: 6px;
  right: 6px;
  width: 26px;
  height: 24px;
  padding: 0;
  border: none;
  border-radius: 6px;
  background: rgba(0, 0, 0, 0.5);
  color: #fff;
  font-size: 0.95rem;
  line-height: 1;
  opacity: 0.55;
  transition: opacity 0.15s, background 0.15s;
}

.card:hover .card-more,
.card-more:focus-visible {
  opacity: 1;
}

.card-more:hover,
.card-more:focus-visible {
  background: rgba(0, 0, 0, 0.75);
  opacity: 1;
}

.thumb img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

figcaption {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 8px 10px 4px;
}

.name {
  font-size: 0.82rem;
  color: var(--text);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.meta {
  font-size: 0.74rem;
  color: var(--text-tertiary);
}

.menu-backdrop {
  position: fixed;
  inset: 0;
  z-index: 60;
}

.img-menu {
  position: fixed;
  z-index: 61;
  display: flex;
  flex-direction: column;
  min-width: 140px;
  padding: 4px;
  border: 1px solid var(--border);
  border-radius: 9px;
  background: var(--card-bg);
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.22);
}

.img-menu-item {
  padding: 8px 10px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 0.84rem;
  text-align: left;
}

.img-menu-item:hover {
  background: rgba(var(--accent-rgb), 0.1);
  color: var(--accent);
}

.img-menu-item.danger {
  color: #e5484d;
}

.img-menu-item.danger:hover {
  background: rgba(229, 72, 77, 0.1);
  color: #e5484d;
}

.img-menu-item.danger.confirming {
  background: #8f1d21;
  color: #fff;
}
</style>
