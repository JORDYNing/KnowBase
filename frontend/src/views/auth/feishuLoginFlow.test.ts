import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import * as vue from 'vue'
import { teamRouteRedirect } from './teamAccessState.ts'

const renderer = vue.createRenderer<any, any>({
  createElement: () => ({}), createText: () => ({}), createComment: () => ({}),
  insert() {}, remove() {}, setElementText() {}, setText() {}, patchProp() {},
  parentNode: () => null, nextSibling: () => null,
})
const manualLoginPath = '/login?auto_login=0'
const startURL = '/api/v1/auth/feishu/start?return_origin=https%3A%2F%2Fkb.example.com'
const feishuUA = 'Mozilla/5.0 Lark/7.50.0'
const readyConfig = { success: true, enabled: true }
async function settle() { await new Promise<void>(resolve => setImmediate(resolve)); await vue.nextTick() }
function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => { resolve = done })
  return { promise, resolve }
}
function compile(source: string) {
  return ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 } }).outputText
}

function fixture(options: { ua?: string; search?: string; hash?: string; loggedIn?: boolean } = {}) {
  // A fresh module represents a new document; remounts within the fixture share it.
  const autoLogin: any = {}
  runInNewContext(compile(readFileSync(new URL('../../utils/feishuAutoLogin.ts', import.meta.url), 'utf8')), { exports: autoLogin, URLSearchParams })
  const redirects: Array<[string, string]> = []
  const routes: string[] = []
  const errors: string[] = []
  const hydrated: unknown[] = []
  let throwNavigation = false
  let config = async () => readyConfig
  let applyResponse = async (_response: any) => true
  let logouts = 0
  const auth = vue.reactive({
    isLoggedIn: options.loggedIn ?? false, hasValidTenant: true,
    token: options.loggedIn ? 'old-access-token' : '',
    async ensureAuthMe() { return auth.isLoggedIn },
    async applyLoginResponse(response: any) { hydrated.push(response); return applyResponse(response) },
    logout() { logouts++; auth.isLoggedIn = false; auth.token = '' },
  })
  const storage = new Map<string, string>()
  const localStorage = {
    getItem: (key: string) => storage.get(key) ?? null,
    setItem: (key: string, value: string) => storage.set(key, value),
    removeItem: (key: string) => storage.delete(key),
  }
  if (options.loggedIn) localStorage.setItem('gamelib_token', auth.token)
  const location = {
    origin: 'https://kb.example.com', pathname: '/login', href: 'https://kb.example.com/login',
    hash: options.hash ?? '', search: options.search ?? '',
    assign(url: string) { if (throwNavigation) throw new Error('navigation failed'); redirects.push(['assign', url]) },
    replace(url: string) { if (throwNavigation) throw new Error('navigation failed'); redirects.push(['replace', url]) },
  }
  const listeners = new Map<string, (...args: any[]) => void>()
  const document = { title: 'KnowBase', addEventListener: (name: string, fn: (...args: any[]) => void) => listeners.set(name, fn), removeEventListener: (name: string) => listeners.delete(name) }
  const window = {
    location, navigator: { userAgent: options.ua ?? feishuUA }, atob,
    history: { replaceState(_state: unknown, _title: string, path: string) {
      const url = new URL(path, location.origin)
      location.pathname = url.pathname; location.hash = url.hash; location.search = url.search
    } },
  }
  function refreshHelpers() {
    const exports: any = {}
    runInNewContext(compile(readFileSync(new URL('../../utils/authRefresh.ts', import.meta.url), 'utf8')), { exports, window, localStorage, require(name: string) {
      assert.equal(name, './api-base')
      return { getApiBaseUrl: () => '' }
    } })
    return exports
  }
  function routerGuard() {
    let guard!: (to: any, from: any, next: (destination?: unknown) => void) => Promise<void>
    const router = { beforeResolve() {}, beforeEach(fn: typeof guard) { guard = fn } }
    const dependencies: Record<string, any> = {
      ...modules,
      'vue-router': { createRouter: () => router, createWebHistory() {} },
      '@/stores/settings': {},
      '@/stores/deploymentCapabilities': { useDeploymentCapabilitiesStore() { throw new Error('Public login must not load capabilities') } },
      '@/i18n': { __esModule: true, default: {} },
      '@/config/settingsRoute': { normalizeSettingsSection() {} },
      '@/config/toolbox': { isToolboxSection: () => false, toolboxLocation() {} },
      '@/views/auth/teamAccessState': { teamRouteRedirect },
    }
    const source = readFileSync(new URL('../../router/index.ts', import.meta.url), 'utf8')
      .replace('import.meta.env.BASE_URL', "'/'").replace('import.meta.env.DEV', 'false')
    runInNewContext(compile(source), { exports: {}, window, localStorage, require(name: string) {
      assert.ok(name in dependencies, `Unexpected router dependency: ${name}`)
      return dependencies[name]
    } })
    return guard
  }
  const modules: Record<string, any> = {
    vue,
    '@/i18n': { setI18nLanguage: async (lang: string) => lang },
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key, tm: (key: string) => key, locale: vue.ref('en-US') }) },
    'vue-router': { useRouter: () => ({ resolve: (href: string) => ({ href }), replace: async (path: string) => { routes.push(path) } }) },
    'tdesign-vue-next': { MessagePlugin: { error: (message: string) => errors.push(message) }, NotifyPlugin: { success() {} } },
    '@/stores/auth': { useAuthStore: () => auth },
    '@/api/auth': { getFeishuConfig: () => config() },
    '@/utils/feishuAutoLogin': autoLogin,
    '@/utils/tenantSwitch': { consumePendingTenantSwitchToast: () => null },
    '@/composables/useRoleLabel': { useRoleLabel: () => ({ formatRole() {}, roleIcon() {} }) },
    '@/utils/loginNotify': { notifyLoginSuccess() {} },
    '@/utils/workspaceNotifyContent': { renderWorkspaceNotifyContent() {} },
    'swiper/vue': { Swiper: {}, SwiperSlide: {} },
    'swiper/modules': { Autoplay: {}, EffectFade: {}, Pagination: {} },
  }
  function mount(path = './Login.vue') {
    const { descriptor } = parse(readFileSync(new URL(path, import.meta.url), 'utf8'))
    const source = compileScript(descriptor, { id: 'feishu-login-test' }).content
      .replace('__expose();', '')
      .replace('return __returned__', '__expose(__returned__); return __returned__')
    const exports: any = {}
    runInNewContext(compile(source), {
      exports, window, document, URLSearchParams, TextDecoder, Uint8Array,
      console: { error() {} },
      require(name: string) {
        if (name in modules) return modules[name]
        if (name.startsWith('@/assets/') || name.endsWith('.vue') || name.startsWith('swiper/css') || name.startsWith('tdesign-vue-next/esm/locale/')) return { __esModule: true, default: {} }
        throw new Error(`Unexpected module: ${name}`)
      },
    })
    exports.default.render = () => null
    const instance = vue.ref<any>()
    const app = renderer.createApp({ render: () => vue.h(exports.default, { ref: instance }) })
    app.mount({})
    return { vm: instance.value, unmount: () => app.unmount() }
  }
  return {
    mount, redirects, routes, errors, hydrated, auth, location, autoLogin, localStorage, refreshHelpers, routerGuard,
    setConfig(next: () => Promise<typeof readyConfig>) { config = next },
    setApplyResponse(next: (response: any) => Promise<boolean>) { applyResponse = next },
    failNavigation(value: boolean) { throwNavigation = value },
    get logouts() { return logouts },
  }
}

