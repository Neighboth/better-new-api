export const TICKET_MAX_MESSAGE_BYTES = 100 * 1024 * 1024 // 100 MB

export function classifyLocalFile(
  file: File
): 'image' | 'video' | 'audio' | 'file' {
  const mime = file.type.toLowerCase()
  const ext = file.name.split('.').pop()?.toLowerCase() ?? ''
  if (
    mime.startsWith('image/') ||
    ['png', 'jpg', 'jpeg', 'gif', 'webp', 'bmp', 'avif'].includes(ext)
  ) {
    return 'image'
  }
  if (
    mime.startsWith('video/') ||
    ['mp4', 'webm', 'mov', 'm4v', 'mkv', 'avi', 'ogv'].includes(ext)
  ) {
    return 'video'
  }
  if (
    mime.startsWith('audio/') ||
    ['mp3', 'wav', 'ogg', 'm4a', 'flac', 'aac'].includes(ext)
  ) {
    return 'audio'
  }
  return 'file'
}
