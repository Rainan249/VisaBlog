import { onMounted, onUnmounted, ref } from "vue";

/** 站点上线时间（关于页的运行时长从它算起） */
export const SITE_START_DATE = "2026-07-16T14:30:00";

function formatUptime(): string {
  const diff = Date.now() - new Date(SITE_START_DATE).getTime();
  const days = Math.floor(diff / 86_400_000);
  const hours = Math.floor((diff % 86_400_000) / 3_600_000);
  const minutes = Math.floor((diff % 3_600_000) / 60_000);
  const seconds = Math.floor((diff % 60_000) / 1000);
  return `已运行 ${days} 天 ${hours} 小时 ${minutes} 分 ${seconds} 秒`;
}

/** 每秒刷新的站点运行时长；组件卸载时自动清理定时器 */
export function useUptime() {
  const timeText = ref(formatUptime());
  let timer: ReturnType<typeof setInterval> | null = null;

  onMounted(() => {
    timeText.value = formatUptime();
    timer = setInterval(() => {
      timeText.value = formatUptime();
    }, 1000);
  });

  onUnmounted(() => {
    if (timer) clearInterval(timer);
  });

  return { timeText };
}
