<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from '@/composables/useI18n'
import { useToastStore } from '@/stores/toast'
import { useBodyScrollLock } from '@/composables/useBodyScrollLock'
import { useDialogA11y } from '@/composables/useDialogA11y'
import { icons } from '@/utils/icons'
import { formatBytes, formatDateTime } from '@/utils/format'
import { api, type InstallStatus, type VersionsPayload } from '@/api'
import DialogCloseButton from '@/components/DialogCloseButton.vue'
import ConfirmDialog from '@/components/ConfirmDialog.vue'

// 版本管理弹窗：列已安装版本 + 可下载版本，负责下载进度、切换与删除。
// 数据全部来自控制台自己的 /api/versions（后端去 GitHub releases 取列表、
// 下载到 <数据目录>/magpie/versions/<ver>/，并校验 SHA256）。
const props = defineProps<{
  visible: boolean
  /** 打开时立刻开始下载的版本号（概览页「更新到 vX」用）。 */
  initialInstall?: string
}>()

const emit = defineEmits<{
  (e: 'update:visible', v: boolean): void
  (e: 'changed'): void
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

const data = ref<VersionsPayload | null>(null)
const loading = ref(false)
const loadError = ref('')
const busyVersion = ref('')
const install = ref<InstallStatus | null>(null)
const needRestart = ref(false)

const confirmDelete = ref('')
const confirmVisible = ref(false)

let pollTimer: number | null = null

function stopPolling() {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
}

async function load(force = false) {
  loading.value = true
  loadError.value = ''
  try {
    data.value = await api.versions(force)
  } catch (e) {
    loadError.value = (e as Error).message
  } finally {
    loading.value = false
  }
}

async function pollInstall() {
  try {
    const st = await api.installStatus()
    install.value = st
    if (st.running) return
    // 一轮安装结束：成功则刷新列表并通知概览页重新取状态（新版本可能已切换到运行中的 magpie）
    stopPolling()
    if (st.phase === 'done') {
      toast.show(t('version_install_done', { version: st.version }), 'success')
      await load(true)
      emit('changed')
    } else if (st.phase === 'error') {
      toast.show(t('version_install_failed', { error: st.error || t('common_unknown') }), 'error')
    }
    busyVersion.value = ''
  } catch {
    // 轮询失败（服务重启等）就停下，避免无限打点
    stopPolling()
    busyVersion.value = ''
  }
}

function startPolling() {
  stopPolling()
  pollTimer = window.setInterval(() => void pollInstall(), 800)
}

async function installVersion(version: string) {
  if (busyVersion.value) return
  busyVersion.value = version
  try {
    await api.installVersion(version)
    startPolling()
    void pollInstall()
  } catch (e) {
    busyVersion.value = ''
    toast.show((e as Error).message || t('common_op_failed'), 'error')
  }
}

async function activate(version: string) {
  try {
    const res = await api.activateVersion(version)
    toast.show(t('version_activate_done', { version }), 'success')
    needRestart.value = res.needRestart
    await load(true)
    emit('changed')
  } catch (e) {
    toast.show((e as Error).message || t('common_op_failed'), 'error')
  }
}

async function restartNow() {
  try {
    await api.restartMagpie()
    needRestart.value = false
    toast.show(t('overview_restarted'), 'success')
    emit('changed')
  } catch (e) {
    toast.show((e as Error).message || t('common_op_failed'), 'error')
  }
}

function askDelete(version: string) {
  confirmDelete.value = version
  confirmVisible.value = true
}

async function removeVersion() {
  const version = confirmDelete.value
  if (!version) return
  try {
    await api.deleteVersion(version)
    confirmVisible.value = false
    confirmDelete.value = ''
    await load(true)
  } catch (e) {
    toast.show((e as Error).message || t('common_op_failed'), 'error')
  }
}

const progressPct = computed(() => {
  const s = install.value
  if (!s || !s.running || s.total <= 0) return 0
  return Math.min(100, Math.round((s.received / s.total) * 100))
})

const installLabel = computed(() => {
  const s = install.value
  if (!s) return ''
  if (s.phase === 'verifying') return t('version_verifying', { version: s.version })
  return t('version_downloading', { version: s.version })
})

watch(
  () => props.visible,
  (v) => {
    if (!v) {
      stopPolling()
      return
    }
    needRestart.value = false
    void load().then(() => {
      if (props.initialInstall) void installVersion(props.initialInstall)
    })
  }
)

onBeforeUnmount(stopPolling)
</script>

<template>
  <Teleport to="body">
    <div
      v-if="visible"
      class="fixed inset-0 z-50 flex items-center justify-center p-3 sm:p-6 backdrop-blur-sm"
      @click.self="close"
    >
      <div class="absolute inset-0 g-modal-mask" aria-hidden="true"></div>

      <div
        ref="panel"
        class="relative w-full max-w-2xl max-h-[calc(100dvh-2rem)] flex flex-col bg-white dark:bg-[#16161B] border border-line dark:border-[#2A2A32] rounded-xl shadow-card p-5 outline-none"
        role="dialog"
        aria-modal="true"
        tabindex="-1"
      >
        <div class="flex items-start justify-between gap-3 shrink-0">
          <div class="min-w-0">
            <h3 class="g-dialog-title font-display text-base font-semibold">{{ t('version_title') }}</h3>
            <p v-if="data" class="text-xs text-ink-faint mt-1">
              {{ t('version_current') }} ·
              <span class="font-mono">{{ data.currentVersion || t('version_not_running') }}</span>
              <span v-if="data.platform" class="ml-2">· {{ t('version_platform', { platform: data.platform }) }}</span>
            </p>
          </div>
          <div class="flex items-center gap-1 shrink-0">
            <button
              class="g-btn-ghost !h-8 !px-2 !text-xs"
              :title="t('version_refresh')"
              @click="load(true)"
            >
              <span class="w-4 h-4 inline-block" :class="{ 'animate-spin': loading }" v-html="icons.refresh"></span>
            </button>
            <DialogCloseButton :label="t('common_close')" @close="close" class="!static !top-0" />
          </div>
        </div>

        <!-- 下载进度：固定在顶部，切到列表任何位置都能看见 -->
        <div v-if="install && install.running" class="mt-4 shrink-0">
          <div class="flex items-center justify-between text-xs text-ink-soft mb-1.5">
            <span>{{ installLabel }}</span>
            <span class="font-mono">{{ progressPct }}%</span>
          </div>
          <div class="h-1.5 rounded-full bg-black/[0.06] dark:bg-white/[0.08] overflow-hidden">
            <div class="h-full bg-brand transition-all duration-300" :style="{ width: progressPct + '%' }"></div>
          </div>
        </div>

        <!-- magpie 不是控制台启动的时候，控制台没有权限重启它，按钮点了只会报错 -->
        <p v-if="needRestart && data?.managed" class="mt-4 shrink-0 text-xs rounded-lg bg-warning/10 text-warning-ink px-3 py-2 flex items-center gap-2">
          <span class="flex-1">{{ t('version_need_restart') }}</span>
          <button class="font-medium underline" @click="restartNow">{{ t('version_restart_now') }}</button>
        </p>
        <p v-else-if="needRestart" class="mt-4 shrink-0 text-xs rounded-lg bg-warning/10 text-warning-ink px-3 py-2">
          {{ t('version_need_restart') }}
        </p>

        <p v-if="data && !data.managed" class="mt-3 shrink-0 text-[11px] text-ink-faint">{{ t('version_unmanaged_hint') }}</p>
        <!-- 当前选中的二进制跑不起来（0.1.2 之前在 Linux 上装成了桌面版，缺 WebKitGTK） -->
        <p v-if="data?.activeBroken" class="mt-3 shrink-0 text-xs rounded-lg bg-danger/10 text-danger-ink px-3 py-2">
          {{ t('version_active_broken') }}
        </p>
        <p v-if="loadError" class="mt-3 shrink-0 text-xs text-danger-ink">{{ t('version_load_failed', { error: loadError }) }}</p>

        <div class="mt-4 flex-1 min-h-0 overflow-y-auto -mx-1 px-1">
          <p v-if="loading && !data" class="text-sm text-ink-soft py-6 text-center">{{ t('common_loading') }}</p>

          <template v-else-if="data">
            <h4 class="text-xs font-semibold text-ink-soft uppercase tracking-wide">{{ t('version_installed_section') }}</h4>
            <p v-if="data.installed.length === 0" class="text-sm text-ink-soft mt-2">{{ t('version_empty_installed') }}</p>
            <ul v-else class="mt-2 flex flex-col gap-2">
              <li
                v-for="v in data.installed"
                :key="v.version"
                class="rounded-xl border border-line dark:border-[#2A2A32] px-3 py-2.5 flex flex-wrap items-center gap-x-3 gap-y-1.5"
              >
                <span class="font-mono text-sm font-semibold">{{ v.version }}</span>
                <span
                  v-if="v.active"
                  class="px-1.5 py-0.5 rounded text-[11px] font-medium bg-brand/10 text-brand"
                >{{ t('version_active') }}</span>
                <span class="text-xs text-ink-faint">{{ formatBytes(v.sizeBytes) }}</span>
                <span class="text-xs text-ink-faint hidden sm:inline">{{ t('version_installed_at', { time: formatDateTime(v.installedAt) }) }}</span>
                <span class="ml-auto flex items-center gap-2">
                  <button
                    v-if="!v.active"
                    class="g-btn-secondary !h-8 !px-3 !text-xs"
                    :disabled="!!busyVersion"
                    @click="activate(v.version)"
                  >{{ t('version_use') }}</button>
                  <button
                    v-if="!v.active"
                    class="g-btn-ghost !h-8 !px-3 !text-xs text-danger-ink"
                    :disabled="!!busyVersion"
                    @click="askDelete(v.version)"
                  >{{ t('version_delete') }}</button>
                </span>
              </li>
            </ul>

            <h4 class="text-xs font-semibold text-ink-soft uppercase tracking-wide mt-5">{{ t('version_remote_section') }}</h4>
            <p v-if="data.remote.length === 0" class="text-sm text-ink-soft mt-2">{{ t('version_empty_remote') }}</p>
            <ul v-else class="mt-2 flex flex-col gap-2">
              <li
                v-for="v in data.remote"
                :key="v.version"
                class="rounded-xl border border-line dark:border-[#2A2A32] px-3 py-2.5 flex flex-wrap items-center gap-x-3 gap-y-1.5"
              >
                <span class="font-mono text-sm font-semibold">{{ v.version }}</span>
                <span
                  v-if="v.version === data.latest"
                  class="px-1.5 py-0.5 rounded text-[11px] font-medium bg-brand/10 text-brand"
                >{{ t('version_latest_badge') }}</span>
                <span class="text-xs text-ink-faint">{{ formatBytes(v.sizeBytes) }}</span>
                <span class="text-xs text-ink-faint hidden sm:inline">{{ t('version_published', { time: formatDateTime(v.published) }) }}</span>
                <span class="ml-auto">
                  <span v-if="v.installed" class="text-xs text-ink-faint">{{ t('version_installed_badge') }}</span>
                  <button
                    v-else
                    class="g-btn-secondary !h-8 !px-3 !text-xs"
                    :disabled="!!busyVersion"
                    @click="installVersion(v.version)"
                  >{{ t('version_install') }}</button>
                </span>
              </li>
            </ul>
          </template>
        </div>
      </div>
    </div>
  </Teleport>

  <ConfirmDialog
    v-model:visible="confirmVisible"
    :title="t('version_delete')"
    :message="t('version_delete_confirm', { version: confirmDelete })"
    :confirm-text="t('version_delete')"
    danger
    @confirm="removeVersion"
    @cancel="confirmVisible = false"
  />
</template>
