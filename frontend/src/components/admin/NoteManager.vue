<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { adminApi, type NoteMeta } from "../../lib/adminApi";
import { renderMarkdown } from "../../lib/markdown";

/** 「未打标签」筛选项的哨兵值，避免和真实标签重名 */
const UNTAGGED = "__untagged__";

interface FormState {
  title: string;
  date: string;
  tags: string;
  content: string;
}

const notes = ref<NoteMeta[]>([]);
/** posts 下实际存在的文章目录名（侧边栏标签是否有对应文件夹） */
const noteFolders = ref<Set<string>>(new Set());
const loading = ref(false);
const saving = ref(false);
const error = ref("");
const notice = ref("");
const editingPath = ref<string | null>(null);
const showPreview = ref(false);
const previewHtml = ref("");
const form = ref<FormState>(blankForm());
const activeTag = ref("");
/** 文件夹的手动排序（目录名），没有记录的文件夹排在后面 */
const folderOrder = ref<string[]>([]);

/** 排序权重：清单里有位置就用位置，否则排到末尾 */
function folderRank(name: string) {
  const index = folderOrder.value.indexOf(name);
  return index === -1 ? Number.MAX_SAFE_INTEGER : index;
}

/** 笔记按 frontmatter 标签归类：这里统计每个标签的文章数 */
const tags = computed(() => {
  const counts = new Map<string, number>();
  for (const note of notes.value) {
    for (const tag of note.tags) {
      counts.set(tag, (counts.get(tag) ?? 0) + 1);
    }
  }
  return [...counts.entries()].sort(
    (a, b) =>
      folderRank(folderForTag(a[0])) - folderRank(folderForTag(b[0])) ||
      b[1] - a[1] ||
      a[0].localeCompare(b[0], "zh-CN")
  );
});

const filteredNotes = computed(() => {
  if (activeTag.value === UNTAGGED) {
    return notes.value.filter((note) => note.tags.length === 0);
  }
  return activeTag.value
    ? notes.value.filter((note) => note.tags.includes(activeTag.value))
    : notes.value;
});

const untaggedCount = computed(
  () => notes.value.filter((note) => note.tags.length === 0).length
);

/** 目录存在但还没有对应标签的文件夹（新建的目录也要能看到） */
const folderOnly = computed(() =>
  [...noteFolders.value]
    .filter(
      (name) =>
        name !== "未分类" && !tags.value.some(([tag]) => folderForTag(tag) === name)
    )
    .sort(
      (a, b) => folderRank(a) - folderRank(b) || a.localeCompare(b, "zh-CN")
    )
);

const heading = computed(() => {
  if (activeTag.value === UNTAGGED) return "未打标签";
  return activeTag.value || "全部文章";
});

function selectTag(tag: string) {
  closeFolderMenu();
  activeTag.value = activeTag.value === tag ? "" : tag;
}

function blankForm(): FormState {
  return {
    title: "",
    date: new Date().toISOString().slice(0, 10),
    tags: "",
    content: "",
  };
}

const tagsArray = computed(() =>
  form.value.tags
    .split(/[,，]/)
    .map((tag) => tag.trim())
    .filter(Boolean)
);

/* 标签只能从已有标签里选：下拉框挑选，选中后变成可移除的小标签 */
const tagPick = ref("");
const availableTags = computed(() => {
  const names = new Set(tags.value.map(([tag]) => tag));
  for (const folder of noteFolders.value) {
    if (folder !== "未分类") names.add(folder);
  }
  return [...names]
    .filter((name) => !tagsArray.value.includes(name))
    .sort((a, b) => a.localeCompare(b, "zh-CN"));
});

function addTag() {
  const tag = tagPick.value;
  tagPick.value = "";
  if (tag && !tagsArray.value.includes(tag)) {
    form.value.tags = [...tagsArray.value, tag].join(", ");
  }
}

function removeTag(tag: string) {
  form.value.tags = tagsArray.value.filter((item) => item !== tag).join(", ");
}

