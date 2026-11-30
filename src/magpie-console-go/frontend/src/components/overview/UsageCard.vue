<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from '@/composables/useI18n'
import { formatDateTime } from '@/utils/format'
import { icons } from '@/utils/icons'
import { api, type Usage, type RequestRow } from '@/api'

const props = defineProps<{ usage: Usage | null }>()
const { t } = useI18n()

const period = ref<'7d' | '30d'>('30d')
const local = ref<Usage | null>(null)
const rows = ref<RequestRow[]>([])
const loading = ref(false)
const showRequests = ref(false)

// 概览首屏已经带了 30d 的用量，切到 7d 才需要自己再取一次。
watch(
  () => props.usage,
  (u) => {
    if (u && period.value === '30d') local.value = u
  },
  { immediate: true }
)

const usage = computed(() => (period.value === '30d' ? (props.usage ?? local.value) : local.value))

async function setPeriod(p: '7d' | '30d') {
  if (period.value === p) return
  period.value = p
  if (p === '7d') await loadUsage('7d')
}

async function loadUsage(p: '7d' | '30d') {
  loading.value = true
  try {
    local.value = await api.usage(p)
  } catch {
    local.value = null
  } finally {
    loading.value = false
  }
}

async function toggleRequests() {
  showRequests.value = !showRequests.value
  if (showRequests.value && !rows.value.length) {
    loading.value = true
    try {
      const r = await api.requests(12)
      rows.value = r.rows ?? []
    } catch {
      rows.value = []
    } finally {
      loading.value = false
    }
  }
}

function num(n: number | undefined): string {
  if (!Number.isFinite(n ?? NaN)) return '—'
  const v = n as number
  if (Math.abs(v) >= 1e9) return (v / 1e9).toFixed(2) + 'B'
  if (Math.abs(v) >= 1e6) return (v / 1e6).toFixed(2) + 'M'
  if (Math.abs(v) >= 1e4) return (v / 1e3).toFixed(1) + 'K'
  return String(v)
}

function ms(n: number | undefined): string {
  if (!Number.isFinite(n ?? NaN) || (n as number) <= 0) return '—'
  const v = n as number
  return v >= 1000 ? (v / 1000).toFixed(1) + 's' : Math.round(v) + 'ms'
}

// 平均首字延迟：后端给的是「总量 / 次数」，这里自己算，避免除零。
const avgTTFT = computed(() => {
  const u = usage.value
  if (!u || !u.decode_n) return 0
  return u.ttft_ms / u.decode_n
})

function costText(u: Usage | null): string {
  if (!u) return '—'
  if (u.credits > 0) return u.credits.toFixed(1)
  return '$' + (u.cost || 0).toFixed(2)
}

function statusClass(code: number): string {
  if (code >= 200 && code < 300) return 'text-success-ink'
  if (code >= 400 && code < 500) return 'text-warning-ink'
  return 'text-danger-ink'
}
</script>

