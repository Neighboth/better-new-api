import { ExternalLink } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { VideoJsPlayer } from '@/features/studio/components/video-js-player'

import type { ModelTestResult } from '../api'

export function ModelTestOutput(props: { result: ModelTestResult }) {
  const { t } = useTranslation()
  const result = props.result
  const url = result.media_url
  if (!url || !['video', 'image', 'audio'].includes(result.type)) {
    return (
      <pre className='bg-background max-h-64 overflow-auto rounded-md border p-3 text-xs whitespace-pre-wrap'>
        {result.text || result.raw}
      </pre>
    )
  }

  return (
    <div className='min-w-0 space-y-2'>
      {result.type === 'video' && (
        <VideoJsPlayer
          src={url}
          direct
          preload='metadata'
          className='max-h-[min(18rem,45dvh)] rounded-md bg-black'
        />
      )}
      {result.type === 'image' && (
        <img
          src={url}
          alt={t('Image')}
          className='max-h-72 w-full rounded-md object-contain'
        />
      )}
      {result.type === 'audio' && (
        <audio src={url} controls className='w-full' />
      )}
      <a
        href={url}
        target='_blank'
        rel='noreferrer'
        className='text-primary inline-flex max-w-full items-center gap-1 text-xs break-all underline'
      >
        {url}
        <ExternalLink className='size-3 shrink-0' />
      </a>
    </div>
  )
}
