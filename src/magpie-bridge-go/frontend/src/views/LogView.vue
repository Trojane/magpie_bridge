<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from '@/composables/useI18n'
import { useEventStream } from '@/composables/useEventStream'
import { useToastStore } from '@/stores/toast'
import { useLogViewStore } from '@/stores/logView'
import { icons } from '@/utils/icons'
import { toLines as splitLines, type LogLevel, type LogCat, type LogLine } from '@/utils/logLevel'
import { api, sseUrl } from '@/api'
import PageHeader from '@/components/PageHeader.vue'

type Level = LogLevel
type Cat = LogCat
type Line = LogLine

const { t } = useI18n()
const toast = useToastStore()
const view = useLogViewStore()

const content = ref('')
const consoleLog = ref('')
const magpieLog = ref('')
const loading = ref(true)

const viewer = ref<HTMLElement | null>(null)
const stickToBottom = ref(true)
let programmatic = false
let stickTimer: number | null = null

// 级别与来源的判定都在 utils/logLevel.ts 里（那里有单元测试，且与后端保持同一套规则）。
const toLines = splitLines

const levels: Level[] = ['info', 'warn', 'error']
const cats: Cat[] = ['console', 'magpie']

const activeLevels = ref<Set<Level>>(new Set(levels))
const activeCats = ref<Set<Cat>>(new Set(cats))

function toggleLevel(l: Level) {
  const s = new Set(activeLevels.value)
  if (s.has(l)) s.delete(l)
  else s.add(l)
  activeLevels.value = s
}

function toggleCat(c: Cat) {
  const s = new Set(activeCats.value)
  if (s.has(c)) s.delete(c)
  else s.add(c)
  activeCats.value = s
}

// 「清除」之后只显示 clearedAt 之后新增的部分；日志轮转导致内容变短时自动失效。
const visibleContent = computed(() => {
  const at = view.clearedAt
  if (at <= 0) return content.value
  if (at >= content.value.length) return ''
  return content.value.slice(at)
})

const baseLines = computed(() => toLines(visibleContent.value))

const filteredLines = computed(() =>
  baseLines.value.filter((l) => activeLevels.value.has(l.level) && activeCats.value.has(l.cat))
)

const levelCounts = computed(() => {
  const c: Record<Level, number> = { info: 0, warn: 0, error: 0 }
  for (const l of baseLines.value) c[l.level]++
  return c
})

const catCounts = computed(() => {
  const c: Record<Cat, number> = { console: 0, magpie: 0 }
  for (const l of baseLines.value) c[l.cat]++
  return c
})

const hiddenLineCount = computed(() => {
  if (view.clearedAt <= 0) return 0
  return toLines(content.value.slice(0, view.clearedAt)).length
})

function lineClass(l: Line): string {
  if (l.level === 'error') return 'log-line-error'
  if (l.level === 'warn') return 'log-line-warn'
  return l.cat === 'magpie' ? 'log-line-magpie' : ''
}

// ---------- 数据 ----------
function applySnapshot(data: unknown) {
  const d = data as { content?: string; consoleLog?: string; magpieLog?: string } | null
  if (!d || typeof d.content !== 'string') return
  content.value = d.content
  if (d.consoleLog) consoleLog.value = d.consoleLog
  if (d.magpieLog) magpieLog.value = d.magpieLog
  // 内容比「已清除位置」还短（服务重启 / 日志轮转）→ 清除标记失效，否则页面会一直空白
  if (view.clearedAt > 0 && view.clearedAt >= content.value.length) view.showAll()
  loading.value = false
}

async function loadOnce() {
  try {
    applySnapshot(await api.logs())
  } catch (e) {
    toast.show((e as Error).message || t('common_network_error'), 'error')
    loading.value = false
  }
}

const stream = useEventStream(
  () => sseUrl('/api/logs/stream'),
  { log: applySnapshot },
  { pauseWhenHidden: true }
)
const connected = stream.connected

// ---------- 自动滚动 ----------
function scrollToBottom() {
  const el = viewer.value
  if (!el) return
  programmatic = true
  el.scrollTop = el.scrollHeight
  if (stickTimer) window.clearTimeout(stickTimer)
  stickTimer = window.setTimeout(() => {
    programmatic = false
  }, 200)
}

function onScroll() {
  if (programmatic) return
  const el = viewer.value
  if (!el) return
  stickToBottom.value = el.scrollHeight - el.scrollTop - el.clientHeight < 40
}

watch(
  () => filteredLines.value.length,
  async () => {
    if (!stickToBottom.value) return
    await nextTick()
    scrollToBottom()
  }
)

watch(stickToBottom, (v) => {
  if (v) void nextTick().then(scrollToBottom)
})

// ---------- 操作 ----------
function clearView() {
  view.clearAt(content.value.length)
  stickToBottom.value = true
  toast.show(t('logs_cleared'), 'success')
}

