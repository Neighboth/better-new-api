import { createFileRoute } from '@tanstack/react-router'

import { BannedAccountPage } from '@/features/banned'

export const Route = createFileRoute('/_authenticated/banned')({
  component: BannedAccountPage,
})
