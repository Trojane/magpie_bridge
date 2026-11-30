<script setup lang="ts">
import { computed, ref, onMounted, onBeforeUnmount } from 'vue'
import { useI18n } from '@/composables/useI18n'
import { useTheme } from '@/composables/useTheme'
import { api, ApiError } from '@/api'
import { icons } from '@/utils/icons'

const props = defineProps<{ defaultPassword: boolean; consoleVersion: string }>()
const emit = defineEmits<{ success: [] }>()

const { t, locale, setLocale } = useI18n()
const { themeMode, cycleTheme } = useTheme()

const password = ref('')
const showPassword = ref(false)
const submitting = ref(false)
const error = ref('')
const lockedUntil = ref(0)
const now = ref(Date.now())

const lockMinutes = computed(() => {
  const left = Math.ceil((lockedUntil.value - now.value) / 60000)
  return left > 0 ? left : 0
})
const locked = computed(() => lockMinutes.value > 0)

const themeIcon = computed(() =>
  themeMode.value === 'dark' ? icons.moon : themeMode.value === 'light' ? icons.sun : icons.monitor
)

let tick: ReturnType<typeof setInterval> | null = null
onMounted(() => {
  tick = setInterval(() => {
    now.value = Date.now()
  }, 1000)
})
onBeforeUnmount(() => {
  if (tick) clearInterval(tick)
})

async function submit() {
  if (submitting.value || locked.value) return
  const pw = password.value
  if (!pw) return
  submitting.value = true
  error.value = ''
  try {
    await api.login(pw)
    password.value = ''
    emit('success')
  } catch (e) {
    const err = e as ApiError
    if (err.status === 429) {
      // 后端限速 8 次 / 5 分钟；这里直接按 5 分钟倒计时，比让用户盲试更好。
      lockedUntil.value = Date.now() + 5 * 60 * 1000
      error.value = ''
    } else if (err.status === 401) {
      error.value = t('login_failed')
    } else {
      error.value = err.message || t('common_op_failed')
    }
    password.value = ''
  } finally {
    submitting.value = false
  }
}

function cycleLanguage() {
  setLocale(locale.value === 'zh' ? 'en' : 'zh')
}
</script>

<template>
  <div class="min-h-screen flex flex-col items-center justify-center px-4 py-10 bg-bg dark:bg-[#0B0B0F]">
    <!-- 右上角：主题 / 语言（登录前也能切，避免深色环境下被白屏刺眼） -->
    <div class="fixed top-4 right-4 flex items-center gap-2">
      <button
        class="w-9 h-9 rounded-xl bg-black/[0.03] dark:bg-white/[0.06] text-ink-soft dark:text-[#A6A6AD] hover:text-ink dark:hover:text-white hover:bg-black/5 dark:hover:bg-white/10 flex items-center justify-center transition-all active:scale-95"
        :title="t(themeMode === 'dark' ? 'theme_dark' : themeMode === 'light' ? 'theme_light' : 'theme_system')"
        @click="cycleTheme">
        <span class="w-5 h-5 inline-block" v-html="themeIcon"></span>
      </button>
      <button
        class="h-9 px-3 rounded-xl bg-black/[0.03] dark:bg-white/[0.06] text-ink-soft dark:text-[#A6A6AD] hover:text-ink dark:hover:text-white hover:bg-black/5 dark:hover:bg-white/10 flex items-center gap-1.5 text-xs font-medium transition-all active:scale-95"
        :title="t(locale === 'zh' ? 'lang_zh' : 'lang_en')"
        @click="cycleLanguage">
        <span class="w-4 h-4 inline-block" v-html="icons.globe"></span>
        <span>{{ locale === 'zh' ? '中文' : 'EN' }}</span>
      </button>
    </div>

    <div class="w-full max-w-sm">
      <div class="flex flex-col items-center mb-8">
        <span class="w-14 h-14 rounded-2xl bg-brand/10 flex items-center justify-center mb-4">
          <span class="w-8 h-8 inline-block text-brand" v-html="icons.magpie"></span>
        </span>
        <h1 class="font-display text-lg font-semibold text-ink dark:text-white">{{ t('login_title') }}</h1>
        <p class="text-xs text-ink-faint mt-1">{{ t('login_subtitle') }}</p>
      </div>

      <form class="g-card p-5 flex flex-col gap-4" @submit.prevent="submit">
        <label class="flex flex-col gap-1.5">
          <span class="text-xs font-medium text-ink-soft">{{ t('login_password') }}</span>
          <div class="relative">
            <input
              v-model="password"
              :type="showPassword ? 'text' : 'password'"
              class="g-input w-full pr-11"
              :placeholder="t('login_placeholder')"
              autocomplete="current-password"
              autofocus
              :disabled="submitting || locked"
            />
            <button
              type="button"
              class="absolute right-1 top-1/2 -translate-y-1/2 w-9 h-9 rounded-lg flex items-center justify-center text-ink-faint hover:text-ink dark:hover:text-white transition-colors"
              :title="showPassword ? t('common_close') : t('common_open')"
              @click="showPassword = !showPassword">
              <span class="w-4 h-4 inline-block" v-html="showPassword ? icons.eyeOff : icons.eye"></span>
            </button>
          </div>
        </label>

        <p v-if="error" class="text-xs text-danger-ink">{{ error }}</p>
        <p v-else-if="locked" class="text-xs text-warning-ink">{{ t('login_locked', { minutes: lockMinutes }) }}</p>

        <button
          type="submit"
          class="g-btn-primary h-10 w-full"
          :disabled="submitting || locked || !password">
          {{ submitting ? t('login_submitting') : t('login_submit') }}
        </button>

        <p v-if="props.defaultPassword" class="text-[11px] leading-5 text-ink-faint border-t border-line dark:border-[#2A2A32] pt-3">
          {{ t('login_default_hint') }}
        </p>
      </form>

      <p class="text-center text-[11px] text-ink-faint mt-6">
        {{ t('app_name') }}<span v-if="props.consoleVersion && props.consoleVersion !== 'dev'"> · v{{ props.consoleVersion }}</span>
      </p>
    </div>
  </div>
</template>
