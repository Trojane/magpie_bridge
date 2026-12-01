<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from '@/composables/useI18n'
import type { MagpieStatus, UpdateInfo } from '@/api'
import VersionDialog from '@/components/overview/VersionDialog.vue'

const props = defineProps<{ status: MagpieStatus | null; update: UpdateInfo | null; checking: boolean }>()
const emit = defineEmits<{ refresh: []; changed: [] }>()

const { t } = useI18n()
const dialogVisible = ref(false)
const initialInstall = ref('')

const running = computed(() => !!props.status?.running)
// 当前版本只取「正在运行的 magpie 的版本」：未运行时显示「未运行」，
// 不能拿控制台自己的版本号顶替。
const current = computed(() => (running.value ? props.status?.version || t('version_unknown') : t('version_not_running')))
const hasUpdate = computed(() => !!props.update?.hasUpdate)

function openManage(version = '') {
  initialInstall.value = version
  dialogVisible.value = true
}

function onChanged() {
  emit('changed')
}
</script>

<template>
  <section class="g-card g-card-hover p-5 flex flex-col">
    <h2 class="font-display text-base font-semibold text-ink dark:text-white">{{ t('overview_version_card') }}</h2>
    <p class="text-xs text-ink-faint dark:text-[#8A8A92] mt-1 mb-3">{{ t('overview_version_hint') }}</p>

    <div class="divide-y divide-line dark:divide-[#2A2A32]">
      <div class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 py-2.5">
        <span class="text-xs text-ink-soft dark:text-[#A6A6AD]">{{ t('overview_magpie_version') }}</span>
        <div class="flex items-center gap-3 min-w-0">
          <!-- 版本号即入口：点开就是版本列表（下载 / 切换 / 停用 / 删除） -->
          <button
            class="relative min-w-0 text-left font-mono text-sm font-semibold text-ink dark:text-white underline underline-offset-4 decoration-ink-soft/50 dark:decoration-[#A6A6AD]/50"
            :title="current"
            @click="openManage()">
            <span class="block truncate">{{ current }}</span>
            <span v-if="hasUpdate" class="absolute -top-1.5 -right-2.5 h-2.5 w-2.5 rounded-full bg-[#EF4444] shadow"></span>
          </button>
          <!-- 检查更新：与版本号同一行，图标按钮，不占正文 -->
          <button
            type="button"
            class="flex-shrink-0 text-ink-soft dark:text-[#A6A6AD] hover:text-brand dark:hover:text-brand transition-colors disabled:opacity-50"
            :title="t('overview_check_update')"
            :aria-label="t('overview_check_update')"
            :disabled="checking"
            @click="emit('refresh')">
            <svg
              :class="checking ? 'animate-spin' : ''"
              class="h-4 w-4"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2"
              stroke-linecap="round"
              stroke-linejoin="round"
            ><path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8" /><path d="M21 3v5h-5" /></svg>
          </button>
        </div>
      </div>
    </div>

    <VersionDialog v-model:visible="dialogVisible" :initial-install="initialInstall" @changed="onChanged" />
  </section>
</template>
