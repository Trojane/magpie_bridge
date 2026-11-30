<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from '@/composables/useI18n'
import { useToastStore } from '@/stores/toast'
import { icons } from '@/utils/icons'
import { api, type Settings } from '@/api'
import PageHeader from '@/components/PageHeader.vue'

const { t } = useI18n()
const toast = useToastStore()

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
  consoleVersion: '',
  dataDir: '',
})
const initial = ref('')

// 启动参数在界面上按「一行一个」编辑，比逗号分隔更不容易出错。
const argsText = ref('')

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
  })
}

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
  form.consoleVersion = s.consoleVersion || ''
  form.dataDir = s.dataDir || ''
  form.extraDirs = s.extraDirs || []
  argsText.value = (s.magpieArgs || []).join('\n')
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
      magpieArgs: argsText.value
        .split('\n')
        .map((s) => s.trim())
        .filter(Boolean),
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

// ---------- 修改密码 ----------
const oldPw = ref('')
const newPw = ref('')
const confirmPw = ref('')
const pwBusy = ref(false)
const pwError = ref('')

const canChangePw = computed(() => !!oldPw.value && newPw.value.length >= 6 && !!confirmPw.value)

async function changePassword() {
  pwError.value = ''
  if (newPw.value.length < 6) {
    pwError.value = t('settings_password_too_short')
    return
  }
  if (newPw.value !== confirmPw.value) {
    pwError.value = t('settings_password_mismatch')
    return
  }
  pwBusy.value = true
  try {
    await api.changePassword(oldPw.value, newPw.value)
    oldPw.value = ''
    newPw.value = ''
    confirmPw.value = ''
    toast.show(t('settings_password_changed'), 'success')
  } catch (e) {
    const msg = (e as Error).message || ''
    // 后端对旧密码错误返回 400 + 中文说明，其它情况（如网络）原样透出更利于排查
    pwError.value = msg || t('settings_password_wrong')
  } finally {
    pwBusy.value = false
  }
}

async function logout() {
  try {
    await api.logout()
  } catch {
    /* 即使请求失败也要回到登录页 */
  }
  window.location.reload()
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

      <!-- 控制台 -->
      <section class="g-card p-5">
        <h2 class="font-display text-base font-semibold text-ink dark:text-white">{{ t('settings_section_console') }}</h2>
        <div class="mt-4 flex flex-wrap items-center gap-x-8 gap-y-3">
          <span class="text-xs text-ink-soft">
            {{ t('settings_console_version') }}:
            <span class="font-mono text-ink dark:text-white">{{ form.consoleVersion || '—' }}</span>
          </span>
          <label class="flex items-center gap-2 cursor-pointer">
            <input v-model="form.updateCheck" type="checkbox" />
            <span class="text-xs text-ink dark:text-white">{{ t('settings_update_check') }}</span>
          </label>
        </div>
        <p class="text-[11px] text-ink-faint mt-1.5">{{ t('settings_update_check_hint') }}</p>
      </section>

      <!-- 安全 -->
      <section class="g-card p-5">
        <h2 class="font-display text-base font-semibold text-ink dark:text-white">{{ t('settings_section_security') }}</h2>
        <p class="text-[11px] text-ink-faint mt-1">{{ t('settings_change_password_hint') }}</p>

        <div class="mt-4 grid grid-cols-1 md:grid-cols-3 gap-4">
          <label class="block">
            <span class="text-xs text-ink-soft">{{ t('settings_old_password') }}</span>
            <input v-model="oldPw" type="password" class="g-input w-full mt-1" autocomplete="current-password" />
          </label>
          <label class="block">
            <span class="text-xs text-ink-soft">{{ t('settings_new_password') }}</span>
            <input v-model="newPw" type="password" class="g-input w-full mt-1" autocomplete="new-password" />
          </label>
          <label class="block">
            <span class="text-xs text-ink-soft">{{ t('settings_confirm_password') }}</span>
            <input v-model="confirmPw" type="password" class="g-input w-full mt-1" autocomplete="new-password" />
          </label>
        </div>

        <p v-if="pwError" class="text-xs text-danger-ink mt-3">{{ pwError }}</p>

        <div class="flex flex-wrap items-center gap-3 mt-4">
          <button class="g-btn-secondary h-8 px-3 text-xs" :disabled="pwBusy || !canChangePw" @click="changePassword">
            {{ pwBusy ? t('common_loading') : t('settings_change_password') }}
          </button>
          <button class="g-btn-danger h-8 px-3 text-xs ml-auto" @click="logout">{{ t('settings_logout') }}</button>
        </div>
      </section>
    </div>
  </div>
</template>
