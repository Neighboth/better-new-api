export type InteractiveRequestMode = 'server' | 'client'

// Interactive HTML blocks (iframe / raw HTML embeds in blog content) can be
// delivered in two modes:
// - client (default): the block is rendered directly on the reader's browser
//   inside a credentialless sandboxed frame; requests and sub-frames come
//   from the reader's IP.
// - server: the block is rendered by the site server (proxied/proxied frame
//   page) so the reader's browser never talks to the third party directly;
//   useful when the embedded page blocks client-side frames or needs a stable
//   origin.
export type InteractiveMode =
  | { kind: 'offline' }
  | { kind: 'online'; url: URL; requestMode: InteractiveRequestMode }

// parseInteractiveRequestMode reads a per-block request origin option.
export function parseInteractiveRequestMode(
  tokens: string[]
): InteractiveRequestMode | undefined {
  let mode: InteractiveRequestMode | undefined
  for (const token of tokens) {
    // Accept both fence tokens (server, mode=server) and HTML-style
    // attribute tokens pasted into a fence (mode="server").
    const lower = token.trim().toLowerCase().replaceAll(/["']/g, '')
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
export function parseInteractiveMode(
  language: string,
  target?: string,
  requestMode?: InteractiveRequestMode
): InteractiveMode | null {
  if (language.toLowerCase() !== 'interactive-html') return null
  if (!target) return { kind: 'offline' }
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
      url.pathname !== '/'
    ) {
      return null
    }
    return {
      kind: 'online',
      url,
      requestMode: requestMode ?? 'client',
    }
  } catch {
    return null
  }
}
