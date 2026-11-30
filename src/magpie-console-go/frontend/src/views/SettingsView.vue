<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from '@/composables/useI18n'
import { useToastStore } from '@/stores/toast'
import { icons } from '@/utils/icons'
import { api, type Settings } from '@/api'
import PageHeader from '@/components/PageHeader.vue'

const { t } = useI18n()
const toast = useToastStore()

// GitHub 加速源：前缀拼在 https://github.com/... 与 https://api.github.com/... 前面。
// 只放几个常用的，其余走「自定义」；空字符串表示直连。
const MIRROR_PRESETS = [
  { value: '', label: '' },
  { value: 'https://ghfast.top/', label: 'ghfast.top' },
  { value: 'https://gh-proxy.com/', label: 'gh-proxy.com' },
  { value: 'https://ghproxy.net/', label: 'ghproxy.net' },
  { value: 'https://mirror.ghproxy.com/', label: 'mirror.ghproxy.com' }
]
const CUSTOM = '__custom__'

const loading = ref(true)
const saving = ref(false)
const form = reactive<Settings>({
  magpieUrl: '',
  magpieKey: '',
  magpieBin: '',
  magpieDataDir: '',
  magpieLogFile: '',
  magpieArgs: [],
  manageMagpie: true,
  backupDir: '',
  workspaceDir: '',
  extraDirs: [],
  updateCheck: true,
  githubMirror: '',
  httpProxy: '',
  consoleVersion: '',
  dataDir: ''
})
const initial = ref('')

// 启动参数在界面上按「一行一个」编辑，比逗号分隔更不容易出错。
const argsText = ref('')

const mirrorSelect = ref('')
const mirrorCustom = ref('')

const dirty = computed(() => snapshot() !== initial.value)

function snapshot(): string {
  return JSON.stringify({
    magpieUrl: form.magpieUrl.trim(),
    magpieKey: form.magpieKey.trim(),
    magpieBin: form.magpieBin.trim(),
    magpieDataDir: form.magpieDataDir.trim(),
    magpieLogFile: form.magpieLogFile.trim(),
    args: argsText.value
      .split('\n')
      .map((s) => s.trim())
      .filter(Boolean),
    manageMagpie: form.manageMagpie,
    backupDir: form.backupDir.trim(),
    updateCheck: form.updateCheck,
    githubMirror: form.githubMirror.trim(),
    httpProxy: form.httpProxy.trim()
  })
}

