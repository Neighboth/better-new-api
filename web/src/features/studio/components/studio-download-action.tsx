import { DownloadIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'

export function StudioDownloadAction(props: {
  url?: string
  iconOnly?: boolean
}) {
  const { t } = useTranslation()
  return (
    <a
      role='link'
      href={props.url || undefined}
      download
      rel='noreferrer'
      target='_blank'
      title={t('Download')}
      aria-label={t('Download')}
      aria-disabled={!props.url}
      tabIndex={props.url ? undefined : -1}
      className={cn(
        buttonVariants({
          variant: props.iconOnly ? 'ghost' : 'outline',
          size: props.iconOnly ? 'icon-sm' : 'sm',
        }),
        'aria-disabled:pointer-events-none aria-disabled:opacity-50',
        props.iconOnly && 'text-muted-foreground hover:text-foreground'
      )}
    >
      <DownloadIcon aria-hidden='true' className='size-3.5' />
      {!props.iconOnly && t('Download')}
    </a>
  )
}
