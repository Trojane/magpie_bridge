<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from '@/composables/useI18n'
import type { MagpieStatus } from '@/api'

const props = defineProps<{ status: MagpieStatus | null; busy: boolean }>()
const emit = defineEmits<{ start: []; stop: []; restart: [] }>()

const { t } = useI18n()

// 只有确认在运行时才显示「停止 / 重启」。状态还没拿到、或 magpie 根本没装/没跑时，
// 只给「启动」——否则版本卡上写着「未安装」，旁边却有个「重启」，用户会以为能重启一个不存在的东西。
const running = computed(() => props.status?.running === true)
const unreachable = computed(() => !!props.status && !props.status.running)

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

// 外部启动的 magpie 不在控制台的进程表里，停不了也重启不了：
// 这种情况不摆按钮，只说明原因，免得用户点了个必然失败的「重启」。
// （注意「托管」现在按二进制路径判断：只要 magpie 是从控制台的 versions 目录里跑的，
// 就算控制台自己启动的，升级前启动的老进程也能被认领。）
const manageable = computed(() => !!props.status?.managed)

// 用户点过「停用」：控制台不使用任何版本，启动按钮也点不动。
const disabled = computed(() => props.status?.disabled === true)

const statusLabel = computed(() => {
  if (!props.status) return t('common_loading')
  if (props.status.authError) return t('overview_running_limited')
  if (props.status.running) return t('overview_running')
  if (disabled.value) return t('overview_disabled')
  return t('overview_stopped')
})
const statusDot = computed(() => {
  if (!props.status) return 'bg-ink-faint'
  if (props.status.authError) return 'bg-warning'
  if (props.status.running) return 'bg-success'
  return unreachable.value ? 'bg-danger' : 'bg-ink-faint'
})
</script>

<template>
  <section class="g-card g-card-hover p-5 flex flex-col">
    <div class="flex items-start justify-between gap-3 mb-4">
      <div class="min-w-0">
        <h2 class="font-display text-base font-semibold text-ink dark:text-white">magpie</h2>
        <p class="text-xs text-ink-faint mt-1">
          <span v-if="status?.port" class="font-mono">
            {{ t('overview_port') }} {{ status.port }}
          </span>
          <span v-if="status?.port && status?.version" class="mx-1">·</span>
          <span v-if="status?.version" class="font-mono">v{{ status.version }}</span>
          <span v-if="!status?.port && !status?.version">{{ t('overview_subtitle') }}</span>
        </p>
      </div>
      <span class="g-status shrink-0">
        <span class="w-1.5 h-1.5 rounded-full" :class="statusDot"></span>
        {{ statusLabel }}
      </span>
    </div>

    <!-- 四宫格：CPU / 内存 / PID / 运行时间 -->
    <div class="grid grid-cols-2 gap-3 mb-4">
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft">{{ t('overview_cpu') }}</div>
        <div class="font-mono text-sm font-semibold" :class="cpuClass">{{ cpuValue }}</div>
      </div>
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft">{{ t('overview_memory') }}</div>
        <div class="font-mono text-sm font-semibold" :class="memClass">{{ memText }}</div>
      </div>
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft">{{ t('overview_pid') }}</div>
        <div class="font-mono text-sm font-semibold text-ink dark:text-white">{{ pidText }}</div>
      </div>
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft">{{ t('overview_uptime') }}</div>
        <div class="font-mono text-sm font-semibold text-ink dark:text-white">{{ uptimeText }}</div>
      </div>
    </div>

    <!-- 出错时把原因摊开：只说「未运行」用户根本不知道是端口冲突还是二进制跑不起来 -->
    <p v-if="status?.error" class="text-[11px] text-danger-ink break-all mb-3">{{ status.error }}</p>
    <!-- magpie 在跑、但控制台被它拒了（401 / 429）：进程是活的，只是读不到状态 -->
    <p v-if="status?.authError" class="text-[11px] text-warning-ink break-all mb-3">{{ status.authError }}</p>

    <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-ink-faint mb-4">
      <span v-if="status && status.running">
        {{ status.managed ? t('overview_managed_by_console') : t('overview_managed_external') }}
      </span>
      <span v-if="status?.models">{{ t('overview_models') }}: <span class="font-mono">{{ status.models }}</span></span>
      <span v-if="status?.hostname">{{ t('overview_hostname') }}: <span class="font-mono">{{ status.hostname }}</span></span>
    </div>

    <!-- 操作按钮：未运行时只有「启动」；「重启」只对运行中、且由控制台托管的进程有意义。
         启动仍占第一列，否则单个按钮会被拉长成整行。 -->
    <div v-if="running && !manageable" class="mt-auto pt-1 text-[11px] text-ink-faint">
      {{ t('overview_external_stop_hint') }}
    </div>
    <!-- 已停用：没有可用版本，别摆一个点了会报错的「启动」 -->
    <div v-else-if="disabled && !running" class="mt-auto pt-1 text-[11px] text-ink-faint">
      {{ t('overview_disabled_hint') }}
    </div>
    <div v-else class="grid grid-cols-2 gap-3 mt-auto">
      <button
        v-if="!running"
        class="g-btn-primary !h-9 !text-sm bg-success-ink hover:bg-success-ink/90"
        :disabled="busy"
        @click="emit('start')">
        {{ busy ? t('overview_starting') : t('overview_start') }}
      </button>
      <template v-else>
        <button class="g-btn-danger !h-9 !text-sm" :disabled="busy" @click="emit('stop')">
          {{ t('overview_stop') }}
        </button>
        <button class="g-btn-warning !h-9 !text-sm" :disabled="busy" @click="emit('restart')">
          {{ t('overview_restart') }}
        </button>
      </template>
    </div>
  </section>
</template>
