<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from '@/composables/useI18n'
import { useToastStore } from '@/stores/toast'
import { useBodyScrollLock } from '@/composables/useBodyScrollLock'
import { useDialogA11y } from '@/composables/useDialogA11y'
import { formatBytes } from '@/utils/format'
import { api, type BackupStatus } from '@/api'
import DialogCloseButton from '@/components/DialogCloseButton.vue'

// 备份弹窗只做「观察者」：真正的打包在服务端异步跑。
// 所以关掉窗口不会中断备份，重新打开时先问一次状态，把进度接上。
const props = defineProps<{ visible: boolean }>()
const emit = defineEmits<{
  (e: 'update:visible', v: boolean): void
  (e: 'done'): void
}>()

const { t } = useI18n()
const toast = useToastStore()

const panel = ref<HTMLElement | null>(null)
const open = computed(() => props.visible)

function close() {
  emit('update:visible', false)
}

useBodyScrollLock(open)
useDialogA11y(open, panel, { onClose: close })

const status = ref<BackupStatus | null>(null)
const starting = ref(false)
const cancelling = ref(false)
const syncing = ref(false)
const lastError = ref('')

let pollTimer: number | null = null

function stopPolling() {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
}

const running = computed(() => !!status.value?.running)
const finished = computed(() => {
  const s = status.value
  return !!s && !s.running && (s.phase === 'done' || s.phase === 'error' || s.phase === 'cancelled')
})

const percent = computed(() => {
  const s = status.value
  if (!s || s.totalBytes <= 0) return 0
  return Math.min(100, Math.max(0, Math.round((s.bytes / s.totalBytes) * 100)))
})
const totalKnown = computed(() => (status.value?.totalBytes ?? 0) > 0)

const phaseLabel = computed(() => {
  const s = status.value
  if (!s) return ''
  if (s.phase === 'scanning') return t('directory_scanning')
  return t('directory_backup_running')
})

const progressText = computed(() => {
  const s = status.value
  if (!s) return ''
  const size = `${formatBytes(s.bytes)}${totalKnown.value ? ' / ' + formatBytes(s.totalBytes) : ''}`
  return t('directory_backup_progress', { files: s.files, size })
})

async function poll() {
  try {
    const st = await api.backupStatus()
    status.value = st
    if (!st.running) {
      stopPolling()
      if (st.phase === 'done') {
        toast.show(t('directory_backup_done', { name: st.name }), 'success')
        emit('done')
      } else if (st.phase === 'error') {
        lastError.value = st.error || t('common_unknown')
        toast.show(t('directory_backup_failed', { error: lastError.value }), 'error')
      }
    }
  } catch {
    stopPolling()
  }
}

function startPolling() {
  stopPolling()
  pollTimer = window.setInterval(() => void poll(), 700)
}

async function sync() {
  syncing.value = true
  try {
    const st = await api.backupStatus()
    // 只有正在跑的任务才接管界面。已经结束的旧任务不能让弹窗一打开就是
    // 「上次的结果」，否则「开始备份」按钮永远不出现，用户点第二次也无法再备份。
    status.value = st.running ? st : null
    if (st.running) startPolling()
  } catch {
    /* 没有任务时忽略 */
  } finally {
    syncing.value = false
  }
}

async function start() {
  if (starting.value || running.value) return
  starting.value = true
  lastError.value = ''
  status.value = null
  try {
    await api.createBackup()
    await poll()
    startPolling()
  } catch (e) {
    lastError.value = (e as Error).message || t('common_op_failed')
    toast.show(t('directory_backup_failed', { error: lastError.value }), 'error')
  } finally {
    starting.value = false
  }
}

async function cancel() {
  if (cancelling.value) return
  cancelling.value = true
  try {
    await api.cancelBackup()
    toast.show(t('directory_backup_cancelled'), 'info')
    await poll()
  } catch (e) {
    toast.show((e as Error).message || t('common_op_failed'), 'error')
  } finally {
    cancelling.value = false
  }
}

