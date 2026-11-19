<script setup lang="ts">
import { ref } from "vue";
import type { TreeNode } from "../../lib/adminApi";

defineOptions({ name: "CategoryTree" });

const props = defineProps<{
  nodes: TreeNode[];
  selected: string;
}>();

const emit = defineEmits<{
  select: [path: string];
  /** 把图片拖到分类上 */
  drop: [path: string];
  /** 同级分类拖动排序：parent + 新的名称顺序 */
  reorder: [payload: { parent: string; order: string[] }];
  /** 点击分类行右侧「⋯」 */
  menu: [payload: { node: TreeNode; event: MouseEvent }];
}>();

/** 拖动分类时使用的自定义类型，用来和图片拖拽区分 */
const CATEGORY_MIME = "application/x-gallery-category";

const dragOver = ref("");
const dragPath = ref("");

function parentOf(rel: string) {
  const index = rel.lastIndexOf("/");
  return index < 0 ? "" : rel.slice(0, index);
}

function nameOf(rel: string) {
  return rel.slice(rel.lastIndexOf("/") + 1);
}

function isCategoryDrag(event: DragEvent) {
  return Boolean(event.dataTransfer?.types.includes(CATEGORY_MIME));
}

function startDrag(event: DragEvent, node: TreeNode) {
  dragPath.value = node.path;
  event.dataTransfer?.setData(CATEGORY_MIME, node.path);
  event.dataTransfer?.setData("text/plain", node.path);
  if (event.dataTransfer) event.dataTransfer.effectAllowed = "move";
}

function endDrag() {
  dragPath.value = "";
  dragOver.value = "";
}

function onDragOver(event: DragEvent, node: TreeNode) {
  if (isCategoryDrag(event)) {
    // 分类只能在同一父级下调整顺序
    const from = dragPath.value;
    if (!from || from === node.path || parentOf(from) !== parentOf(node.path)) return;
    event.preventDefault();
    if (event.dataTransfer) event.dataTransfer.dropEffect = "move";
    dragOver.value = node.path;
    return;
  }
  // 图片拖拽：任意分类都可以作为目标
  event.preventDefault();
  if (event.dataTransfer) event.dataTransfer.dropEffect = "move";
}

function onDragLeave(node: TreeNode) {
  if (dragOver.value === node.path) dragOver.value = "";
}

function onDrop(event: DragEvent, node: TreeNode) {
  event.preventDefault();
  dragOver.value = "";
  if (isCategoryDrag(event)) {
    const from = dragPath.value;
    dragPath.value = "";
    if (!from || from === node.path || parentOf(from) !== parentOf(node.path)) return;
    const order = props.nodes.map((item) => item.name).filter((name) => name !== nameOf(from));
    const index = order.indexOf(node.name);
    order.splice(index, 0, nameOf(from));
    emit("reorder", { parent: parentOf(node.path), order });
    return;
  }
  emit("drop", node.path);
}
</script>

<template>
  <ul class="tree">
    <li v-for="node in nodes" :key="node.path">
      <div class="tree-row">
        <button
          type="button"
          class="tree-item"
          :class="{
            active: selected === node.path,
            'drag-over': dragOver === node.path,
            dragging: dragPath === node.path,
          }"
          draggable="true"
          @dragstart="startDrag($event, node)"
          @dragend="endDrag"
          @click="emit('select', node.path)"
          @dragover="onDragOver($event, node)"
          @dragleave="onDragLeave(node)"
          @drop="onDrop($event, node)"
        >
          <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7z" />
          </svg>
          <span class="tree-name">{{ node.name }}</span>
          <span class="tree-count">{{ node.count }}</span>
        </button>
        <button
          class="tree-more"
          type="button"
          title="分类操作"
          @click.stop="emit('menu', { node, event: $event })"
        >⋯</button>
      </div>
      <CategoryTree
        v-if="node.children?.length"
        :nodes="node.children"
        :selected="selected"
        @select="emit('select', $event)"
        @drop="emit('drop', $event)"
        @reorder="emit('reorder', $event)"
        @menu="emit('menu', $event)"
      />
    </li>
  </ul>
</template>

<style scoped>
.tree {
  list-style: none;
  margin: 0;
  padding: 0 0 0 8px;
}

.tree .tree {
  padding-left: 14px;
  border-left: 1px solid var(--border);
  margin-left: 14px;
}

li {
  margin: 2px 0;
}

.tree-row {
  display: flex;
  align-items: center;
  gap: 2px;
}

.tree-item {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 1;
  min-width: 0;
  padding: 6px 10px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 0.9rem;
  text-align: left;
  cursor: grab;
  transition: background 0.15s, color 0.15s;
}

.tree-item:hover {
  background: rgba(var(--accent-rgb), 0.08);
  color: var(--accent);
}

.tree-item.active {
  background: rgba(var(--accent-rgb), 0.14);
  color: var(--accent);
  font-weight: 600;
}

.tree-item.dragging {
  opacity: 0.45;
  cursor: grabbing;
}

.tree-item.drag-over {
  background: rgba(var(--accent-rgb), 0.18);
  outline: 1px dashed var(--accent);
  color: var(--accent);
}

.tree-item svg {
  flex-shrink: 0;
  opacity: 0.7;
}

.tree-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tree-count {
  flex-shrink: 0;
  font-size: 0.72rem;
  font-weight: 400;
  color: var(--text-tertiary);
}

.tree-more {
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

.tree-row:hover .tree-more,
.tree-more:focus-visible {
  opacity: 1;
}

.tree-more:hover,
.tree-more:focus-visible {
  background: rgba(var(--accent-rgb), 0.12);
  color: var(--accent);
}
</style>
