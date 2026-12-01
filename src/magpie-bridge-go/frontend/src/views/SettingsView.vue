<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n, type I18nKey } from '@/composables/useI18n'
import { useToastStore } from '@/stores/toast'
import { useTheme, type ThemeMode } from '@/composables/useTheme'
import { icons } from '@/utils/icons'
import { api, type Settings } from '@/api'
import PageHeader from '@/components/PageHeader.vue'
import { consumeFnosAuthReturn, onPickedFromCallback } from '@/utils/directoryPicker'

// 设置页参照 opencode 控制台：卡片网格、两列、每张卡一件事。
// 字段分两类：
//   1) 开关类（立即保存）：改完马上 PUT，并提示「重启生效」；
//   2) 文本/端口类：只改本地表单，点「保存配置」才提交。
// 这样既不会每敲一个字就发请求，也不会让用户忘了点保存。
const { t, locale, setLocale } = useI18n()
const toast = useToastStore()
const { themeMode, setTheme } = useTheme()

const MIRROR_PRESETS: { value: string; label: string; key?: I18nKey }[] = [
  { value: '', label: '', key: 'settings_mirror_off' },
  { value: 'https://ghfast.top/', label: 'ghfast.top' },
  { value: 'https://gh-proxy.com/', label: 'gh-proxy.com' },
  { value: 'https://ghproxy.net/', label: 'ghproxy.net' },
  { value: 'https://mirror.ghproxy.com/', label: 'mirror.ghproxy.com' },
]
const CUSTOM = '__custom__'

const form = reactive<Settings>({
  magpiePort: 3425,
  magpieBin: '',
  magpieDisabled: false,
  magpieDataDir: '',
  magpieLogFile: '',
  manageMagpie: true,
  magpieUiMode: 'full',
  magpieGatewayKey: '',
  backupDir: '',
  extraDirs: [],
  updateCheck: true,
  githubMirror: '',
  httpProxy: '',
  magpieProxy: '',
  consoleVersion: '',
  dataDir: '',
  magpieWebUrl: '',
})

const initial = ref('')
const loading = ref(true)
const saving = ref(false)
const unsaved = ref(false)
const saveHintShown = ref(false)

const mirrorSelect = ref('')
const mirrorCustom = ref('')

// 网关密钥：控制台自动生成并写进 magpie 的 caller-keys.json，设置页只展示。
// inMagpie 为 false 说明数据目录不对（容器部署），这时才需要用户自己粘一把。
const keyInMagpie = ref(true)
const regenerating = ref(false)

const THEME_OPTIONS: { value: ThemeMode; key: I18nKey; icon: string }[] = [
  { value: 'light', key: 'theme_light', icon: icons.sun },
  { value: 'dark', key: 'theme_dark', icon: icons.moon },
  { value: 'system', key: 'theme_system', icon: icons.monitor },
]

const LANG_OPTIONS: { value: 'zh' | 'en'; key: I18nKey }[] = [
  { value: 'zh', key: 'lang_zh' },
  { value: 'en', key: 'lang_en' },
]

function snapshot(): string {
  return JSON.stringify({
    magpiePort: form.magpiePort,
    magpieBin: form.magpieBin.trim(),
    magpieDataDir: form.magpieDataDir.trim(),
    magpieLogFile: form.magpieLogFile.trim(),
    manageMagpie: form.manageMagpie,
    magpieUiMode: form.magpieUiMode,
    magpieGatewayKey: form.magpieGatewayKey.trim(),
    backupDir: form.backupDir.trim(),
    updateCheck: form.updateCheck,
    githubMirror: form.githubMirror.trim(),
    httpProxy: form.httpProxy.trim(),
    magpieProxy: form.magpieProxy.trim(),
  })
}

const dirty = computed(() => snapshot() !== initial.value)

function syncMirrorSelect(v: string) {
  const preset = MIRROR_PRESETS.find((p) => p.value === v)
  if (preset) {
    mirrorSelect.value = preset.value
    mirrorCustom.value = ''
  } else {
    mirrorSelect.value = CUSTOM
    mirrorCustom.value = v
  }
}

watch(mirrorSelect, (v) => {
  if (v === CUSTOM) {
    form.githubMirror = mirrorCustom.value
  } else {
    form.githubMirror = v
  }
})

watch(mirrorCustom, (v) => {
  if (mirrorSelect.value === CUSTOM) form.githubMirror = v
})

