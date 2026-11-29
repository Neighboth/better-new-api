import { createFileRoute } from '@tanstack/react-router'

import { PlansPage } from '@/features/subscription-plans'

export const Route = createFileRoute('/plans')({
  component: PlansPage,
})
