/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import type { TicketPresenceAttachment } from '../types'

// Pending attachments are not uploaded until the visitor sends the message.
// While the visitor is typing, admins viewing the live-support ticket still
// get a small preview (name, kind, size and an image/video thumbnail) through
// the ephemeral presence channel.
const MAX_PRESENCE_ATTACHMENTS = 6
const THUMBNAIL_MAX_SIDE = 320
const THUMBNAIL_QUALITY = 0.72
const MAX_PREVIEW_CHARS = 120_000

interface LocalAttachment {
  file: File
  kind: 'image' | 'video' | 'audio' | 'file'
}

function drawThumbnail(
  source: CanvasImageSource,
  width: number,
  height: number
): string {
  if (!width || !height || typeof document === 'undefined') return ''
  try {
    const scale = Math.min(1, THUMBNAIL_MAX_SIDE / Math.max(width, height))
    const canvas = document.createElement('canvas')
    canvas.width = Math.max(1, Math.round(width * scale))
    canvas.height = Math.max(1, Math.round(height * scale))
    const ctx = canvas.getContext('2d')
    if (!ctx) return ''
    ctx.drawImage(source, 0, 0, canvas.width, canvas.height)
    const url = canvas.toDataURL('image/jpeg', THUMBNAIL_QUALITY)
    return url.length <= MAX_PREVIEW_CHARS ? url : ''
  } catch {
    return ''
  }
}

async function imagePreview(file: File): Promise<string> {
  if (typeof document === 'undefined') return ''
  const url = URL.createObjectURL(file)
  try {
    const image = await new Promise<HTMLImageElement>((resolve, reject) => {
      const element = new Image()
      element.onload = () => resolve(element)
      element.onerror = () => reject(new Error('image load failed'))
      element.src = url
    })
    return drawThumbnail(image, image.naturalWidth, image.naturalHeight)
  } catch {
    return ''
  } finally {
    URL.revokeObjectURL(url)
  }
}

async function videoPreview(file: File): Promise<string> {
  if (typeof document === 'undefined') return ''
  const url = URL.createObjectURL(file)
  try {
    const video = document.createElement('video')
    video.muted = true
    video.playsInline = true
    video.preload = 'metadata'
    const ready = new Promise<void>((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error('video timeout')), 1500)
      video.onloadeddata = () => {
        clearTimeout(timer)
        resolve()
      }
      video.onerror = () => {
        clearTimeout(timer)
        reject(new Error('video load failed'))
      }
    })
    video.src = url
    await ready
    return drawThumbnail(video, video.videoWidth, video.videoHeight)
  } catch {
    return ''
  } finally {
    URL.revokeObjectURL(url)
  }
}

export async function buildTicketPresenceAttachments(
  files: LocalAttachment[]
): Promise<TicketPresenceAttachment[]> {
  const selected = files.slice(0, MAX_PRESENCE_ATTACHMENTS)
  return Promise.all(
    selected.map(async (item) => {
      const kind =
        item.kind === 'image' || item.kind === 'video' ? item.kind : 'file'
      let preview = ''
      if (kind === 'image') preview = await imagePreview(item.file)
      else if (kind === 'video') preview = await videoPreview(item.file)
      return {
        name: item.file.name.slice(0, 120),
        kind,
        size: item.file.size,
        ...(preview ? { preview } : {}),
      }
    })
  )
}
