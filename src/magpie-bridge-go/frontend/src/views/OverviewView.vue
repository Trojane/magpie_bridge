<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from '@/composables/useI18n'
import { useEventStream } from '@/composables/useEventStream'
import { useToastStore } from '@/stores/toast'
import { icons } from '@/utils/icons'
import {
  api,
  sseUrl,
  type AccessRecord,
  type MagpieStatus,
  type OverviewPayload,
  type Quota,
  type RequestRow,
  type UpdateInfo,
  type Usage
} from '@/api'
import PageHeader from '@/components/PageHeader.vue'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import ServiceCard from '@/components/overview/ServiceCard.vue'
import ConnectionCard from '@/components/overview/ConnectionCard.vue'
import VersionCard from '@/components/overview/VersionCard.vue'
import AccessCard from '@/components/overview/AccessCard.vue'
import UsageCard from '@/components/overview/UsageCard.vue'
import QuotaCard from '@/components/overview/QuotaCard.vue'
import type { Settings } from '@/api'

const { t } = useI18n()
const toast = useToastStore()

const status = ref<MagpieStatus | null>(null)
const usage = ref<Usage | null>(null)
const quotas = ref<Quota[]>([])
const requests = ref<RequestRow[]>([])
const access = ref<AccessRecord[]>([])
const update = ref<UpdateInfo | null>(null)
const settings = ref<Settings | null>(null)

const loading = ref(true)
const checking = ref(false)
const busy = ref(false)

const confirmKind = ref<'stop' | 'restart' | null>(null)
const confirmVisible = ref(false)

// 「标签页进入」打开 magpie 网页：它已经在控制台的反代子路径下（同 origin），
// 桌面浏览器直接新标签打开即可，不涉及跨入口凭据。
function openMagpieEntry() {
  const url = settings.value?.magpieWebUrl
  if (!url) return
  window.open(url, '_blank', 'noopener')
}

async function loadOverview() {
  try {
    const data: OverviewPayload = await api.overview()
    status.value = data.status ?? null
    usage.value = data.usage ?? null
    quotas.value = data.quotas ?? []
    requests.value = data.requests ?? []
    access.value = data.access ?? []
    update.value = data.update ?? null
    settings.value = data.settings ?? null
  } catch (e) {
    toast.show((e as Error).message || t('common_network_error'), 'error')
  } finally {
    loading.value = false
  }
}

// 版本切换/重启后只需要状态与版本号，不必把用量额度全部重拉。
async function refreshStatus() {
  try {
    status.value = await api.status()
  } catch {
    /* 状态流会自动纠偏，这里静默 */
  }
}

async function refreshUpdate() {
  checking.value = true
  try {
    update.value = await api.updateInfo(true)
  } catch (e) {
    toast.show((e as Error).message || t('common_network_error'), 'error')
  } finally {
    checking.value = false
  }
}

function askStop() {
  confirmKind.value = 'stop'
  confirmVisible.value = true
}

function askRestart() {
  confirmKind.value = 'restart'
  confirmVisible.value = true
}

async function runLifecycle() {
  const kind = confirmKind.value
  if (!kind) return
  busy.value = true
  try {
    if (kind === 'stop') {
      await api.stopMagpie()
      toast.show(t('overview_stopped_toast'), 'success')
    } else {
      await api.restartMagpie()
      toast.show(t('overview_restarted'), 'success')
    }
    confirmVisible.value = false
  } catch (e) {
    toast.show((e as Error).message || t('common_op_failed'), 'error')
  } finally {
    busy.value = false
    confirmKind.value = null
  }
}

async function startMagpie() {
  busy.value = true
  try {
    await api.startMagpie()
    toast.show(t('overview_started'), 'success')
  } catch (e) {
    toast.show((e as Error).message || t('common_op_failed'), 'error')
  } finally {
    busy.value = false
  }
}

// 运行状态走 SSE（后端每 2s 或状态变化时推送），比轮询省电、移动端也更稳。
const statusStream = useEventStream(
  () => sseUrl('/api/status/stream'),
  {
    status: (data) => {
      const s = data as MagpieStatus
      if (s && typeof s.running === 'boolean') status.value = s
    }
  }
)

// magpie 没有推送访问记录的通道，后端每 5 秒重读一次 usage.jsonl 推整份列表；
// 推来的就是最终结果，前端不再回源请求（否则会多一轮无意义的往返）。
const accessStream = useEventStream(
  () => sseUrl('/api/access/stream'),
  {
    access: (data) => {
      const d = data as { data?: AccessRecord[] } | null
      if (d && Array.isArray(d.data)) access.value = d.data
    }
  }
)

onMounted(async () => {
  await loadOverview()
  statusStream.start()
  accessStream.start()
})

onBeforeUnmount(() => {
  statusStream.stop()
  accessStream.stop()
})
</script>

<template>
  <div class="px-4 sm:px-8 pt-3 sm:pt-4 pb-8 sm:pb-12 max-w-6xl mx-auto">
    <PageHeader :title="t('nav_overview')" :icon="icons.overview" sticky>
      <button
        v-if="settings?.magpieWebUrl && settings?.magpieWebPortActive"
        class="g-btn-secondary h-8 px-3 text-xs"
        @click="openMagpieEntry">
        {{ t('overview_enter') }}
      </button>
    </PageHeader>

    <!-- 两列各自独立堆叠：左列变高不会把右列卡片拉出空白。
         左列「服务 + 连接信息」，右列「版本 + 用量 + 额度 + 访问」，与 opencode 控制台一致。 -->
    <div class="g-card-cols g-fade-in mt-3">
      <div class="g-card-col">
        <ServiceCard class="ov-order-service" :status="status" :busy="busy" @start="startMagpie" @stop="askStop" @restart="askRestart" />
        <ConnectionCard
          class="ov-order-connection"
          :web-url="settings?.magpieWebPortActive ? settings?.magpieWebUrl || '' : ''"
          :gateway-port="status?.port || settings?.magpiePort || 0"
          :running="!!status?.running" />
      </div>
      <div class="g-card-col">
        <VersionCard
          class="ov-order-version"
          :status="status"
          :update="update"
          :checking="checking"
          @refresh="refreshUpdate"
          @changed="refreshStatus" />
        <UsageCard class="ov-order-usage" :usage="usage" />
        <QuotaCard class="ov-order-quota" :quotas="quotas" />
        <AccessCard class="ov-order-access" :records="access" :loading="loading" />
      </div>
    </div>

    <ConfirmDialog
      v-model:visible="confirmVisible"
      :title="confirmKind === 'stop' ? t('overview_stop_confirm_title') : t('overview_restart_confirm_title')"
      :message="confirmKind === 'stop' ? t('overview_stop_confirm') : t('overview_restart_confirm')"
      :confirm-text="confirmKind === 'stop' ? t('overview_stop') : t('overview_restart')"
      :danger="confirmKind === 'stop'"
      :confirm-loading="busy"
      @confirm="runLifecycle"
      @cancel="confirmVisible = false" />
  </div>
</template>
