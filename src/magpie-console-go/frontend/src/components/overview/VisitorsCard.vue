<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from '@/composables/useI18n'
import { formatDateTime } from '@/utils/format'
import { icons } from '@/utils/icons'
import type { Visitor } from '@/api'

const props = defineProps<{ visitors: Visitor[]; loading: boolean; deletingId: string | null }>()
const emit = defineEmits<{ remove: [id: string] }>()

const { t } = useI18n()

// 默认只展示最近 2 条，其余折叠 —— 概览页要一眼看完，访问记录不是主角。
// 卡片**不做内部滚动**：高度随内容走，滚动交给整页（用户明确要求过的行为）。
const COLLAPSED_COUNT = 2
const expanded = ref(false)

// 排序：最近访问倒序；同一时间按 IP 兜底，保证列表不会因 Map 顺序抖动而跳动。
const sorted = computed(() =>
  [...props.visitors].sort((a, b) => {
    const ta = Date.parse(a.lastAccess) || 0
    const tb = Date.parse(b.lastAccess) || 0
    if (tb !== ta) return tb - ta
    return a.ip.localeCompare(b.ip, undefined, { numeric: true })
  })
)
const visible = computed(() => (expanded.value ? sorted.value : sorted.value.slice(0, COLLAPSED_COUNT)))
const hiddenCount = computed(() => Math.max(0, sorted.value.length - COLLAPSED_COUNT))

// 条数掉到 2 条以内时强制收起，避免留下一个「收起」按钮但没东西可收。
watch(
  () => sorted.value.length,
  (n) => {
    if (n <= COLLAPSED_COUNT) expanded.value = false
  }
)
</script>

<template>
  <section class="g-card g-card-hover p-5 flex flex-col">
    <div class="flex items-start justify-between gap-3">
      <div>
        <h2 class="font-display text-base font-semibold text-ink dark:text-white">{{ t('overview_visitors') }}</h2>
        <p class="text-xs text-ink-faint mt-1">{{ t('overview_visitors_sub') }}</p>
      </div>
      <span class="text-[11px] text-ink-faint font-mono shrink-0">{{ sorted.length }}/10</span>
    </div>

    <p v-if="loading && !sorted.length" class="text-xs text-ink-faint py-6 text-center">{{ t('common_loading') }}</p>
    <p v-else-if="!sorted.length" class="text-xs text-ink-faint py-6 text-center">{{ t('overview_visitors_empty') }}</p>

    <ul v-else class="mt-4 flex flex-col divide-y divide-line dark:divide-[#2A2A32]">
      <li v-for="v in visible" :key="v.id" class="py-3 first:pt-0 last:pb-0 flex items-start gap-3">
        <span class="w-8 h-8 rounded-lg bg-black/[0.04] dark:bg-white/[0.06] flex items-center justify-center shrink-0 text-ink-soft">
          <span class="w-4 h-4 inline-block" v-html="icons.user"></span>
        </span>

        <div class="min-w-0 flex-1">
          <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span class="font-mono text-sm text-ink dark:text-white truncate">{{ v.ip }}</span>
            <span v-if="v.self" class="px-1.5 py-0.5 rounded-full text-[10px] font-medium bg-brand/10 text-brand">
              {{ t('overview_visitor_self') }}
            </span>
          </div>
          <p class="text-[11px] text-ink-faint truncate mt-0.5" :title="v.userAgent">{{ v.userAgent || t('common_unknown') }}</p>
          <p class="text-[11px] text-ink-faint mt-0.5">
            {{ t('overview_visitor_last') }} <span class="font-mono">{{ formatDateTime(v.lastAccess) }}</span>
            · {{ t('overview_visitor_count') }} <span class="font-mono">{{ v.count }}</span>
          </p>
        </div>

        <button
          v-if="!v.self"
          class="g-btn-danger !h-7 !px-2 !text-[11px] shrink-0"
          :disabled="deletingId === v.id"
          :title="t('overview_visitor_remove')"
          @click="emit('remove', v.id)">
          {{ deletingId === v.id ? '…' : t('common_remove') }}
        </button>
      </li>
    </ul>

    <button
      v-if="hiddenCount > 0"
      class="mt-3 self-start text-xs font-medium text-brand hover:underline"
      @click="expanded = !expanded">
      {{ expanded ? t('overview_visitor_collapse') : t('overview_visitor_expand', { n: hiddenCount }) }}
    </button>
  </section>
</template>