watch(
  () => props.visible,
  (v) => {
    if (!v) {
      stopPolling()
      return
    }
    lastError.value = ''
    status.value = null
    void sync()
  }
)

onBeforeUnmount(stopPolling)
</script>

<template>
  <Teleport to="body">
    <div
      v-if="visible"
      class="fixed inset-0 z-50 flex items-center justify-center p-4 backdrop-blur-sm"
      @click.self="close">
      <div class="g-modal-mask" aria-hidden="true"></div>
      <div
        ref="panel"
        class="relative w-full max-w-sm bg-white dark:bg-[#16161B] border border-line dark:border-[#2A2A32] rounded-xl shadow-card p-6 outline-none"
        role="dialog"
        aria-modal="true"
        tabindex="-1">
        <DialogCloseButton :label="t('common_close')" @close="close" />
        <h3 class="g-dialog-title font-display text-base font-semibold text-ink dark:text-white pr-10">
          {{ t('directory_backup_title') }}
        </h3>

        <!-- 进行中 -->
        <template v-if="running">
          <p class="text-xs text-ink-soft mt-2">{{ phaseLabel }}</p>
          <div class="mt-4">
            <div class="h-2 rounded-full bg-black/10 dark:bg-white/10 overflow-hidden">
              <div
                v-if="totalKnown"
                class="h-full bg-brand transition-all duration-300"
                :style="{ width: percent + '%' }"></div>
              <div v-else class="h-full bg-brand progress-indeterminate"></div>
            </div>
            <div class="flex items-center justify-between text-[11px] text-ink-faint mt-1.5">
              <span>{{ progressText }}</span>
              <span v-if="totalKnown" class="font-mono">{{ percent }}%</span>
            </div>
          </div>
          <p class="text-[11px] text-ink-faint mt-3">{{ t('directory_backup_continue') }}</p>
        </template>

        <!-- 同步中 -->
        <p v-else-if="syncing" class="text-xs text-ink-soft mt-4 flex items-center gap-2">
          <span class="inline-block w-3 h-3 rounded-full border-2 border-line dark:border-[#2A2A32] border-t-brand animate-spin"></span>
          {{ t('common_loading') }}
        </p>

        <!-- 已结束 -->
        <template v-else-if="finished">
          <p v-if="status?.phase === 'done'" class="text-sm text-ink dark:text-white mt-3">
            {{ t('directory_backup_done', { name: status.name }) }}
          </p>
          <p v-else-if="status?.phase === 'cancelled'" class="text-sm text-ink-soft mt-3">
            {{ t('directory_backup_cancelled') }}
          </p>
          <p v-else class="text-sm text-danger-ink mt-3">
            {{ t('directory_backup_failed', { error: status?.error || lastError || t('common_unknown') }) }}
          </p>
        </template>

        <!-- 未开始 -->
        <template v-else>
          <p class="text-xs text-ink-soft mt-2 leading-5">{{ t('directory_backup_desc') }}</p>
          <p v-if="lastError" class="text-xs rounded-lg bg-danger/10 text-danger-ink px-3 py-2 mt-3 break-all">
            {{ t('directory_backup_last_error', { error: lastError }) }}
          </p>
        </template>

        <div class="g-dialog-actions mt-5">
          <button class="g-btn-secondary" @click="close">{{ t('common_close') }}</button>
          <button v-if="running" class="g-btn-danger" :disabled="cancelling" @click="cancel">
            {{ cancelling ? t('version_cancelling') : t('directory_backup_cancel') }}
          </button>
          <button v-else-if="finished && status?.phase === 'error'" class="g-btn-primary" @click="start">
            {{ t('common_retry') }}
          </button>
          <button v-else-if="!finished" class="g-btn-primary" :disabled="starting || syncing" @click="start">
            {{ starting ? t('common_loading') : t('directory_backup_start') }}
          </button>
        </div>
      </div>
    </div>
  </Teleport>
</template>
