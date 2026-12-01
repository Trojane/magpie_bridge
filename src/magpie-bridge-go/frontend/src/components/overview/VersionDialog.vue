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

const confirmDisable = ref('')
const disableConfirmVisible = ref(false)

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
    } else if (st.phase === 'cancelled') {
      // 取消是用户主动的，不用报错；列表里该版本仍然是「可下载」
      await load(true)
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

// 取消下载：后端把 phase 置成 cancelled 并取消请求的 context，正在写的 .part 会被删掉。
// 这里不立刻清 busyVersion，等轮询看到 phase 变成 cancelled 再收尾，避免状态闪一下。
const cancelling = ref(false)

async function cancelInstall() {
  if (cancelling.value) return
  cancelling.value = true
  try {
    await api.cancelInstall()
    toast.show(t('version_cancelled', { version: busyVersion.value }), 'info')
  } catch (e) {
    toast.show((e as Error).message || t('common_op_failed'), 'error')
  } finally {
    cancelling.value = false
    void pollInstall()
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

// 停用：停掉 magpie 进程，并且不再使用这个版本。
// 不会自动切到别的版本 —— 用户明确要求「只有点击切换并启动才可以切换版本」。
function askDisable(version: string) {
  confirmDisable.value = version
  disableConfirmVisible.value = true
}

async function disableVersion() {
  const version = confirmDisable.value
  try {
    await api.disableVersion(version)
    disableConfirmVisible.value = false
    confirmDisable.value = ''
    toast.show(t('version_disable_done', { version }), 'success')
    await load(true)
    emit('changed')
  } catch (e) {
    toast.show((e as Error).message || t('common_op_failed'), 'error')
  }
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

// 版本号按「点分数字」比较，与后端 compareVersions 一致；不是数字段时退回字符串比较。
function compareVersions(a: string, b: string): number {
  const pa = a.replace(/^v/, '').split('.').map((n) => parseInt(n, 10))
  const pb = b.replace(/^v/, '').split('.').map((n) => parseInt(n, 10))
  const len = Math.max(pa.length, pb.length)
  for (let i = 0; i < len; i++) {
    const x = pa[i] ?? 0
    const y = pb[i] ?? 0
    if (x !== y) return x - y
  }
  return 0
}

interface VersionRow {
  version: string
  installed: boolean
  active: boolean
  sizeBytes: number
  installedAt: string
  published: string
  isLatest: boolean
}

// 单一版本列表：把「可下载」（remote，含 installed 标记）与「已安装」（本地独有、
// 远端列表里没有的）合并成一张表，按版本号降序。这对应 opencode 控制台的版本弹窗样式，
// 不再分「已安装 / 可下载」两段。
const rows = computed<VersionRow[]>(() => {
  const d = data.value
  if (!d) return []
  const m = new Map<string, VersionRow>()
  for (const v of d.remote) {
    m.set(v.version, {
      version: v.version,
      installed: v.installed,
      active: false,
      sizeBytes: v.sizeBytes,
      installedAt: '',
      published: v.published,
      isLatest: v.version === d.latest
    })
  }
  for (const v of d.installed) {
    const r = m.get(v.version)
    if (r) {
      r.installed = true
      r.active = v.active
      r.sizeBytes = v.sizeBytes
      r.installedAt = v.installedAt
    } else {
      m.set(v.version, {
        version: v.version,
        installed: true,
        active: v.active,
        sizeBytes: v.sizeBytes,
        installedAt: v.installedAt,
        published: '',
        isLatest: false
      })
    }
  }
  const list = [...m.values()]
  list.sort((a, b) => compareVersions(b.version, a.version))
  return list
})

watch(
  () => props.visible,
  (v) => {
    if (!v) {
      stopPolling()
      return
    }
    needRestart.value = false
    void load().then(async () => {
      if (props.initialInstall) {
        void installVersion(props.initialInstall)
        return
      }
      // 恢复进行中的下载：用户推出再进，后端 installJob 可能还在跑。
      // 这里主动问一次状态，若正在下载就续上轮询与进度条，而不是傻等下一次点下载被 409 拦。
      try {
        const st = await api.installStatus()
        if (st.running) {
          install.value = st
          busyVersion.value = st.version
          startPolling()
        }
      } catch {
        /* 后端无进行中的任务时忽略 */
      }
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

        <!-- 下载进度：固定在顶部，切到列表任何位置都能看见；右侧随时可取消 -->
        <div v-if="install && install.running" class="mt-4 shrink-0">
          <div class="flex items-center justify-between gap-3 text-xs text-ink-soft mb-1.5">
            <span class="min-w-0 truncate">{{ installLabel }}</span>
            <span class="flex items-center gap-3 shrink-0">
              <span class="font-mono">{{ progressPct }}%</span>
              <button
                class="g-btn-danger !h-7 !px-2 !text-[11px]"
                :disabled="cancelling"
                @click="cancelInstall">
                {{ cancelling ? t('version_cancelling') : t('version_cancel') }}
              </button>
            </span>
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
            <p v-if="rows.length === 0" class="text-sm text-ink-soft py-6 text-center">{{ t('version_empty_remote') }}</p>
            <ul v-else class="flex flex-col gap-2">
              <li
                v-for="v in rows"
                :key="v.version"
                class="rounded-xl border border-line dark:border-[#2A2A32] px-3 py-2.5 flex flex-wrap items-center gap-x-3 gap-y-1.5"
              >
                <span class="font-mono text-sm font-semibold">{{ v.version }}</span>
                <span
                  v-if="v.active && data?.disabled"
                  class="px-1.5 py-0.5 rounded text-[11px] font-medium bg-black/[0.06] dark:bg-white/[0.1] text-ink-soft"
                >{{ t('version_disabled_badge') }}</span>
                <span
                  v-else-if="v.active"
                  class="px-1.5 py-0.5 rounded text-[11px] font-medium bg-brand/10 text-brand"
                >{{ t('version_active') }}</span>
                <span
                  v-else-if="v.installed"
                  class="px-1.5 py-0.5 rounded text-[11px] font-medium bg-black/[0.05] dark:bg-white/[0.08] text-ink-soft"
                >{{ t('version_installed_badge') }}</span>
                <span
                  v-if="v.isLatest"
                  class="px-1.5 py-0.5 rounded text-[11px] font-medium bg-brand/10 text-brand"
                >{{ t('version_latest_badge') }}</span>
                <span class="text-xs text-ink-faint">{{ formatBytes(v.sizeBytes) }}</span>
                <span v-if="v.installed && v.installedAt" class="text-xs text-ink-faint hidden sm:inline">{{ t('version_installed_at', { time: formatDateTime(v.installedAt) }) }}</span>
                <span v-else-if="v.published" class="text-xs text-ink-faint hidden sm:inline">{{ t('version_published', { time: formatDateTime(v.published) }) }}</span>

                <span class="ml-auto flex items-center gap-2">
                  <!-- 安装中：显示进度 + 取消；不提供删除，避免与下载冲突 -->
                  <template v-if="busyVersion === v.version && install?.running">
                    <span class="font-mono text-xs text-ink-soft">{{ progressPct }}%</span>
                    <button
                      class="g-btn-ghost !h-8 !px-3 !text-xs text-danger-ink"
                      :disabled="cancelling"
                      @click="cancelInstall"
                    >{{ cancelling ? t('version_cancelling') : t('version_cancel') }}</button>
                  </template>
                  <template v-else>
                    <button
                      v-if="!v.installed"
                      class="g-btn-secondary !h-8 !px-3 !text-xs"
                      :disabled="!!busyVersion"
                      @click="installVersion(v.version)"
                    >{{ t('version_install') }}</button>
                    <button
                      v-if="v.installed && !v.active"
                      class="g-btn-secondary !h-8 !px-3 !text-xs"
                      :disabled="!!busyVersion"
                      @click="activate(v.version)"
                    >{{ t('version_use') }}</button>
                    <!-- 当前在用的版本：只能停用（停进程 + 不再使用），不能直接删 -->
                    <button
                      v-if="v.active && !data?.disabled"
                      class="g-btn-ghost !h-8 !px-3 !text-xs"
                      :disabled="!!busyVersion"
                      @click="askDisable(v.version)"
                    >{{ t('version_disable') }}</button>
                    <!-- 停用之后这个版本可以删了；点「使用」会重新启用并启动 -->
                    <button
                      v-if="v.installed && (!v.active || data?.disabled)"
                      class="g-btn-ghost !h-8 !px-3 !text-xs text-danger-ink"
                      :disabled="!!busyVersion"
                      @click="askDelete(v.version)"
                    >{{ t('version_delete') }}</button>
                  </template>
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

  <ConfirmDialog
    v-model:visible="disableConfirmVisible"
    :title="t('version_disable')"
    :message="t('version_disable_confirm', { version: confirmDisable })"
    :confirm-text="t('version_disable')"
    @confirm="disableVersion"
    @cancel="disableConfirmVisible = false"
  />
</template>
