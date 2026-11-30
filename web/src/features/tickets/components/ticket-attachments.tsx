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
import { Download, FileText, Film, Image as ImageIcon, Music, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog, DialogContent } from '@/components/ui/dialog'
import { VideoJsPlayer } from '@/features/studio/components/video-js-player'

import type { TicketAttachmentItem } from '../types'

export const TICKET_MAX_MESSAGE_BYTES = 100 * 1024 * 1024 // 100 MB

export function parseTicketAttachments(raw?: string): TicketAttachmentItem[] {
  if (!raw || !raw.trim()) return []
  try {
    const parsed = JSON.parse(raw)
    if (Array.isArray(parsed)) {
      return parsed.filter(
        (item): item is TicketAttachmentItem =>
          Boolean(item && typeof item === 'object' && typeof item.url === 'string')
      )
    }
  } catch {
    // ignore invalid json
  }
  return []
}

export function formatFileSizeShort(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

export interface PendingTicketFile {
  id: string
  file: File
  previewUrl?: string
  kind: 'image' | 'video' | 'audio' | 'file'
}

export function classifyLocalFile(file: File): PendingTicketFile['kind'] {
  const mime = (file.type || '').toLowerCase()
  const ext = (file.name.split('.').pop() || '').toLowerCase()
  if (mime.startsWith('image/') || ['png', 'jpg', 'jpeg', 'gif', 'webp', 'bmp', 'avif'].includes(ext)) {
    return 'image'
  }
  if (mime.startsWith('video/') || ['mp4', 'webm', 'mov', 'm4v', 'mkv', 'avi', 'ogv'].includes(ext)) {
    return 'video'
  }
  if (mime.startsWith('audio/') || ['mp3', 'wav', 'ogg', 'm4a', 'flac', 'aac'].includes(ext)) {
    return 'audio'
  }
  return 'file'
}

export function TicketAttachmentPreviewBar({
  files,
  onRemove,
  compact = false,
}: {
  files: PendingTicketFile[]
  onRemove: (id: string) => void
  compact?: boolean
}) {
  const { t } = useTranslation()
  if (files.length === 0) return null

  return (
    <div className='flex flex-wrap gap-2 pb-2'>
      {files.map((item) => (
        <div
          key={item.id}
          className={`bg-muted/60 border-border relative flex items-center gap-2 overflow-hidden rounded-lg border ${
            compact ? 'max-w-[170px] p-1' : 'max-w-[220px] p-1.5'
          }`}
        >
          {item.kind === 'image' && item.previewUrl ? (
            <img
              src={item.previewUrl}
              alt={item.file.name}
              className={`${compact ? 'h-10 w-10' : 'h-12 w-12'} shrink-0 rounded object-cover`}
            />
          ) : item.kind === 'video' && item.previewUrl ? (
            <div className={`${compact ? 'h-10 w-14' : 'h-12 w-16'} relative shrink-0 overflow-hidden rounded bg-black`}>
              <video
                src={item.previewUrl}
                muted
                playsInline
                preload='metadata'
                className='h-full w-full object-cover'
              />
              <Film className='pointer-events-none absolute right-1 bottom-1 h-3 w-3 text-white drop-shadow' />
            </div>
          ) : (
            <div className={`${compact ? 'h-9 w-9' : 'h-10 w-10'} bg-background flex shrink-0 items-center justify-center rounded border`}>
              {item.kind === 'audio' ? (
                <Music className='text-muted-foreground h-4 w-4' />
              ) : item.kind === 'image' ? (
                <ImageIcon className='text-muted-foreground h-4 w-4' />
              ) : (
                <FileText className='text-muted-foreground h-4 w-4' />
              )}
            </div>
          )}
          <div className='min-w-0 flex-1 pr-4'>
            <p className='text-foreground truncate text-[11px] font-medium'>
              {item.file.name}
            </p>
            <p className='text-muted-foreground text-[10px]'>
              {formatFileSizeShort(item.file.size)}
            </p>
          </div>
          <button
            type='button'
            aria-label={t('Remove')}
            onClick={() => onRemove(item.id)}
            className='bg-background/90 hover:bg-destructive hover:text-destructive-foreground absolute top-1 right-1 flex h-4 w-4 items-center justify-center rounded-full border text-foreground shadow-xs transition-colors'
          >
            <X className='h-2.5 w-2.5' />
          </button>
        </div>
      ))}
    </div>
  )
}

export function TicketMessageAttachments({
  rawAttachments,
  compact = false,
}: {
  rawAttachments?: string
  compact?: boolean
}) {
  const { t } = useTranslation()
  const [lightboxUrl, setLightboxUrl] = useState<string | null>(null)
  const items = useMemo(() => parseTicketAttachments(rawAttachments), [rawAttachments])

  if (items.length === 0) return null

  return (
    <div className={`mt-1.5 flex ${compact ? 'flex-wrap gap-1.5 max-w-full' : 'flex-col gap-2'}`}>
      {items.map((att) => {
        if (att.kind === 'image') {
          if (compact) {
            return (
              <button
                key={att.id || att.url}
                type='button'
                onClick={() => setLightboxUrl(att.url)}
                className='bg-background/90 hover:bg-background flex max-w-[180px] items-center gap-2 overflow-hidden rounded-lg border p-1 text-left text-foreground shadow-2xs transition-colors'
              >
                <img
                  src={att.url}
                  alt={att.filename}
                  loading='lazy'
                  className='h-10 w-10 shrink-0 rounded object-cover'
                />
                <div className='min-w-0 flex-1 pr-1'>
                  <p className='truncate text-[11px] font-medium'>{att.filename}</p>
                  <p className='text-muted-foreground text-[10px]'>
                    {formatFileSizeShort(att.size)}
                  </p>
                </div>
              </button>
            )
          }
          return (
            <button
              key={att.id || att.url}
              type='button'
              onClick={() => setLightboxUrl(att.url)}
              className='group relative block overflow-hidden rounded-lg border bg-black/5 text-left'
            >
              <img
                src={att.url}
                alt={att.filename}
                loading='lazy'
                className='max-h-80 w-auto max-w-full rounded-lg object-contain transition-opacity group-hover:opacity-95'
              />
            </button>
          )
        }

        if (att.kind === 'video') {
          if (compact) {
            return (
              <a
                key={att.id || att.url}
                href={att.url}
                target='_blank'
                rel='noopener noreferrer'
                className='bg-background/90 hover:bg-background flex max-w-[200px] items-center gap-2 overflow-hidden rounded-lg border p-1.5 text-foreground shadow-2xs transition-colors'
              >
                <div className='relative flex h-9 w-11 shrink-0 items-center justify-center rounded bg-black/85 text-white'>
                  <Film className='h-4 w-4' />
                </div>
                <div className='min-w-0 flex-1'>
                  <p className='truncate text-[11px] font-medium'>{att.filename}</p>
                  <p className='text-muted-foreground text-[10px]'>
                    {formatFileSizeShort(att.size)}
                  </p>
                </div>
              </a>
            )
          }
          return (
            <div
              key={att.id || att.url}
              className='w-full max-w-[600px] overflow-hidden rounded-lg border bg-black'
            >
              <VideoJsPlayer
                src={att.url}
                className='aspect-video w-full'
                controls
                playsInline
                preload='metadata'
              />
            </div>
          )
        }

        if (att.kind === 'audio') {
          return (
            <div
              key={att.id || att.url}
              className='bg-background/80 flex flex-col gap-1 rounded-lg border p-2 text-foreground'
            >
              <span className='truncate text-[11px] font-medium'>{att.filename}</span>
              <audio src={att.url} controls className='h-8 w-full max-w-[240px]' />
            </div>
          )
        }

        return (
          <a
            key={att.id || att.url}
            href={att.url}
            download={att.filename}
            target='_blank'
            rel='noopener noreferrer'
            className={`bg-background/90 hover:bg-muted flex items-center gap-2 rounded-lg border text-foreground transition-colors ${
              compact ? 'max-w-[200px] px-2 py-1.5 text-[11px]' : 'px-2.5 py-2 text-xs'
            }`}
          >
            <FileText className='text-muted-foreground h-3.5 w-3.5 shrink-0' />
            <div className='min-w-0 flex-1'>
              <p className='truncate font-medium'>{att.filename}</p>
              <p className='text-muted-foreground text-[10px]'>
                {formatFileSizeShort(att.size)}
              </p>
            </div>
            <Download className='text-muted-foreground h-3.5 w-3.5 shrink-0' />
          </a>
        )
      })}

      <Dialog open={Boolean(lightboxUrl)} onOpenChange={(o) => !o && setLightboxUrl(null)}>
        <DialogContent className='max-w-4xl p-2 bg-black/90 border-border/30'>
          {lightboxUrl && (
            <img
              src={lightboxUrl}
              alt={t('Attachment preview')}
              className='max-h-[82vh] w-full rounded object-contain'
            />
          )}
        </DialogContent>
      </Dialog>
    </div>
  )
}
