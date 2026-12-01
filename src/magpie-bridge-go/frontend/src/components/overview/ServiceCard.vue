<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from '@/composables/useI18n'
import type { MagpieStatus } from '@/api'

const props = defineProps<{ status: MagpieStatus | null; busy: boolean }>()
const emit = defineEmits<{ start: []; stop: []; restart: [] }>()

const { t } = useI18n()

// 只有确认在运行时才显示「停止 / 重启」。状态还没拿到、或 magpie 根本没跑时只给
// 「启动」——否则版本卡上写着「未运行」，旁边却有个「重启」。
const running = computed(() => props.status?.running === true)

// ---- 运行时间前端秒表 ----
// 后端只在状态变化时推一次 uptimeSec，界面上会一动不动；这里按 pid 定一个基准，
// 每秒自己往前走，pid 变了（重启）就重新定基准。
const uptimeBase = ref<{ pid: number; seconds: number; at: number } | null>(null)
const uptimeTick = ref(Date.now())
let uptimeTimer: number | undefined

function adoptStatus(s: MagpieStatus | null) {
  if (!s || !s.running || typeof s.uptimeSec !== 'number' || s.uptimeSec <= 0) {
    uptimeBase.value = null
    return
  }
  const base = uptimeBase.value
  if (base && base.pid === s.pid) return
  uptimeBase.value = { pid: s.pid, seconds: s.uptimeSec, at: Date.now() }
}

watch(() => props.status, (s) => adoptStatus(s), { immediate: true })

const uptimeSeconds = computed(() => {
  const base = uptimeBase.value
  if (!base) return undefined
  return base.seconds + Math.max(0, Math.floor((uptimeTick.value - base.at) / 1000))
})

onBeforeUnmount(() => {
  if (uptimeTimer) window.clearInterval(uptimeTimer)
})

if (typeof window !== 'undefined') {
  uptimeTimer = window.setInterval(() => {
    uptimeTick.value = Date.now()
  }, 1000)
}

const uptimeText = computed(() => {
  const sec = uptimeSeconds.value
  if (sec === undefined) return '—'
  return formatUptime(sec)
})

function formatUptime(sec: number): string {
  if (!Number.isFinite(sec) || sec <= 0) return '—'
  const d = Math.floor(sec / 86400)
  const h = Math.floor((sec % 86400) / 3600)
  const m = Math.floor((sec % 3600) / 60)
  const s = Math.floor(sec % 60)
  // 只取最大的两个单位，够看又不占地方
  if (d > 0) return `${d}${t('common_days')} ${h}${t('common_hours')}`
  if (h > 0) return `${h}${t('common_hours')} ${m}${t('common_minutes')}`
  if (m > 0) return `${m}${t('common_minutes')} ${s}${t('common_seconds')}`
  return `${s}${t('common_seconds')}`
}

// CPU / 内存只在 Linux 上采得到（后端返回 -1 表示不支持），这时显示「—」
// 而不是一个「-1%」误导用户。
const cpuValue = computed(() => {
  const v = props.status?.cpuPercent ?? -1
  return v >= 0 ? `${v.toFixed(0)}%` : '—'
})
const cpuClass = computed(() => {
  const v = props.status?.cpuPercent ?? -1
  if (v < 0) return 'text-ink dark:text-white'
  if (v < 20) return 'text-success-ink'
  if (v < 50) return 'text-warning-ink'
  return 'text-danger-ink'
})
const memText = computed(() => {
  const s = props.status
  if (!s || s.memUsedMB < 0) return '—'
  return `${(s.memUsedMB / 1024).toFixed(2)} GB`
})
const memClass = computed(() => {
  const v = props.status?.memUsedMB ?? -1
  if (v < 0) return 'text-ink dark:text-white'
  if (v < 500) return 'text-success-ink'
  if (v < 1000) return 'text-warning-ink'
  return 'text-danger-ink'
})
const pidText = computed(() => {
  const p = props.status?.pid ?? 0
  return p > 0 ? String(p) : '—'
})

