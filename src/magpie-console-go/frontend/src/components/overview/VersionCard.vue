<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from '@/composables/useI18n'
import { formatDateTime } from '@/utils/format'
import { icons } from '@/utils/icons'
import type { MagpieStatus, UpdateInfo } from '@/api'
import VersionDialog from '@/components/overview/VersionDialog.vue'

const props = defineProps<{ status: MagpieStatus | null; update: UpdateInfo | null; checking: boolean }>()
const emit = defineEmits<{ refresh: []; changed: [] }>()

const { t } = useI18n()
const showNotes = ref(false)
const dialogVisible = ref(false)
const initialInstall = ref('')

const running = computed(() => !!props.status?.running)
const hasUpdate = computed(() => !!props.update?.hasUpdate)
// 当前版本只取「正在运行的 magpie 的版本」：未安装/未运行时显示「未运行」，
// 不能拿控制台自己的版本号顶替（那正是 0.0.2 时被吐槽的错位）。
const current = computed(() => (running.value ? props.status?.version || t('version_unknown') : t('version_not_running')))
const latest = computed(() => props.update?.latest || t('version_unknown'))
const notes = computed(() => (props.update?.notes || '').trim())
const checkedAt = computed(() => (props.update?.checkedAt ? formatDateTime(props.update.checkedAt) : ''))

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
    <div class="flex items-start justify-between gap-3 mb-3">
      <h2 class="font-display text-base font-semibold text-ink dark:text-white">{{ t('overview_version_card') }}</h2>
      <button
        class="g-btn-ghost h-7 px-2 text-[11px] flex items-center gap-1"
        :disabled="checking"
        @click="emit('refresh')">
        <span class="w-3.5 h-3.5 inline-block" :class="checking ? 'animate-spin' : ''" v-html="icons.refresh"></span>
        {{ t('overview_check_update') }}
      </button>
    </div>

    <!-- 当前 / 最新：两个数字并排，避免「大片空白」 -->
    <div class="flex flex-wrap items-baseline gap-x-4 gap-y-1">
      <div class="flex items-baseline gap-1.5">
        <span class="text-[11px] text-ink-soft">{{ t('overview_current_version') }}</span>
        <span
          class="font-mono text-sm font-semibold"
          :class="running ? 'text-ink dark:text-white' : 'text-ink-faint'">{{ current }}</span>
      </div>
      <div class="flex items-baseline gap-1.5">
        <span class="text-[11px] text-ink-soft">{{ t('overview_latest_version') }}</span>
        <span class="font-mono text-sm font-semibold" :class="hasUpdate ? 'text-brand' : 'text-ink dark:text-white'">{{ latest }}</span>
      </div>
      <span
        v-if="update"
        class="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] font-medium"
        :class="hasUpdate ? 'bg-brand/10 text-brand' : 'bg-success/10 text-success-ink'">
        {{ hasUpdate ? t('overview_has_update') : t('overview_up_to_date') }}
      </span>
    </div>

    <p v-if="update?.error" class="text-[11px] text-danger-ink mt-2 break-all">
      {{ t('overview_update_error', { error: update.error }) }}
    </p>
    <p v-else-if="checkedAt" class="text-[11px] text-ink-faint mt-2">
      {{ t('overview_checked_at', { time: checkedAt }) }}
      <span v-if="update?.published"> · {{ t('overview_published_at', { time: formatDateTime(update.published) }) }}</span>
    </p>

    <div class="flex flex-wrap items-center gap-2 mt-3">
      <button class="g-btn-secondary h-8 px-3 text-xs inline-flex items-center gap-1.5" @click="openManage()">
        <span class="w-3.5 h-3.5 inline-block" v-html="icons.server"></span>
        {{ t('version_manage') }}
      </button>
      <button
        v-if="hasUpdate && update?.latest"
        class="g-btn-primary h-8 px-3 text-xs"
        @click="openManage(update.latest)">
        {{ t('version_update_to', { version: update.latest }) }}
      </button>
      <a
        v-if="hasUpdate && update?.url"
        :href="update.url"
        target="_blank"
        rel="noopener noreferrer"
        class="g-btn-ghost h-8 px-2 text-xs inline-flex items-center gap-1.5">
        {{ t('overview_view_release') }}
        <span class="w-3 h-3 inline-block" v-html="icons.external"></span>
      </a>
      <button v-if="hasUpdate && notes" class="g-btn-ghost h-8 px-2 text-xs" @click="showNotes = !showNotes">
        {{ showNotes ? t('common_collapse') : t('overview_release_notes') }}
      </button>
    </div>

    <!-- 更新内容：默认折叠，避免版本卡片被一大段 Markdown 撑爆 -->
    <div v-if="showNotes && notes" class="mt-3 rounded-lg bg-black/[0.03] dark:bg-white/[0.05] p-3">
      <pre class="text-[11px] leading-5 whitespace-pre-wrap break-words text-ink-soft font-sans m-0 max-h-64 overflow-auto select-text">{{ notes }}</pre>
    </div>

    <VersionDialog v-model:visible="dialogVisible" :initial-install="initialInstall" @changed="onChanged" />
  </section>
</template>
