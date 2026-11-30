<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from '@/composables/useI18n'
import { formatDateTime } from '@/utils/format'
import { icons } from '@/utils/icons'
import type { Quota, QuotaWindow } from '@/api'

const props = defineProps<{ quotas: Quota[] }>()
const { t } = useI18n()

// 只展示有窗口数据的额度（balance 类 provider 的 windows 常为空，展示出来只是噪声）
const list = computed(() => (props.quotas || []).filter((q) => q.windows && q.windows.length > 0))

// magpie 的 window 里 remaining 是「剩余百分比」（0–100），used / limit 是 credits 绝对值，
// display 是给人和看的「已用 / 总量」。三者并不总是自洽，进度条以 remaining 为准。
function pct(w: QuotaWindow): number {
  if (Number.isFinite(w.remaining) && w.remaining >= 0 && w.remaining <= 100) {
    return Math.max(0, Math.min(100, w.remaining))
  }
  if ((w.limit ?? 0) > 0) {
    return Math.max(0, Math.min(100, 100 - ((w.used ?? 0) / w.limit) * 100))
  }
  return 0
}

function barClass(w: QuotaWindow): string {
  const p = pct(w)
  if (p <= 10) return 'bg-danger-ink'
  if (p <= 30) return 'bg-warning-ink'
  return 'bg-brand'
}

function amountText(w: QuotaWindow): string {
  if (w.display) return w.display
  if ((w.limit ?? 0) > 0) {
    const used = Number.isFinite(w.used) ? Math.round((w.used ?? 0) * 100) / 100 : 0
    return `${used} / ${w.limit}${w.unit ? ' ' + w.unit : ''}`
  }
  if (Number.isFinite(w.remaining)) return `${Math.round(w.remaining)}%`
  return '—'
}

function leftText(w: QuotaWindow): string {
  return t('overview_quota_left').replace('{pct}', String(Math.round(pct(w) * 10) / 10))
}
</script>

<template>
  <section class="g-card g-card-hover p-5 flex flex-col">
    <div class="flex items-center gap-2">
      <span class="w-4 h-4 inline-block text-brand" v-html="icons.activity"></span>
      <h2 class="font-display text-base font-semibold text-ink dark:text-white">{{ t('overview_quotas') }}</h2>
    </div>

    <p v-if="!list.length" class="text-xs text-ink-faint py-6 text-center">{{ t('overview_quotas_empty') }}</p>

    <ul v-else class="mt-4 flex flex-col gap-4">
      <li v-for="q in list" :key="q.provider + q.name" class="flex flex-col gap-2">
        <div class="flex items-baseline justify-between gap-2">
          <span class="text-sm font-medium text-ink dark:text-white truncate">{{ q.name || q.provider }}</span>
          <span class="text-[11px] text-ink-faint font-mono shrink-0">{{ q.plan || q.kind }}</span>
        </div>

        <div v-for="w in q.windows" :key="w.name" class="flex flex-col gap-1">
          <div class="flex items-baseline justify-between gap-2 text-[11px]">
            <span class="text-ink-soft truncate">{{ w.name }}</span>
            <span class="font-mono text-ink dark:text-[#EDEDF0] shrink-0">{{ amountText(w) }}</span>
          </div>
          <div class="h-1.5 rounded-full bg-black/[0.06] dark:bg-white/[0.08] overflow-hidden">
            <div class="h-full rounded-full transition-all" :class="barClass(w)" :style="{ width: pct(w) + '%' }"></div>
          </div>
          <div class="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[10px] text-ink-faint">
            <span class="font-mono">{{ leftText(w) }}</span>
            <span v-if="w.resetsAt">{{ t('overview_quota_reset') }} {{ formatDateTime(w.resetsAt) }}</span>
            <span v-if="w.runsOutAt" class="text-warning-ink">{{ t('overview_quota_runs_out') }} {{ formatDateTime(w.runsOutAt) }}</span>
          </div>
        </div>
      </li>
    </ul>
  </section>
</template>
