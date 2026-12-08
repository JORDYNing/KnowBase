/** Resolve the service origin for browser and Wails clients, preserving proxy prefixes. */
export function resolveSkillApiBaseUrl(apiBaseUrl: string, origin: string): string {
  try {
    const url = new URL(apiBaseUrl, origin && origin !== 'null' ? origin : undefined)
    if (url.protocol === 'https:' || url.protocol === 'http:') {
      return url.toString().replace(/\/+$/, '')
    }
  } catch {
    // The desktop API binding may still be loading.
  }
  return ''
}

export function skillDownloadUrl(apiBaseUrl: string, origin: string): string {
  const base = resolveSkillApiBaseUrl(apiBaseUrl, origin)
  return base ? `${base}/downloads/gamelib-skill.zip` : ''
}
