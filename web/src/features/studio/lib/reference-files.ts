export type ReferenceFileLimits = {
  image_max_mib?: number
  audio_max_mib?: number
  video_max_mib?: number
  format_max_mib?: Record<string, number>
  allowed_formats?: string[]
}

export const REFERENCE_FORMATS = {
  image: ['png', 'jpg', 'jpeg', 'webp', 'gif'],
  audio: ['mp3', 'wav', 'ogg', 'm4a'],
  video: ['mp4', 'webm', 'mov'],
} as const

function referenceFileExtension(filename: string): string {
  return filename.split('.').at(-1)?.trim().toLowerCase() ?? ''
}

export function referenceFileAllowed(
  limits: ReferenceFileLimits | undefined,
  filename: string
): boolean {
  const allowed = limits?.allowed_formats
    ?.map((format) => format.trim().toLowerCase().replace(/^\./, ''))
    .filter(Boolean)
  if (!allowed || allowed.length === 0) return true
  return allowed.includes(referenceFileExtension(filename))
}

export function referenceFileAccept(
  limits: ReferenceFileLimits | undefined,
  kind: 'image' | 'audio' | 'video'
): string {
  const fallback = `${kind}/*`
  const allowed = limits?.allowed_formats
    ?.map((format) => format.trim().toLowerCase().replace(/^\./, ''))
    .filter((format) =>
      (REFERENCE_FORMATS[kind] as readonly string[]).includes(format)
    )
  if (!allowed || allowed.length === 0) return fallback
  return allowed.map((format) => `.${format}`).join(',')
}

export function referenceFileLimitMiB(
  limits: ReferenceFileLimits | undefined,
  filename: string,
  kind: 'image' | 'audio' | 'video'
): number {
  const format = referenceFileExtension(filename)
  const override = limits?.format_max_mib?.[format]
  const value = override || limits?.[`${kind}_max_mib`] || 8
  // Invalid on-disk settings must not turn a limit into an unlimited upload.
  if (!Number.isInteger(value) || value < 1 || value > 256) return 0
  return value
}