test('desktop and mobile Feishu clients automatically start the existing OAuth flow', async () => {
  for (const ua of [feishuUA, 'Mozilla/5.0 (iPhone) Mobile feishu/7.50.0', 'Mozilla/5.0 (Linux; Android 14) LARK/7.50.0']) {
    const f = fixture({ ua }); const page = f.mount(); await settle()
    assert.deepEqual(f.redirects, [['replace', startURL]])
    assert.equal(page.vm.feishuLoading, true)
    page.unmount()
  }
})

test('ordinary browsers keep manual login and valid existing sessions are preserved', async () => {
  const browser = fixture({ ua: 'Mozilla/5.0 Chrome/130.0' })
  const page = browser.mount(); await settle()
  assert.equal(browser.redirects.length, 0)
  page.vm.handleFeishuLogin()
  assert.deepEqual(browser.redirects, [['assign', startURL]])
  page.unmount()
  const authenticated = fixture({ loggedIn: true })
  const loggedInPage = authenticated.mount(); await settle()
  assert.equal(authenticated.redirects.length, 0)
  assert.equal(authenticated.auth.isLoggedIn, true)
  loggedInPage.unmount()
})

test('a direct login visit clears expired in-memory credentials before automatic login', async () => {
  const f = fixture({ loggedIn: true })
  const refresh = f.refreshHelpers()
  f.auth.ensureAuthMe = async () => {
    try { await refresh.refreshAccessTokenShared() } catch { return false }
    return true
  }
  const destinations: unknown[] = []
  await f.routerGuard()({ path: '/login', meta: { requiresAuth: false }, query: {} }, {}, destination => destinations.push(destination))
  assert.deepEqual(destinations, [undefined])
  assert.equal(f.logouts, 1)
  assert.equal(f.auth.isLoggedIn, false)
  const page = f.mount(); await settle()
  assert.deepEqual(f.redirects, [['replace', startURL]])
  page.unmount()
})

