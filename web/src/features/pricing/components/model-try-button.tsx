import { useNavigate } from '@tanstack/react-router'
import { FlaskConical } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { isSidebarModuleEnabled } from '@/lib/nav-modules'

import { resolveModelNavigationTarget } from '../lib/model-navigation'
import type { PricingModel } from '../types'

export function ModelTryButton(props: { model: PricingModel }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const target = resolveModelNavigationTarget(props.model, {
    playground: isSidebarModuleEnabled('chat', 'playground'),
    studio: isSidebarModuleEnabled('chat', 'studio'),
  })

  if (!target) return null

  const label =
    target === 'studio' ? t('Try in Studio') : t('Try in Playground')
  return (
    <Button
      size='sm'
      className='h-8 gap-1.5'
      onClick={() =>
        navigate({
          to: target === 'studio' ? '/studio' : '/playground',
          search: { model: props.model.model_name },
        })
      }
    >
      <FlaskConical className='size-3.5' />
      {label}
    </Button>
  )
}
