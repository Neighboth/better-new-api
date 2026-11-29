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
import { CheckCircle2 } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { PublicLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { formatDuration, formatResetPeriod } from '@/features/subscriptions/lib'
import type { PlanRecord } from '@/features/subscriptions/types'
import { useSeoMeta } from '@/hooks/use-seo-meta'
import { useStatus } from '@/hooks/use-status'
import { useSystemConfig } from '@/hooks/use-system-config'
import { api } from '@/lib/api'
import {
  parsePricingPageConfig,
  resolveLocalizedLines,
  resolveLocalizedText,
} from '@/lib/console-content-config'
import { formatBillingCurrencyFromUSD } from '@/lib/currency'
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

function getBillingPeriodLabel(
  unit: string | undefined,
  value: number | undefined,
  t: (key: string, opts?: Record<string, unknown>) => string
): string {
  const count = Number(value || 1)
  switch (unit) {
    case 'year':
      return count > 1
        ? t('Every {{count}} years', { count })
        : t('Every year')
    case 'month':
      return count > 1
        ? t('Every {{count}} months', { count })
        : t('Every month')
    case 'day':
      return count > 1 ? t('Every {{count}} days', { count }) : t('Every day')
    case 'hour':
      return count > 1
        ? t('Every {{count}} hours', { count })
        : t('Every hour')
    case 'custom':
      return t('One-time')
    default:
      return t('Every month')
  }
}

function splitCurrencyParts(formatted: string): {
  prefix: string
  amount: string
  suffix: string
} {
  const trimmed = formatted.trim()
  const match = trimmed.match(/^([^\d-]+)?(-?[\d.,]+)(.*)$/)
  if (!match) {
    return { prefix: '', amount: trimmed, suffix: '' }
  }
  const amount = (match[2] ?? '').replace(/([.,])00$/, '')
  return {
    prefix: (match[1] ?? '').trim(),
    amount,
    suffix: (match[3] ?? '').trim(),
  }
}

export function PlansPage() {
  const { t, i18n } = useTranslation()
  const { status } = useStatus()
  // Subscribe to currency changes so prices re-render instantly when currency switches
  const { currency } = useSystemConfig()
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

  const headline =
    resolveLocalizedText(config.headline_i18n, config.headline, i18n.language) ||
    t('Choose your pricing plan')
  const subtitle = resolveLocalizedText(
    config.subtitle_i18n,
    config.subtitle,
    i18n.language
  )

  const freeTitle =
    resolveLocalizedText(
      config.free_plan_title_i18n,
      config.free_plan_title,
      i18n.language
    ) || t('Free Plan')
  const freeSubtitle =
    resolveLocalizedText(
      config.free_plan_subtitle_i18n,
      config.free_plan_subtitle,
      i18n.language
    ) || t('Perfect for beginners')
  const freeCta =
    resolveLocalizedText(
      config.free_plan_cta_i18n,
      config.free_plan_cta,
      i18n.language
    ) || (isAuthenticated ? t('Open Console') : t('Get Started'))
  const freeFeatures = resolveLocalizedLines(
    config.free_plan_features_i18n,
    config.free_plan_features,
    i18n.language
  )
  const resolvedFreeFeatures =
    freeFeatures.length > 0
      ? freeFeatures
      : [
          t('Pay-as-you-go API access'),
          t('Access to standard models and playground'),
          t('Upgrade to a subscription anytime'),
        ]

  const totalCards = plans.length + (config.show_free_plan ? 1 : 0)
  const autoPopularIndex = plans.length >= 3 ? Math.floor(plans.length / 2) : 0

  // Keep currency variable referenced cleanly for reactive formatting
  void currency

  return (
    <PublicLayout>
      <div className='mx-auto w-full max-w-6xl px-4 py-14 sm:px-6 lg:py-20'>
        <div className='mx-auto max-w-2xl text-center'>
          <h1 className='text-foreground text-3xl font-bold tracking-tight sm:text-4xl'>
            {headline}
          </h1>
          {subtitle && (
            <p className='text-muted-foreground mt-3 text-base'>{subtitle}</p>
          )}
        </div>

        {isLoading ? (
          <div className='mt-14 grid grid-cols-1 gap-7 md:grid-cols-2 lg:grid-cols-3'>
            {[1, 2, 3].map((k) => (
              <Skeleton key={k} className='h-[460px] w-full rounded-xl' />
            ))}
          </div>
        ) : totalCards === 0 ? (
          <div className='bg-card mt-14 rounded-xl border p-12 text-center shadow-xs'>
            <p className='text-muted-foreground text-sm'>
              {t('No subscription plans are currently available.')}
            </p>
          </div>
        ) : (
          <div
            className={cn(
              'mt-14 grid grid-cols-1 items-stretch gap-7',
              totalCards === 1 && 'mx-auto max-w-sm',
              totalCards === 2 && 'mx-auto max-w-3xl md:grid-cols-2',
              totalCards >= 3 && 'md:grid-cols-2 lg:grid-cols-3'
            )}
          >
            {config.show_free_plan && (() => {
              const freePriceParts = splitCurrencyParts(
                config.free_plan_price_label || '$0'
              )
              return (
                <div className='bg-card border-border/70 relative flex flex-col rounded-xl border shadow-[0_8px_30px_rgb(0,0,0,0.05)] transition-shadow hover:shadow-[0_12px_36px_rgb(0,0,0,0.08)] dark:shadow-none'>
                  <div className='px-7 pt-9 pb-7 text-center'>
                    <h2 className='text-foreground text-lg font-bold tracking-tight'>
                      {freeTitle}
                    </h2>

                    <div className='mt-5 flex items-start justify-center gap-0.5'>
                      {freePriceParts.prefix && (
                        <span className='text-foreground mt-1.5 text-lg font-bold'>
                          {freePriceParts.prefix}
                        </span>
                      )}
                      <span className='text-foreground text-5xl leading-none font-bold tracking-tight tabular-nums'>
                        {freePriceParts.amount}
                      </span>
                      {freePriceParts.suffix && (
                        <span className='text-foreground mt-1.5 ml-0.5 text-lg font-bold'>
                          {freePriceParts.suffix}
                        </span>
                      )}
                    </div>

                    <p className='text-muted-foreground mt-2 text-xs'>
                      {t('Every month')}
                    </p>

                    <p className='text-muted-foreground mt-3 min-h-[1.25rem] text-sm'>
                      {freeSubtitle}
                    </p>

                    <Button
                      className='mt-7 h-11 w-full rounded-md bg-[#526a8b] text-sm font-semibold text-white hover:bg-[#435875] dark:bg-slate-600 dark:hover:bg-slate-500'
                      render={
                        isAuthenticated ? (
                          <Link to='/dashboard' />
                        ) : (
                          <Link to='/sign-up' />
                        )
                      }
                    >
                      {freeCta}
                    </Button>
                  </div>

                  <div className='border-border/60 flex-1 border-t px-7 py-6'>
                    <ul className='space-y-3.5'>
                      {resolvedFreeFeatures.map((feature) => (
                        <li
                          key={feature}
                          className='flex items-start gap-2.5 text-[13px] leading-snug text-foreground/85'
                        >
                          <CheckCircle2 className='mt-0.5 size-4 shrink-0 text-emerald-500' />
                          <span>{feature}</span>
                        </li>
                      ))}
                    </ul>
                  </div>
                </div>
              )
            })()}

            {plans.map((record, index) => {
              const plan = record.plan
              if (!plan) return null
              const totalAmount = Number(plan.total_amount || 0)
              const formattedPrice = formatBillingCurrencyFromUSD(
                Number(plan.price_amount || 0)
              )
              const priceParts = splitCurrencyParts(formattedPrice)
              const periodLabel = getBillingPeriodLabel(
                plan.duration_unit,
                plan.duration_value,
                t
              )
              const isPopular = config.popular_plan_id
                ? plan.id === config.popular_plan_id
                : plans.length > 1 && index === autoPopularIndex

              const customLines = resolveLocalizedLines(
                config.plan_features_i18n[String(plan.id)],
                config.plan_features[String(plan.id)] ?? [],
                i18n.language
              )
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
                <div
                  key={plan.id}
                  className={cn(
                    'border-border/70 relative flex flex-col rounded-xl border shadow-[0_8px_30px_rgb(0,0,0,0.05)] transition-shadow hover:shadow-[0_12px_36px_rgb(0,0,0,0.08)] dark:shadow-none',
                    isPopular
                      ? 'bg-muted/25 dark:bg-card ring-border/80 ring-1'
                      : 'bg-card'
                  )}
                >
                  {isPopular && (
                    <div className='absolute -top-3.5 left-1/2 -translate-x-1/2 rounded-sm bg-[#be1e44] px-4 py-1 text-xs font-semibold tracking-wide whitespace-nowrap text-white shadow-sm'>
                      {t('Best Value')}
                    </div>
                  )}

                  <div className='px-7 pt-9 pb-7 text-center'>
                    <h2 className='text-foreground text-lg font-bold tracking-tight'>
                      {plan.title}
                    </h2>

                    <div className='mt-5 flex items-start justify-center gap-0.5'>
                      {priceParts.prefix && (
                        <span className='text-foreground mt-1.5 text-lg font-bold'>
                          {priceParts.prefix}
                        </span>
                      )}
                      <span className='text-foreground text-5xl leading-none font-bold tracking-tight tabular-nums'>
                        {priceParts.amount}
                      </span>
                      {priceParts.suffix && (
                        <span className='text-foreground mt-1.5 ml-0.5 text-lg font-bold'>
                          {priceParts.suffix}
                        </span>
                      )}
                    </div>

                    <p className='text-muted-foreground mt-2 text-xs'>
                      {periodLabel}
                    </p>

                    <p className='text-muted-foreground mt-3 min-h-[1.25rem] text-sm'>
                      {plan.subtitle || ''}
                    </p>

                    <Button
                      className={cn(
                        'mt-7 h-11 w-full rounded-md text-sm font-semibold text-white transition-colors',
                        isPopular
                          ? 'bg-[#be1e44] hover:bg-[#a31839]'
                          : 'bg-[#526a8b] hover:bg-[#435875] dark:bg-slate-600 dark:hover:bg-slate-500'
                      )}
                      render={
                        isAuthenticated ? (
                          <Link to='/wallet' />
                        ) : (
                          <Link to='/sign-in' search={{ redirect: '/wallet' }} />
                        )
                      }
                    >
                      {t('Buy Now')}
                    </Button>
                  </div>

                  <div className='border-border/60 flex-1 border-t px-7 py-6'>
                    <ul className='space-y-3.5'>
                      {featureLines.map((line) => (
                        <li
                          key={line}
                          className='flex items-start gap-2.5 text-[13px] leading-snug text-foreground/85'
                        >
                          <CheckCircle2 className='mt-0.5 size-4 shrink-0 text-emerald-500' />
                          <span>{line}</span>
                        </li>
                      ))}
                    </ul>
                  </div>
                </div>
              )
            })}
          </div>
        )}
      </div>
    </PublicLayout>
  )
}
