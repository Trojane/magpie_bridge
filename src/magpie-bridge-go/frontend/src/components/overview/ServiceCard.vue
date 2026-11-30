<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from '@/composables/useI18n'
import type { MagpieStatus } from '@/api'

const props = defineProps<{ status: MagpieStatus | null; busy: boolean }>()
const emit = defineEmits<{ start: []; stop: []; restart: [] }>()

const { t } = useI18n()

const running = computed(() => !!props.status?.running)
const unreachable = computed(() => !!props.status && !props.status.running)

const uptimeText = computed(() => formatUptime(props.status?.uptimeSec ?? 0))
const consoleUptimeText = computed(() => formatUptime(props.status?.consoleUptimeSec ?? 0))

function formatUptime(sec: number): string {
  if (!Number.isFinite(sec) || sec <= 0) return '—'
  const d = Math.floor(sec / 86400)
  const h = Math.floor((sec % 86400) / 3600)
  const m = Math.floor((sec % 3600) / 60)
  const s = Math.floor(sec % 60)
  if (d > 0) return `${d}${t('common_days')} ${h}${t('common_hours')}`
  if (h > 0) return `${h}${t('common_hours')} ${m}${t('common_minutes')}`
  if (m > 0) return `${m}${t('common_minutes')} ${s}${t('common_seconds')}`
  return `${s}${t('common_seconds')}`
}

// CPU / 内存只在 Linux 上采得到（后端返回 -1 表示不支持），这时整块不显示，
// 而不是显示一个「-1%」误导用户。
const hasCPU = computed(() => (props.status?.cpuPercent ?? -1) >= 0)
const hasMem = computed(() => (props.status?.memUsedMB ?? -1) >= 0 && (props.status?.memTotalMb ?? 0) > 0)

const cpuClass = computed(() => {
  const v = props.status?.cpuPercent ?? 0
  if (v < 20) return 'text-success-ink'
  if (v < 50) return 'text-warning-ink'
  return 'text-danger-ink'
})
const memClass = computed(() => {
  const v = props.status?.memUsedMB ?? 0
  if (v < 500) return 'text-success-ink'
  if (v < 1000) return 'text-warning-ink'
  return 'text-danger-ink'
})
const memText = computed(() => {
  const s = props.status
  if (!s || s.memUsedMB < 0) return '—'
  const used = (s.memUsedMB / 1024).toFixed(2)
  const total = (s.memTotalMb / 1024).toFixed(1)
  return `${used} / ${total} GB`
})

const statusLabel = computed(() => {
  if (!props.status) return t('common_loading')
  if (props.status.running) return t('overview_running')
  return t('overview_stopped')
})
const statusDot = computed(() => {
  if (!props.status) return 'bg-ink-faint'
  if (props.status.running) return 'bg-success'
  return unreachable.value ? 'bg-danger' : 'bg-ink-faint'
})
</script>

<template>
  <section class="g-card g-card-hover p-5 flex flex-col">
    <div class="flex items-start justify-between gap-3 mb-4">
      <div class="min-w-0">
        <h2 class="font-display text-base font-semibold text-ink dark:text-white">{{ t('overview_service') }}</h2>
        <p class="text-xs text-ink-faint mt-1">
          <span v-if="status?.port" class="font-mono">
            {{ t('overview_port') }} {{ status.port }}
          </span>
          <span v-if="status?.port && status?.error" class="mx-1">·</span>
          <span v-if="status?.error" class="break-all">{{ status.error }}</span>
          <span v-if="!status?.port && !status?.error">{{ t('overview_subtitle') }}</span>
        </p>
      </div>
      <span class="g-status shrink-0">
        <span class="w-1.5 h-1.5 rounded-full" :class="statusDot"></span>
        {{ statusLabel }}
      </span>
    </div>

    <!-- 四宫格指标：CPU / 内存 / PID / 运行时间 -->
    <div class="grid grid-cols-2 gap-3">
      <div v-if="hasCPU" class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft">{{ t('overview_cpu') }}</div>
        <div class="font-mono text-sm font-semibold" :class="cpuClass">{{ status?.cpuPercent.toFixed(0) }}%</div>
      </div>
      <div v-if="hasMem" class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft">{{ t('overview_memory') }}</div>
        <div class="font-mono text-sm font-semibold" :class="memClass">{{ memText }}</div>
      </div>
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft">{{ t('overview_pid') }}</div>
        <div class="font-mono text-sm font-semibold text-ink dark:text-white">
          {{ status && status.pid > 0 ? status.pid : '—' }}
        </div>
      </div>
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft">{{ t('overview_uptime') }}</div>
        <div class="font-mono text-sm font-semibold text-ink dark:text-white">{{ uptimeText }}</div>
      </div>
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft">{{ t('overview_version') }}</div>
        <div class="font-mono text-sm font-semibold text-ink dark:text-white">{{ status?.version || '—' }}</div>
      </div>
      <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
        <div class="text-[11px] text-ink-soft">{{ t('overview_models') }}</div>
        <div class="font-mono text-sm font-semibold text-ink dark:text-white">{{ status?.models || '—' }}</div>
      </div>
    </div>

    <!-- 管理方式 + 控制台自身信息 -->
    <div class="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-ink-faint">
      <span v-if="status && status.running">
        {{ status.managed ? t('overview_managed_by_console') : t('overview_managed_external') }}
      </span>
      <span v-if="status?.hostname">{{ t('overview_hostname') }}: <span class="font-mono">{{ status.hostname }}</span></span>
      <span>{{ t('overview_console_uptime') }}: <span class="font-mono">{{ consoleUptimeText }}</span></span>
    </div>

    <!-- 操作按钮：停止 / 重启都先弹确认（在父组件里）。
         未运行时除「启动」外也给「重启」——启动失败后靠它把进程重新拉起。 -->
    <div class="grid grid-cols-2 gap-3 mt-auto pt-4">
      <button
        v-if="!running"
        class="g-btn-primary !h-9 !text-sm bg-success-ink"
        :disabled="busy"
        @click="emit('start')">
        {{ busy ? t('overview_starting') : t('overview_start') }}
      </button>
      <template v-else>
        <button class="g-btn-danger !h-9 !text-sm" :disabled="busy" @click="emit('stop')">
          {{ t('overview_stop') }}
        </button>
      </template>
      <button class="g-btn-warning !h-9 !text-sm" :disabled="busy" @click="emit('restart')">
        {{ t('overview_restart') }}
      </button>
    </div>
  </section>
</template>