/** 与后端一致：保存目录取第一个标签，无标签归入「未分类」 */
function folderForTag(tag: string): string {
  const name = tag
    .replace(/[\\/:*?"<>|\u0000-\u001f]/g, " ")
    .replace(/\s+/g, " ")
    .replace(/^[.\s]+|[.\s]+$/g, "");
  return name || "未分类";
}

const saveDir = computed(() => folderForTag(tagsArray.value[0] ?? ""));
const saveHint = computed(() => `新笔记将保存到 posts/${saveDir.value}`);

/* 文章内嵌图片：保存到 posts/Picture，保留原文件名供 ![[文件名]] 引用 */
const imageInput = ref<HTMLInputElement | null>(null);
const folderInput = ref<HTMLInputElement | null>(null);
const uploading = ref(false);
const IMAGE_RE = /\.(png|jpe?g|gif|webp|svg|bmp|avif)$/i;

function pickImages() {
  imageInput.value?.click();
}

function pickFolder() {
  folderInput.value?.click();
}

async function uploadImages(event: Event) {
  const input = event.target as HTMLInputElement;
  const selected = [...(input.files ?? [])];
  input.value = "";
  if (selected.length === 0) return;

  const images = selected.filter((file) => IMAGE_RE.test(file.name));
  if (images.length === 0) {
    error.value = "没有找到图片文件";
    return;
  }

  uploading.value = true;
  error.value = "";
  notice.value = "";
  try {
    const { saved, skipped } = await adminApi.uploadNoteImages(images);
    const ignored = selected.length - images.length;
    notice.value =
      `已上传 ${saved.length} 张图片到 posts/Picture` +
      (skipped.length ? `，${skipped.length} 张同名已跳过` : "") +
      (ignored ? `，忽略 ${ignored} 个非图片文件` : "");
  } catch (err) {
    error.value = (err as Error).message;
  } finally {
    uploading.value = false;
  }
}

async function load() {
  loading.value = true;
  error.value = "";
  try {
    const [noteRes, treeRes, orderRes] = await Promise.allSettled([
      adminApi.allNotes(),
      adminApi.tree("notes"),
      adminApi.noteFolderOrder(),
    ]);
    if (noteRes.status === "rejected") throw noteRes.reason;
    notes.value = noteRes.value.notes;
    if (treeRes.status === "fulfilled") {
      noteFolders.value = new Set(treeRes.value.tree.map((node) => node.name));
    }
    if (orderRes.status === "fulfilled") {
      folderOrder.value = orderRes.value.order;
    }
  } catch (err) {
    error.value = (err as Error).message;
  } finally {
    loading.value = false;
  }
}

/** 在某个文件夹下新建文章：预填首个标签（=保存目录）并切到该文件夹 */
function newNote(tag = "") {
  closeMenus();
  editingPath.value = null;
  form.value = blankForm();
  if (tag) {
    form.value.tags = tag === UNTAGGED ? "" : tag;
    activeTag.value = tag;
  }
  showPreview.value = false;
  previewHtml.value = "";
  notice.value = "";
}

function newNoteIn(tag: string) {
  newNote(tag);
}

async function open(note: NoteMeta) {
  error.value = "";
  try {
    const detail = await adminApi.getNote(note.path);
    editingPath.value = detail.path;
    form.value = {
      title: detail.title,
      date: detail.date,
      tags: detail.tags.join(", "),
      content: detail.content,
    };
    showPreview.value = false;
  } catch (err) {
    error.value = (err as Error).message;
  }
}

async function save() {
  if (!form.value.title.trim()) {
    error.value = "标题不能为空";
    return;
  }
  saving.value = true;
  error.value = "";
  notice.value = "";
  try {
    const payload = {
      title: form.value.title,
      date: form.value.date,
      tags: tagsArray.value,
      content: form.value.content,
    };
    const result = editingPath.value
      ? await adminApi.updateNote(editingPath.value, payload)
      : await adminApi.createNote(payload);
    editingPath.value = result.path;
    notice.value = "已保存";
    await load();
  } catch (err) {
    error.value = (err as Error).message;
  } finally {
    saving.value = false;
  }
}

/* 文章行右侧「⋯」菜单：先展开菜单，再点「删除」并确认一次才真正删除 */
const noteMenuPath = ref("");
const noteMenuConfirm = ref(false);
const noteMenuStyle = ref({ top: "0px", left: "0px" });

function toggleNoteMenu(note: NoteMeta, event: MouseEvent) {
  if (noteMenuPath.value === note.path) {
    closeNoteMenu();
    return;
  }
  const rect = (event.currentTarget as HTMLElement).getBoundingClientRect();
  noteMenuStyle.value = {
    top: `${rect.bottom + 4}px`,
    left: `${Math.max(8, rect.right - 150)}px`,
  };
  noteMenuPath.value = note.path;
  noteMenuConfirm.value = false;
}

function closeNoteMenu() {
  noteMenuPath.value = "";
  noteMenuConfirm.value = false;
}

async function removeFromMenu() {
  const note = notes.value.find((item) => item.path === noteMenuPath.value);
  if (!note) return;
  if (!noteMenuConfirm.value) {
    noteMenuConfirm.value = true;
    return;
  }
  closeNoteMenu();
  error.value = "";
  notice.value = "";
  try {
    await adminApi.deleteNote(note.path);
    if (editingPath.value === note.path) newNote();
    await load();
    notice.value = `已删除「${note.title}」`;
  } catch (err) {
    error.value = (err as Error).message;
  }
}

/* 每个文件夹右侧「⋯」菜单：重命名 / 删除 */
const menuTag = ref("");
const menuConfirm = ref(false);
const menuStyle = ref({ top: "0px", left: "0px" });

function folderOf(tag: string) {
  return tag === UNTAGGED ? "未分类" : folderForTag(tag);
}

function hasFolder(tag: string) {
  return noteFolders.value.has(folderOf(tag));
}

function toggleFolderMenu(tag: string, event: MouseEvent) {
  if (menuTag.value === tag) {
    closeFolderMenu();
    return;
  }
  const rect = (event.currentTarget as HTMLElement).getBoundingClientRect();
  menuStyle.value = {
    top: `${rect.bottom + 4}px`,
    left: `${Math.max(8, rect.right - 150)}px`,
  };
  menuTag.value = tag;
  menuConfirm.value = false;
}

function closeFolderMenu() {
  menuTag.value = "";
  menuConfirm.value = false;
}

/** 菜单遮罩点击：两个菜单都收起来 */
function closeMenus() {
  closeFolderMenu();
  closeNoteMenu();
}

/** 「全部」行的菜单哨兵值：只提供新建文件夹 */
const ROOT_MENU = "__root__";

async function createFolder() {
  closeFolderMenu();
  const name = window.prompt("新建文件夹名称：")?.trim();
  if (!name) return;
  error.value = "";
  notice.value = "";
  try {
    await adminApi.createCategory("notes", "", name);
    await load();
    notice.value = `已创建文件夹 ${name}`;
  } catch (err) {
    error.value = (err as Error).message;
  }
}

async function renameFolder() {
  const tag = menuTag.value;
  const oldDir = folderOf(tag);
  closeFolderMenu();
  const input = window.prompt(`重命名文件夹「${oldDir}」：`, oldDir)?.trim();
  if (!input || input === oldDir) return;
  error.value = "";
  notice.value = "";
  try {
    await adminApi.renameCategory("notes", oldDir, input);
    if (activeTag.value === tag) activeTag.value = input;
    await load();
    notice.value = `文件夹已重命名为 ${input}`;
  } catch (err) {
    error.value = (err as Error).message;
  }
}

async function deleteFolder() {
  const tag = menuTag.value;
  if (!tag) return;
  if (!menuConfirm.value) {
    menuConfirm.value = true;
    return;
  }
  const dir = folderOf(tag);
  closeFolderMenu();
  error.value = "";
  notice.value = "";
  try {
    await adminApi.deleteCategory("notes", dir);
    if (editingPath.value?.startsWith(`${dir}/`)) newNote();
    if (activeTag.value === tag) activeTag.value = "";
    await load();
    notice.value = `已删除文件夹 posts/${dir}`;
  } catch (err) {
    error.value =
      (err as { status?: number }).status === 409
        ? "只能删除空文件夹，请先删除或移走里面的文章"
        : (err as Error).message;
  }
}

/* 拖拽文章到左侧文件夹：改首个标签，文件随之移动到该目录 */
const draggingNote = ref<NoteMeta | null>(null);
const dropTarget = ref("");

function startNoteDrag(event: DragEvent, note: NoteMeta) {
  draggingNote.value = note;
  event.dataTransfer?.setData("text/plain", note.path);
  if (event.dataTransfer) event.dataTransfer.effectAllowed = "move";
}

function endNoteDrag() {
  draggingNote.value = null;
  dropTarget.value = "";
}

function onTagDragOver(event: DragEvent, key: string) {
  if (draggingFolder.value) {
    // 文件夹只能排到其他文件夹上
    if (draggingFolder.value === key || key === UNTAGGED) return;
  } else if (!draggingNote.value) {
    return;
  }
  event.preventDefault();
  if (event.dataTransfer) event.dataTransfer.dropEffect = "move";
  dropTarget.value = key;
}

function onTagDragLeave(key: string) {
  if (dropTarget.value === key) dropTarget.value = "";
}

function onTagDrop(event: DragEvent, tag: string) {
  event.preventDefault();
  if (draggingFolder.value) {
    const from = draggingFolder.value;
    endFolderDrag();
    reorderFolderRows(from, tag);
    return;
  }
  const note = draggingNote.value;
  endNoteDrag();
  if (!note) return;
  moveNoteTo(note, tag);
}

/* 拖拽文件夹本身：调整侧边栏顺序，保存到 posts/.folders-order.json */
const draggingFolder = ref("");

function startFolderDrag(event: DragEvent, key: string) {
  draggingFolder.value = key;
  event.dataTransfer?.setData("text/plain", key);
  if (event.dataTransfer) event.dataTransfer.effectAllowed = "move";
}

function endFolderDrag() {
  draggingFolder.value = "";
  dropTarget.value = "";
}

/** 当前侧边栏可见的文件夹行（不含「全部」和「未打标签」），按显示顺序 */
const folderRowKeys = computed(() => [
  ...tags.value.map(([tag]) => tag),
  ...folderOnly.value,
]);

async function reorderFolderRows(fromKey: string, toKey: string) {
  if (fromKey === toKey) return;
  const keys = [...folderRowKeys.value];
  const from = keys.indexOf(fromKey);
  const to = keys.indexOf(toKey);
  if (from < 0 || to < 0) return;
  const [moved] = keys.splice(from, 1);
  keys.splice(to, 0, moved);

  const dirs: string[] = [];
  for (const key of keys) {
    const dir = folderForTag(key);
    if (dir && !dirs.includes(dir)) dirs.push(dir);
  }

  error.value = "";
  try {
    await adminApi.reorderNoteFolders(dirs);
    folderOrder.value = dirs;
    notice.value = "文件夹顺序已保存";
  } catch (err) {
    error.value = (err as Error).message;
  }
}

async function moveNoteTo(note: NoteMeta, tag: string) {
  const nextTags =
    tag === UNTAGGED ? [] : [tag, ...note.tags.slice(1).filter((item) => item !== tag)];
  if (
    note.tags.length === nextTags.length &&
    note.tags.every((item, index) => item === nextTags[index])
  ) {
    return;
  }

  error.value = "";
  notice.value = "";
  try {
    const detail = await adminApi.getNote(note.path);
    const updated = await adminApi.updateNote(note.path, {
      title: detail.title,
      date: detail.date,
      tags: nextTags,
      content: detail.content,
    });
    if (editingPath.value === note.path) {
      editingPath.value = updated.path;
      form.value.tags = updated.tags.join(", ");
    }
    await load();
    notice.value = tag === UNTAGGED ? "已移动到 未分类" : `已移动到 ${tag}`;
  } catch (err) {
    error.value = (err as Error).message;
  }
}

async function togglePreview() {
  showPreview.value = !showPreview.value;
  if (showPreview.value) {
    previewHtml.value = await renderMarkdown(form.value.content);
  }
}

onMounted(() => {
  load();
  // 文件夹选择是非标准属性，只能在运行时设置
  if (folderInput.value) {
    (folderInput.value as HTMLInputElement & { webkitdirectory: boolean }).webkitdirectory = true;
  }
});
</script>

<template>
  <div class="notes">
    <div class="toolbar">
      <div class="toolbar-title">
        <h2>{{ heading }}</h2>
        <span class="count">{{ filteredNotes.length }} 篇</span>
      </div>
      <div class="actions">
        <button class="btn" @click="load">刷新</button>
      </div>
    </div>

    <p v-if="error" class="alert error">{{ error }}</p>
    <p v-else-if="notice" class="alert ok">{{ notice }}</p>

    <div v-if="menuTag || noteMenuPath" class="menu-backdrop" @click="closeMenus"></div>
    <div v-if="menuTag" class="folder-menu" :style="menuStyle">
      <template v-if="menuTag === ROOT_MENU">
        <button class="menu-item" @click="createFolder">新建文件夹</button>
      </template>
      <template v-else>
        <button class="menu-item" @click="renameFolder">重命名文件夹</button>
        <button class="menu-item danger" @click="deleteFolder">
          {{ menuConfirm ? "确认删除？" : "删除文件夹" }}
        </button>
      </template>
    </div>
    <div v-if="noteMenuPath" class="folder-menu" :style="noteMenuStyle">
      <button
        class="menu-item danger"
        :class="{ confirming: noteMenuConfirm }"
        @click="removeFromMenu"
      >{{ noteMenuConfirm ? "确认删除？" : "删除文章" }}</button>
    </div>

    <div class="note-layout">
      <aside class="tag-list">
        <div class="tag-row">
          <button
            class="tag-item"
            :class="{ active: activeTag === '' }"
            @click="selectTag('')"
          >
            <span class="tag-name">全部</span>
            <span class="tag-count">{{ notes.length }}</span>
          </button>
          <button
            class="tag-more"
            type="button"
            title="文件夹操作"
            @click.stop="toggleFolderMenu(ROOT_MENU, $event)"
          >⋯</button>
        </div>
        <div
          v-for="[tag, count] in tags"
          :key="tag"
          class="tag-row"
          :class="{ 'drop-target': dropTarget === tag }"
          @dragover="onTagDragOver($event, tag)"
          @dragleave="onTagDragLeave(tag)"
          @drop="onTagDrop($event, tag)"
        >
          <button
            class="tag-item"
            :class="{ active: activeTag === tag, dragging: draggingFolder === tag }"
            draggable="true"
            @dragstart="startFolderDrag($event, tag)"
            @dragend="endFolderDrag"
            @click="selectTag(tag)"
          >
            <span class="tag-name">{{ tag }}</span>
            <span class="tag-count">{{ count }}</span>
          </button>
          <button
            class="tag-add"
            type="button"
            title="在此文件夹新建文章"
            @click.stop="newNoteIn(tag)"
          >+</button>
          <button
            v-if="hasFolder(tag)"
            class="tag-more"
            type="button"
            title="文件夹操作"
            @click.stop="toggleFolderMenu(tag, $event)"
          >⋯</button>
        </div>
        <div
          v-for="name in folderOnly"
          :key="name"
          class="tag-row"
          :class="{ 'drop-target': dropTarget === name }"
          @dragover="onTagDragOver($event, name)"
          @dragleave="onTagDragLeave(name)"
          @drop="onTagDrop($event, name)"
        >
          <button
            class="tag-item"
            :class="{ active: activeTag === name, dragging: draggingFolder === name }"
            draggable="true"
            @dragstart="startFolderDrag($event, name)"
            @dragend="endFolderDrag"
            @click="selectTag(name)"
          >
            <span class="tag-name">{{ name }}</span>
            <span class="tag-count">0</span>
          </button>
          <button
            class="tag-add"
            type="button"
            title="在此文件夹新建文章"
            @click.stop="newNoteIn(name)"
          >+</button>
          <button
            class="tag-more"
            type="button"
            title="文件夹操作"
            @click.stop="toggleFolderMenu(name, $event)"
          >⋯</button>
        </div>
        <div
          v-if="untaggedCount > 0"
          class="tag-row"
          :class="{ 'drop-target': dropTarget === UNTAGGED }"
          @dragover="onTagDragOver($event, UNTAGGED)"
          @dragleave="onTagDragLeave(UNTAGGED)"
          @drop="onTagDrop($event, UNTAGGED)"
        >
          <button
            class="tag-item"
            :class="{ active: activeTag === UNTAGGED }"
            @click="selectTag(UNTAGGED)"
          >
            <span class="tag-name">未打标签</span>
            <span class="tag-count">{{ untaggedCount }}</span>
          </button>
          <button
            class="tag-add"
            type="button"
            title="新建无标签文章"
            @click.stop="newNoteIn(UNTAGGED)"
          >+</button>
          <button
            v-if="hasFolder(UNTAGGED)"
            class="tag-more"
            type="button"
            title="文件夹操作"
            @click.stop="toggleFolderMenu(UNTAGGED, $event)"
          >⋯</button>
        </div>
        <p v-if="tags.length === 0" class="hint">还没有标签</p>
      </aside>

      <aside class="note-list">
        <p v-if="loading" class="hint">加载中…</p>
        <p v-else-if="filteredNotes.length === 0" class="hint">没有文章</p>
        <div
          v-for="note in filteredNotes"
          :key="note.path"
          class="note-row"
          :class="{ active: editingPath === note.path, dragging: draggingNote?.path === note.path }"
        >
          <button
            class="note-item"
            draggable="true"
            @dragstart="startNoteDrag($event, note)"
            @dragend="endNoteDrag"
            @click="open(note)"
          >
            <span class="note-title">{{ note.title }}</span>
            <span class="note-date">{{ note.date }}</span>
            <span v-if="note.tags.length" class="note-tags">{{ note.tags.join(" · ") }}</span>
          </button>
          <button
            class="note-more"
            type="button"
            title="文章操作"
            @click.stop="toggleNoteMenu(note, $event)"
          >⋯</button>
        </div>
      </aside>

      <section class="editor">
        <div class="grid">
          <label>
            <span>标题（同时作为文件名）</span>
            <input v-model="form.title" type="text" placeholder="文章标题" />
          </label>
          <label>
            <span>日期</span>
            <input v-model="form.date" type="date" />
          </label>
          <label class="tags-field">
            <span>标签（只能选已有的，第一个决定保存目录）</span>
            <div class="tag-picker">
              <span v-for="tag in tagsArray" :key="tag" class="tag-chip">
                {{ tag }}
                <button
                  type="button"
                  class="chip-remove"
                  title="移除标签"
                  @click="removeTag(tag)"
                >×</button>
              </span>
              <select v-model="tagPick" @change="addTag">
                <option value="">+ 选择标签</option>
                <option v-for="tag in availableTags" :key="tag" :value="tag">{{ tag }}</option>
              </select>
            </div>
          </label>
        </div>

        <div class="upload-bar">
          <span class="upload-hint">正文图片保存到 posts/Picture，用 ![[图片名.png]] 引用</span>
          <div class="upload-actions">
            <button class="btn" :disabled="uploading" @click="pickImages">
              {{ uploading ? "上传中…" : "上传图片" }}
            </button>
            <button class="btn" :disabled="uploading" @click="pickFolder">上传文件夹</button>
          </div>
          <input ref="imageInput" type="file" accept="image/*" multiple hidden @change="uploadImages" />
          <input ref="folderInput" type="file" multiple hidden @change="uploadImages" />
        </div>

        <div class="editor-tabs">
          <button class="tab" :class="{ active: !showPreview }" @click="showPreview = false">编辑</button>
          <button class="tab" :class="{ active: showPreview }" @click="togglePreview">预览</button>
          <span class="path">{{ editingPath || saveHint }}</span>
        </div>

        <textarea
          v-if="!showPreview"
          v-model="form.content"
          class="content-input"
          placeholder="正文支持 Markdown / Obsidian 语法；图片先点上方上传，再用 ![[图片名.png]] 引用"
        ></textarea>
        <div v-else class="preview post-content" v-html="previewHtml"></div>

        <div class="editor-footer">
          <button class="btn primary" :disabled="saving" @click="save">
            {{ saving ? "保存中…" : editingPath ? "保存修改" : "创建笔记" }}
          </button>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.notes {
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-height: 0;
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

.btn {
  padding: 7px 14px;
  border: 1px solid var(--border);
  border-radius: 8px;
  background: var(--card-bg);
  color: var(--text-secondary);
  font-size: 0.88rem;
  transition: all 0.15s;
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

.btn.primary:hover {
  opacity: 0.9;
}

.btn:disabled {
  opacity: 0.55;
  cursor: not-allowed;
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

.note-layout {
  display: grid;
  grid-template-columns: 176px 230px minmax(0, 1fr);
  gap: 16px;
  min-height: 0;
}

.tag-list {
  display: flex;
  flex-direction: column;
  gap: 3px;
  max-height: 68vh;
  overflow: auto;
  padding-right: 8px;
  border-right: 1px solid var(--border);
}

.tag-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  padding: 6px 9px;
  border: 1px solid transparent;
  border-radius: 7px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 0.85rem;
  text-align: left;
  transition: background 0.15s;
}

.tag-item:hover {
  background: var(--bg-secondary);
}

.tag-item.active {
  background: rgba(var(--accent-rgb), 0.12);
  border-color: rgba(var(--accent-rgb), 0.28);
  color: var(--accent);
}

.tag-item[draggable="true"] {
  cursor: grab;
}

.tag-item.dragging {
  opacity: 0.45;
  cursor: grabbing;
}

.tag-row {
  position: relative;
  display: flex;
  align-items: center;
  gap: 2px;
}

.tag-row .tag-item {
  flex: 1;
  min-width: 0;
}

.tag-more {
  flex-shrink: 0;
  width: 24px;
  height: 26px;
  padding: 0;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-tertiary);
  font-size: 0.95rem;
  line-height: 1;
  opacity: 0.45;
  transition: opacity 0.15s, background 0.15s, color 0.15s;
}

.tag-row:hover .tag-more,
.tag-more:focus-visible {
  opacity: 1;
}

.tag-more:hover,
.tag-more:focus-visible {
  background: rgba(var(--accent-rgb), 0.12);
  color: var(--accent);
}

.tag-add {
  flex-shrink: 0;
  width: 22px;
  height: 26px;
  padding: 0;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-tertiary);
  font-size: 1rem;
  line-height: 1;
  opacity: 0.45;
  transition: opacity 0.15s, background 0.15s, color 0.15s;
}

.tag-row:hover .tag-add,
.tag-add:focus-visible {
  opacity: 1;
}

.tag-add:hover,
.tag-add:focus-visible {
  background: rgba(var(--accent-rgb), 0.12);
  color: var(--accent);
}

.menu-backdrop {
  position: fixed;
  inset: 0;
  z-index: 60;
}

.folder-menu {
  position: fixed;
  z-index: 61;
  display: flex;
  flex-direction: column;
  min-width: 150px;
  padding: 4px;
  border: 1px solid var(--border);
  border-radius: 9px;
  background: var(--card-bg);
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.22);
}

.menu-item {
  padding: 8px 10px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 0.84rem;
  text-align: left;
}

.menu-item:hover {
  background: rgba(var(--accent-rgb), 0.1);
  color: var(--accent);
}

.menu-item.danger {
  color: #e5484d;
}

.menu-item.danger:hover {
  background: rgba(229, 72, 77, 0.1);
  color: #e5484d;
}

.menu-item.danger.confirming {
  background: #8f1d21;
  color: #fff;
}

.tag-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tag-count {
  flex-shrink: 0;
  font-size: 0.72rem;
  color: var(--text-tertiary);
}

.note-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-height: 68vh;
  overflow: auto;
  padding-right: 4px;
}

