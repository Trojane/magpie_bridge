<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { useI18n } from '@/composables/useI18n'
import { icons } from '@/utils/icons'

const props = defineProps<{
  webUrl: string
  gatewayPort: number
  running: boolean
}>()

const { t } = useI18n()

// magpie 的网页入口由控制台反代在 /magpie/ 下，同 origin，直接拼当前主机名即可。
const webEntry = computed(() => {
  if (!props.webUrl) return ''
  if (/^https?:\/\//i.test(props.webUrl)) return props.webUrl
  return new URL(props.webUrl, document.baseURI).toString()
})

const gatewayAddr = computed(() => (props.gatewayPort ? `127.0.0.1:${props.gatewayPort}` : '—'))

const copied = ref('')
let copiedTimer: number | undefined

async function copyText(text: string, key: string) {
  if (!text) return
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
    } else {
      // 飞牛 App 的 WebView 里 clipboard API 可能不可用，退回 textarea 方案
      const ta = document.createElement('textarea')
      ta.value = text
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      document.execCommand('copy')
      document.body.removeChild(ta)
    }
    copied.value = key
    if (copiedTimer) window.clearTimeout(copiedTimer)
    copiedTimer = window.setTimeout(() => {
      copied.value = ''
    }, 1500)
  } catch {
    /* 复制失败不打扰用户 */
  }
}

onBeforeUnmount(() => {
  if (copiedTimer) window.clearTimeout(copiedTimer)
})
</script>

<template>
  <section class="g-card g-card-hover p-5 flex flex-col">
    <div class="pb-3 mb-4 border-b border-line dark:border-[#2A2A32]">
      <h2 class="font-display text-base font-semibold text-ink dark:text-white">{{ t('connect_title') }}</h2>
      <p class="text-xs text-ink-faint mt-1">{{ t('connect_desc') }}</p>
    </div>

    <div class="flex flex-col gap-4">
      <!-- 网页入口 -->
      <div>
        <div class="text-[11px] text-ink-soft mb-1.5">{{ t('connect_web') }}</div>
        <div class="flex items-center gap-2">
          <code class="flex-1 min-w-0 font-mono text-xs text-ink dark:text-white bg-black/[0.03] dark:bg-white/[0.05] rounded-lg px-3 py-2 truncate">
            {{ webEntry || '—' }}
          </code>
          <button
            class="g-btn-secondary h-8 px-2 text-xs shrink-0"
            :disabled="!webEntry"
            :title="copied === 'web' ? t('common_copied') : t('common_copy')"
            @click="copyText(webEntry, 'web')">
            <span class="w-3.5 h-3.5 inline-block" v-html="copied === 'web' ? icons.check : icons.copy"></span>
          </button>
          <a
            v-if="webEntry"
            :href="webEntry"
            target="_blank"
            rel="noopener"
            class="g-btn-secondary h-8 px-2 text-xs shrink-0">
            {{ t('common_open') }}
          </a>
        </div>
      </div>

      <!-- 网关地址 -->
      <div>
        <div class="text-[11px] text-ink-soft mb-1.5">{{ t('connect_gateway') }}</div>
        <div class="flex items-center gap-2">
          <code class="flex-1 min-w-0 font-mono text-xs text-ink dark:text-white bg-black/[0.03] dark:bg-white/[0.05] rounded-lg px-3 py-2 truncate">
            {{ gatewayAddr }}
          </code>
          <button
            class="g-btn-secondary h-8 px-2 text-xs shrink-0"
            :disabled="!gatewayPort"
            :title="copied === 'gw' ? t('common_copied') : t('common_copy')"
            @click="copyText(gatewayAddr, 'gw')">
            <span class="w-3.5 h-3.5 inline-block" v-html="copied === 'gw' ? icons.check : icons.copy"></span>
          </button>
        </div>
        <p class="text-[11px] text-ink-faint mt-1.5">{{ t('connect_gateway_hint') }}</p>
      </div>
    </div>

    <p class="text-[11px] text-ink-faint mt-auto pt-4">
      {{ running ? t('connect_hint') : t('connect_stopped_hint') }}
    </p>
  </section>
</template>
