<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from '@/composables/useI18n'
import { useToastStore } from '@/stores/toast'
import { useBodyScrollLock } from '@/composables/useBodyScrollLock'
import { useDialogA11y } from '@/composables/useDialogA11y'
import { formatBytes, formatDateTime } from '@/utils/format'
import { api, type BackupFile, type BackupStatus } from '@/api'
import DialogCloseButton from '@/components/DialogCloseButton.vue'
import ConfirmDialog from '@/components/ConfirmDialog.vue'

// 恢复和备份一样在服务端异步执行，这里只是观察者：选文件、看进度、取消。
// 备份列表由本弹窗自己拉取（/api/backups 只返回鹊桥自己写的 magpie 备份），
// 目录页不展示列表 —— 目录页只负责「有哪些目录」，备份的增删恢复都收进弹窗。
const props = defineProps<{ visible: boolean }>()
const emit = defineEmits<{
  (e: 'update:visible', v: boolean): void
  (e: 'done'): void
}>()

const { t } = useI18n()
const toast = useToastStore()

const panel = ref<HTMLElement | null>(null)
const open = computed(() => props.visible)
const deleteOpen = ref(false)
const deleting = ref(false)
const deleteTarget = ref<BackupFile | null>(null)

function close() {
  emit('update:visible', false)
}
function closeDelete() {
  deleteOpen.value = false
}

useBodyScrollLock(open)
useDialogA11y(open, panel, { onClose: close })

const backups = ref<BackupFile[]>([])
const selected = ref('')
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
  switch (s.phase) {
    case 'scanning':
      return t('directory_scanning')
    case 'writing':
      return t('directory_writing')
    case 'extracting':
      return t('directory_extracting')
    default:
      return t('directory_restore_running')
  }
})

const progressText = computed(() => {
  const s = status.value
  if (!s) return ''
  const size = `${formatBytes(s.bytes)}${totalKnown.value ? ' / ' + formatBytes(s.totalBytes) : ''}`
  return t('directory_backup_progress', { files: s.files, size })
})

async function loadBackups() {
  try {
    const res = await api.backups()
    backups.value = res.data ?? []
  } catch {
    // 列表读不到时保持空列表，用户关掉重开即可；不要弹一堆错。
    backups.value = []
  }
  if (!backups.value.some((b) => b.name === selected.value)) {
    selected.value = backups.value[0]?.name || ''
  }
}