test('a transient identity-check failure keeps credentials for the existing session', async () => {
  const f = fixture({ loggedIn: true })
  f.auth.ensureAuthMe = async () => false
  await f.routerGuard()({ path: '/login', meta: { requiresAuth: false }, query: {} }, {}, () => {})
  assert.equal(f.logouts, 0)
  assert.equal(f.auth.isLoggedIn, true)
  assert.equal(f.localStorage.getItem('gamelib_token'), 'old-access-token')
})

test('disabled or failed config does not redirect; config can be retried explicitly', async () => {
  for (const response of [{ success: true, enabled: false }, { success: false, enabled: false }]) {
    const f = fixture(); f.setConfig(async () => response)
    const page = f.mount(); await settle()
    page.vm.handleFeishuLogin()
    assert.equal(f.redirects.length, 0)
    assert.equal(page.vm.configLoading, false)
    f.setConfig(async () => readyConfig)
    await page.vm.loadFeishuConfig()
    assert.deepEqual(f.redirects, [['replace', startURL]])
    page.unmount()
  }
})

test('an automatic attempt is shared across remounts but never blocks manual retry', async () => {
  const f = fixture(); f.failNavigation(true)
  const first = f.mount(); await settle()
  assert.equal(f.errors.length, 1)
  first.unmount()
  f.failNavigation(false)
  const second = f.mount(); await settle()
  assert.equal(f.redirects.length, 0)
  second.vm.handleFeishuLogin()
  assert.deepEqual(f.redirects, [['assign', startURL]])
  second.unmount()
})

test('explicit logout suppression survives reload; a new normal link allows auto login', async () => {
  const f = fixture({ search: '?auto_login=0' }); const page = f.mount(); await settle()
  assert.equal(f.redirects.length, 0)
  page.vm.handleFeishuLogin()
  assert.deepEqual(f.redirects, [['assign', startURL]])
  page.unmount()
  const reopened = fixture(); const normalPage = reopened.mount(); await settle()
  assert.deepEqual(reopened.redirects, [['replace', startURL]])
  normalPage.unmount()
})

