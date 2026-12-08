import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import * as vue from 'vue'
import * as stateHelpers from './teamAccessState.ts'
import { FEISHU_MANUAL_LOGIN_PATH } from '../../utils/feishuAutoLogin.ts'
import type { MyTenantJoinRequest, TenantJoinRequest } from '@/api/tenant/join-requests'

const require = createRequire(import.meta.url)
const renderer = vue.createRenderer<any, any>({
  createElement: () => ({}), createText: () => ({}), createComment: () => ({}),
  insert() {}, remove() {}, setElementText() {}, setText() {}, patchProp() {},
  parentNode: () => null, nextSibling: () => null,
})
const request: TenantJoinRequest = { id: 9, tenant_id: 10000, user_id: 'u', source: 'feishu', status: 'pending', version: 3, created_at: '', updated_at: '', username: 'User', email: 'u@example.com' }
const pending: MyTenantJoinRequest = { request, tenant: { id: 10000, name: 'Team' }, membership: null, target_tenant_id: 10000, target_available: true, can_resubmit: false, access_revoked: false }
async function settle() { await new Promise<void>(resolve => setImmediate(resolve)); await vue.nextTick() }

function mount(path: string, modules: Record<string, any>, props: Record<string, any> = {}, globals: Record<string, any> = {}) {
  const { descriptor } = parse(readFileSync(new URL(path, import.meta.url), 'utf8'))
  const script = compileScript(descriptor, { id: 'team-flow-test' }).content
    .replace('__expose();', '')
    .replace('return __returned__', '__expose(__returned__); return __returned__')
  const exports: any = {}
  const compiled = ts.transpileModule(script, { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 } }).outputText
  const common: Record<string, any> = {
    vue,
    '@/components/NotificationBell.vue': { __esModule: true, default: { render: () => null } },
    '@/components/PlatformWorkspaceManager.vue': { __esModule: true, default: { render: () => null } },
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key, locale: vue.ref('en-US') }) },
    'tdesign-vue-next': { MessagePlugin: { success() {} } },
    './teamAccessState': stateHelpers,
    '@/views/auth/teamAccessState': stateHelpers,
    '@/utils/feishuAutoLogin': { FEISHU_MANUAL_LOGIN_PATH },
  }
  runInNewContext(compiled, { exports, console, ...globals, require(name: string) {
    return modules[name] ?? common[name] ?? require(name)
  } })
  const component = exports.default
  component.render = () => null
  const instance = vue.ref<any>()
  const app = renderer.createApp({ render: () => vue.h(component, { ...props, ref: instance }) })
  app.mount({})
  return { vm: instance.value, unmount: () => app.unmount() }
}
function onboardingFixture(initial: MyTenantJoinRequest = pending, options: { logout?: () => Promise<unknown> } = {}) {
  let snapshot = initial
  let calls = 0
  let entries = 0
  let logouts = 0
  let logoutRequests = 0
  const submits: unknown[] = []
  const destinations: string[] = []
  const intervals = new Map<number, { fn: () => void; ms: number }>()
  const listeners = new Map<string, () => void>()
  const document = { visibilityState: 'visible', addEventListener: (name: string, fn: () => void) => listeners.set(name, fn), removeEventListener: (name: string) => listeners.delete(name) }
  const auth = {
    user: { email: 'u@example.com' } as { email: string } | null,
    token: 'session-token',
    hasValidTenant: false,
    async enterTeamWorkspace() { entries++; auth.hasValidTenant = true; return true },
    logout() { logouts++; auth.user = null; auth.token = ''; auth.hasValidTenant = false },
  }
  const mounted = mount('./WorkspaceOnboarding.vue', {
    'vue-router': { useRouter: () => ({ replace: async (path: string) => destinations.push(path) }) },
    '@/stores/auth': { useAuthStore: () => auth },
    '@/api/auth': { logout: async () => { logoutRequests++; return options.logout ? options.logout() : { success: true } } },
    '@/api/tenant/join-requests': {
      getMyTenantJoinRequest: async () => { calls++; return { success: true, data: snapshot } },
      submitTenantJoinRequest: async (version: unknown) => { submits.push(version); snapshot = { ...pending, request: { ...request, version: 4 } }; return { success: true, data: snapshot } },
    },
  }, {}, { document, setInterval: (fn: () => void, ms: number) => { const id = intervals.size + 1; intervals.set(id, { fn, ms }); return id }, clearInterval: (id: number) => intervals.delete(id) })
  return { ...mounted, intervals, listeners, document, submits, destinations, auth, get calls() { return calls }, get entries() { return entries }, get logouts() { return logouts }, get logoutRequests() { return logoutRequests }, setSnapshot(value: MyTenantJoinRequest) { snapshot = value } }
}

