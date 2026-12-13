export type ReferenceFileLimits = {
  image_max_mib?: number
  audio_max_mib?: number
  video_max_mib?: number
  format_max_mib?: Record<string, number>
}

export const REFERENCE_FORMATS = {
  image: ['png', 'jpg', 'jpeg', 'webp', 'gif'],
  audio: ['mp3', 'wav', 'ogg', 'm4a'],
  video: ['mp4', 'webm', 'mov'],
} as const

export function referenceFileLimitMiB(
  limits: ReferenceFileLimits | undefined,
  filename: string,
  kind: 'image' | 'audio' | 'video'
): number {
  const format = filename.split('.').at(-1)?.toLowerCase() ?? ''
  const override = limits?.format_max_mib?.[format]
  const value = override || limits?.[`${kind}_max_mib`] || 8
  // Invalid on-disk settings must not turn a limit into an unlimited upload.
  if (!Number.isInteger(value) || value < 1 || value > 256) return 0
  return value
}