// 鹊桥只管自己拉起的 magpie：判定依据是进程可执行文件的路径（落在
// <数据目录>/magpie/versions/ 下才算）。用户手动起的、系统服务起的 magpie
// 归它们自己管——鹊桥不越权去停或换。
const manageable = computed(() => !!props.status?.managed)

// 用户点过「停用」：控制台不使用任何版本，启动按钮也点不动。
const disabled = computed(() => props.status?.disabled === true)

// 卡片里只留一行必要的说明：读不到状态、连不上、不是鹊桥起的、或已停用。
// 其余细节（完整错误、主机名、模型数量）在日志页里，不往卡片上堆。
const note = computed<{ text: string; cls: string } | null>(() => {
  const s = props.status
  if (!s) return null
  if (s.authError) return { text: t('overview_auth_note'), cls: 'text-warning-ink' }
  if (!s.running && disabled.value) return { text: t('overview_disabled_hint'), cls: 'text-ink-faint' }
  if (!s.running && s.error) return { text: t('overview_unreachable'), cls: 'text-danger-ink' }
  if (s.running && !manageable.value) return { text: t('overview_external_note'), cls: 'text-ink-faint' }
  return null
})
</script>

<template>
  <section class="g-card g-card-hover p-5 flex flex-col">
    <div class="mb-4">
      <h2 class="font-display text-base font-semibold text-ink dark:text-white">magpie</h2>
      <p class="text-xs text-ink-faint dark:text-[#8A8A92] mt-1">{{ t('overview_subtitle') }}</p>
    </div>

    <!-- 四宫格：CPU / 内存 / PID / 运行时间 -->
    <div class="grid grid-cols-2 gap-3 mb-4">
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft dark:text-[#A6A6AD] mb-0.5">{{ t('overview_cpu') }}</div>
        <div class="font-mono text-sm font-semibold" :class="cpuClass">{{ cpuValue }}</div>
      </div>
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft dark:text-[#A6A6AD] mb-0.5">{{ t('overview_memory') }}</div>
        <div class="font-mono text-sm font-semibold" :class="memClass">{{ memText }}</div>
      </div>
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft dark:text-[#A6A6AD] mb-0.5">{{ t('overview_pid') }}</div>
        <div class="font-mono text-sm font-semibold text-ink dark:text-[#EDEDF0]">{{ pidText }}</div>
      </div>
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft dark:text-[#A6A6AD] mb-0.5">{{ t('overview_uptime') }}</div>
        <div class="font-mono text-sm font-semibold text-ink dark:text-[#EDEDF0]">{{ uptimeText }}</div>
      </div>
    </div>

    <p v-if="note" class="text-[11px] mb-3" :class="note.cls">{{ note.text }}</p>

    <!-- 启停操作：两列栅格，按钮宽度与小面板一致。停止时只剩「启动」，仍占第一列 ——
         不要改成单列或 flex 撑满，否则按钮会被拉长。 -->
    <div class="grid grid-cols-2 gap-3 mt-auto">
      <button
        v-if="!running"
        class="g-btn-primary !h-9 !text-sm bg-success-ink hover:bg-success-ink/90"
        :disabled="busy"
        @click="emit('start')">
        {{ busy ? t('overview_starting') : t('overview_start') }}
      </button>
      <template v-else>
        <button
          class="g-btn-danger !h-9 !text-sm"
          :disabled="busy || !manageable"
          :title="manageable ? '' : t('overview_external_note')"
          @click="emit('stop')">
          {{ t('overview_stop') }}
        </button>
        <button
          class="g-btn-warning !h-9 !text-sm"
          :disabled="busy || !manageable"
          :title="manageable ? '' : t('overview_external_note')"
          @click="emit('restart')">
          {{ t('overview_restart') }}
        </button>
      </template>
    </div>
  </section>
</template>
