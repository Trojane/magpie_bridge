import { ref, type Ref } from 'vue'

export type Locale = 'zh' | 'en'

// 语言偏好只保存在本浏览器（localStorage），不随设置持久化到后端。
const LOCALE_KEY = 'console-language'

function readStoredLocale(): Locale {
  try {
    const v = localStorage.getItem(LOCALE_KEY)
    return isLocale(v || '') ? (v as Locale) : 'zh'
  } catch {
    // 隐私模式 / localStorage 被禁用：回退中文，不影响应用启动。
    return 'zh'
  }
}

// 当前语言（模块级共享，reactive）。
const locale = ref<Locale>(readStoredLocale()) as Ref<Locale>

function applyDocumentLang(l: Locale) {
  if (typeof document !== 'undefined') {
    document.documentElement.lang = l === 'en' ? 'en' : 'zh-CN'
  }
}
applyDocumentLang(locale.value)

export function isLocale(v: string): v is Locale {
  return v === 'zh' || v === 'en'
}

function setLocale(l: Locale) {
  locale.value = l
  applyDocumentLang(l)
  try {
    localStorage.setItem(LOCALE_KEY, l)
  } catch {
    /* 隐私模式：本次会话内仍然生效 */
  }
}

const zh = {
  // ===== 导航 =====
  nav_overview: '概览',
  nav_directory: '目录',
  nav_settings: '设置',
  nav_logs: '日志',
  sidebar_expand: '展开',
  sidebar_collapse: '折叠',
  theme_light: '浅色',
  theme_dark: '深色',
  theme_system: '跟随系统',
  lang_zh: '中文',
  lang_en: 'English',
  app_name: '鹊桥塔',

  // ===== 通用 =====
  common_save: '保存',
  common_cancel: '取消',
  common_confirm: '确定',
  common_delete: '删除',
  common_close: '关闭',
  common_refresh: '刷新',
  common_retry: '重试',
  common_loading: '加载中…',
  common_none: '无',
  common_unknown: '未知',
  common_copy: '复制',
  common_copied: '已复制',
  common_remove: '移除',
  common_open: '打开',
  common_expand: '展开',
  common_collapse: '收起',
  common_back: '返回',
  common_yes: '是',
  common_no: '否',
  common_all: '全部',
  common_edit: '修改',
  common_add: '添加',
  common_seconds: '秒',
  common_minutes: '分钟',
  common_hours: '小时',
  common_days: '天',
  common_op_failed: '操作失败',
  common_network_error: '无法连接控制台服务',

  // ===== 登录 =====
  login_title: '登录鹊桥塔',
  login_subtitle: '输入控制台密码以继续',
  login_password: '密码',
  login_placeholder: '请输入密码',
  login_submit: '登录',
  login_submitting: '登录中…',
  login_failed: '密码错误',
  login_default_hint: '初始密码为 magpie-console，登录后请尽快在设置里修改。',
  login_locked: '尝试次数过多，请 {minutes} 分钟后再试。',
  login_logout: '退出登录',
  login_logout_confirm: '确定要退出登录吗？',

  // ===== 概览 =====
  overview_title: '概览',
  overview_subtitle: 'magpie 网关的运行状态与用量',
  overview_service: 'magpie 服务',
  overview_running: '运行中',
  overview_stopped: '未运行',
  overview_unreachable: '无法连接',
  overview_version: '版本',
  overview_pid: '进程 PID',
  overview_models: '模型数量',
  overview_mcp: 'MCP Hub',
  overview_hostname: '主机名',
  overview_uptime: '运行时间',
  overview_cpu: 'CPU',
  overview_memory: '内存',
  overview_addr: '监听地址',
  overview_start: '启动',
  overview_stop: '停止',
  overview_restart: '重启',
  overview_managed_by_console: '由控制台启动',
  overview_managed_external: '由系统启动',
  overview_console: '鹊桥塔',
  overview_console_uptime: '控制台运行时间',
  overview_stop_confirm_title: '停止 magpie？',
  overview_stop_confirm: '停止后所有使用 magpie 网关的客户端都会断开，直到重新启动。',
  overview_restart_confirm_title: '重启 magpie？',
  overview_restart_confirm: '重启期间正在进行的请求会中断。',
  overview_external_stop_hint: 'magpie 不是由控制台启动的，请用系统方式停止（或关闭 magpie 窗口）。',
  overview_starting: '正在启动…',
  overview_waiting_ready: '已启动，等待网关就绪…',
  overview_started: '已启动',
  overview_stopped_toast: '已停止',
  overview_restarted: '已重启',

  overview_version_card: '版本',
  overview_current_version: '当前版本',
  overview_latest_version: '最新版本',
  overview_up_to_date: '已是最新版本',
  overview_has_update: '有新版本可用',
  overview_view_release: '查看发布说明',
  overview_check_update: '检查更新',
  overview_checked_at: '检查于 {time}',
  overview_update_error: '检查更新失败：{error}',
  overview_release_notes: '更新内容',
  overview_published_at: '发布于 {time}',

  overview_usage: '用量统计',
  overview_period_7d: '近 7 天',
  overview_period_30d: '近 30 天',
  overview_calls: '请求数',
  overview_errors: '错误',
  overview_cost: '花费',
  overview_credits: '积分',
  overview_input_tokens: '输入 tokens',
  overview_output_tokens: '输出 tokens',
  overview_cache_read: '缓存命中',
  overview_ttft: '平均首字',
  overview_decode: '平均解码',
  overview_requests: '最近请求',
  overview_requests_empty: '暂无请求记录',
  overview_col_time: '时间',
  overview_col_agent: '客户端',
  overview_col_model: '模型',
  overview_col_status: '状态',
  overview_col_duration: '耗时',
  overview_col_tokens: 'Tokens',

  overview_quotas: '额度',
  overview_quotas_empty: '暂无额度信息',
  overview_quota_reset: '重置',
  overview_quota_runs_out: '预计用完',
  overview_quota_left: '剩余 {pct}%',
  overview_quota_balance: '余额',

  overview_visitors: '访问记录',
  overview_visitors_sub: '最近访问控制台的设备，最多保留 10 条',
  overview_visitor_self: '当前设备',
  overview_visitor_ip: 'IP',
  overview_visitor_last: '最近访问',
  overview_visitor_count: '访问次数',
  overview_visitor_first: '首次访问',
  overview_visitor_expand: '展开其余 {n} 条',
  overview_visitor_collapse: '收起',
  overview_visitor_remove: '移除记录',
  overview_visitor_remove_confirm: '确定移除这条访问记录吗？该设备需要重新登录。',
  overview_visitors_empty: '暂无访问记录',

  // ===== 设置 =====
  settings_title: '设置',
  settings_save: '保存配置',
  settings_saved: '设置已保存',
  settings_unsaved: '有未保存的修改',
  settings_save_failed: '保存失败：{error}',

  settings_section_connection: 'magpie 连接',
  settings_magpie_url: '网关地址',
  settings_magpie_url_hint: 'magpie 的 HTTP 地址，默认 http://127.0.0.1:3425',
  settings_magpie_key: '访问密钥',
  settings_magpie_key_hint: 'magpie 开启了鉴权时填写；留空表示不鉴权',

  settings_section_process: 'magpie 进程',
  settings_manage_magpie: '由控制台管理 magpie 进程',
  settings_manage_magpie_hint: '开启后可在概览页启动/停止 magpie；关闭则只做状态检测',
  settings_magpie_bin: 'magpie 可执行文件',
  settings_magpie_bin_hint: '留空自动探测',
  settings_magpie_args: '启动参数',
  settings_magpie_args_hint: '每行一个参数，默认 web --no-open --addr 127.0.0.1:3425',

  settings_section_paths: '路径',
  settings_magpie_data_dir: 'magpie 数据目录',
  settings_magpie_data_dir_hint: '包含 providers.json、settings.json 等配置的目录',
  settings_magpie_log_file: 'magpie 日志文件',
  settings_magpie_log_file_hint: '日志页会追加显示该文件的内容',
  settings_backup_dir: '备份目录',
  settings_backup_dir_hint: '目录页创建的数据备份存放位置',
  settings_workspace_dir: '工作目录',
  settings_workspace_dir_hint: '在目录页设置后显示，供客户端参考',
  settings_data_dir: '控制台数据目录',
  settings_data_dir_hint: '控制台自身的配置与会话存放位置（只读）',

  settings_section_console: '控制台',
  settings_console_version: '控制台版本',
  settings_update_check: '自动检查 magpie 更新',
  settings_update_check_hint: '每小时向 GitHub 查询一次最新版本',

  settings_section_security: '安全',
  settings_change_password: '修改密码',
  settings_change_password_hint: '控制台登录密码，至少 6 位',
  settings_old_password: '当前密码',
  settings_new_password: '新密码',
  settings_confirm_password: '确认新密码',
  settings_password_mismatch: '两次输入的新密码不一致',
  settings_password_too_short: '新密码至少 6 位',
  settings_password_changed: '密码已修改',
  settings_password_wrong: '当前密码不正确',
  settings_logout: '退出登录',

  // ===== 目录 =====
  directory_title: '目录',
  directory_add: '添加目录',
  directory_add_title: '添加目录',
  directory_add_path: '目录路径',
  directory_add_path_hint: '输入服务器上的绝对路径',
  directory_add_label: '备注名（可选）',
  directory_added: '已添加目录',
  directory_add_failed: '添加失败：{error}',
  directory_not_exist: '目录不存在或无法访问',
  directory_backup: '备份数据',
  directory_backing_up: '备份中…',
  directory_backup_done: '备份完成：{name}',
  directory_backup_failed: '备份失败：{error}',
  directory_restore: '恢复备份',
  directory_restore_title: '恢复备份',
  directory_restore_confirm: '恢复会用备份内容覆盖 magpie 数据目录。恢复前会自动再存一份当前数据。',
  directory_restore_done: '已恢复 {files} 个文件，请重启 magpie 使其生效',
  directory_restore_failed: '恢复失败：{error}',
  directory_restore_empty: '备份目录中还没有备份文件',
  directory_backup_delete_confirm: '确定删除这个备份文件吗？',
  directory_remove_confirm: '确定移除这个目录吗？只移除记录，不删除磁盘上的文件。',
  directory_set_workspace: '设为工作目录',
  directory_clear_workspace: '清除工作目录',
  directory_workspace_set: '已设为工作目录',
  directory_workspace_cleared: '已清除工作目录',
  directory_kind_magpie_data: 'magpie 数据',
  directory_kind_backup: '备份目录',
  directory_kind_workspace: '工作目录',
  directory_kind_extra: '自定义目录',
  directory_not_exists: '目录不存在',
  directory_entries: '{n} 项',
  directory_modified: '备份时间',
  directory_no_backups: '暂无备份',
  directory_backup_dir_label: '备份存放位置',
  directory_size: '大小',

  // ===== 日志 =====
  logs_title: '日志',
  logs_export: '导出日志',
  logs_clear: '清除',
  logs_show_all: '显示全部',
  logs_auto_scroll: '自动滚动',
  logs_level: '级别',
  logs_category: '来源',
  logs_cat_console: '控制台',
  logs_cat_magpie: 'magpie',
  logs_empty: '暂无日志',
  logs_stream_down: '日志流已断开，正在重连…',
  logs_path: '日志文件',
  logs_cleared: '已清除当前视图（刷新后仍保留）',
  logs_level_info: '信息',
  logs_level_warn: '警告',
  logs_level_error: '错误',
}

