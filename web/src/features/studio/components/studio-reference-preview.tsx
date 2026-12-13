import { XIcon } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { cn } from '@/lib/utils'

import { VideoJsPlayer } from './video-js-player'

export function StudioReferencePreview(props: {
  url: string
  label: string
  type: 'image' | 'audio' | 'video'
  className?: string
  children: ReactNode
  onPreview?: () => void
}) {
  const { t } = useTranslation()
  const [failed, setFailed] = useState(false)
  const title = `${t('Preview:', { nsSeparator: false })} ${props.label}`
  const handleError = () => setFailed(true)

  return (
    <Dialog
      onOpenChange={(open) => {
        if (open) {
          setFailed(false)
          props.onPreview?.()
        }
      }}
    >
      <DialogTrigger
        type='button'
        aria-label={title}
        title={title}
        className={cn(
          'focus-visible:ring-ring flex max-w-full cursor-zoom-in items-center justify-center gap-2 rounded-md focus-visible:ring-2 focus-visible:ring-inset',
          props.className
        )}
      >
        {props.children}
      </DialogTrigger>
      <DialogContent
        showCloseButton={false}
        className='flex w-[94vw] max-w-5xl flex-col gap-3 overflow-y-auto'
      >
        <div className='flex items-center justify-between gap-2'>
          <DialogTitle className='break-words'>{title}</DialogTitle>
          <DialogClose
            type='button'
            aria-label={t('Close')}
            className='hover:bg-muted shrink-0 rounded-md p-2'
          >
            <XIcon className='size-4' aria-hidden='true' />
          </DialogClose>
        </div>
        {failed && (
          <p role='alert' className='text-destructive'>
            {t('Failed to load')}
          </p>
        )}
        {props.type === 'image' && (
          <img
            alt={props.label}
            src={props.url}
            onError={handleError}
            className='max-h-[72dvh] min-h-0 w-full object-contain'
          />
        )}
        {props.type === 'video' && (
          <VideoJsPlayer
            src={props.url}
            preload='metadata'
            onError={handleError}
          />
        )}
        {props.type === 'audio' && (
          <audio
            aria-label={props.label}
            controls
            preload='metadata'
            src={props.url}
            onError={handleError}
            className='w-full min-w-0'
          />
        )}
      </DialogContent>
    </Dialog>
  )
}
