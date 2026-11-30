<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from '@/composables/useI18n'
import { formatDateTime } from '@/utils/format'
import { icons } from '@/utils/icons'
import type { UpdateInfo } from '@/api'

const props = defineProps<{ update: UpdateInfo | null; checking: boolean; consoleVersion: string }>()
const emit = defineEmits<{ refresh: [] }>()

const { t } = useI18n()
const showNotes = ref(false)

const hasUpdate = computed(() => !!props.update?.hasUpdate)
const current = computed(() => props.update?.current || props.consoleVersion || '—')
const latest = computed(() => props.update?.latest || '—')
const notes = computed(() => (props.update?.notes || '').trim())
const checkedAt = computed(() => (props.update?.checkedAt ? formatDateTime(props.update.checkedAt) : ''))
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
        <span class="font-mono text-sm font-semibold text-ink dark:text-white">{{ current }}</span>
      </div>
      <div class="flex items-baseline gap-1.5">
        <span class="text-[11px] text-ink-soft">{{ t('overview_latest_version') }}</span>
        <span class="font-mono text-sm font-semibold" :class="hasUpdate ? 'text-brand' : 'text-ink dark:text-white'">{{ latest }}</span>
      </div>
      <span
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

    <div v-if="hasUpdate" class="flex flex-wrap items-center gap-2 mt-3">
      <a
        v-if="update?.url"
        :href="update.url"
        target="_blank"
        rel="noopener noreferrer"
        class="g-btn-secondary h-8 px-3 text-xs inline-flex items-center gap-1.5">
        {{ t('overview_view_release') }}
        <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" class="w-3.5 h-3.5" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/><polyline points="15 3 21 3 21 9"/><line x1="10" x2="21" y1="14" y2="3"/></svg>
      </a>
      <button v-if="notes" class="g-btn-ghost h-8 px-2 text-xs" @click="showNotes = !showNotes">
        {{ showNotes ? t('common_collapse') : t('overview_release_notes') }}
      </button>
    </div>

    <!-- 更新内容：默认折叠，避免版本卡片被一大段 Markdown 撑爆 -->
    <div v-if="showNotes && notes" class="mt-3 rounded-lg bg-black/[0.03] dark:bg-white/[0.05] p-3">
      <pre class="text-[11px] leading-5 whitespace-pre-wrap break-words text-ink-soft font-sans m-0 max-h-64 overflow-auto select-text">{{ notes }}</pre>
    </div>
  </section>
</template>
