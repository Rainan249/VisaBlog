<script setup lang="ts">
import { useRoute } from "vue-router";
import NavBar from "./components/NavBar.vue";
import CustomCursor from "./components/CustomCursor.vue";
import TopProgress from "./components/TopProgress.vue";
import ClickRipple from "./components/ClickRipple.vue";

const route = useRoute();

// 后台保存笔记后只刷新前台文章页，后台编辑状态不丢
if (import.meta.hot) {
  import.meta.hot.on("post:update", () => {
    if (route.name !== "admin") window.location.reload();
  });
  // 后台拖动文件夹排序后，前台标签行要跟着变
  import.meta.hot.on("folder:update", () => {
    if (route.name !== "admin") window.location.reload();
  });
}
</script>

<template>
  <TopProgress />
  <CustomCursor v-if="route.name !== 'admin'" />
  <ClickRipple v-if="route.name !== 'admin'" />
  <NavBar v-if="route.name !== 'post' && route.name !== 'admin'" />
  <router-view />
</template>
