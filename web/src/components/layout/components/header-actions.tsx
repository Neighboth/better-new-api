import type { HTMLAttributes } from 'react'

import { cn } from '@/lib/utils'

// Public and console headers share compact mobile action spacing.
export function HeaderActions(props: HTMLAttributes<HTMLDivElement>) {
  return (
    <div
      {...props}
      className={cn('flex items-center gap-0.5', props.className)}
    />
  )
}