function syncMirrorSelect(value: string) {
  const v = value || ''
  if (MIRROR_PRESETS.some((p) => p.value === v)) {
    mirrorSelect.value = v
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
  form.magpieUrl = s.magpieUrl || ''
  form.magpieKey = s.magpieKey || ''
  form.magpieBin = s.magpieBin || ''
  form.magpieDataDir = s.magpieDataDir || ''
  form.magpieLogFile = s.magpieLogFile || ''
  form.manageMagpie = !!s.manageMagpie
  form.backupDir = s.backupDir || ''
  form.workspaceDir = s.workspaceDir || ''
  form.updateCheck = !!s.updateCheck
  form.githubMirror = s.githubMirror || ''
  form.httpProxy = s.httpProxy || ''
  form.consoleVersion = s.consoleVersion || ''
  form.dataDir = s.dataDir || ''
  form.extraDirs = s.extraDirs || []
  argsText.value = (s.magpieArgs || []).join('\n')
  syncMirrorSelect(form.githubMirror)
  initial.value = snapshot()
}

async function load() {
  loading.value = true
  try {
    fill(await api.getSettings())
  } catch (e) {
    toast.show((e as Error).message || t('common_network_error'), 'error')
  } finally {
    loading.value = false
  }
}

async function save() {
  if (saving.value) return
  saving.value = true
  try {
    const payload: Settings = {
      ...form,
      githubMirror: form.githubMirror.trim(),
      httpProxy: form.httpProxy.trim(),
      magpieArgs: argsText.value
        .split('\n')
        .map((s) => s.trim())
        .filter(Boolean)
    }
    const saved = await api.saveSettings(payload)
    fill(saved)
    toast.show(t('settings_saved'), 'success')
  } catch (e) {
    toast.show(t('settings_save_failed', { error: (e as Error).message }), 'error')
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="px-4 sm:px-8 pt-3 sm:pt-4 pb-8 sm:pb-12 max-w-6xl mx-auto">
    <PageHeader :title="t('nav_settings')" :icon="icons.settings" sticky>
      <div class="flex items-center gap-2">
        <span v-if="dirty" class="text-[11px] text-warning-ink hidden sm:inline">{{ t('settings_unsaved') }}</span>
        <button class="g-btn-primary h-8 px-3 text-xs" :disabled="saving || !dirty" @click="save">
          {{ saving ? t('common_loading') : t('settings_save') }}
        </button>
      </div>
    </PageHeader>

    <p v-if="loading" class="text-xs text-ink-faint py-10 text-center">{{ t('common_loading') }}</p>

    <div v-else class="g-fade-in mt-3 flex flex-col gap-4">
      <!-- magpie 连接 -->
      <section class="g-card p-5">
        <h2 class="font-display text-base font-semibold text-ink dark:text-white">{{ t('settings_section_connection') }}</h2>
        <div class="mt-4 grid grid-cols-1 md:grid-cols-2 gap-4">
          <label class="block">
            <span class="text-xs text-ink-soft">{{ t('settings_magpie_url') }}</span>
            <input v-model="form.magpieUrl" class="g-input w-full mt-1 font-mono text-xs" placeholder="http://127.0.0.1:3425" />
            <span class="text-[11px] text-ink-faint mt-1 block">{{ t('settings_magpie_url_hint') }}</span>
          </label>
          <label class="block">
            <span class="text-xs text-ink-soft">{{ t('settings_magpie_key') }}</span>
            <input v-model="form.magpieKey" type="password" class="g-input w-full mt-1 font-mono text-xs" autocomplete="off" />
            <span class="text-[11px] text-ink-faint mt-1 block">{{ t('settings_magpie_key_hint') }}</span>
          </label>
        </div>
      </section>

      <!-- magpie 进程 -->
      <section class="g-card p-5">
        <h2 class="font-display text-base font-semibold text-ink dark:text-white">{{ t('settings_section_process') }}</h2>

        <label class="flex items-start gap-3 mt-4 cursor-pointer">
          <input v-model="form.manageMagpie" type="checkbox" class="mt-0.5" />
          <span class="min-w-0">
            <span class="text-sm text-ink dark:text-white block">{{ t('settings_manage_magpie') }}</span>
            <span class="text-[11px] text-ink-faint block mt-0.5">{{ t('settings_manage_magpie_hint') }}</span>
          </span>
        </label>

        <div class="mt-4 grid grid-cols-1 md:grid-cols-2 gap-4">
          <label class="block">
            <span class="text-xs text-ink-soft">{{ t('settings_magpie_bin') }}</span>
            <input v-model="form.magpieBin" class="g-input w-full mt-1 font-mono text-xs" />
            <span class="text-[11px] text-ink-faint mt-1 block">{{ t('settings_magpie_bin_hint') }}</span>
          </label>
          <label class="block">
            <span class="text-xs text-ink-soft">{{ t('settings_magpie_args') }}</span>
            <textarea v-model="argsText" rows="4" class="g-input w-full mt-1 font-mono text-xs leading-5"></textarea>
            <span class="text-[11px] text-ink-faint mt-1 block">{{ t('settings_magpie_args_hint') }}</span>
          </label>
        </div>
      </section>

      <!-- 路径 -->
      <section class="g-card p-5">
        <h2 class="font-display text-base font-semibold text-ink dark:text-white">{{ t('settings_section_paths') }}</h2>
        <div class="mt-4 grid grid-cols-1 md:grid-cols-2 gap-4">
          <label class="block">
            <span class="text-xs text-ink-soft">{{ t('settings_magpie_data_dir') }}</span>
            <input v-model="form.magpieDataDir" class="g-input w-full mt-1 font-mono text-xs" />
            <span class="text-[11px] text-ink-faint mt-1 block">{{ t('settings_magpie_data_dir_hint') }}</span>
          </label>
          <label class="block">
            <span class="text-xs text-ink-soft">{{ t('settings_magpie_log_file') }}</span>
            <input v-model="form.magpieLogFile" class="g-input w-full mt-1 font-mono text-xs" />
            <span class="text-[11px] text-ink-faint mt-1 block">{{ t('settings_magpie_log_file_hint') }}</span>
          </label>
          <label class="block">
            <span class="text-xs text-ink-soft">{{ t('settings_backup_dir') }}</span>
            <input v-model="form.backupDir" class="g-input w-full mt-1 font-mono text-xs" />
            <span class="text-[11px] text-ink-faint mt-1 block">{{ t('settings_backup_dir_hint') }}</span>
          </label>
          <label class="block">
            <span class="text-xs text-ink-soft">{{ t('settings_data_dir') }}</span>
            <input :value="form.dataDir" readonly class="g-input w-full mt-1 font-mono text-xs opacity-70" />
            <span class="text-[11px] text-ink-faint mt-1 block">{{ t('settings_data_dir_hint') }}</span>
          </label>
        </div>
        <p v-if="form.workspaceDir" class="text-[11px] text-ink-faint mt-3 break-all">
          {{ t('settings_workspace_dir') }}: <span class="font-mono">{{ form.workspaceDir }}</span>
        </p>
      </section>

      <!-- 更新与网络：加速源 + 代理 + 自动检查更新 -->
      <section class="g-card p-5">
        <h2 class="font-display text-base font-semibold text-ink dark:text-white">{{ t('settings_section_update') }}</h2>

        <div class="mt-4 grid grid-cols-1 md:grid-cols-2 gap-4">
          <label class="block">
            <span class="text-xs text-ink-soft">{{ t('settings_github_mirror') }}</span>
            <select v-model="mirrorSelect" class="g-input w-full mt-1 text-xs">
              <option v-for="p in MIRROR_PRESETS" :key="p.value" :value="p.value">
                {{ p.value ? p.label : t('settings_mirror_off') }}
              </option>
              <option :value="CUSTOM">{{ t('settings_mirror_custom') }}</option>
            </select>
            <input
              v-if="mirrorSelect === CUSTOM"
              v-model="mirrorCustom"
              class="g-input w-full mt-2 font-mono text-xs"
              :placeholder="t('settings_mirror_custom_placeholder')"
            />
            <span class="text-[11px] text-ink-faint mt-1 block">{{ t('settings_github_mirror_hint') }}</span>
          </label>
          <label class="block">
            <span class="text-xs text-ink-soft">{{ t('settings_http_proxy') }}</span>
            <input
              v-model="form.httpProxy"
              class="g-input w-full mt-1 font-mono text-xs"
              :placeholder="t('settings_http_proxy_placeholder')"
            />
            <span class="text-[11px] text-ink-faint mt-1 block">{{ t('settings_http_proxy_hint') }}</span>
          </label>
        </div>

        <label class="flex items-center gap-2 mt-4 cursor-pointer">
          <input v-model="form.updateCheck" type="checkbox" />
          <span class="text-xs text-ink dark:text-white">{{ t('settings_update_check') }}</span>
        </label>
        <p class="text-[11px] text-ink-faint mt-1.5">{{ t('settings_update_check_hint') }}</p>
      </section>

      <!-- 关于：只有版本号，不放可编辑项，避免像以前的「控制台」卡片那样责任不清 -->
      <p class="text-[11px] text-ink-faint text-center">
        {{ t('settings_console_version') }} · <span class="font-mono">{{ form.consoleVersion || '—' }}</span>
      </p>
    </div>
  </div>
</template>