const en: Record<string, string> = {
  nav_overview: 'Overview',
  nav_directory: 'Directories',
  nav_settings: 'Settings',
  nav_logs: 'Logs',
  sidebar_expand: 'Expand',
  sidebar_collapse: 'Collapse',
  theme_light: 'Light',
  theme_dark: 'Dark',
  theme_system: 'System',
  lang_zh: '中文',
  lang_en: 'English',
  app_name: 'Magpie Console',

  common_save: 'Save',
  common_cancel: 'Cancel',
  common_confirm: 'Confirm',
  common_delete: 'Delete',
  common_close: 'Close',
  common_refresh: 'Refresh',
  common_retry: 'Retry',
  common_loading: 'Loading…',
  common_none: 'None',
  common_unknown: 'Unknown',
  common_copy: 'Copy',
  common_copied: 'Copied',
  common_remove: 'Remove',
  common_open: 'Open',
  common_expand: 'Expand',
  common_collapse: 'Collapse',
  common_back: 'Back',
  common_yes: 'Yes',
  common_no: 'No',
  common_all: 'All',
  common_edit: 'Change',
  common_add: 'Add',
  common_seconds: 's',
  common_minutes: 'min',
  common_hours: 'h',
  common_days: 'd',
  common_op_failed: 'Operation failed',
  common_network_error: 'Cannot reach the console service',

  login_title: 'Sign in to Magpie Console',
  login_subtitle: 'Enter the console password to continue',
  login_password: 'Password',
  login_placeholder: 'Enter password',
  login_submit: 'Sign in',
  login_submitting: 'Signing in…',
  login_failed: 'Wrong password',
  login_default_hint: 'The initial password is magpie-console. Change it in Settings soon after signing in.',
  login_locked: 'Too many attempts. Try again in {minutes} minutes.',
  login_logout: 'Sign out',
  login_logout_confirm: 'Sign out of the console?',

  overview_title: 'Overview',
  overview_subtitle: 'Status and usage of the magpie gateway',
  overview_service: 'magpie service',
  overview_running: 'Running',
  overview_stopped: 'Stopped',
  overview_unreachable: 'Unreachable',
  overview_version: 'Version',
  overview_pid: 'PID',
  overview_models: 'Models',
  overview_mcp: 'MCP Hub',
  overview_hostname: 'Host',
  overview_uptime: 'Uptime',
  overview_cpu: 'CPU',
  overview_memory: 'Memory',
  overview_addr: 'Address',
  overview_start: 'Start',
  overview_stop: 'Stop',
  overview_restart: 'Restart',
  overview_managed_by_console: 'Started by console',
  overview_managed_external: 'Started externally',
  overview_console: 'Console',
  overview_console_uptime: 'Console uptime',
  overview_stop_confirm_title: 'Stop magpie?',
  overview_stop_confirm: 'All clients using the magpie gateway will be disconnected until it is started again.',
  overview_restart_confirm_title: 'Restart magpie?',
  overview_restart_confirm: 'Requests in flight will be interrupted.',
  overview_external_stop_hint: 'magpie was not started by the console. Stop it the way it was started (or close the magpie window).',
  overview_starting: 'Starting…',
  overview_waiting_ready: 'Started, waiting for the gateway…',
  overview_started: 'Started',
  overview_stopped_toast: 'Stopped',
  overview_restarted: 'Restarted',

  overview_version_card: 'Version',
  overview_current_version: 'Current',
  overview_latest_version: 'Latest',
  overview_up_to_date: 'Up to date',
  overview_has_update: 'Update available',
  overview_view_release: 'Release notes',
  overview_check_update: 'Check for updates',
  overview_checked_at: 'Checked {time}',
  overview_update_error: 'Update check failed: {error}',
  overview_release_notes: 'What changed',
  overview_published_at: 'Published {time}',

  overview_usage: 'Usage',
  overview_period_7d: 'Last 7 days',
  overview_period_30d: 'Last 30 days',
  overview_calls: 'Requests',
  overview_errors: 'Errors',
  overview_cost: 'Cost',
  overview_credits: 'Credits',
  overview_input_tokens: 'Input tokens',
  overview_output_tokens: 'Output tokens',
  overview_cache_read: 'Cache hits',
  overview_ttft: 'Avg. first token',
  overview_decode: 'Avg. decode',
  overview_requests: 'Recent requests',
  overview_requests_empty: 'No requests yet',
  overview_col_time: 'Time',
  overview_col_agent: 'Client',
  overview_col_model: 'Model',
  overview_col_status: 'Status',
  overview_col_duration: 'Duration',
  overview_col_tokens: 'Tokens',

  overview_quotas: 'Quotas',
  overview_quotas_empty: 'No quota information',
  overview_quota_reset: 'Resets',
  overview_quota_runs_out: 'Runs out',
  overview_quota_left: '{pct}% left',
  overview_quota_balance: 'Balance',

  overview_visitors: 'Access log',
  overview_visitors_sub: 'Devices that recently opened the console, at most 10 kept',
  overview_visitor_self: 'This device',
  overview_visitor_ip: 'IP',
  overview_visitor_last: 'Last access',
  overview_visitor_count: 'Visits',
  overview_visitor_first: 'First seen',
  overview_visitor_expand: 'Show {n} more',
  overview_visitor_collapse: 'Show less',
  overview_visitor_remove: 'Remove record',
  overview_visitor_remove_confirm: 'Remove this access record? The device will have to sign in again.',
  overview_visitors_empty: 'No access records yet',

  settings_title: 'Settings',
  settings_save: 'Save',
  settings_saved: 'Settings saved',
  settings_unsaved: 'Unsaved changes',
  settings_save_failed: 'Save failed: {error}',

  settings_section_connection: 'magpie connection',
  settings_magpie_url: 'Gateway URL',
  settings_magpie_url_hint: 'HTTP address of magpie, default http://127.0.0.1:3425',
  settings_magpie_key: 'Access key',
  settings_magpie_key_hint: 'Required when magpie has authentication enabled; leave empty otherwise',

  settings_section_process: 'magpie process',
  settings_manage_magpie: 'Let the console manage the magpie process',
  settings_manage_magpie_hint: 'When on, you can start and stop magpie from the overview page',
  settings_magpie_bin: 'magpie executable',
  settings_magpie_bin_hint: 'Leave empty to detect automatically',
  settings_magpie_args: 'Start arguments',
  settings_magpie_args_hint: 'One per line, default web --no-open --addr 127.0.0.1:3425',

  settings_section_paths: 'Paths',
  settings_magpie_data_dir: 'magpie data directory',
  settings_magpie_data_dir_hint: 'Directory holding providers.json, settings.json and friends',
  settings_magpie_log_file: 'magpie log file',
  settings_magpie_log_file_hint: 'The logs page appends the contents of this file',
  settings_backup_dir: 'Backup directory',
  settings_backup_dir_hint: 'Where data backups created on the Directories page are stored',
  settings_workspace_dir: 'Workspace directory',
  settings_workspace_dir_hint: 'Shown for reference after being set on the Directories page',
  settings_data_dir: 'Console data directory',
  settings_data_dir_hint: 'Where the console keeps its own config and sessions (read-only)',

  settings_section_console: 'Console',
  settings_console_version: 'Console version',
  settings_update_check: 'Check for magpie updates automatically',
  settings_update_check_hint: 'Asks GitHub for the latest release once an hour',

  settings_section_security: 'Security',
  settings_change_password: 'Change password',
  settings_change_password_hint: 'Console sign-in password, at least 6 characters',
  settings_old_password: 'Current password',
  settings_new_password: 'New password',
  settings_confirm_password: 'Confirm new password',
  settings_password_mismatch: 'The two new passwords do not match',
  settings_password_too_short: 'The new password must be at least 6 characters',
  settings_password_changed: 'Password changed',
  settings_password_wrong: 'Current password is incorrect',
  settings_logout: 'Sign out',

  directory_title: 'Directories',
  directory_add: 'Add directory',
  directory_add_title: 'Add directory',
  directory_add_path: 'Directory path',
  directory_add_path_hint: 'Absolute path on the server',
  directory_add_label: 'Label (optional)',
  directory_added: 'Directory added',
  directory_add_failed: 'Could not add: {error}',
  directory_not_exist: 'Directory does not exist or is not accessible',
  directory_backup: 'Back up data',
  directory_backing_up: 'Backing up…',
  directory_backup_done: 'Backup created: {name}',
  directory_backup_failed: 'Backup failed: {error}',
  directory_restore: 'Restore backup',
  directory_restore_title: 'Restore backup',
  directory_restore_confirm: 'Restoring overwrites the magpie data directory with the backup contents. The current data is saved first.',
  directory_restore_done: 'Restored {files} files. Restart magpie to apply.',
  directory_restore_failed: 'Restore failed: {error}',
  directory_restore_empty: 'There are no backups yet',
  directory_backup_delete_confirm: 'Delete this backup file?',
  directory_remove_confirm: 'Remove this directory from the list? Files on disk are not deleted.',
  directory_set_workspace: 'Set as workspace',
  directory_clear_workspace: 'Clear workspace',
  directory_workspace_set: 'Workspace set',
  directory_workspace_cleared: 'Workspace cleared',
  directory_kind_magpie_data: 'magpie data',
  directory_kind_backup: 'Backups',
  directory_kind_workspace: 'Workspace',
  directory_kind_extra: 'Custom',
  directory_not_exists: 'Directory missing',
  directory_entries: '{n} entries',
  directory_modified: 'Created',
  directory_no_backups: 'No backups',
  directory_backup_dir_label: 'Backup location',
  directory_size: 'Size',

  logs_title: 'Logs',
  logs_export: 'Export logs',
  logs_clear: 'Clear',
  logs_show_all: 'Show all',
  logs_auto_scroll: 'Auto-scroll',
  logs_level: 'Level',
  logs_category: 'Source',
  logs_cat_console: 'Console',
  logs_cat_magpie: 'magpie',
  logs_empty: 'No log lines yet',
  logs_stream_down: 'Log stream disconnected, reconnecting…',
  logs_path: 'Log file',
  logs_cleared: 'Current view cleared (kept after reload)',
  logs_level_info: 'Info',
  logs_level_warn: 'Warn',
  logs_level_error: 'Error',
}

const dict: Record<Locale, Record<string, string>> = { zh, en }

export type I18nKey = keyof typeof zh

function localizeParam(value: string | number): string {
  return typeof value === 'number' ? String(value) : value
}

function tr(key: string, params?: Record<string, string | number>): string {
  let s = dict[locale.value][key]
  if (s === undefined) s = dict.zh[key]
  if (s === undefined) s = key
  if (params) {
    for (const k of Object.keys(params)) {
      s = s.replace(new RegExp(`\\{${k}\\}`, 'g'), localizeParam(params[k]))
    }
  }
  return s
}

// 对外的 t 只接受字典里真实存在的 key：拼错、改名漏改都会在 vue-tsc 阶段暴露。
function t(key: I18nKey, params?: Record<string, string | number>): string {
  return tr(key, params)
}

export function useI18n() {
  return { locale, t, setLocale }
}
