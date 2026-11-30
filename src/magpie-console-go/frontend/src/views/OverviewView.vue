<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from '@/composables/useI18n'
import { useEventStream } from '@/composables/useEventStream'
import { useToastStore } from '@/stores/toast'
import { icons } from '@/utils/icons'
import { api, sseUrl, type MagpieStatus, type OverviewPayload, type Quota, type RequestRow, type UpdateInfo, type Usage, type Visitor } from '@/api'
import PageHeader from '@/components/PageHeader.vue'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import ServiceCard from '@/components/overview/ServiceCard.vue'
import VersionCard from '@/components/overview/VersionCard.vue'
import VisitorsCard from '@/components/overview/VisitorsCard.vue'
import UsageCard from '@/components/overview/UsageCard.vue'
import QuotaCard from '@/components/overview/QuotaCard.vue'

const { t } = useI18n()
const toast = useToastStore()

const status = ref<MagpieStatus | null>(null)
const usage = ref<Usage | null>(null)
const quotas = ref<Quota[]>([])
const requests = ref<RequestRow[]>([])
const visitors = ref<Visitor[]>([])
const update = ref<UpdateInfo | null>(null)
const consoleVersion = ref('')

const loading = ref(true)
const checking = ref(false)
const busy = ref(false)
const deletingId = ref<string | null>(null)

const confirmKind = ref<'stop' | 'restart' | null>(null)
const confirmVisible = ref(false)

async function loadOverview() {
  try {
    const data: OverviewPayload = await api.overview()
    status.value = data.status ?? null
    consoleVersion.value = data.status?.consoleVersion || data.settings?.consoleVersion || ''
    usage.value = data.usage ?? null
    quotas.value = data.quotas ?? []
    requests.value = data.requests ?? []
    visitors.value = data.visitors ?? []
    update.value = data.update ?? null
  } catch (e) {
    toast.show((e as Error).message || t('common_network_error'), 'error')
  } finally {
    loading.value = false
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

async function removeVisitor(id: string) {
  deletingId.value = id
  try {
    await api.deleteVisitor(id)
    visitors.value = visitors.value.filter((v) => v.id !== id)
  } catch (e) {
    toast.show((e as Error).message || t('common_op_failed'), 'error')
  } finally {
    deletingId.value = null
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

const visitorStream = useEventStream(
  () => sseUrl('/api/visitors/stream'),
  {
    // 后端直接推整份列表，前端不必再发一次请求（否则每个推送都会多一次 touch）
    visitors: (data) => {
      const d = data as { data?: Visitor[] } | null
      if (d && Array.isArray(d.data)) visitors.value = d.data
    }
  }
)

onMounted(async () => {
  await loadOverview()
  statusStream.start()
  visitorStream.start()
})

onBeforeUnmount(() => {
  statusStream.stop()
  visitorStream.stop()
})
</script>

<template>
  <div class="px-4 sm:px-8 pt-3 sm:pt-4 pb-8 sm:pb-12 max-w-6xl mx-auto">
    <PageHeader :title="t('nav_overview')" :icon="icons.overview" sticky />

    <!-- 两列各自独立堆叠：左列变高不会把右列卡片拉出空白 -->
    <div class="g-card-cols g-fade-in mt-3">
      <div class="g-card-col">
        <ServiceCard :status="status" :busy="busy" @start="startMagpie" @stop="askStop" @restart="askRestart" />
        <UsageCard :usage="usage" />
      </div>
      <div class="g-card-col">
        <VersionCard :update="update" :checking="checking" :console-version="consoleVersion" @refresh="refreshUpdate" />
        <QuotaCard :quotas="quotas" />
        <VisitorsCard
          :visitors="visitors"
          :loading="loading"
          :deleting-id="deletingId"
          @remove="removeVisitor" />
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

    <!-- 外部启动的 magpie 无法由控制台停止，直接提示，别让用户点了个必然失败的重启 -->
    <p v-if="status && status.running && !status.managed" class="text-[11px] text-ink-faint mt-3">
      {{ t('overview_external_stop_hint') }}
    </p>
  </div>
</template>
