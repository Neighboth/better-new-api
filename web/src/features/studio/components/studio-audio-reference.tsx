import { Maximize2Icon, XIcon } from 'lucide-react'
import { useRef } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

import { StudioReferencePreview } from './studio-reference-preview'

export function StudioAudioReference(props: {
  url: string
  index: number
  label?: string
  onRemove?: () => void
}) {
  const { t } = useTranslation()
  const label = props.label ?? t('Audio {{index}}', { index: props.index + 1 })
  const player = useRef<HTMLAudioElement>(null)
  return (
    <div className='bg-muted flex max-w-full shrink-0 items-center gap-2 rounded-lg border p-2'>
      <audio
        ref={player}
        aria-label={label}
        controls
        preload='metadata'
        src={props.url}
        className='h-9 w-56 min-w-0'
      />
      <StudioReferencePreview
        type='audio'
        label={label}
        url={props.url}
        className='hover:bg-background size-8 shrink-0'
        onPreview={() => {
          if (player.current && !player.current.paused) player.current.pause()
        }}
      >
        <Maximize2Icon className='size-4' aria-hidden='true' />
      </StudioReferencePreview>
      {props.onRemove && (
        <Button
          variant='ghost'
          size='icon-sm'
          aria-label={t('Remove audio reference {{index}}', {
            index: props.index + 1,
          })}
          onClick={props.onRemove}
        >
          <XIcon aria-hidden='true' className='size-3.5' />
        </Button>
      )}
    </div>
  )
}