.note-row {
  display: flex;
  align-items: center;
  gap: 2px;
  border-radius: 8px;
}

.note-row .note-item {
  flex: 1;
  min-width: 0;
}

.note-item {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
  padding: 8px 10px;
  border: 1px solid transparent;
  border-radius: 8px;
  background: transparent;
  text-align: left;
  transition: background 0.15s;
}

.note-item:hover {
  background: var(--bg-secondary);
}

.note-row.active .note-item {
  background: rgba(var(--accent-rgb), 0.1);
  border-color: rgba(var(--accent-rgb), 0.25);
}

.note-item[draggable="true"] {
  cursor: grab;
}

.note-row.dragging .note-item {
  opacity: 0.45;
  cursor: grabbing;
}

.note-more {
  flex-shrink: 0;
  width: 24px;
  height: 26px;
  padding: 0;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-tertiary);
  font-size: 0.95rem;
  line-height: 1;
  opacity: 0.45;
  transition: opacity 0.15s, background 0.15s, color 0.15s;
}

.note-row:hover .note-more,
.note-more:focus-visible {
  opacity: 1;
}

.note-more:hover,
.note-more:focus-visible {
  background: rgba(var(--accent-rgb), 0.12);
  color: var(--accent);
}

.tag-row.drop-target {
  border-radius: 7px;
  outline: 1px dashed var(--accent);
  background: rgba(var(--accent-rgb), 0.14);
}