function exportLogs() {
  const a = document.createElement('a')
  a.href = sseUrl('/api/logs/download')
  a.download = ''
  document.body.appendChild(a)
  a.click()
  a.remove()
}

function levelLabel(l: Level): string {
  return t(`logs_level_${l}` as 'logs_level_info')
}

function catLabel(c: Cat): string {
  return c === 'console' ? t('logs_cat_console') : t('logs_cat_magpie')
}

// 断流超过 8 秒才提示，避免切后台 / 网络抖动时闪一下横幅
const showDown = ref(false)
let downTimer: number | null = null
watch(connected, (v) => {
  if (v) {
    if (downTimer) window.clearTimeout(downTimer)
    downTimer = null
    showDown.value = false
    return
  }
  if (downTimer) return
  downTimer = window.setTimeout(() => {
    downTimer = null
    if (!document.hidden) showDown.value = true
  }, 8000)
})

onMounted(async () => {
  await loadOnce()
  stream.start()
})

onBeforeUnmount(() => {
  stream.stop()
  if (stickTimer) window.clearTimeout(stickTimer)
  if (downTimer) window.clearTimeout(downTimer)
})
</script>

<template>
  <div class="log-page flex flex-col gap-3 px-4 sm:px-8 pt-3 sm:pt-4 pb-4 sm:pb-6 max-w-6xl mx-auto w-full h-[calc(100dvh_-_var(--bottom-nav-h))] md:h-[100dvh]">
    <PageHeader :title="t('nav_logs')" :icon="icons.logs" sticky>
      <button class="g-btn-secondary h-8 px-3 text-xs" @click="exportLogs">{{ t('logs_export') }}</button>
    </PageHeader>

    <div class="g-card p-0 flex flex-col flex-1 min-h-0 overflow-hidden">
      <!-- 路径栏 -->
      <div class="flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2.5 border-b border-line dark:border-[#2A2A32]">
        <span class="font-mono text-[11px] text-ink-faint truncate min-w-0 flex-1" :title="consoleLog || magpieLog">
          {{ consoleLog || t('common_unknown') }}
        </span>
        <div class="flex items-center gap-1 shrink-0">
          <button v-if="hiddenLineCount > 0" class="g-btn-ghost h-6 px-2 text-[11px]" @click="view.showAll()">
            {{ t('logs_show_all') }} ({{ hiddenLineCount }})
          </button>
          <button class="g-btn-ghost h-6 px-2 text-[11px]" @click="clearView">{{ t('logs_clear') }}</button>
          <button
            class="g-btn-ghost h-6 px-2 text-[11px]"
            :class="stickToBottom ? 'text-brand' : 'text-ink-faint'"
            @click="stickToBottom = !stickToBottom">
            {{ t('logs_auto_scroll') }}
          </button>
        </div>
      </div>

      <!-- 筛选栏 -->
      <div class="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-2 border-b border-line dark:border-[#2A2A32]">
        <div class="flex items-center gap-1">
          <span class="text-[10px] text-ink-faint mr-0.5">{{ t('logs_level') }}</span>
          <button
            v-for="l in levels"
            :key="l"
            class="px-2 h-6 rounded-md text-[11px] border transition-colors"
            :class="activeLevels.has(l) ? 'border-brand/50 bg-brand/10 text-brand' : 'border-line dark:border-[#2A2A32] text-ink-faint line-through'"
            @click="toggleLevel(l)">
            {{ levelLabel(l) }}<span class="opacity-60 ml-1 font-mono">{{ levelCounts[l] }}</span>
          </button>
        </div>
        <div class="flex items-center gap-1">
          <span class="text-[10px] text-ink-faint mr-0.5">{{ t('logs_category') }}</span>
          <button
            v-for="c in cats"
            :key="c"
            class="px-2 h-6 rounded-md text-[11px] border transition-colors"
            :class="activeCats.has(c) ? 'border-brand/50 bg-brand/10 text-brand' : 'border-line dark:border-[#2A2A32] text-ink-faint line-through'"
            @click="toggleCat(c)">
            {{ catLabel(c) }}<span class="opacity-60 ml-1 font-mono">{{ catCounts[c] }}</span>
          </button>
        </div>
      </div>

      <p v-if="showDown" class="px-4 py-1.5 text-[11px] text-warning-ink bg-warning/10">{{ t('logs_stream_down') }}</p>

      <!-- 日志内容 -->
      <pre
        ref="viewer"
        class="log-viewer select-text flex-1 min-h-0 overflow-auto p-4 text-xs leading-5 font-mono whitespace-pre-wrap break-all m-0"
        @scroll="onScroll"><template v-if="loading">{{ t('common_loading') }}</template><template v-else-if="!filteredLines.length">{{ t('logs_empty') }}</template><template v-else><span v-for="(l, i) in filteredLines" :key="i" :class="lineClass(l)">{{ l.text }}
</span></template></pre>
    </div>
  </div>
</template>
