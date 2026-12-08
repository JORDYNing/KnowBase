<script setup lang="ts">
import { computed, nextTick, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin, NotifyPlugin } from 'tdesign-vue-next'
import ProtectedResourcePreview from '@/components/ProtectedResourcePreview.vue'
import ManualKnowledgeEditor from '@/components/manual-knowledge-editor.vue'
import UploadConfirmHost from '@/components/UploadConfirmHost.vue'
import { useAuthStore } from '@/stores/auth'
import { consumePendingTenantSwitchToast } from '@/utils/tenantSwitch'
import { useRoleLabel } from '@/composables/useRoleLabel'
import { notifyLoginSuccess } from '@/utils/loginNotify'
import { renderWorkspaceNotifyContent } from '@/utils/workspaceNotifyContent'
import { FEISHU_MANUAL_LOGIN_PATH, hasFeishuCallback, markFeishuLoginAttempted } from '@/utils/feishuAutoLogin'

// TDesign locale configs
import enUSConfig from 'tdesign-vue-next/esm/locale/en_US'
import zhCNConfig from 'tdesign-vue-next/esm/locale/zh_CN'
import koKRConfig from 'tdesign-vue-next/esm/locale/ko_KR'
import jaJPConfig from 'tdesign-vue-next/esm/locale/ja_JP'
import ruRUConfig from 'tdesign-vue-next/esm/locale/ru_RU'
import zhTWConfig from 'tdesign-vue-next/esm/locale/zh_TW'

const { locale, t, tm } = useI18n()
const { formatRole, roleIcon } = useRoleLabel()
const router = useRouter()
const authStore = useAuthStore()

const tdLocaleMap: Record<string, object> = {
  'en-US': enUSConfig,
  'zh-CN': zhCNConfig,
  'zh-TW': zhTWConfig,
  'ko-KR': koKRConfig,
  'ja-JP': jaJPConfig,
  'ru-RU': ruRUConfig,
}

const tdGlobalConfig = computed(() => tdLocaleMap[locale.value] || enUSConfig)

const decodeFeishuResult = (encoded: string) => {
  const normalized = encoded.replace(/-/g, '+').replace(/_/g, '/')
  const padded = normalized + '='.repeat((4 - normalized.length % 4) % 4)
  const binary = window.atob(padded)
  const bytes = Uint8Array.from(binary, char => char.charCodeAt(0))
  return JSON.parse(new TextDecoder().decode(bytes))
}

const clearFeishuCallbackState = (path = '/') => {
  window.history.replaceState(window.history.state, document.title, router.resolve(path).href)
}

// Feishu uses the existing signed callback envelope; all session hydration
// stays in the auth store so pending users never mount tenant resources.
const persistFeishuLoginResponse = async (response: any) => {
  if (!await authStore.applyLoginResponse(response)) throw new Error(t('auth.feishuLoginFailed'))
  await nextTick()
  await router.replace(authStore.hasValidTenant ? '/platform/knowledge-bases' : '/onboarding/workspace')
}

const handleGlobalFeishuCallback = async () => {
  if (!hasFeishuCallback(window.location.hash)) return
  // Claim before clearing the hash: Login may still be waiting for config,
  // or mount while applyLoginResponse is reconciling the new session.
  markFeishuLoginAttempted()
  const hash = window.location.hash.startsWith('#') ? window.location.hash.slice(1) : ''

  const params = new URLSearchParams(hash)
  const oidcError = params.get('oidc_error')
  const oidcErrorDescription = params.get('oidc_error_description')
  const oidcResult = params.get('oidc_result')

  if (oidcError) {
    clearFeishuCallbackState(FEISHU_MANUAL_LOGIN_PATH)
    await router.replace(FEISHU_MANUAL_LOGIN_PATH)
    MessagePlugin.error(oidcErrorDescription || t('auth.feishuLoginFailed'))
    return
  }

  try {
    if (!oidcResult) {
      clearFeishuCallbackState(FEISHU_MANUAL_LOGIN_PATH)
      await router.replace(FEISHU_MANUAL_LOGIN_PATH)
      MessagePlugin.error(t('auth.feishuLoginFailed'))
      return
    }

    const response = decodeFeishuResult(oidcResult)
    if (response.success) {
      // Keep a failed /auth/me refresh on this manual-login page while the
      // callback is being hydrated, instead of scheduling a fresh auto login.
      clearFeishuCallbackState(FEISHU_MANUAL_LOGIN_PATH)
      await persistFeishuLoginResponse(response)
      notifyLoginSuccess(response, t, tm, formatRole, roleIcon)
      return
    }

    clearFeishuCallbackState(FEISHU_MANUAL_LOGIN_PATH)
    await router.replace(FEISHU_MANUAL_LOGIN_PATH)
    MessagePlugin.error(response.message || t('auth.feishuLoginFailed'))
  } catch (error: any) {
    console.error('Feishu callback handling failed:', error)
    authStore.logout()
    clearFeishuCallbackState(FEISHU_MANUAL_LOGIN_PATH)
    await router.replace(FEISHU_MANUAL_LOGIN_PATH)
    MessagePlugin.error(error.message || t('auth.feishuLoginFailed'))
  }
}

// 切换空间后会 hard reload；切换前 stash 的 toast 这里 consume 并弹出，
// 这样 toast 显示在新页面上，duration 才真正生效。
const showPendingTenantSwitchToast = () => {
  const pending = consumePendingTenantSwitchToast()
  if (!pending) return
  const templateKey = pending.role
    ? 'tenant.switchSuccessContentWithRole'
    : 'tenant.switchSuccessContent'
  // Use tm() not t() — vue-i18n v11's `t()` replaces unspecified named
  // placeholders with empty strings, which would strip {name}/{role}
  // before the chip renderer can split on them. tm() returns the raw
  // message verbatim.
  const rawTemplate = tm(templateKey)
  const template = typeof rawTemplate === 'string' ? rawTemplate : ''
  NotifyPlugin.success({
    title: t('tenant.switchSuccessTitle'),
    content: renderWorkspaceNotifyContent({
      template,
      name: pending.name,
      roleLabel: pending.role,
      roleEnum: pending.roleEnum,
      roleIconName: pending.roleEnum ? roleIcon(pending.roleEnum) : undefined,
    }),
    duration: 6000,
    closeBtn: true,
  })
}

onMounted(() => {
  handleGlobalFeishuCallback()
  showPendingTenantSwitchToast()
})
</script>
<template>
  <t-config-provider :globalConfig="tdGlobalConfig">
    <div id="app">
      <RouterView />
      <template v-if="authStore.hasValidTenant">
        <ManualKnowledgeEditor />
        <ProtectedResourcePreview />
        <UploadConfirmHost />
      </template>
    </div>
  </t-config-provider>
</template>
<style>
html {
  /* 提示 UA 使用对应配色绘制滚动条等，减少主题切换时的额外重绘 */
  color-scheme: light dark;
}

body,
html,
#app {
  width: 100%;
  height: 100%;
  margin: 0;
  padding: 0;
  font-size: 14px;
  font-family: var(--app-font-family);
  -webkit-font-smoothing: antialiased;
  -moz-osx-font-smoothing: grayscale;
  background: var(--td-bg-color-page);
  color: var(--td-text-color-primary);
}

#app {
  /* 独立合成层，减轻 WebKit 全量重绘时整窗与内容的撕裂感（桌面 WebView 尤其明显） */
  isolation: isolate;
  transform: translateZ(0);
  backface-visibility: hidden;
}
</style>
