<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from '@/composables/useI18n'
import { useToastStore } from '@/stores/toast'
import { formatBytes, formatDateTime } from '@/utils/format'
import { icons } from '@/utils/icons'
import { api, type BackupFile, type DirEntry } from '@/api'
import PageHeader from '@/components/PageHeader.vue'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import DialogCloseButton from '@/components/DialogCloseButton.vue'
import { useBodyScrollLock } from '@/composables/useBodyScrollLock'
import { useDialogA11y } from '@/composables/useDialogA11y'

const { t } = useI18n()
const toast = useToastStore()

const dirs = ref<DirEntry[]>([])
const backups = ref<BackupFile[]>([])
const backupDir = ref('')
const loading = ref(true)
const backingUp = ref(false)
const restoring = ref(false)
const deletingBackup = ref<string | null>(null)

// ---------- 添加目录 ----------
const addOpen = ref(false)
const addPanel = ref<HTMLElement | null>(null)
const addPath = ref('')
const addLabel = ref('')
const addError = ref('')
const adding = ref(false)
useBodyScrollLock(() => addOpen.value)
useDialogA11y(() => addOpen.value, addPanel, { onClose: () => (addOpen.value = false) })

// ---------- 恢复备份 ----------
const restoreOpen = ref(false)
const restorePanel = ref<HTMLElement | null>(null)
const restoreName = ref('')
useBodyScrollLock(() => restoreOpen.value)
useDialogA11y(() => restoreOpen.value, restorePanel, { onClose: () => (restoreOpen.value = false) })

// ---------- 移除目录 ----------
const removeTarget = ref<DirEntry | null>(null)
const removeOpen = ref(false)
const removeBusy = ref(false)

// ---------- 删除备份 ----------
const deleteBackupTarget = ref<BackupFile | null>(null)
const deleteBackupOpen = ref(false)

const workspaceDir = computed(() => dirs.value.find((d) => d.kind === 'workspace')?.path || '')

function kindLabel(kind: DirEntry['kind']): string {
  switch (kind) {
    case 'magpie-data':
      return t('directory_kind_magpie_data')
    case 'backup':
      return t('directory_kind_backup')
    case 'workspace':
      return t('directory_kind_workspace')
    default:
      return t('directory_kind_extra')
  }
}

// 自定义目录可以移除；magpie 数据目录与备份目录是控制台自己推导出来的，不给移除按钮。
const canRemove = (d: DirEntry) => d.kind === 'extra'
// 备份目录 / 工作目录可设为工作目录；magpie 数据目录是只读参照，不参与。
const canSetWorkspace = (d: DirEntry) => d.exists && d.kind !== 'magpie-data'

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