.note-title {
  font-size: 0.9rem;
  color: var(--text);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 100%;
}

.note-date {
  font-size: 0.75rem;
  color: var(--text-tertiary);
}

.note-tags {
  font-size: 0.72rem;
  color: var(--accent);
  opacity: 0.75;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 100%;
}

.editor {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-width: 0;
}

.grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}

.grid label {
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: 0.78rem;
  color: var(--text-tertiary);
}

input {
  height: 34px;
  padding: 0 10px;
  border: 1px solid var(--border);
  border-radius: 7px;
  background: var(--card-bg);
  color: var(--text);
  font-size: 0.9rem;
  outline: none;
}

input:focus {
  border-color: var(--accent);
}

select {
  height: 34px;
  padding: 0 8px;
  border: 1px solid var(--border);
  border-radius: 7px;
  background: var(--card-bg);
  color: var(--text);
  font-size: 0.85rem;
  outline: none;
}

select:focus {
  border-color: var(--accent);
}

.tags-field {
  grid-column: 1 / -1;
}

.tag-picker {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  min-height: 42px;
  padding: 6px 8px;
  border: 1px solid var(--border);
  border-radius: 7px;
  background: var(--card-bg);
}

.tag-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 8px;
  border-radius: 999px;
  background: rgba(var(--accent-rgb), 0.12);
  color: var(--accent);
  font-size: 0.8rem;
}

