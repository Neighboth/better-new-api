/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ArrowRight, Check, Sparkles } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { PublicLayout } from '@/components/layout'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { formatDuration, formatResetPeriod } from '@/features/subscriptions/lib'
import type { PlanRecord } from '@/features/subscriptions/types'
import { useSeoMeta } from '@/hooks/use-seo-meta'
import { useStatus } from '@/hooks/use-status'
import { api } from '@/lib/api'
import { parsePricingPageConfig } from '@/lib/console-content-config'
import { formatQuota } from '@/lib/format'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

interface PublicPlansPayload {
  plans: PlanRecord[]
  pricing_page_config?: string
}

async function fetchPublicSubscriptionPlans(): Promise<PublicPlansPayload> {
  const res = await api.get<{
    success: boolean
    data?: PublicPlansPayload
  }>('/api/public/subscription/plans', { skipErrorHandler: true })
  return res.data?.data ?? { plans: [], pricing_page_config: '' }
}

function getBillingSuffix(
  unit: string | undefined,
  value: number | undefined,
  t: (key: string) => string
): string {
  const count = Number(value || 1)
  switch (unit) {
    case 'year':
      return count > 1 ? `/${count} ${t('years')}` : `/${t('yr')}`
    case 'month':
      return count > 1 ? `/${count} ${t('months')}` : `/${t('mo')}`
    case 'day':
      return count > 1 ? `/${count} ${t('days')}` : `/${t('day')}`
    case 'hour':
      return count > 1 ? `/${count} ${t('hours')}` : `/${t('hr')}`
    case 'custom':
      return ''
    default:
      return `/${t('mo')}`
  }
}

