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

import { CheckIcon, CopyIcon, XIcon } from 'lucide-react'
/**
 * Read-only detail view for one Studio generation: prompt, model settings,
 * uploaded references, start/end frames and negative prompt.
 */
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'

import type { StudioItem, StudioItemDetails } from '../types'
import { StudioAudioReference } from './studio-audio-reference'
import { StudioReferencePreview } from './studio-reference-preview'
import { VideoJsPlayer } from './video-js-player'

function Section({
  label,
  children,
}: {
  label: string
  children: React.ReactNode
}) {
  return (
    <section className='space-y-1'>
      <p className='text-muted-foreground text-[10px] font-semibold tracking-wide uppercase'>
        {label}
      </p>
      {children}
    </section>
  )
}

function SettingRow({
  label,
  value,
}: {
  label: string
  value?: string | number
}) {
  if (value === undefined || value === null || value === '') return null
  return (
    <div className='border-border/40 flex items-baseline justify-between gap-4 border-b py-1 text-xs'>
      <span className='text-muted-foreground'>{label}</span>
      <span className='text-right font-medium break-all'>{String(value)}</span>
    </div>
  )
}

function FrameImage({ src, alt }: { src?: string; alt: string }) {
  if (!src) return null
  return (
    <StudioReferencePreview url={src} type='image' label={alt}>
      <img
        src={src}
        alt={alt}
        className='border-border/60 bg-muted/40 max-h-36 rounded-md border object-contain'
      />
    </StudioReferencePreview>
  )
}

function ReferenceStrip({ urls }: { urls?: string[] }) {
  const { t } = useTranslation()
  if (!urls || urls.length === 0) return null
  return (
    <div className='flex flex-wrap gap-2'>
      {urls.map((url, index) => (
        <StudioReferencePreview
          key={url}
          url={url}
          type='image'
          label={t('Reference image {{index}}', { index: index + 1 })}
        >
          <img
            src={url}
            alt={t('Reference images')}
            className='border-border/60 bg-muted/40 size-20 rounded-md border object-cover'
            loading='lazy'
          />
        </StudioReferencePreview>
      ))}
    </div>
  )
}

function ReferenceMediaStrip(props: {
  urls?: string[]
  type: 'audio' | 'video'
  label?: string
}) {
  const { t } = useTranslation()
  if (!props.urls || props.urls.length === 0) return null
  return (
    <div className='space-y-2'>
      {props.urls.map((url, index) => (
        <div key={url} className='flex flex-wrap items-center gap-2'>
          {props.type === 'audio' ? (
            <StudioAudioReference url={url} index={index} label={props.label} />
          ) : (
            <StudioReferencePreview
              url={url}
              type='video'
              label={props.label ?? t('Video {{index}}', { index: index + 1 })}
            >
              <VideoJsPlayer
                controls={false}
                preload='metadata'
                src={url}
                className='border-border/60 pointer-events-none max-h-[min(9rem,50dvh)] rounded-md border bg-black'
              />
            </StudioReferencePreview>
          )}
          <a
            href={url}
            target='_blank'
            rel='noreferrer'
            className='text-primary max-w-48 truncate text-xs underline'
          >
            {url}
          </a>
        </div>
      ))}
    </div>
  )
}

const settingLabelKeys: Record<string, string> = {
  model: 'Model',
  duration: 'Duration',
  ratio: 'Ratio',
  quality: 'Quality',
  size: 'Size',
  count: 'Count',
  group: 'Group',
}

function detailRows(
  item: StudioItem,
  details?: StudioItemDetails
): Array<[string, string | number | undefined]> {
  const rows: Array<[string, string | number | undefined]> = []
  const settings = (item.settings ?? {}) as Record<
    string,
    string | number | undefined
  >
  for (const key of [
    'model',
    'duration',
    'ratio',
    'quality',
    'size',
    'count',
    'group',
  ] as const) {
    const value = settings[key]
    if (value !== undefined && value !== '') {
      rows.push([settingLabelKeys[key] ?? key, value])
    }
  }
  if (details?.engine) rows.push(['Engine', details.engine])
  if (details?.seed !== undefined) rows.push(['Seed', details.seed])
  return rows
}