function fill(s: Settings) {
  form.magpiePort = s.magpiePort || 3425
  form.magpieBin = s.magpieBin || ''
  form.magpieDataDir = s.magpieDataDir || ''
  form.magpieLogFile = s.magpieLogFile || ''
  form.manageMagpie = !!s.manageMagpie
  form.magpieUiMode = s.magpieUiMode || 'full'
  form.magpieGatewayKey = s.magpieGatewayKey || ''
  form.backupDir = s.backupDir || ''
  form.extraDirs = s.extraDirs || []
  form.updateCheck = !!s.updateCheck
  form.githubMirror = s.githubMirror || ''
  form.httpProxy = s.httpProxy || ''
  form.magpieProxy = s.magpieProxy || ''
  form.consoleVersion = s.consoleVersion || ''
  form.dataDir = s.dataDir || ''
  form.magpieWebUrl = s.magpieWebUrl || ''
  syncMirrorSelect(form.githubMirror)
  initial.value = snapshot()
  unsaved.value = false
}

async function load() {
  loading.value = true
  try {
    fill(await api.getSettings())
    // 密钥是否已经写进 magpie 的密钥表：写进去了就不用用户操心；写不进去
    // （容器部署时宿主机看不到数据目录）才提示用户去 magpie 网页生成一把。
    try {
      const k = await api.gatewayKey()
      keyInMagpie.value = k.inMagpie
    } catch {
      keyInMagpie.value = false
    }
  } catch (e) {
    toast.show((e as Error).message || t('common_network_error'), 'error')
  } finally {
    loading.value = false
  }
}

// 换一把新密钥：后端会写进 caller-keys.json 并删掉旧的，前端只需要刷新。
async function regenerateKey() {
  regenerating.value = true
  try {
    const res = await api.regenerateGatewayKey()
    form.magpieGatewayKey = res.magpieGatewayKey
    keyInMagpie.value = true
    initial.value = snapshot()
    unsaved.value = false
    toast.show(t('settings_gateway_key_regenerated'), 'success')
  } catch (e) {
    toast.show((e as Error).message || t('common_network_error'), 'error')
  } finally {
    regenerating.value = false
  }
}

async function copyKey() {
  const text = form.magpieGatewayKey
  if (!text) return
  try {
    await navigator.clipboard.writeText(text)
    toast.show(t('settings_gateway_key_copied'), 'success')
  } catch {
    toast.show(text, 'info')
  }
}

// 文本/端口类字段：只标记未保存，第一次提示一次，避免每敲一下都弹
function onPendingChange() {
  if (dirty.value) {
    unsaved.value = true
    if (!saveHintShown.value) {
      saveHintShown.value = true
      toast.show(t('settings_need_save'), 'info')
    }
  } else {
    unsaved.value = false
  }
}

async function save(successMessage?: string) {
  const port = Number(form.magpiePort)
  if (!Number.isInteger(port) || port <= 0 || port > 65535) {
    toast.show(t('settings_port_invalid'), 'error')
    return
  }
  saving.value = true
  try {
    const saved = await api.saveSettings({ ...form })
    fill(saved)
    toast.show(successMessage || t('settings_saved'), 'success')
  } catch (e) {
    toast.show(t('settings_save_failed', { error: (e as Error).message }), 'error')
  } finally {
    saving.value = false
  }
}

// 开关类：改完立即保存
async function saveNow(message: string) {
  await save(message)
}

function setLang(v: 'zh' | 'en') {
  setLocale(v)
}

let offPicked: (() => void) | null = null

onMounted(async () => {
  offPicked = onPickedFromCallback((path) => {
    if (!path) return
    form.backupDir = path
    void save(t('settings_backup_dir_picked', { path }))
  })

  await load()
  const path = consumeFnosAuthReturn()
  if (path) {
    form.backupDir = path
    await save(t('settings_backup_dir_picked', { path }))
  }
})

onBeforeUnmount(() => {
  offPicked?.()
  offPicked = null
})
</script>

