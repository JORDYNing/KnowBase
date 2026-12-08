import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

const compiled = ts.transpileModule(
  readFileSync(new URL('./request.ts', import.meta.url), 'utf8'),
  { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022, esModuleInterop: false } },
).outputText

type RequestConfig = {
  url: string
  headers: Record<string, string>
  _retry?: boolean
}

type ResponseError = {
  config: RequestConfig
  response: { status: number; data: unknown }
}

function fixture(refreshSucceeds = false) {
  let rejectResponse!: (error: ResponseError) => Promise<unknown>
  const calls = { refresh: 0, redirect: 0 }
  const replayed: RequestConfig[] = []
  const replayResult = { success: true }
  const location = { href: 'https://knowbase.example/login' }
  const forceReloginRedirect = () => {
    calls.redirect += 1
    location.href = '/login'
  }
  const instance = Object.assign(async (config: RequestConfig) => {
    replayed.push(config)
    return replayResult
  }, {
    interceptors: {
      request: { use() {} },
      response: { use(_resolve: unknown, reject: typeof rejectResponse) { rejectResponse = reject } },
    },
  })
  const modules: Record<string, unknown> = {
    axios: { default: { create: () => instance } },
    './index': { generateRandomString: () => 'request-id', MAX_FILE_SIZE_MB: 50, MAX_SKILL_BUNDLE_SIZE_MB: 50 },
    '@/i18n': { default: { global: { t: (key: string) => key } } },
    './api-base': { getApiBaseUrl: () => '' },
    './uploadLimit': { isSkillBundleUploadUrl: () => false },
    './requestTimeouts': { isTimeoutError: () => false, uploadTimeoutMs: () => 30000 },
    './authRefresh': {
      forceReloginRedirect,
      isEmbedPage: () => false,
      refreshAccessTokenShared: async () => {
        calls.refresh += 1
        if (refreshSucceeds) return 'fresh-access-token'
        forceReloginRedirect()
        throw new Error('Session refresh failed')
      },
    },
  }
  runInNewContext(compiled, {
    exports: {},
    require(name: string) {
      assert.ok(name in modules, `Unexpected request dependency: ${name}`)
      return modules[name]
    },
  })
  assert.equal(typeof rejectResponse, 'function')
  return { rejectResponse, calls, replayed, replayResult, location }
}

for (const scenario of [
  { name: 'Feishu config', status: 401, url: '/api/v1/auth/feishu/config', data: { error: { message: 'Feishu configuration unavailable' } }, message: 'Feishu configuration unavailable' },
  { name: 'Feishu config', status: 403, url: 'https://knowbase.example/api/v1/auth/feishu/config', data: { error: 'Feishu login disabled' }, message: 'Feishu login disabled' },
  { name: 'Logout', status: 401, url: '/api/v1/auth/logout', data: { error: { message: 'Session already expired' } }, message: 'Session already expired' },
  { name: 'Logout', status: 403, url: '/api/v1/auth/logout', data: { message: 'Session no longer available' }, message: 'Session no longer available' },
]) {
  test(`${scenario.name} HTTP ${scenario.status} preserves the error without refreshing or redirecting`, async () => {
    const { rejectResponse, calls, replayed, location } = fixture()
    const config: RequestConfig = { url: scenario.url, headers: {} }
    await assert.rejects(
      () => rejectResponse({ config, response: { status: scenario.status, data: scenario.data } }),
      (error: any) => {
        assert.equal(error.status, scenario.status)
        assert.equal(error.$httpStatus, scenario.status)
        assert.equal(error.message, scenario.message)
        return true
      },
    )
    assert.deepEqual(calls, { refresh: 0, redirect: 0 })
    assert.equal(config._retry, undefined)
    assert.equal(replayed.length, 0)
    assert.equal(location.href, 'https://knowbase.example/login')
  })
}

test('a business request still refreshes once and retries with the new access token', async () => {
  const { rejectResponse, calls, replayed, replayResult } = fixture(true)
  const config: RequestConfig = { url: '/api/v1/knowledge-bases', headers: {} }
  const error = { config, response: { status: 401, data: { message: 'Access token expired' } } }

  assert.equal(await rejectResponse(error), replayResult)
  assert.equal(config._retry, true)
  assert.equal(config.headers.Authorization, 'Bearer fresh-access-token')
  assert.equal(replayed.length, 1)
  assert.equal(replayed[0], config)

  await assert.rejects(() => rejectResponse(error), (failure: any) => {
    assert.equal(failure.status, 401)
    assert.equal(failure.message, 'Access token expired')
    return true
  })
  assert.deepEqual(calls, { refresh: 1, redirect: 0 })
  assert.equal(replayed.length, 1)
})
