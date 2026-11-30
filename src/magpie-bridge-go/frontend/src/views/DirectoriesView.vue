<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from '@/composables/useI18n'
import { useToastStore } from '@/stores/toast'
import { formatBytes, formatDateTime } from '@/utils/format'
import { icons } from '@/utils/icons'
import { api, type BackupFile, type BackupStatus, type DirEntry } from '@/api'
import PageHeader from '@/components/PageHeader.vue'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import DialogCloseButton from '@/components/DialogCloseButton.vue'
import BackupDialog from '@/components/directories/BackupDialog.vue'
import RestoreDialog from '@/components/directories/RestoreDialog.vue'
import { useBodyScrollLock } from '@/composables/useBodyScrollLock'
import { useDialogA11y } from '@/composables/useDialogA11y'
import {
  consumeFnosAuthReturn,
  onPickedFromCallback,
  openFileManager,
  pickDirectory,
} from '@/utils/directoryPicker'

const { t } = useI18n()
const toast = useToastStore()

const dirs = ref<DirEntry[]>([])
const backups = ref<BackupFile[]>([])
const backupDir = ref('')
const loading = ref(true)
const deletingBackup = ref<string | null>(null)

// 备份/恢复都在服务端异步跑，页头只关心「有没有在跑」来显示小转圈。
const backupJob = ref<BackupStatus | null>(null)
const backupRunning = computed(() => !!backupJob.value?.running)

const backupVisible = ref(false)
const restoreVisible = ref(false)

// ---------- 添加目录 ----------
const addOpen = ref(false)
const addPanel = ref<HTMLElement | null>(null)
const addPath = ref('')
const addLabel = ref('')
const addError = ref('')
const adding = ref(false)
const picking = ref(false)
useBodyScrollLock(addOpen)
useDialogA11y(addOpen, addPanel, { onClose: () => (addOpen.value = false) })

// ---------- 移除目录 ----------
const removeTarget = ref<DirEntry | null>(null)
const removeOpen = ref(false)
const removeBusy = ref(false)

// ---------- 删除备份 ----------
const deleteBackupTarget = ref<BackupFile | null>(null)
const deleteBackupOpen = ref(false)

const mainDir = computed(() => dirs.value.find((d) => d.kind === 'magpie-data') || null)
const backupEntry = computed(() => dirs.value.find((d) => d.kind === 'backup') || null)
const extraDirs = computed(() => dirs.value.filter((d) => d.kind === 'extra'))
const backupPath = computed(() => backupEntry.value?.path || backupDir.value)

async function load() {
  loading.value = true
  try {
    const [d, b] = await Promise.all([api.directories(), api.backups()])
    dirs.value = d.data ?? []
    backups.value = b.data ?? []
    backupDir.value = b.dir || ''
  } catch (e) {
    toast.show((e as Error).message || t('common_network_error'), 'error')
  } finally {
    loading.value = false
  }
}

async function refreshJob() {
  try {
    backupJob.value = await api.backupStatus()
  } catch {
    /* 忽略 */
  }
}

// ---------- 打开目录 ----------
function openDir(path: string) {
  void openFileManager(path)
}

// ---------- 修改备份目录 ----------
const backupDirBusy = ref(false)

async function chooseBackupDir() {
  if (backupDirBusy.value) return
  backupDirBusy.value = true
  try {
    const path = await pickDirectory()
    if (!path) return
    await applyBackupDir(path)
  } finally {
    backupDirBusy.value = false
  }
}

async function applyBackupDir(path: string) {
  if (!path || path === backupPath.value) return
  try {
    const current = await api.getSettings()
    await api.saveSettings({ ...current, backupDir: path })
    toast.show(t('settings_backup_dir_picked', { path }), 'success')
    await load()
  } catch (e) {
    toast.show((e as Error).message || t('common_op_failed'), 'error')
  }
}

// ---------- 添加目录 ----------
function openAdd() {
  addPath.value = ''
  addLabel.value = ''
  addError.value = ''
  addOpen.value = true
}

async function pickAddPath() {
  if (picking.value) return
  picking.value = true
  try {
    const path = await pickDirectory()
    if (path) addPath.value = path
  } finally {
    picking.value = false
  }
}

