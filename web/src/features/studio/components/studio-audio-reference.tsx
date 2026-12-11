import { XIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

export function StudioAudioReference(props: {
  url: string
  index: number
  onRemove?: () => void
}) {
  const { t } = useTranslation()
  const label = t('Audio {{index}}', { index: props.index + 1 })
  return (
    <div className='bg-muted flex max-w-full shrink-0 items-center gap-2 rounded-lg border p-2'>
      <audio
        aria-label={label}
        controls
        preload='metadata'
        src={props.url}
        className='h-9 w-56 max-w-full'
      />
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
