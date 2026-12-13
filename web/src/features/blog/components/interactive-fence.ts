export type InteractiveMode =
  | { kind: 'offline' }
  | { kind: 'online'; url: URL }
  | { kind: 'tester'; url: URL }

// Only a canonical DNS origin may be interpolated into the frame policy.
// The browser, not a server-side proxy, makes external requests.
export function parseInteractiveMode(
  language: string,
  target?: string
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
    return tester ? { kind: 'tester', url } : { kind: 'online', url }
  } catch {
    return null
  }
}
