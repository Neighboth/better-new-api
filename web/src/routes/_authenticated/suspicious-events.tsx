import { createFileRoute } from '@tanstack/react-router'

import { SuspiciousEventsPage } from '@/features/suspicious-events'

export const Route = createFileRoute('/_authenticated/suspicious-events')({
  component: SuspiciousEventsPage,
})
