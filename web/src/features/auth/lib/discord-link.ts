import { z } from 'zod'

export const discordLinkCode = z.string().regex(/^[A-Za-z0-9_-]{43}$/)

// Only hold the short-lived bot code in this document, never in a redirect
// query, browser storage, the OAuth state or the provider URL.
let pending: { code: string; expires: number } | undefined

export function captureDiscordLink(): void {
  const { pathname, hash } = window.location
  if (pathname !== '/profile' || !hash.startsWith('#discord-link=')) return
  window.history.replaceState(window.history.state, '', '/profile')
  resumeDiscordLink(hash.slice('#discord-link='.length))
}

export function resumeDiscordLink(value: unknown): boolean {
  const result = discordLinkCode.safeParse(value)
  pending = result.success
    ? { code: result.data, expires: Date.now() + 300_000 }
    : undefined
  return result.success
}

export function pendingDiscordCode(): string {
  return pending && pending.expires > Date.now() ? pending.code : ''
}

export function forgetDiscordLink(): void {
  pending = undefined
}
