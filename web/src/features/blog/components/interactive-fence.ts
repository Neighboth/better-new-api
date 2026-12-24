export type InteractiveRequestMode = 'server' | 'client'

export type InteractiveMode =
  | { kind: 'offline' }
  | { kind: 'online'; url: URL; requestMode: InteractiveRequestMode }
  | { kind: 'tester'; url: URL; requestMode: InteractiveRequestMode }

// parseInteractiveRequestMode reads a per-block request origin option. API
// tester blocks default to server-side requests so CORS on the target does not
// block readers; passing client switches that block back to browser requests.
export function parseInteractiveRequestMode(
  tokens: string[]
): InteractiveRequestMode | undefined {
  let mode: InteractiveRequestMode | undefined
  for (const token of tokens) {
    const lower = token.trim().toLowerCase()
    if (!lower) continue
    if (
      lower === 'client' ||
      lower === 'client=true' ||
      lower === 'mode=client' ||
      lower === 'request=client' ||
      lower === 'fetch=client'
    ) {
      mode = 'client'
    } else if (
      lower === 'server' ||
      lower === 'client=false' ||
      lower === 'mode=server' ||
      lower === 'request=server' ||
      lower === 'fetch=server'
    ) {
      mode = 'server'
    }
  }
  return mode
}

// Only a canonical DNS origin may be interpolated into the frame policy.
// The browser, not a server-side proxy, makes external requests.
export function parseInteractiveMode(
  language: string,
  target?: string,
  requestMode?: InteractiveRequestMode
): InteractiveMode | null {
  const tester = language.toLowerCase() === 'api-tester'
  if (!target) return tester ? null : { kind: 'offline' }
  if (
    typeof window === 'undefined' ||
    target.length > 2048 ||
    !/^https:\/\/[a-z0-9.-]+(?::\d+)?(?:\/[a-z0-9_./~-]*)?$/i.test(target)
  ) {
    return null
  }

  try {
    const url = new URL(target)
    const hostname = url.hostname
    const site = window.location.hostname.toLowerCase().replace(/\.$/, '')
    if (
      !/^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$/.test(
        hostname
      ) ||
      hostname === site ||
      hostname.endsWith('.localhost') ||
      hostname.endsWith('.local') ||
      (!tester && url.pathname !== '/')
    ) {
      return null
    }
    const resolvedMode: InteractiveRequestMode =
      requestMode ?? (tester ? 'server' : 'client')
    return tester
      ? { kind: 'tester', url, requestMode: resolvedMode }
      : { kind: 'online', url, requestMode: resolvedMode }
  } catch {
    return null
  }
}