test('pending onboarding polls only while visible and stops on unmount', async () => {
  const f = onboardingFixture()
  await settle()
  assert.equal(f.calls, 1)
  assert.equal(f.intervals.size, 1)
  assert.equal([...f.intervals.values()][0]!.ms, 30_000)
  f.document.visibilityState = 'hidden'; f.listeners.get('visibilitychange')!()
  assert.equal(f.intervals.size, 0)
  f.document.visibilityState = 'visible'; f.listeners.get('visibilitychange')!()
  await settle()
  assert.equal(f.calls, 2)
  assert.equal(f.entries, 0)
  f.unmount()
  assert.equal(f.intervals.size, 0)
  assert.equal(f.listeners.size, 0)
})

test('onboarding logout stops polling, clears the session, and pauses automatic login', async () => {
  let completeLogout!: () => void
  const f = onboardingFixture(pending, { logout: () => new Promise<void>(resolve => { completeLogout = resolve }) })
  await settle()
  assert.equal(f.intervals.size, 1)
  const loggingOut = f.vm.handleLogout()
  assert.equal(f.intervals.size, 0, 'polling must stop before the logout request finishes')
  await f.vm.handleLogout()
  f.document.visibilityState = 'visible'; f.listeners.get('visibilitychange')!()
  await f.vm.loadStatus()
  assert.equal(f.calls, 1, 'visibility changes and refreshes must not restart requests after logout begins')
  assert.equal(f.logoutRequests, 1, 'repeated clicks must share the pending logout')
  completeLogout()
  await loggingOut
  assert.equal(f.logouts, 1)
  assert.equal(f.auth.user, null)
  assert.equal(f.auth.token, '')
  assert.deepEqual(f.destinations, ['/login?auto_login=0'])
  f.unmount()
})

test('onboarding logout still clears the session and pauses automatic login when the server fails', async () => {
  const f = onboardingFixture(pending, { logout: async () => { throw new Error('Logout unavailable') } })
  await settle()
  await assert.rejects(f.vm.handleLogout(), /Logout unavailable/)
  assert.equal(f.intervals.size, 0)
  assert.equal(f.logouts, 1)
  assert.equal(f.auth.user, null)
  assert.equal(f.auth.token, '')
  assert.deepEqual(f.destinations, ['/login?auto_login=0'])
  f.unmount()
})

test('the user menu clears the session and pauses automatic login even if server logout fails', async () => {
  for (const serverFails of [false, true]) {
    let logouts = 0
    let logoutRequests = 0
    const destinations: string[] = []
    const auth = {
      user: { email: 'u@example.com' } as { email: string } | null,
      token: 'session-token',
      ensureAuthMe: async () => true,
      logout() { logouts++; auth.user = null; auth.token = '' },
    }
    const f = mount('../../components/UserMenu.vue', {
      'vue-router': { useRouter: () => ({ replace: async (path: string) => destinations.push(path) }) },
      '@/stores/ui': { useUIStore: () => ({}) },
      '@/stores/auth': { useAuthStore: () => auth },
      '@/api/auth': { logout: async () => { logoutRequests++; if (serverFails) throw new Error('Logout unavailable'); return { success: true } } },
      '@/composables/useRoleLabel': { useRoleLabel: () => ({ formatRole: () => '', roleIcon: () => '' }) },
      '@/config/contextualGuides': { openNewUserGuide() {} },
      '@/config/settingsAccess': { SETTINGS_MANAGEMENT_SHORTCUT_MIN_ROLE: { models: 'admin' } },
    }, {}, { document: { addEventListener() {}, removeEventListener() {} } })
    f.vm.menuVisible = true
    if (serverFails) await assert.rejects(f.vm.handleLogout(), /Logout unavailable/)
    else await f.vm.handleLogout()
    assert.equal(f.vm.menuVisible, false)
    assert.equal(logoutRequests, 1)
    assert.equal(logouts, 1)
    assert.equal(auth.user, null)
    assert.equal(auth.token, '')
    assert.deepEqual(destinations, ['/login?auto_login=0'])
    f.unmount()
  }
})

