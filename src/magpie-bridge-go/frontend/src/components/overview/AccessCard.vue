<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from '@/composables/useI18n'
import { icons } from '@/utils/icons'
import { formatDateTime } from '@/utils/format'
import type { AccessRecord } from '@/api'

// 访问记录展示的是「谁调用了 magpie」（来自 magpie 的 usage.jsonl），
// 不是谁打开了本控制台 —— 控制台自己由飞牛统一网关鉴权，不需要再记一份。
const props = defineProps<{
  records: AccessRecord[]
  loading: boolean
}>()

const { t } = useI18n()

// 后端已按最近调用时间倒序，这里只做兜底排序：时间相同时按 IP/客户端名，
// 保证每次渲染顺序稳定（否则 SSE 每 5 秒一推，列表会跳动）。
const sorted = computed(() =>
  [...props.records].sort((a, b) => {
    const ta = Date.parse(a.lastSeen) || 0
    const tb = Date.parse(b.lastSeen) || 0
    if (tb !== ta) return tb - ta
    return (a.ip + a.agentLabel).localeCompare(b.ip + b.agentLabel, undefined, { numeric: true })
  })
)

const COLLAPSED_COUNT = 2
const expanded = ref(false)
const visible = computed(() => (expanded.value ? sorted.value : sorted.value.slice(0, COLLAPSED_COUNT)))
const hiddenCount = computed(() => Math.max(0, sorted.value.length - COLLAPSED_COUNT))

// 记录减少到 2 条以内时收起：否则「展开其余 0 条」会挂在那儿没法点掉。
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
      <div class="min-w-0">
        <h2 class="font-display text-base font-semibold flex items-center gap-2">
          <span class="w-4 h-4 inline-block text-brand shrink-0" v-html="icons.activity"></span>
          {{ t('access_title') }}
        </h2>
        <p class="text-xs text-ink-faint mt-1">{{ t('access_sub') }}</p>
      </div>
      <span class="text-xs text-ink-faint font-mono shrink-0 pt-0.5">{{ sorted.length }}/10</span>
    </div>

    <p v-if="loading && sorted.length === 0" class="text-sm text-ink-soft mt-4">{{ t('common_loading') }}</p>
    <p v-else-if="sorted.length === 0" class="text-sm text-ink-soft mt-4">{{ t('access_empty') }}</p>

    <!-- 不设内部滚动：卡片高度随内容走，展开后由整页滚动（与访问列表一致） -->
    <ul v-else class="mt-3 flex flex-col gap-2.5">
      <li
        v-for="r in visible"
        :key="r.id"
        class="rounded-xl bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5"
      >
        <div class="flex items-center gap-2 min-w-0">
          <span class="w-4 h-4 inline-block text-ink-soft shrink-0" v-html="icons.user"></span>
          <span class="text-sm font-medium truncate">{{ r.agentLabel || r.agent }}</span>
          <span class="font-mono text-xs text-ink-soft truncate">{{ r.ip }}</span>
          <!-- 只有真的拿到状态码才显示胶囊，否则右侧会挂一个没意义的红框 -->
          <span
            v-if="r.lastStatus > 0"
            class="ml-auto shrink-0 px-1.5 py-0.5 rounded text-[11px] font-medium"
            :class="r.lastStatus >= 200 && r.lastStatus < 300
              ? 'bg-success/10 text-success-ink'
              : 'bg-danger/10 text-danger-ink'"
          >{{ r.lastStatus }}</span>
        </div>
        <div class="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-ink-soft">
          <span class="shrink-0">{{ t('access_count', { n: r.count }) }}</span>
          <span class="shrink-0">{{ t('access_last') }} · {{ formatDateTime(r.lastSeen) }}</span>
          <span class="font-mono truncate min-w-0">{{ r.lastModel || '—' }}</span>
        </div>
      </li>
    </ul>

    <button
      v-if="hiddenCount > 0"
      class="mt-3 self-start text-xs font-medium text-brand hover:underline"
      @click="expanded = !expanded"
    >
      {{ expanded ? t('access_collapse') : t('access_expand', { n: hiddenCount }) }}
    </button>
  </section>
</template>
