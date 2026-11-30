import { type ReactNode } from 'react'

import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'

/**
 * Placeholder KPI cards rendered while an integration section is still
 * loading. They keep the shared KPI grid height and rhythm stable so the
 * page does not reflow / mix finished and empty boxes.
 */
export function SiteStatCardSkeletons({ count = 5 }: { count?: number }) {
  return (
    <>
      {Array.from({ length: count }, (_, i) => (
        <Skeleton key={i} className='h-24 sm:h-28' />
      ))}
    </>
  )
}

export const SITE_STATS_KPI_GRID_CLASS =
  'grid grid-cols-2 gap-3 md:grid-cols-3 lg:grid-cols-5'

export interface SiteStatCardProps {
  icon: ReactNode
  label: string
  value: string
  description?: string
  onClick?: () => void
}

/**
 * Shared KPI stat card used across both the core Site Statistics sections and
 * all bottom integration cards (Fine-Tuning, Proxy Pool, Clarity, GA4, GSC) so
 * every metric box on the page has identical spacing, borders, typography, and
 * column rhythm.
 */
export function SiteStatCard({
  icon,
  label,
  value,
  description,
  onClick,
}: SiteStatCardProps) {
  return (
    <Card
      onClick={onClick}
      className={
        onClick
          ? 'cursor-pointer transition-colors hover:border-primary/50 hover:bg-muted/30'
          : undefined
      }
    >
      <CardHeader className='min-w-0 pb-2'>
        <CardTitle className='text-muted-foreground flex min-w-0 items-start gap-2 text-xs leading-snug font-medium sm:text-sm'>
          <span className='mt-0.5 flex size-4 shrink-0 items-center justify-center'>
            {icon}
          </span>
          <span className='min-w-0 break-words'>{label}</span>
        </CardTitle>
      </CardHeader>
      <CardContent className='min-w-0'>
        <div className='truncate text-xl font-bold tabular-nums sm:text-2xl'>
          {value}
        </div>
        {description ? (
          <p className='text-muted-foreground mt-1 text-[11px] leading-snug break-words sm:text-xs'>
            {description}
          </p>
        ) : null}
      </CardContent>
    </Card>
  )
}