.chip-remove {
  padding: 0;
  border: none;
  background: transparent;
  color: inherit;
  font-size: 0.9rem;
  line-height: 1;
  opacity: 0.7;
}

.chip-remove:hover {
  opacity: 1;
}

.tag-picker select {
  flex: 1;
  min-width: 120px;
  height: 28px;
  padding: 0 4px;
  border: none;
  background: transparent;
  color: var(--text-secondary);
}

.upload-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 10px;
  border: 1px dashed var(--border);
  border-radius: 8px;
}

.upload-hint {
  font-size: 0.75rem;
  color: var(--text-tertiary);
}

.upload-actions {
  display: flex;
  flex-shrink: 0;
  gap: 6px;
}

.editor-tabs {
  display: flex;
  align-items: center;
  gap: 6px;
  border-bottom: 1px solid var(--border);
  padding-bottom: 8px;
}

.tab {
  padding: 5px 12px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-tertiary);
  font-size: 0.85rem;
}

.tab.active {
  background: rgba(var(--accent-rgb), 0.12);
  color: var(--accent);
}

.path {
  margin-left: auto;
  font-size: 0.75rem;
  color: var(--text-tertiary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.content-input {
  min-height: 320px;
  padding: 12px;
  border: 1px solid var(--border);
  border-radius: 8px;
  background: var(--card-bg);
  color: var(--text);
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 0.88rem;
  line-height: 1.6;
  resize: vertical;
  outline: none;
}

.content-input:focus {
  border-color: var(--accent);
}

.preview {
  min-height: 320px;
  padding: 12px 18px;
  border: 1px solid var(--border);
  border-radius: 8px;
  background: var(--card-bg);
  overflow: auto;
  line-height: 1.8;
  color: var(--text);
}

.preview :deep(h1),
.preview :deep(h2),
.preview :deep(h3) {
  margin: 0.9em 0 0.4em;
  line-height: 1.35;
}

.preview :deep(h1) { font-size: 1.5rem; }
.preview :deep(h2) { font-size: 1.25rem; }
.preview :deep(h3) { font-size: 1.08rem; }

.preview :deep(p) {
  margin: 0.6em 0;
}

.preview :deep(img) {
  max-width: 100%;
  border-radius: 8px;
}

.preview :deep(code) {
  padding: 2px 5px;
  border-radius: 4px;
  background: var(--code-inline-bg);
  font-size: 0.86em;
}

.preview :deep(pre) {
  padding: 12px;
  border-radius: 8px;
  background: var(--code-bg);
  overflow: auto;
}

.preview :deep(blockquote) {
  margin: 0.8em 0;
  padding-left: 12px;
  border-left: 3px solid var(--accent);
  color: var(--text-secondary);
}

.editor-footer {
  display: flex;
  gap: 8px;
}

@media (max-width: 900px) {
  .note-layout {
    grid-template-columns: 1fr;
  }
  .tag-list {
    flex-direction: row;
    flex-wrap: wrap;
    max-height: none;
    padding-right: 0;
    border-right: none;
  }
  .tag-item {
    border-color: var(--border);
  }
  .note-list {
    max-height: none;
  }
  .note-row {
    width: 100%;
  }
  .grid {
    grid-template-columns: 1fr;
  }
}
</style>