<template>
  <div class="px-4 sm:px-8 pt-3 sm:pt-4 pb-8 sm:pb-12 max-w-6xl mx-auto">
    <PageHeader :title="t('settings_title')" :icon="icons.settings" sticky>
      <span v-if="unsaved" class="text-xs text-warning-ink mr-1">{{ t('settings_unsaved') }}</span>
      <button class="g-btn-primary h-8 px-3 text-xs" :disabled="saving || loading" @click="save()">
        {{ saving ? t('common_loading') : t('settings_save') }}
      </button>
    </PageHeader>

    <p v-if="loading" class="text-xs text-ink-faint py-10 text-center">{{ t('common_loading') }}</p>

    <div v-else class="g-card-grid g-card-grid-2 g-fade-in mt-3">
      <!-- 端口 -->
      <section class="g-card g-card-hover p-5 flex flex-col">
        <h2 class="font-display text-base font-semibold text-ink dark:text-white pb-3 mb-4 border-b border-line dark:border-[#2A2A32]">
          {{ t('settings_section_connection') }}
        </h2>
        <div class="flex flex-col gap-4">
          <label class="block">
            <span class="block text-sm text-ink-soft dark:text-[#A6A6AD] mb-1.5">{{ t('settings_magpie_port') }}</span>
            <input v-model.number="form.magpiePort" type="number" min="1" max="65535" inputmode="numeric" class="g-input font-mono" @change="onPendingChange" />
            <p class="text-xs text-ink-faint dark:text-[#8A8A92] mt-1.5">{{ t('settings_magpie_port_hint') }}</p>
          </label>
          <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
            <div class="text-[11px] text-ink-soft">{{ t('settings_magpie_web') }}</div>
            <a v-if="form.magpieWebUrl" :href="form.magpieWebUrl" target="_blank" rel="noopener" class="font-mono text-xs text-brand hover:underline break-all">
              {{ t('settings_magpie_web_open') }}
            </a>
            <span v-else class="font-mono text-xs text-ink-faint">—</span>
          </div>
          <label class="block">
            <span class="block text-sm text-ink-soft dark:text-[#A6A6AD] mb-1.5">{{ t('settings_gateway_key') }}</span>
            <input
              v-model="form.magpieGatewayKey"
              class="g-input font-mono text-xs"
              :readonly="keyInMagpie"
              :placeholder="t('settings_gateway_key_placeholder')"
              autocomplete="off"
              @change="onPendingChange" />
            <div class="flex flex-wrap items-center gap-2 mt-2">
              <button
                class="g-btn-secondary h-7 px-2.5 text-xs"
                :disabled="regenerating"
                @click="regenerateKey">
                {{ regenerating ? t('common_loading') : t('settings_gateway_key_regenerate') }}
              </button>
              <button class="g-btn-secondary h-7 px-2.5 text-xs" :disabled="!form.magpieGatewayKey" @click="copyKey">
                {{ t('settings_gateway_key_copy') }}
              </button>
              <span
                class="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] font-medium"
                :class="keyInMagpie ? 'bg-brand/10 text-brand' : 'bg-warning-ink/10 text-warning-ink'">
                {{ keyInMagpie ? t('settings_gateway_key_ready') : t('settings_gateway_key_missing') }}
              </span>
            </div>
            <p class="text-xs text-ink-faint dark:text-[#8A8A92] mt-1.5">{{ t('settings_gateway_key_hint') }}</p>
          </label>
        </div>
      </section>

      <!-- magpie 进程 -->
      <section class="g-card g-card-hover p-5 flex flex-col">
        <h2 class="font-display text-base font-semibold text-ink dark:text-white pb-3 mb-4 border-b border-line dark:border-[#2A2A32]">
          {{ t('settings_section_process') }}
        </h2>
        <div class="flex flex-col gap-4">
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <div class="text-sm text-ink dark:text-white">{{ t('settings_manage_magpie') }}</div>
              <p class="text-xs text-ink-faint dark:text-[#8A8A92] mt-1">{{ t('settings_manage_magpie_hint') }}</p>
            </div>
            <label class="relative inline-flex items-center cursor-pointer flex-shrink-0">
              <input
                v-model="form.manageMagpie"
                type="checkbox"
                class="sr-only peer"
                @change="saveNow(t('settings_restart_hint'))" />
              <span class="w-11 h-6 bg-[#E8E8EC] dark:bg-[#2A2A32] rounded-full peer peer-checked:bg-brand transition-colors"></span>
              <span class="absolute left-0.5 top-0.5 w-5 h-5 bg-white rounded-full transition-transform peer-checked:translate-x-5"></span>
            </label>
          </div>

          <label class="block">
            <span class="block text-sm text-ink-soft dark:text-[#A6A6AD] mb-1.5">{{ t('settings_magpie_ui_mode') }}</span>
            <select v-model="form.magpieUiMode" class="g-input" @change="onPendingChange">
              <option value="full">{{ t('settings_magpie_ui_mode_full') }}</option>
              <option value="gateway">{{ t('settings_magpie_ui_mode_gateway') }}</option>
              <option value="auto">{{ t('settings_magpie_ui_mode_auto') }}</option>
            </select>
            <p class="text-xs text-ink-faint dark:text-[#8A8A92] mt-1.5">{{ t('settings_magpie_ui_mode_hint') }}</p>
          </label>

          <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5">
            <div class="text-[11px] text-ink-soft">{{ t('settings_magpie_bin') }}</div>
            <div class="font-mono text-xs text-ink dark:text-white break-all mt-0.5">{{ form.magpieBin || '—' }}</div>
            <p class="text-[11px] text-ink-faint mt-1">{{ t('settings_magpie_bin_hint') }}</p>
          </div>
        </div>
      </section>

      <!-- 代理 -->
      <section class="g-card g-card-hover p-5 flex flex-col">
        <h2 class="font-display text-base font-semibold text-ink dark:text-white pb-3 mb-4 border-b border-line dark:border-[#2A2A32]">
          {{ t('settings_section_proxy') }}
        </h2>
        <div class="flex flex-col gap-4">
          <label class="block">
            <span class="block text-sm text-ink-soft dark:text-[#A6A6AD] mb-1.5">{{ t('settings_http_proxy') }}</span>
            <input
              v-model="form.httpProxy"
              class="g-input font-mono text-xs"
              :placeholder="t('settings_http_proxy_placeholder')"
              @change="onPendingChange" />
            <p class="text-xs text-ink-faint dark:text-[#8A8A92] mt-1.5">{{ t('settings_http_proxy_hint') }}</p>
          </label>
          <label class="block">
            <span class="block text-sm text-ink-soft dark:text-[#A6A6AD] mb-1.5">{{ t('settings_magpie_proxy') }}</span>
            <input
              v-model="form.magpieProxy"
              class="g-input font-mono text-xs"
              :placeholder="t('settings_magpie_proxy_placeholder')"
              @change="onPendingChange" />
            <p class="text-xs text-ink-faint dark:text-[#8A8A92] mt-1.5">{{ t('settings_magpie_proxy_hint') }}</p>
          </label>
          <label class="block">
            <span class="block text-sm text-ink-soft dark:text-[#A6A6AD] mb-1.5">{{ t('settings_github_mirror') }}</span>
            <select v-model="mirrorSelect" class="g-input" @change="onPendingChange">
              <option v-for="p in MIRROR_PRESETS" :key="p.value" :value="p.value">
                {{ p.key ? t(p.key) : p.label }}
              </option>
              <option :value="CUSTOM">{{ t('settings_mirror_custom') }}</option>
            </select>
            <input
              v-if="mirrorSelect === CUSTOM"
              v-model="mirrorCustom"
              class="g-input font-mono text-xs mt-2"
              :placeholder="t('settings_mirror_custom_placeholder')"
              @change="onPendingChange" />
            <p class="text-xs text-ink-faint dark:text-[#8A8A92] mt-1.5">{{ t('settings_github_mirror_hint') }}</p>
          </label>
        </div>
      </section>

      <!-- 更新与界面 -->
      <section class="g-card g-card-hover p-5 flex flex-col">
        <h2 class="font-display text-base font-semibold text-ink dark:text-white pb-3 mb-4 border-b border-line dark:border-[#2A2A32]">
          {{ t('settings_section_console') }}
        </h2>
        <div class="flex flex-col gap-4">
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <div class="text-sm text-ink dark:text-white">{{ t('settings_update_check') }}</div>
              <p class="text-xs text-ink-faint dark:text-[#8A8A92] mt-1">{{ t('settings_update_check_hint') }}</p>
            </div>
            <label class="relative inline-flex items-center cursor-pointer flex-shrink-0">
              <input
                v-model="form.updateCheck"
                type="checkbox"
                class="sr-only peer"
                @change="saveNow(t('settings_saved'))" />
              <span class="w-11 h-6 bg-[#E8E8EC] dark:bg-[#2A2A32] rounded-full peer peer-checked:bg-brand transition-colors"></span>
              <span class="absolute left-0.5 top-0.5 w-5 h-5 bg-white rounded-full transition-transform peer-checked:translate-x-5"></span>
            </label>
          </div>

          <div>
            <div class="block text-sm text-ink-soft dark:text-[#A6A6AD] mb-1.5">{{ t('settings_theme') }}</div>
            <div class="flex items-center gap-2">
              <button
                v-for="opt in THEME_OPTIONS"
                :key="opt.value"
                class="g-btn-secondary h-8 px-3 text-xs flex items-center gap-1.5"
                :class="themeMode === opt.value ? 'border-brand text-brand' : ''"
                @click="setTheme(opt.value)">
                <span class="w-3.5 h-3.5 inline-block" v-html="opt.icon"></span>
                {{ t(opt.key) }}
              </button>
            </div>
          </div>

          <div>
            <div class="block text-sm text-ink-soft dark:text-[#A6A6AD] mb-1.5">{{ t('settings_language') }}</div>
            <div class="flex items-center gap-2">
              <button
                v-for="opt in LANG_OPTIONS"
                :key="opt.value"
                class="g-btn-secondary h-8 px-3 text-xs"
                :class="locale === opt.value ? 'border-brand text-brand' : ''"
                @click="setLang(opt.value)">
                {{ t(opt.key) }}
              </button>
            </div>
          </div>

          <div class="rounded-lg bg-black/[0.03] dark:bg-white/[0.05] px-3 py-2.5 text-[11px] text-ink-faint">
            <div class="flex items-center justify-between gap-2">
              <span>{{ t('settings_console_version') }}</span>
              <span class="font-mono text-ink dark:text-white">{{ form.consoleVersion || '—' }}</span>
            </div>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>
