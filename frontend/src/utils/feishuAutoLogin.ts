export const FEISHU_MANUAL_LOGIN_PATH = '/login?auto_login=0'

// Shared by Login and the callback handler for the lifetime of this document.
// Do not persist this: reopening a normal link should allow automatic login.
let loginAttempted = false

export function hasFeishuCallback(hash: string): boolean {
  const params = new URLSearchParams(hash.startsWith('#') ? hash.slice(1) : hash)
  return params.has('oidc_result') || params.has('oidc_error')
}

export function markFeishuLoginAttempted(): void {
  loginAttempted = true
}

export function claimFeishuAutoLogin(options: {
  enabled: boolean
  authenticated: boolean
  userAgent: string
  search: string
  hash: string
  callbackOnEntry: boolean
}): boolean {
  if (loginAttempted || !options.enabled || options.authenticated || options.callbackOnEntry
    || hasFeishuCallback(options.hash)
    || new URLSearchParams(options.search).get('auto_login') === '0'
    || !/(?:Lark|Feishu)\//i.test(options.userAgent)) return false

  markFeishuLoginAttempted()
  return true
}

export function feishuLoginURL(origin: string): string {
  return `/api/v1/auth/feishu/start?return_origin=${encodeURIComponent(origin)}`
}