test('config completion rechecks session, callback, pause flag and component lifetime', async () => {
  for (const change of ['session', 'callback', 'pause', 'unmount']) {
    const f = fixture(); const pending = deferred<typeof readyConfig>()
    f.setConfig(() => pending.promise)
    const page = f.mount()
    if (change === 'session') f.auth.isLoggedIn = true
    if (change === 'callback') f.location.hash = '#oidc_result=pending'
    if (change === 'pause') f.location.search = '?auto_login=0'
    if (change === 'unmount') page.unmount()
    pending.resolve(readyConfig); await settle()
    assert.equal(f.redirects.length, 0, change)
    if (change !== 'unmount') page.unmount()
  }
})

test('a callback present on entry blocks auto login even after its hash is cleared', async () => {
  const f = fixture({ hash: '#oidc_result=pending' }); const pending = deferred<typeof readyConfig>()
  f.setConfig(() => pending.promise)
  const page = f.mount()
  f.location.hash = ''
  pending.resolve(readyConfig); await settle()
  assert.equal(f.redirects.length, 0)
  page.unmount()
})

test('successful callbacks block late-mounted login while hydrating and preserve workspace routing', async () => {
  for (const hasWorkspace of [true, false]) {
    const payload = { success: true, token: 'local-access-token', user: { username: '飞书用户' } }
    const f = fixture({ hash: `#oidc_result=${Buffer.from(JSON.stringify(payload)).toString('base64url')}` })
    f.auth.hasValidTenant = hasWorkspace
    const hydration = deferred<boolean>(); f.setApplyResponse(() => hydration.promise)
    const root = f.mount('../../App.vue')
    const page = f.mount(); await settle()
    assert.equal(f.location.hash, '')
    assert.equal(f.location.pathname, '/login')
    assert.equal(f.location.search, '?auto_login=0')
    assert.equal(f.redirects.length, 0)
    assert.deepEqual(JSON.parse(JSON.stringify(f.hydrated)), [payload])
    hydration.resolve(true); await settle()
    assert.deepEqual(f.routes, [hasWorkspace ? '/platform/knowledge-bases' : '/onboarding/workspace'])
    page.unmount(); root.unmount()
  }
})

test('a failed session refresh during callback hydration cannot schedule a full-page auto login', async () => {
  const payload = Buffer.from(JSON.stringify({ success: true, token: 'rejected-token' })).toString('base64url')
  const f = fixture({ hash: `#oidc_result=${payload}` })
  f.location.pathname = '/'
  const refresh = f.refreshHelpers()
  f.setApplyResponse(async () => {
    try { await refresh.refreshAccessTokenShared() } catch { return false }
    return true
  })
  const originalHref = f.location.href
  const root = f.mount('../../App.vue'); await settle()
  assert.equal(f.location.href, originalHref, 'refresh failure must not start a document navigation')
  assert.deepEqual(f.routes, [manualLoginPath])
  assert.equal(f.location.search, '?auto_login=0')
  assert.equal(f.logouts, 1)
  root.unmount()
})

test('every failed callback reaches a manual retry page and cannot loop after reload', async () => {
  const failedPayload = Buffer.from(JSON.stringify({ success: false, message: 'account disabled' })).toString('base64url')
  const successfulPayload = Buffer.from(JSON.stringify({ success: true })).toString('base64url')
  for (const hash of ['#oidc_error=access_denied', '#oidc_result=', '#oidc_result=invalid', `#oidc_result=${failedPayload}`, `#oidc_result=${successfulPayload}`]) {
    const f = fixture({ hash }); f.setApplyResponse(async () => false)
    const root = f.mount('../../App.vue'); await settle()
    assert.deepEqual(f.routes, [manualLoginPath])
    assert.equal(f.location.hash, '')
    assert.equal(f.location.search, '?auto_login=0')
    assert.equal(f.errors.length, 1)
    const reloaded = fixture({ search: f.location.search }); const page = reloaded.mount(); await settle()
    assert.equal(reloaded.redirects.length, 0)
    page.vm.handleFeishuLogin()
    assert.deepEqual(reloaded.redirects, [['assign', startURL]])
    page.unmount(); root.unmount()
  }
})