export function PlansPage() {
  const { t } = useTranslation()
  const { status } = useStatus()
  const { auth } = useAuthStore()
  const isAuthenticated = Boolean(auth.user)

  useSeoMeta({
    title: t('Subscriptions'),
    description: t('Choose the plan that fits your API usage and team scale.'),
  })

  const { data, isLoading } = useQuery({
    queryKey: ['public-subscription-plans'],
    queryFn: fetchPublicSubscriptionPlans,
    staleTime: 60 * 1000,
  })

  const plans = useMemo(() => data?.plans ?? [], [data?.plans])
  const config = useMemo(
    () =>
      parsePricingPageConfig(
        data?.pricing_page_config ||
          (typeof status?.pricing_page_config === 'string'
            ? status.pricing_page_config
            : '')
      ),
    [data?.pricing_page_config, status?.pricing_page_config]
  )

  const headline = config.headline.trim() || t('Simple, transparent pricing')
  const subtitle =
    config.subtitle.trim() ||
    t('Choose the plan that fits your API usage and scale anytime.')

  const totalCards = plans.length + (config.show_free_plan ? 1 : 0)

  return (
    <PublicLayout>
      <div className='mx-auto w-full max-w-6xl px-4 py-12 sm:px-6 lg:py-16'>
        <div className='mx-auto max-w-2xl text-center'>
          <Badge variant='secondary' className='mb-3 rounded-full px-3 py-1 text-xs'>
            <Sparkles className='mr-1.5 size-3.5 text-sky-500' />
            {t('Subscriptions')}
          </Badge>
          <h1 className='text-3xl font-bold tracking-tight sm:text-4xl'>
            {headline}
          </h1>
          <p className='text-muted-foreground mt-3 text-base sm:text-lg'>
            {subtitle}
          </p>
        </div>

        {isLoading ? (
          <div className='mt-10 grid grid-cols-1 gap-6 md:grid-cols-2 lg:grid-cols-3'>
            {[1, 2, 3].map((k) => (
              <Skeleton key={k} className='h-96 w-full rounded-2xl' />
            ))}
          </div>
        ) : totalCards === 0 ? (
          <div className='bg-card mt-10 rounded-2xl border p-12 text-center'>
            <p className='text-muted-foreground text-sm'>
              {t('No subscription plans are currently available.')}
            </p>
          </div>
        ) : (
          <div
            className={cn(
              'mt-10 grid grid-cols-1 gap-6',
              totalCards === 1 && 'mx-auto max-w-md',
              totalCards === 2 && 'mx-auto max-w-3xl md:grid-cols-2',
              totalCards >= 3 && 'md:grid-cols-2 lg:grid-cols-3'
            )}
          >
            {config.show_free_plan && (
              <Card className='flex flex-col rounded-2xl border shadow-xs'>
                <CardContent className='flex flex-1 flex-col p-6'>
                  <div>
                    <h2 className='text-xl font-semibold'>
                      {config.free_plan_title.trim() || t('Free Plan')}
                    </h2>
                    <p className='text-muted-foreground mt-1 text-sm'>
                      {config.free_plan_subtitle.trim() ||
                        t('Get started with pay-as-you-go access and core models.')}
                    </p>
                  </div>

                  <div className='my-6 flex items-baseline gap-1'>
                    <span className='text-4xl font-bold tracking-tight'>
                      {config.free_plan_price_label || '$0'}
                    </span>
                    <span className='text-muted-foreground text-sm'>
                      /{t('mo')}
                    </span>
                  </div>

                  <ul className='flex-1 space-y-3 pb-6'>
                    {(config.free_plan_features.length > 0
                      ? config.free_plan_features
                      : [
                          t('Pay-as-you-go API access'),
                          t('Access to standard models and playground'),
                          t('Upgrade to a subscription anytime'),
                        ]
                    ).map((feature) => (
                      <li
                        key={feature}
                        className='flex items-start gap-2.5 text-sm leading-snug'
                      >
                        <Check className='mt-0.5 size-4 shrink-0 text-sky-500' />
                        <span>{feature}</span>
                      </li>
                    ))}
                  </ul>

                  <Button
                    variant='outline'
                    className='w-full'
                    render={
                      isAuthenticated ? (
                        <Link to='/dashboard' />
                      ) : (
                        <Link to='/sign-up' />
                      )
                    }
                  >
                    {config.free_plan_cta.trim() ||
                      (isAuthenticated ? t('Open Console') : t('Get Started'))}
                    <ArrowRight className='ml-1.5 size-4' />
                  </Button>
                </CardContent>
              </Card>
            )}

            {plans.map((record, index) => {
              const plan = record.plan
              if (!plan) return null
              const totalAmount = Number(plan.total_amount || 0)
              const priceFormatted = Number(plan.price_amount || 0)
                .toFixed(2)
                .replace(/\.00$/, '')
              const billingSuffix = getBillingSuffix(
                plan.duration_unit,
                plan.duration_value,
                t
              )
              const isPopular = config.popular_plan_id
                ? plan.id === config.popular_plan_id
                : index === 0 && plans.length > 1

              const customLines = config.plan_features[String(plan.id)] ?? []
              const fallbackLines = [
                totalAmount > 0
                  ? `${t('Total Quota')}: ${formatQuota(totalAmount)}`
                  : `${t('Total Quota')}: ${t('Unlimited')}`,
                `${t('Validity Period')}: ${formatDuration(plan, t)}`,
                formatResetPeriod(plan, t) !== t('No Reset')
                  ? `${t('Quota Reset')}: ${formatResetPeriod(plan, t)}`
                  : null,
                plan.upgrade_group
                  ? `${t('Upgrade Group')}: ${plan.upgrade_group}`
                  : null,
              ].filter(Boolean) as string[]

              const featureLines =
                customLines.length > 0 ? customLines : fallbackLines

              return (
                <Card
                  key={plan.id}
                  className={cn(
                    'relative flex flex-col rounded-2xl border shadow-xs',
                    isPopular && 'border-sky-500/80 ring-1 ring-sky-500/30 shadow-md'
                  )}
                >
                  <CardContent className='flex flex-1 flex-col p-6'>
                    <div className='flex items-start justify-between gap-3'>
                      <div className='min-w-0'>
                        <h2 className='text-xl font-semibold'>{plan.title}</h2>
                        {plan.subtitle && (
                          <p className='text-muted-foreground mt-1 text-sm'>
                            {plan.subtitle}
                          </p>
                        )}
                      </div>
                      {isPopular && (
                        <Badge className='shrink-0 bg-sky-500/15 text-sky-600 hover:bg-sky-500/15 dark:text-sky-400'>
                          <Sparkles className='mr-1 size-3' />
                          {t('Recommended')}
                        </Badge>
                      )}
                    </div>

                    <div className='my-6 flex items-baseline gap-1'>
                      <span className='text-4xl font-bold tracking-tight'>
                        ${priceFormatted}
                      </span>
                      {billingSuffix && (
                        <span className='text-muted-foreground text-sm'>
                          {billingSuffix}
                        </span>
                      )}
                    </div>

                    <ul className='flex-1 space-y-3 pb-6'>
                      {featureLines.map((line) => (
                        <li
                          key={line}
                          className='flex items-start gap-2.5 text-sm leading-snug'
                        >
                          <Check className='mt-0.5 size-4 shrink-0 text-sky-500' />
                          <span>{line}</span>
                        </li>
                      ))}
                    </ul>

                    <Button
                      variant={isPopular ? 'default' : 'outline'}
                      className='w-full'
                      render={
                        isAuthenticated ? (
                          <Link to='/wallet' />
                        ) : (
                          <Link to='/sign-in' search={{ redirect: '/wallet' }} />
                        )
                      }
                    >
                      {t('Subscribe Now')}
                      <ArrowRight className='ml-1.5 size-4' />
                    </Button>
                  </CardContent>
                </Card>
              )
            })}
          </div>
        )}
      </div>
    </PublicLayout>
  )
}