async function poll() {
  try {
    const st = await api.backupStatus()
    status.value = st
    if (!st.running) {
      stopPolling()
      if (st.phase === 'done') {
        toast.show(t('directory_restore_done', { files: st.files }), 'success')
        emit('done')
      } else if (st.phase === 'error') {
        lastError.value = st.error || t('common_unknown')
        toast.show(t('directory_restore_failed', { error: lastError.value }), 'error')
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
    // 同 BackupDialog：只接管正在跑的任务。旧结果不能让弹窗一打开就变成
    // 「已结束」，否则没法再发起一次恢复。
    status.value = st.running ? st : null
    if (st.running) startPolling()
  } catch {
    /* 没有任务时忽略 */
  } finally {
    syncing.value = false
  }
}

async function start() {
  if (starting.value || running.value || !selected.value) return
  starting.value = true
  lastError.value = ''
  status.value = null
  try {
    await api.restoreBackup(selected.value)
    await poll()
    startPolling()
  } catch (e) {
    lastError.value = (e as Error).message || t('common_op_failed')
    toast.show(t('directory_restore_failed', { error: lastError.value }), 'error')
  } finally {
    starting.value = false
  }
}

async function cancel() {
  if (cancelling.value) return
  cancelling.value = true
  try {
    await api.cancelBackup()
    toast.show(t('directory_restore_cancelled'), 'info')
    await poll()
  } catch (e) {
    toast.show((e as Error).message || t('common_op_failed'), 'error')
  } finally {
    cancelling.value = false
  }
}

function askDelete(b: BackupFile) {
  deleteTarget.value = b
  deleteOpen.value = true
}

async function confirmDelete() {
  const b = deleteTarget.value
  if (!b) return
  deleting.value = true
  try {
    await api.deleteBackup(b.name)
    toast.show(t('directory_backup_deleted'), 'success')
    deleteOpen.value = false
    deleteTarget.value = null
    await loadBackups()
  } catch (e) {
    toast.show((e as Error).message || t('common_op_failed'), 'error')
  } finally {
    deleting.value = false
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
    selected.value = ''
    void loadBackups()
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
        class="relative w-full max-w-lg bg-white dark:bg-[#16161B] border border-line dark:border-[#2A2A32] rounded-xl shadow-card p-6 outline-none"
        role="dialog"
        aria-modal="true"
        tabindex="-1">
        <DialogCloseButton :label="t('common_close')" @close="close" />
        <h3 class="g-dialog-title font-display text-base font-semibold text-ink dark:text-white pr-10">
          {{ t('directory_restore_title') }}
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
          <p class="text-[11px] text-ink-faint mt-3">{{ t('directory_restore_continue') }}</p>
        </template>

        <!-- 同步中 -->
        <p v-else-if="syncing" class="text-xs text-ink-soft mt-4 flex items-center gap-2">
          <span class="inline-block w-3 h-3 rounded-full border-2 border-line dark:border-[#2A2A32] border-t-brand animate-spin"></span>
          {{ t('common_loading') }}
        </p>

        <!-- 已结束 -->
        <template v-else-if="finished">
          <p v-if="status?.phase === 'done'" class="text-sm text-ink dark:text-white mt-3">
            {{ t('directory_restore_done', { files: status.files }) }}
          </p>
          <p v-else-if="status?.phase === 'cancelled'" class="text-sm text-ink-soft mt-3">
            {{ t('directory_restore_cancelled') }}
          </p>
          <p v-else class="text-sm text-danger-ink mt-3 break-all">
            {{ t('directory_restore_failed', { error: status?.error || lastError || t('common_unknown') }) }}
          </p>
        </template>

        <!-- 未开始：选一份备份 -->
        <template v-else>
          <p class="text-xs text-ink-soft mt-2 leading-5">{{ t('directory_restore_desc') }}</p>

          <p v-if="!backups.length" class="text-xs text-ink-faint py-6 text-center">
            {{ t('directory_restore_empty') }}
          </p>

          <div
            v-else
            class="mt-3 border border-line dark:border-[#2A2A32] rounded-lg divide-y divide-line dark:divide-[#2A2A32] max-h-64 overflow-auto">
            <label
              v-for="b in backups"
              :key="b.name"
              class="flex items-center gap-3 px-3 py-2 cursor-pointer hover:bg-black/5 dark:hover:bg-white/5 transition-colors">
              <input
                v-model="selected"
                type="radio"
                name="magpie-restore"
                :value="b.name"
                class="accent-brand flex-shrink-0" />
              <div class="flex-1 min-w-0">
                <div class="text-sm font-mono text-ink dark:text-[#EDEDF0] truncate" :title="b.name">{{ b.name }}</div>
                <div class="text-xs text-ink-faint">
                  {{ formatDateTime(b.createdAt) }} · {{ formatBytes(b.sizeBytes) }}
                </div>
              </div>
              <button
                type="button"
                class="g-btn-danger h-7 px-2 text-[11px] shrink-0"
                @click.prevent.stop="askDelete(b)">
                {{ t('common_delete') }}
              </button>
            </label>
          </div>

          <p v-if="lastError" class="text-xs rounded-lg bg-danger/10 text-danger-ink px-3 py-2 mt-3 break-all">
            {{ lastError }}
          </p>
        </template>

        <div class="g-dialog-actions mt-5">
          <button class="g-btn-secondary" @click="close">{{ t('common_close') }}</button>
          <button v-if="running" class="g-btn-danger" :disabled="cancelling" @click="cancel">
            {{ cancelling ? t('version_cancelling') : t('directory_restore_cancel') }}
          </button>
          <button
            v-else-if="!finished"
            class="g-btn-danger"
            :disabled="starting || syncing || !selected"
            @click="start">
            {{ starting ? t('common_loading') : t('directory_restore_start') }}
          </button>
        </div>
      </div>
    </div>
  </Teleport>

  <ConfirmDialog
    v-model:visible="deleteOpen"
    :title="t('common_delete')"
    :message="t('directory_backup_delete_confirm')"
    :confirm-text="t('common_delete')"
    danger
    :confirm-loading="deleting"
    @confirm="confirmDelete"
    @cancel="closeDelete" />
</template>