function openAdd() {
  addPath.value = ''
  addLabel.value = ''
  addError.value = ''
  addOpen.value = true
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

async function setWorkspace(d: DirEntry) {
  try {
    await api.setWorkspace(d.path)
    toast.show(t('directory_workspace_set'), 'success')
    await load()
  } catch (e) {
    toast.show((e as Error).message || t('common_op_failed'), 'error')
  }
}

async function clearWorkspace() {
  try {
    await api.setWorkspace('')
    toast.show(t('directory_workspace_cleared'), 'success')
    await load()
  } catch (e) {
    toast.show((e as Error).message || t('common_op_failed'), 'error')
  }
}

async function createBackup() {
  if (backingUp.value) return
  backingUp.value = true
  try {
    const b = await api.createBackup()
    toast.show(t('directory_backup_done', { name: b.name }), 'success')
    await load()
  } catch (e) {
    toast.show(t('directory_backup_failed', { error: (e as Error).message }), 'error')
  } finally {
    backingUp.value = false
  }
}

function openRestore() {
  if (!backups.value.length) {
    toast.show(t('directory_restore_empty'), 'info')
    return
  }
  // 默认选中最新的一份（列表已按时间倒序）
  restoreName.value = backups.value[0].name
  restoreOpen.value = true
}

async function confirmRestore() {
  if (!restoreName.value) return
  restoring.value = true
  try {
    const r = await api.restoreBackup(restoreName.value)
    restoreOpen.value = false
    toast.show(t('directory_restore_done', { files: r.files }), 'success')
    await load()
  } catch (e) {
    toast.show(t('directory_restore_failed', { error: (e as Error).message }), 'error')
  } finally {
    restoring.value = false
  }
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

onMounted(load)
</script>

<template>
  <div class="px-4 sm:px-8 pt-3 sm:pt-4 pb-8 sm:pb-12 max-w-6xl mx-auto">
    <PageHeader :title="t('nav_directory')" :icon="icons.folder" sticky>
      <div class="flex items-center gap-2">
        <button class="g-btn-secondary h-8 px-3 text-xs" :disabled="backingUp" @click="createBackup">
          <span v-if="backingUp" class="inline-block w-3 h-3 mr-1.5 rounded-full border-2 border-line dark:border-[#2A2A32] border-t-brand animate-spin align-[-2px]"></span>
          {{ backingUp ? t('directory_backing_up') : t('directory_backup') }}
        </button>
        <button class="g-btn-secondary h-8 px-3 text-xs" :disabled="restoring" @click="openRestore">
          {{ t('directory_restore') }}
        </button>
        <button class="g-btn-secondary h-8 px-3 text-xs" @click="openAdd">{{ t('directory_add') }}</button>
      </div>
    </PageHeader>

    <p v-if="loading" class="text-xs text-ink-faint py-10 text-center">{{ t('common_loading') }}</p>

    <template v-else>
      <!-- 目录卡片 -->
      <div class="g-card-grid g-fade-in mt-3">
        <article
          v-for="d in dirs"
          :key="d.id"
          class="g-card g-card-hover p-4 flex flex-col"
          :class="d.kind === 'magpie-data' ? 'border-brand/40 bg-brand/[0.03]' : ''">
          <div class="flex items-start justify-between gap-2">
            <span class="inline-flex items-center gap-1 px-2 py-1 rounded-full text-[11px] font-medium bg-brand/10 text-brand">
              {{ kindLabel(d.kind) }}
            </span>
            <span v-if="!d.exists" class="px-2 py-1 rounded-full text-[11px] font-medium bg-danger/10 text-danger-ink">
              {{ t('directory_not_exists') }}
            </span>
          </div>

          <p class="font-mono text-sm text-ink dark:text-white break-all mt-2.5">{{ d.path }}</p>
          <p v-if="d.label" class="text-xs text-ink-soft mt-1 truncate">{{ d.label }}</p>

          <p class="text-[11px] text-ink-faint mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-0.5">
            <span>{{ formatBytes(d.sizeBytes) }}</span>
            <span v-if="d.exists">{{ t('directory_entries', { n: d.entries }) }}</span>
            <span v-if="workspaceDir && d.path === workspaceDir" class="text-brand">· {{ t('directory_kind_workspace') }}</span>
          </p>

          <div class="flex flex-wrap items-center gap-2 mt-auto pt-3 border-t border-line dark:border-[#2A2A32]">
            <button
              v-if="canSetWorkspace(d)"
              class="g-btn-ghost h-7 px-2 text-[11px]"
              :disabled="d.path === workspaceDir"
              @click="setWorkspace(d)">
              {{ d.path === workspaceDir ? t('directory_kind_workspace') : t('directory_set_workspace') }}
            </button>
            <button
              v-if="canRemove(d)"
              class="g-btn-danger h-7 px-2 text-[11px]"
              @click="askRemove(d)">
              {{ t('common_remove') }}
            </button>
          </div>
        </article>
      </div>

      <p v-if="workspaceDir" class="mt-3">
        <button class="text-xs font-medium text-brand hover:underline" @click="clearWorkspace">
          {{ t('directory_clear_workspace') }}
        </button>
      </p>

      <!-- 备份列表 -->
      <section class="g-card p-5 mt-4">
        <div class="flex flex-wrap items-baseline justify-between gap-2">
          <h2 class="font-display text-base font-semibold text-ink dark:text-white">{{ t('directory_backup') }}</h2>
          <span class="text-[11px] text-ink-faint font-mono truncate" :title="backupDir">
            {{ t('directory_backup_dir_label') }}: {{ backupDir || '—' }}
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
            <button class="g-btn-danger h-7 px-2 text-[11px] shrink-0" :disabled="deletingBackup === b.name" @click="askDeleteBackup(b)">
              {{ t('common_delete') }}
            </button>
          </li>
        </ul>
      </section>
    </template>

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

    <!-- 恢复备份 -->
    <Teleport to="body">
      <div v-if="restoreOpen" class="fixed inset-0 z-50 flex items-center justify-center p-4 backdrop-blur-sm" @click.self="restoreOpen = false">
        <div class="g-modal-mask"></div>
        <div
          ref="restorePanel"
          class="relative w-full max-w-md bg-white dark:bg-[#16161B] border border-line dark:border-[#2A2A32] rounded-xl shadow-card p-6 outline-none"
          role="dialog"
          aria-modal="true"
          tabindex="-1">
          <DialogCloseButton :label="t('common_close')" @close="restoreOpen = false" />
          <h3 class="g-dialog-title font-display text-base font-semibold text-ink dark:text-white pr-10">{{ t('directory_restore_title') }}</h3>
          <p class="text-xs text-ink-soft mt-2 leading-5">{{ t('directory_restore_confirm') }}</p>

          <label class="block mt-4">
            <select v-model="restoreName" class="g-input w-full text-xs font-mono" data-autofocus>
              <option v-for="b in backups" :key="b.name" :value="b.name">
                {{ b.name }} · {{ formatBytes(b.sizeBytes) }}
              </option>
            </select>
          </label>

          <div class="g-dialog-actions mt-5">
            <button class="g-btn-secondary" @click="restoreOpen = false">{{ t('common_cancel') }}</button>
            <button class="g-btn-danger" :disabled="restoring" @click="confirmRestore">
              {{ restoring ? t('common_loading') : t('directory_restore') }}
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