async function submitAdd() {
  const p = addPath.value.trim()
  if (!p) return
  adding.value = true
  addError.value = ''
  try {
    await api.addDirectory(p, addLabel.value.trim())
    addOpen.value = false
    toast.show(t('directory_added'), 'success')
    await load()
  } catch (e) {
    addError.value = (e as Error).message || t('directory_not_exist')
  } finally {
    adding.value = false
  }
}

// ---------- 移除目录 ----------
function askRemove(d: DirEntry) {
  removeTarget.value = d
  removeOpen.value = true
}

async function confirmRemove() {
  const d = removeTarget.value
  if (!d) return
  removeBusy.value = true
  try {
    await api.removeDirectory(d.id)
    removeOpen.value = false
    removeTarget.value = null
    await load()
  } catch (e) {
    toast.show((e as Error).message || t('common_op_failed'), 'error')
  } finally {
    removeBusy.value = false
  }
}

// ---------- 备份/恢复 ----------
function openRestore() {
  if (!backups.value.length) {
    toast.show(t('directory_restore_empty'), 'info')
    return
  }
  restoreVisible.value = true
}

async function afterJob() {
  await refreshJob()
  await load()
}

function askDeleteBackup(b: BackupFile) {
  deleteBackupTarget.value = b
  deleteBackupOpen.value = true
}

async function confirmDeleteBackup() {
  const b = deleteBackupTarget.value
  if (!b) return
  deletingBackup.value = b.name
  try {
    await api.deleteBackup(b.name)
    deleteBackupOpen.value = false
    deleteBackupTarget.value = null
    await load()
  } catch (e) {
    toast.show((e as Error).message || t('common_op_failed'), 'error')
  } finally {
    deletingBackup.value = null
  }
}

let jobTimer: number | undefined

let offPicked: (() => void) | null = null

onMounted(async () => {
  await load()
  await refreshJob()
  // 页头的小转圈：备份/恢复在后台跑的时候也要能看见
  jobTimer = window.setInterval(() => {
    if (backupRunning.value) void refreshJob()
  }, 2000)

  offPicked = onPickedFromCallback((path) => {
    if (path) void applyBackupDir(path)
  })
  const path = consumeFnosAuthReturn()
  if (path) void applyBackupDir(path)
})

onBeforeUnmount(() => {
  if (jobTimer) window.clearInterval(jobTimer)
  offPicked?.()
  offPicked = null
})
</script>