export function StudioItemDetailsDialog(props: {
  item: StudioItem | null
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  const item = props.item
  if (!item) return null
  const details = { ...item.inputs?.details, ...item.details }
  const rows = detailRows(item, details)
  const created = item.createdAt
    ? new Date(item.createdAt).toLocaleString()
    : ''

  const copyPrompt = async () => {
    try {
      await navigator.clipboard.writeText(item.prompt)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1500)
    } catch {
      toast.error(t('Failed to copy prompt'))
    }
  }

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent
        showCloseButton={false}
        className='flex max-h-[85vh] w-[94vw] flex-col gap-0 overflow-hidden rounded-2xl p-0 sm:w-[86vw] md:max-w-2xl'
      >
        <DialogHeader className='border-border/60 flex flex-row items-center justify-between space-y-0 border-b p-3'>
          <DialogTitle className='text-sm font-semibold'>
            {t('Generation details')}
          </DialogTitle>
          <DialogDescription className='sr-only'>
            {t('Settings and inputs of this generation')}
          </DialogDescription>
          <Button
            variant='ghost'
            size='icon'
            className='text-muted-foreground hover:text-foreground size-7'
            onClick={() => props.onOpenChange(false)}
            aria-label={t('Close')}
          >
            <XIcon className='size-4' />
          </Button>
        </DialogHeader>
        <div className='flex-1 space-y-4 overflow-y-auto p-4 text-xs'>
          {/* Prompt + copy */}
          <Section label={t('Prompt')}>
            <div className='border-border/60 bg-muted/30 flex items-start gap-2 rounded-md border p-2'>
              <p className='flex-1 leading-snug whitespace-pre-wrap'>
                {item.prompt}
              </p>
              <Button
                variant='ghost'
                size='icon'
                className='text-muted-foreground hover:text-foreground size-6 shrink-0'
                onClick={copyPrompt}
                aria-label={t('Copy prompt')}
                title={t('Copy prompt')}
              >
                {copied ? (
                  <CheckIcon className='size-3.5' />
                ) : (
                  <CopyIcon className='size-3.5' />
                )}
              </Button>
            </div>
          </Section>

          {/* Metadata rows */}
          {rows.length > 0 && (
            <Section label={t('Settings')}>
              <div className='border-border/60 rounded-md border px-2 py-1'>
                {rows.map(([label, value]) => (
                  <SettingRow
                    key={label}
                    label={t(String(label))}
                    value={value}
                  />
                ))}
              </div>
            </Section>
          )}

          {/* Negative prompt */}
          {details?.negativePrompt && (
            <Section label={t('Negative prompt')}>
              <p className='border-border/60 bg-muted/30 rounded-md border p-2 leading-snug whitespace-pre-wrap'>
                {details.negativePrompt}
              </p>
            </Section>
          )}

          {/* Frames */}
          {(details?.startFrame || details?.endFrame) && (
            <Section label={t('Frames')}>
              <div className='flex flex-wrap gap-3'>
                {details?.startFrame && (
                  <div className='space-y-1'>
                    <p className='text-muted-foreground text-[10px]'>
                      {t('Start frame')}
                    </p>
                    <FrameImage
                      src={details.startFrame}
                      alt={t('Start frame')}
                    />
                  </div>
                )}
                {details?.endFrame && (
                  <div className='space-y-1'>
                    <p className='text-muted-foreground text-[10px]'>
                      {t('End frame')}
                    </p>
                    <FrameImage src={details.endFrame} alt={t('End frame')} />
                  </div>
                )}
              </div>
            </Section>
          )}

          {/* Reference images */}
          {details?.sourceMedia && (
            <Section label={t('Source media')}>
              {details.sourceMedia.type === 'image' ? (
                <FrameImage
                  src={details.sourceMedia.url}
                  alt={t('Source media')}
                />
              ) : (
                <ReferenceMediaStrip
                  urls={[details.sourceMedia.url]}
                  type={details.sourceMedia.type}
                  label={t('Source media')}
                />
              )}
            </Section>
          )}
          {details?.referenceImages && details.referenceImages.length > 0 && (
            <Section label={t('Reference images')}>
              <ReferenceStrip urls={details.referenceImages} />
            </Section>
          )}

          {details?.referenceAudios && details.referenceAudios.length > 0 && (
            <Section label={t('Reference audio')}>
              <ReferenceMediaStrip
                urls={details.referenceAudios}
                type='audio'
              />
            </Section>
          )}

          {details?.referenceVideos && details.referenceVideos.length > 0 && (
            <Section label={t('Reference video')}>
              <ReferenceMediaStrip
                urls={details.referenceVideos}
                type='video'
              />
            </Section>
          )}

          {/* Chained plan */}

          {/* Footer meta */}
          <div className='text-muted-foreground flex flex-wrap items-center gap-2 pt-1 text-[10px]'>
            {created && <span>{created}</span>}
            {item.taskId && <span className='font-mono'>{item.taskId}</span>}
            {item.localOnly && (
              <Badge variant='outline' className='text-[9px]'>
                {t('Stored in this browser only')}
              </Badge>
            )}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}