function componentHandler(path: string, name: string, globals: Record<string, any>) {
  const { descriptor } = parse(readFileSync(new URL(path, import.meta.url), 'utf8'))
  const source = ts.createSourceFile(path, descriptor.scriptSetup!.content, ts.ScriptTarget.ESNext, true, ts.ScriptKind.TS)
  let initializer: ts.Expression | undefined
  const visit = (node: ts.Node) => {
    if (ts.isVariableDeclaration(node) && ts.isIdentifier(node.name) && node.name.text === name) initializer = node.initializer
    ts.forEachChild(node, visit)
  }
  visit(source)
  assert.ok(initializer, `Missing component handler: ${name}`)
  const exports: any = {}
  const compiled = ts.transpileModule(`export const handler = ${initializer.getText(source)}`, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText
  runInNewContext(compiled, { exports, ...globals })
  return exports.handler
}

test('the sidebar logout clears the session and pauses automatic login even if server logout fails', async () => {
  for (const serverFails of [false, true]) {
    let logouts = 0
    let logoutRequests = 0
    const destinations: string[] = []
    const auth = { token: 'session-token', logout() { logouts++; auth.token = '' } }
    const gotopage = componentHandler('../../components/menu.vue', 'gotopage', {
      pathPrefix: { value: '' },
      logoutApi: async () => { logoutRequests++; if (serverFails) throw new Error('Logout unavailable') },
      authStore: auth,
      MessagePlugin: { success() {} },
      t: (key: string) => key,
      router: { push: (path: string) => destinations.push(path) },
      FEISHU_MANUAL_LOGIN_PATH,
      console: { error() {} },
    })
    await gotopage('logout')
    assert.equal(logoutRequests, 1)
    assert.equal(logouts, 1)
    assert.equal(auth.token, '')
    assert.deepEqual(destinations, ['/login?auto_login=0'])
  }
})

test('rejected onboarding waits for explicit resubmission and sends the current version', async () => {
  const f = onboardingFixture({ ...pending, can_resubmit: true, request: { ...request, status: 'rejected' } })
  await settle()
  assert.equal(f.submits.length, 0)
  assert.equal(f.intervals.size, 0)
  await f.vm.submitRequest(); await settle()
  assert.deepEqual(f.submits, [3])
  assert.equal(f.vm.state, 'pending')
  assert.equal(f.intervals.size, 1)
  f.unmount()
})

test('active approval exchanges credentials before entering the team; revoked approval cannot enter', async () => {
  const ready = onboardingFixture({ ...pending, membership: { tenant_id: 10000, role: 'viewer' } })
  await settle()
  assert.equal(ready.entries, 1)
  assert.deepEqual(ready.destinations, ['/platform/knowledge-bases'])
  ready.unmount()
  const revoked = onboardingFixture({ ...pending, request: { ...request, status: 'approved' }, access_revoked: true })
  await settle()
  assert.equal(revoked.entries, 0)
  assert.equal(revoked.vm.canSubmit, false)
  assert.equal(revoked.vm.state, 'revoked')
  revoked.unmount()
})

test('approval requires an explicit allowed role and includes the optimistic version', async () => {
  const reviews: any[] = []
  const f = mount('../settings/TenantJoinRequests.vue', {
    '@/api/tenant/join-requests': {
      listTenantJoinRequests: async () => ({ success: true, data: { requests: [request], total: 1 } }),
      reviewTenantJoinRequest: async (...args: any[]) => { reviews.push(args); return { success: true, data: { ...request, status: 'approved' } } },
    },
  }, { tenantId: 10000, currentRole: 'admin' })
  await settle()
  f.vm.openReview(request, true)
  assert.equal(f.vm.selectedRole, '')
  await f.vm.reviewRequest()
  assert.equal(reviews.length, 0)
  f.vm.selectedRole = 'admin'
  await f.vm.reviewRequest()
  assert.equal(reviews.length, 0)
  f.vm.selectedRole = 'contributor'
  await f.vm.reviewRequest()
  assert.equal(reviews.length, 1)
  assert.equal(reviews[0][0], 10000)
  assert.equal(reviews[0][1], 9)
  assert.deepEqual(JSON.parse(JSON.stringify(reviews[0][2])), { approved: true, role: 'contributor', version: 3 })
  f.unmount()
})