<template>
  <section class="g-card g-card-hover p-5 flex flex-col">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div class="flex items-center gap-2">
        <span class="w-4 h-4 inline-block text-brand" v-html="icons.chart"></span>
        <h2 class="font-display text-base font-semibold text-ink dark:text-white">{{ t('overview_usage') }}</h2>
      </div>
      <div class="flex items-center gap-1 p-0.5 rounded-lg bg-black/[0.04] dark:bg-white/[0.06]">
        <button
          class="px-2 h-6 rounded-md text-[11px] font-medium transition-colors"
          :class="period === '7d' ? 'bg-surface dark:bg-[#16161B] text-ink dark:text-white shadow-sm' : 'text-ink-soft'"
          @click="setPeriod('7d')">{{ t('overview_period_7d') }}</button>
        <button
          class="px-2 h-6 rounded-md text-[11px] font-medium transition-colors"
          :class="period === '30d' ? 'bg-surface dark:bg-[#16161B] text-ink dark:text-white shadow-sm' : 'text-ink-soft'"
          @click="setPeriod('30d')">{{ t('overview_period_30d') }}</button>
      </div>
    </div>

    <div class="grid grid-cols-2 sm:grid-cols-4 gap-3 mt-4">
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft">{{ t('overview_calls') }}</div>
        <div class="font-mono text-sm font-semibold text-ink dark:text-white">{{ num(usage?.calls) }}</div>
      </div>
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft">{{ t('overview_errors') }}</div>
        <div class="font-mono text-sm font-semibold" :class="(usage?.errors ?? 0) > 0 ? 'text-danger-ink' : 'text-ink dark:text-white'">
          {{ num(usage?.errors) }}
        </div>
      </div>
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft">{{ t('overview_credits') }}</div>
        <div class="font-mono text-sm font-semibold text-ink dark:text-white">{{ costText(usage) }}</div>
      </div>
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft">{{ t('overview_cost') }}</div>
        <div class="font-mono text-sm font-semibold text-ink dark:text-white">${{ (usage?.cost ?? 0).toFixed(2) }}</div>
      </div>
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft">{{ t('overview_input_tokens') }}</div>
        <div class="font-mono text-sm font-semibold text-ink dark:text-white">{{ num(usage?.input) }}</div>
      </div>
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft">{{ t('overview_output_tokens') }}</div>
        <div class="font-mono text-sm font-semibold text-ink dark:text-white">{{ num(usage?.output) }}</div>
      </div>
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft">{{ t('overview_ttft') }}</div>
        <div class="font-mono text-sm font-semibold text-ink dark:text-white">{{ ms(avgTTFT) }}</div>
      </div>
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft">{{ t('overview_cache_read') }}</div>
        <div class="font-mono text-sm font-semibold text-ink dark:text-white">{{ num(usage?.cache_read) }}</div>
      </div>
    </div>

    <!-- 最近请求：默认收起，点开才拉一次（概览首屏不必为它付一次请求） -->
    <button class="mt-3 self-start text-xs font-medium text-brand hover:underline" @click="toggleRequests">
      {{ showRequests ? t('common_collapse') : t('overview_requests') }}
    </button>

    <div v-if="showRequests" class="mt-3 -mx-1 overflow-x-auto">
      <p v-if="loading && !rows.length" class="text-xs text-ink-faint py-3 text-center">{{ t('common_loading') }}</p>
      <p v-else-if="!rows.length" class="text-xs text-ink-faint py-3 text-center">{{ t('overview_requests_empty') }}</p>
      <table v-else class="w-full text-[11px]">
        <thead>
          <tr class="text-ink-faint text-left">
            <th class="font-medium px-1 py-1.5 whitespace-nowrap">{{ t('overview_col_time') }}</th>
            <th class="font-medium px-1 py-1.5 whitespace-nowrap">{{ t('overview_col_agent') }}</th>
            <th class="font-medium px-1 py-1.5 whitespace-nowrap">{{ t('overview_col_model') }}</th>
            <th class="font-medium px-1 py-1.5 whitespace-nowrap text-right">{{ t('overview_col_status') }}</th>
            <th class="font-medium px-1 py-1.5 whitespace-nowrap text-right">{{ t('overview_col_duration') }}</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-line dark:divide-[#2A2A32]">
          <tr v-for="r in rows" :key="r.route_id">
            <td class="px-1 py-1.5 font-mono text-ink-soft whitespace-nowrap">{{ formatDateTime(r.t).slice(5) }}</td>
            <td class="px-1 py-1.5 text-ink dark:text-[#EDEDF0] whitespace-nowrap max-w-[8rem] truncate" :title="r.agentName || r.agent">
              {{ r.agentName || r.agent || '—' }}
            </td>
            <td class="px-1 py-1.5 font-mono text-ink-soft whitespace-nowrap max-w-[12rem] truncate" :title="r.req || r.model">
              {{ r.req || r.model }}
            </td>
            <td class="px-1 py-1.5 font-mono text-right whitespace-nowrap" :class="statusClass(r.status)">{{ r.status }}</td>
            <td class="px-1 py-1.5 font-mono text-right text-ink-soft whitespace-nowrap">{{ ms(r.ms) }}</td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>