<template>
  <div class="px-4 sm:px-8 pt-3 sm:pt-4 pb-8 sm:pb-12 max-w-6xl mx-auto">
    <PageHeader :title="t('nav_directory')" :icon="icons.folder" sticky>
      <button class="g-btn-danger h-8 px-3 text-xs flex-shrink-0" @click="openRestore">
        {{ t('directory_restore') }}
      </button>
      <!-- 备份进行中也保持可点：点开就是进度视图，只是加个小转圈 -->
      <button class="g-btn-secondary h-8 px-3 text-xs flex-shrink-0" @click="backupVisible = true">
        <span
          v-if="backupRunning"
          class="inline-block w-3 h-3 mr-1.5 rounded-full border-2 border-line dark:border-[#2A2A32] border-t-brand animate-spin align-[-2px]"></span>
        {{ t('directory_backup') }}
      </button>
      <button class="g-btn-secondary h-8 px-3 text-xs flex-shrink-0" @click="openAdd">{{ t('directory_add') }}</button>
    </PageHeader>

    <div class="g-card-grid g-fade-in mt-3">
      <!-- magpie 数据目录：控制台的核心目录，高亮 -->
      <article
        v-if="mainDir"
        class="g-card g-card-hover p-4 flex flex-col border-brand/40 dark:border-brand/40 bg-brand/[0.03] dark:bg-brand/[0.05]">
        <div class="flex flex-col gap-1 min-w-0">
          <span class="inline-flex items-center gap-1 px-2 py-1 rounded-full text-xs font-medium bg-brand/10 text-brand self-start">
            {{ t('directory_main_badge') }}
          </span>
          <span class="font-mono text-sm text-ink dark:text-white break-all mt-1.5">{{ mainDir.path }}</span>
          <span v-if="mainDir.label" class="text-xs text-ink-soft truncate">{{ mainDir.label }}</span>
        </div>
        <p class="text-[11px] text-ink-faint mt-2 flex flex-wrap items-center gap-x-3 gap-y-0.5">
          <span>{{ formatBytes(mainDir.sizeBytes) }}</span>
          <span v-if="mainDir.exists">{{ t('directory_entries', { n: mainDir.entries }) }}</span>
          <span v-if="!mainDir.exists" class="text-danger-ink">{{ t('directory_not_exists') }}</span>
        </p>
        <div class="flex flex-wrap items-center gap-2 mt-auto pt-3 border-t border-line dark:border-[#2A2A32]">
          <button class="g-btn-secondary h-8 px-3 text-xs" :disabled="!mainDir.exists" @click="openDir(mainDir.path)">
            {{ t('directory_open') }}
          </button>
        </div>
      </article>

      <!-- 备份目录 -->
      <article v-if="backupPath" class="g-card g-card-hover p-4 flex flex-col">
        <div class="flex flex-col gap-1 min-w-0">
          <span class="inline-flex items-center gap-1 px-2 py-1 rounded-full text-xs font-medium bg-black/5 dark:bg-white/10 text-ink-soft self-start">
            {{ t('directory_backup_badge') }}
          </span>
          <span class="font-mono text-sm text-ink dark:text-white break-all mt-1.5">{{ backupPath }}</span>
        </div>
        <p class="text-[11px] text-ink-faint mt-2">
          {{ backups.length ? t('directory_entries', { n: backups.length }) : t('directory_no_backups') }}
        </p>
        <div class="flex flex-wrap items-center gap-2 mt-auto pt-3 border-t border-line dark:border-[#2A2A32]">
          <button class="g-btn-secondary h-8 px-3 text-xs" @click="openDir(backupPath)">
            {{ t('directory_open') }}
          </button>
          <button class="g-btn-secondary h-8 px-3 text-xs" :disabled="backupDirBusy" @click="chooseBackupDir">
            {{ t('directory_change') }}
          </button>
        </div>
      </article>

      <!-- 自定义目录 -->
      <article v-for="d in extraDirs" :key="d.id" class="g-card g-card-hover p-4 flex flex-col">
        <div class="flex flex-col gap-1 min-w-0">
          <span class="inline-flex items-center gap-1 px-2 py-1 rounded-full text-xs font-medium bg-black/5 dark:bg-white/10 text-ink-soft self-start">
            {{ d.label || t('directory_kind_extra') }}
          </span>
          <span class="font-mono text-sm text-ink dark:text-white break-all mt-1.5">{{ d.path }}</span>
        </div>
        <p class="text-[11px] text-ink-faint mt-2 flex flex-wrap items-center gap-x-3 gap-y-0.5">
          <span>{{ formatBytes(d.sizeBytes) }}</span>
          <span v-if="d.exists">{{ t('directory_entries', { n: d.entries }) }}</span>
          <span v-if="!d.exists" class="text-danger-ink">{{ t('directory_not_exists') }}</span>
        </p>
        <div class="flex flex-wrap items-center gap-2 mt-auto pt-3 border-t border-line dark:border-[#2A2A32]">
          <button class="g-btn-secondary h-8 px-3 text-xs" :disabled="!d.exists" @click="openDir(d.path)">
            {{ t('directory_open') }}
          </button>
          <button class="g-btn-danger h-8 px-3 text-xs" @click="askRemove(d)">
            {{ t('common_remove') }}
          </button>
        </div>
      </article>

      <!-- 加载中 / 空态 -->
      <article v-if="loading" class="g-card p-10 flex items-center justify-center py-16 col-span-full">
        <span class="inline-block w-5 h-5 rounded-full border-2 border-line dark:border-[#2A2A32] border-t-brand animate-spin"></span>
      </article>
      <article
        v-else-if="!mainDir && !backupPath && !extraDirs.length"
        class="g-card p-10 flex flex-col items-center justify-center text-center py-16 col-span-full">
        <span class="w-12 h-12 rounded-full bg-brand/10 text-brand flex items-center justify-center mb-3">
          <span class="w-6 h-6 inline-block" v-html="icons.folder"></span>
        </span>
        <p class="text-sm font-medium text-ink dark:text-white">{{ t('directory_empty_title') }}</p>
        <p class="text-xs text-ink-faint mt-1 max-w-sm">{{ t('directory_empty_desc') }}</p>
      </article>
    </div>

    <!-- 备份列表 -->
    <section class="g-card p-5 mt-4">
      <div class="flex flex-wrap items-baseline justify-between gap-2">
        <h2 class="font-display text-base font-semibold text-ink dark:text-white">{{ t('directory_backup') }}</h2>
        <span class="text-[11px] text-ink-faint font-mono truncate" :title="backupPath">
          {{ t('directory_backup_dir_label') }}: {{ backupPath || '—' }}
        </span>
      </div>

      <p v-if="!backups.length" class="text-xs text-ink-faint py-6 text-center">{{ t('directory_no_backups') }}</p>

      <ul v-else class="mt-3 flex flex-col divide-y divide-line dark:divide-[#2A2A32]">
        <li v-for="b in backups" :key="b.name" class="py-2.5 first:pt-0 flex items-center gap-3">
          <div class="min-w-0 flex-1">
            <p class="font-mono text-xs text-ink dark:text-white truncate" :title="b.name">{{ b.name }}</p>
            <p class="text-[11px] text-ink-faint mt-0.5">
              <span class="font-mono">{{ formatBytes(b.sizeBytes) }}</span>
              · <span class="font-mono">{{ formatDateTime(b.createdAt) }}</span>
            </p>
          </div>
          <button
            class="g-btn-danger h-7 px-2 text-[11px] shrink-0"
            :disabled="deletingBackup === b.name || backupRunning"
            @click="askDeleteBackup(b)">
            {{ t('common_delete') }}
          </button>
        </li>
      </ul>
    </section>

    <BackupDialog v-model:visible="backupVisible" @done="afterJob" />
    <RestoreDialog v-model:visible="restoreVisible" :backups="backups" @done="afterJob" />

    <!-- 添加目录 -->
    <Teleport to="body">
      <div v-if="addOpen" class="fixed inset-0 z-50 flex items-center justify-center p-4 backdrop-blur-sm" @click.self="addOpen = false">
        <div class="g-modal-mask"></div>
        <div
          ref="addPanel"
          class="relative w-full max-w-md bg-white dark:bg-[#16161B] border border-line dark:border-[#2A2A32] rounded-xl shadow-card p-6 outline-none"
          role="dialog"
          aria-modal="true"
          tabindex="-1">
          <DialogCloseButton :label="t('common_close')" @close="addOpen = false" />
          <h3 class="g-dialog-title font-display text-base font-semibold text-ink dark:text-white pr-10">{{ t('directory_add_title') }}</h3>

          <button class="g-btn-secondary w-full mt-4 h-9 text-xs" :disabled="picking" @click="pickAddPath">
            {{ picking ? t('common_loading') : t('settings_backup_dir_pick') }}
          </button>

          <label class="block mt-4">
            <span class="text-xs text-ink-soft">{{ t('directory_add_path') }}</span>
            <input v-model="addPath" class="g-input w-full mt-1 font-mono text-xs" :placeholder="t('directory_add_path_hint')" data-autofocus @keydown.enter="submitAdd" />
          </label>
          <label class="block mt-3">
            <span class="text-xs text-ink-soft">{{ t('directory_add_label') }}</span>
            <input v-model="addLabel" class="g-input w-full mt-1" @keydown.enter="submitAdd" />
          </label>

          <p v-if="addError" class="text-xs text-danger-ink mt-3 break-all">{{ addError }}</p>

          <div class="g-dialog-actions mt-5">
            <button class="g-btn-secondary" @click="addOpen = false">{{ t('common_cancel') }}</button>
            <button class="g-btn-primary" :disabled="adding || !addPath.trim()" @click="submitAdd">
              {{ adding ? t('common_loading') : t('common_add') }}
            </button>
          </div>
        </div>
      </div>
    </Teleport>

    <ConfirmDialog
      v-model:visible="removeOpen"
      :title="t('common_remove')"
      :message="t('directory_remove_confirm')"
      :confirm-text="t('common_remove')"
      danger
      :confirm-loading="removeBusy"
      @confirm="confirmRemove"
      @cancel="removeOpen = false" />

    <ConfirmDialog
      v-model:visible="deleteBackupOpen"
      :title="t('common_delete')"
      :message="t('directory_backup_delete_confirm')"
      :confirm-text="t('common_delete')"
      danger
      :confirm-loading="!!deletingBackup"
      @confirm="confirmDeleteBackup"
      @cancel="deleteBackupOpen = false" />
  </div>
</template>
