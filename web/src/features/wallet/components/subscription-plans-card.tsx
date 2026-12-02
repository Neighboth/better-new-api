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
import { CheckCircle2, Crown, RefreshCw } from 'lucide-react'
import { useState, useEffect, useMemo, useCallback } from 'react'
import { useTranslation } from 'react-i18next'

import {
  StatusBadge,
  dotColorMap,
  textColorMap,
} from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader } from '@/components/ui/card'
import { Progress } from '@/components/ui/progress'
import { Separator } from '@/components/ui/separator'
import { Skeleton } from '@/components/ui/skeleton'
import { TitledCard } from '@/components/ui/titled-card'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import {
  getPublicPlans,
  getSelfSubscriptionFull,
} from '@/features/subscriptions/api'
import { SubscriptionPurchaseDialog } from '@/features/subscriptions/components/dialogs/subscription-purchase-dialog'
import { formatDuration, formatResetPeriod } from '@/features/subscriptions/lib'
import type {
  PlanRecord,
  UserSubscriptionRecord,
} from '@/features/subscriptions/types'
import { useStatus } from '@/hooks/use-status'
import { useSystemConfig } from '@/hooks/use-system-config'
import {
  parsePricingPageConfig,
  resolveLocalizedLines,
} from '@/lib/console-content-config'
import { formatBillingCurrencyFromUSD } from '@/lib/currency'
import { formatQuota } from '@/lib/format'
import { cn } from '@/lib/utils'

import type { PaymentMethod, TopupInfo } from '../types'

interface SubscriptionPlansCardProps {
  topupInfo: TopupInfo | null
  onAvailabilityChange?: (available: boolean) => void
  userQuota?: number
  onPurchaseSuccess?: () => void | Promise<void>
}

// Subscription purchases only support methods served by the ePay gateway.
// Dedicated gateways (Stripe, Creem, Waffo, PayPal, Shopier, PayTR, iyzico,
// Shopify, crypto, wallet balance) and wallet top-up/direct-link methods have
// their own flows; sending them to the ePay client - or opening the wallet
// top-up URL - would charge the wrong thing.
const NON_EPAY_METHOD_TYPES = new Set([
  'stripe',
  'creem',
  'crypto',
  'waffo',
  'waffo_pancake',
  'waffo-pancake',
  'paypal',
  'iyzico',
  'shopier',
  'paytr',
  'shopify',
  'balance',
  'redemption',
  'direct_link',
  'direct-link',
  'direct',
])

function getEpayMethods(
  payMethods: PaymentMethod[] = [],
  directLinkProviders: Array<{ id: string }> = []
): PaymentMethod[] {
  const directLinkIds = new Set(
    directLinkProviders
      .map((p) => p.id?.trim().toLowerCase())
      .filter(Boolean)
  )
  return payMethods.filter((m) => {
    const type = (m?.type || '').trim().toLowerCase()
    if (!type) return false
    if (NON_EPAY_METHOD_TYPES.has(type)) return false
    if (directLinkIds.has(type)) return false
    return true
  })
}

function splitCurrencyParts(formatted: string): {
  prefix: string
  amount: string
  suffix: string
} {
  const trimmed = formatted.trim()
  const match = trimmed.match(/^([^\d]*)([\d.,]+)(.*)$/)
  if (!match) return { prefix: '', amount: trimmed, suffix: '' }
  return {
    prefix: match[1].trim(),
    amount: match[2].trim(),
    suffix: match[3].trim(),
  }
}

function getBillingPeriodLabel(
  unit: string | undefined,
  value: number | undefined,
  t: (key: string, opts?: Record<string, unknown>) => string
): string {
  const n = Number(value || 1)
  switch (unit) {
    case 'year':
      return n === 1
        ? t('Every year')
        : t('Every {{count}} years', { count: n })
    case 'month':
      return n === 1
        ? t('Every month')
        : t('Every {{count}} months', { count: n })
    case 'day':
      return n === 1
        ? t('Every day')
        : t('Every {{count}} days', { count: n })
    case 'hour':
      return n === 1
        ? t('Every hour')
        : t('Every {{count}} hours', { count: n })
    default:
      return t('One-time payment')
  }
}

export function SubscriptionPlansCard({
  topupInfo,
  onAvailabilityChange,
  userQuota,
  onPurchaseSuccess,
}: SubscriptionPlansCardProps) {
  const { t, i18n } = useTranslation()
  const { status } = useStatus()
  const { currency } = useSystemConfig()
  const pricingConfig = useMemo(
    () =>
      parsePricingPageConfig(
        typeof status?.pricing_page_config === 'string'
          ? status.pricing_page_config
          : ''
      ),
    [status?.pricing_page_config]
  )

  const [plans, setPlans] = useState<PlanRecord[]>([])
  const [activeSubscriptions, setActiveSubscriptions] = useState<
    UserSubscriptionRecord[]
  >([])
  const [allSubscriptions, setAllSubscriptions] = useState<
    UserSubscriptionRecord[]
  >([])
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)

  const [purchaseOpen, setPurchaseOpen] = useState(false)
  const [selectedPlan, setSelectedPlan] = useState<PlanRecord | null>(null)

  const enableStripe = !!topupInfo?.enable_stripe_topup
  const enableCreem = !!topupInfo?.enable_creem_topup
  const enableWaffo = !!topupInfo?.enable_waffo_topup
  const waffoPayMethods = topupInfo?.waffo_pay_methods || []
  const enableWaffoPancake = !!topupInfo?.enable_waffo_pancake_topup
  const enableShopier = !!topupInfo?.enable_shopier_topup
  const enablePayTR = !!topupInfo?.enable_paytr_topup
  const enablePayPal = !!topupInfo?.enable_paypal_topup
  const enableIyzico = !!topupInfo?.enable_iyzico_topup
  const enableOnlineTopUp = !!topupInfo?.enable_online_topup
  const epayMethods = useMemo(
    () =>
      getEpayMethods(
        topupInfo?.pay_methods,
        topupInfo?.direct_link_providers
      ),
    [topupInfo?.pay_methods, topupInfo?.direct_link_providers]
  )

  const fetchPlans = useCallback(async () => {
    try {
      const res = await getPublicPlans()
      if (res.success) {
        setPlans(res.data || [])
      }
    } catch {
      setPlans([])
    }
  }, [])

  const fetchSelfSubscription = useCallback(async () => {
    try {
      const res = await getSelfSubscriptionFull()
      if (res.success && res.data) {
        setActiveSubscriptions(res.data.subscriptions || [])
        setAllSubscriptions(res.data.all_subscriptions || [])
      }
    } catch {
      // ignore
    }
  }, [])

  useEffect(() => {
    const init = async () => {
      setLoading(true)
      await Promise.all([fetchPlans(), fetchSelfSubscription()])
      setLoading(false)
    }
    init()
  }, [fetchPlans, fetchSelfSubscription])

  const handleRefresh = async () => {
    setRefreshing(true)
    try {
      await fetchSelfSubscription()
    } finally {
      setRefreshing(false)
    }
  }

  const hasActive = activeSubscriptions.length > 0
  const hasAny = allSubscriptions.length > 0
  const isAvailable = loading || plans.length > 0 || hasAny

  const planPurchaseCountMap = useMemo(() => {
    const map = new Map<number, number>()
    for (const sub of allSubscriptions) {
      const planId = sub?.subscription?.plan_id
      if (!planId) continue
      map.set(planId, (map.get(planId) || 0) + 1)
    }
    return map
  }, [allSubscriptions])

  useEffect(() => {
    onAvailabilityChange?.(isAvailable)
  }, [isAvailable, onAvailabilityChange])

  const planTitleMap = useMemo(() => {
    const map = new Map<number, string>()
    for (const p of plans) {
      if (p?.plan?.id) {
        map.set(p.plan.id, p.plan.title || '')
      }
    }
    return map
  }, [plans])

  const getRemainingDays = (sub: UserSubscriptionRecord) => {
    const endTime = sub?.subscription?.end_time || 0
    if (!endTime) return 0
    const now = Date.now() / 1000
    return Math.max(0, Math.ceil((endTime - now) / 86400))
  }

  const getUsagePercent = (sub: UserSubscriptionRecord) => {
    const total = Number(sub?.subscription?.amount_total || 0)
    const used = Number(sub?.subscription?.amount_used || 0)
    if (total <= 0) return 0
    return Math.round((used / total) * 100)
  }

  void currency

  if (loading) {
    return (
      <Card data-card-hover='false' className='gap-0 overflow-hidden py-0'>
        <CardHeader className='border-b p-3 !pb-3 sm:p-5 sm:!pb-5'>
          <Skeleton className='h-6 w-32' />
        </CardHeader>
        <CardContent className='space-y-4 p-3 sm:p-5'>
          <Skeleton className='h-20 w-full' />
          <div className='grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3'>
            {['first', 'second', 'third'].map((key) => (
              <Skeleton key={key} className='h-48 w-full' />
            ))}
          </div>
        </CardContent>
      </Card>
    )
  }

  if (plans.length === 0 && !hasAny) {
    return null
  }

  return (
    <>
      <TitledCard
        title={t('Subscription Plans')}
        description={t('Subscribe to a plan for model access')}
        icon={<Crown className='h-4 w-4' />}
        iconTone='warning'
        disableHoverEffect
        contentClassName='space-y-4 sm:space-y-5'
      >
        {/* My subscriptions */}
        <div className='rounded-xl border px-3.5 py-2.5'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <div className='flex min-w-0 flex-wrap items-center gap-2'>
              <span className='text-sm font-medium'>
                {t('My Subscriptions')}
              </span>
              <span className='flex items-center gap-1.5 text-xs font-medium'>
                <span
                  className={cn(
                    'size-1.5 shrink-0 rounded-full',
                    hasActive ? dotColorMap.success : dotColorMap.neutral
                  )}
                  aria-hidden='true'
                />
                {hasActive ? (
                  <span className={cn(textColorMap.success)}>
                    {activeSubscriptions.length} {t('active')}
                  </span>
                ) : (
                  <span className='text-muted-foreground'>
                    {t('No Active')}
                  </span>
                )}
                {allSubscriptions.length > activeSubscriptions.length && (
                  <>
                    <span className='text-muted-foreground/30'>·</span>
                    <span className='text-muted-foreground'>
                      {allSubscriptions.length - activeSubscriptions.length}{' '}
                      {t('expired')}
                    </span>
                  </>
                )}
              </span>
              {!hasAny && (
                <span className='text-muted-foreground hidden text-xs sm:inline'>
                  · {t('Subscribe to a plan for model access')}
                </span>
              )}
            </div>
            <div className='flex items-center gap-1'>
              <Button
                variant='ghost'
                size='icon'
                className='h-7 w-7'
                onClick={handleRefresh}
                disabled={refreshing}
              >
                <RefreshCw
                  className={`h-3.5 w-3.5 ${refreshing ? 'animate-spin' : ''}`}
                />
              </Button>
            </div>
          </div>

          {hasAny && (
            <>
              <Separator className='my-2.5' />
              <div className='max-h-64 space-y-2.5 overflow-y-auto pr-1'>
                {allSubscriptions.map((sub) => {
                  const subscription = sub.subscription
                  const totalAmount = Number(subscription?.amount_total || 0)
                  const usedAmount = Number(subscription?.amount_used || 0)
                  const remainAmount =
                    totalAmount > 0 ? Math.max(0, totalAmount - usedAmount) : 0
                  const planTitle =
                    planTitleMap.get(subscription?.plan_id) || ''
                  const remainDays = getRemainingDays(sub)
                  const usagePercent = getUsagePercent(sub)
                  const now = Date.now() / 1000
                  const isExpired = (subscription?.end_time || 0) < now
                  const isCancelled = subscription?.status === 'cancelled'
                  const isActive =
                    subscription?.status === 'active' && !isExpired
                  const nextResetTime = subscription?.next_reset_time ?? 0
                  let statusBadge = (
                    <StatusBadge
                      label={t('Expired')}
                      variant='neutral'
                      copyable={false}
                    />
                  )
                  if (isActive) {
                    statusBadge = (
                      <StatusBadge
                        label={t('Active')}
                        variant='success'
                        copyable={false}
                      />
                    )
                  } else if (isCancelled) {
                    statusBadge = (
                      <StatusBadge
                        label={t('Cancelled')}
                        variant='neutral'
                        copyable={false}
                      />
                    )
                  }

                  let endTimeLabel = t('Expired at')
                  if (isActive) {
                    endTimeLabel = t('Until')
                  } else if (isCancelled) {
                    endTimeLabel = t('Cancelled at')
                  }

                  return (
                    <div
                      key={subscription?.id}
                      className='bg-background rounded-md border p-3 text-xs'
                    >
                      <div className='flex items-center justify-between'>
                        <div className='flex items-center gap-2'>
                          <span className='font-medium'>
                            {planTitle
                              ? `${planTitle} · ${t('Subscription')} #${subscription?.id}`
                              : `${t('Subscription')} #${subscription?.id}`}
                          </span>
                          {statusBadge}
                        </div>
                        {isActive && (
                          <span className='text-muted-foreground'>
                            {t('{{count}} days remaining', {
                              count: remainDays,
                            })}
                          </span>
                        )}
                      </div>
                      <div className='text-muted-foreground mt-1.5'>
                        {endTimeLabel}{' '}
                        {new Date(
                          (subscription?.end_time || 0) * 1000
                        ).toLocaleString()}
                      </div>
                      {isActive && nextResetTime > 0 && (
                        <div className='text-muted-foreground mt-1'>
                          {t('Next reset')}:{' '}
                          {new Date(nextResetTime * 1000).toLocaleString()}
                        </div>
                      )}
                      <div className='text-muted-foreground mt-1'>
                        {t('Total Quota')}:{' '}
                        {totalAmount > 0 ? (
                          <Tooltip>
                            <TooltipTrigger
                              render={<span className='cursor-help' />}
                            >
                              {formatQuota(usedAmount)}/
                              {formatQuota(totalAmount)} · {t('Remaining')}{' '}
                              {formatQuota(remainAmount)}
                            </TooltipTrigger>
                            <TooltipContent>
                              {t('Raw Quota')}: {usedAmount}/{totalAmount} ·{' '}
                              {t('Remaining')} {remainAmount}
                            </TooltipContent>
                          </Tooltip>
                        ) : (
                          t('Unlimited')
                        )}
                        {totalAmount > 0 && (
                          <span className='ml-2'>
                            {t('Used')} {usagePercent}%
                          </span>
                        )}
                      </div>
                      {totalAmount > 0 && isActive && (
                        <Progress value={usagePercent} className='mt-2 h-1.5' />
                      )}
                    </div>
                  )
                })}
              </div>
            </>
          )}
        </div>

        {/* Available plans grid (matching /plans card design) */}
        {plans.length > 0 ? (
          <div className='grid grid-cols-1 items-stretch gap-5 pt-2 sm:grid-cols-2 xl:grid-cols-3'>
            {plans.map((p, index) => {
              const plan = p?.plan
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
              const autoPopularIdx =
                plans.length >= 3 ? Math.floor(plans.length / 2) : 0
              const isPopular = pricingConfig.popular_plan_id
                ? plan.id === pricingConfig.popular_plan_id
                : index === autoPopularIdx && plans.length > 1
              const limit = Number(plan.max_purchase_per_user || 0)
              const count = planPurchaseCountMap.get(plan.id) || 0
              const reached = limit > 0 && count >= limit

              const customFeatures = resolveLocalizedLines(
                pricingConfig.plan_features_i18n[String(plan.id)],
                pricingConfig.plan_features[String(plan.id)] ?? [],
                i18n.language
              )
              const defaultBenefits = [
                totalAmount > 0
                  ? `${t('Total Quota')}: ${formatQuota(totalAmount)}`
                  : `${t('Total Quota')}: ${t('Unlimited')}`,
                `${t('Validity Period')}: ${formatDuration(plan, t)}`,
                formatResetPeriod(plan, t) !== t('No Reset')
                  ? `${t('Quota Reset')}: ${formatResetPeriod(plan, t)}`
                  : null,
                limit > 0 ? `${t('Purchase Limit')}: ${limit}` : null,
                plan.upgrade_group
                  ? `${t('Upgrade Group')}: ${plan.upgrade_group}`
                  : null,
              ].filter(Boolean) as string[]
              const benefits =
                customFeatures.length > 0 ? customFeatures : defaultBenefits

              return (
                <div
                  key={plan.id}
                  className={cn(
                    'border-border/70 relative flex flex-col rounded-xl border shadow-[0_8px_24px_rgb(0,0,0,0.04)] transition-shadow hover:shadow-[0_12px_32px_rgb(0,0,0,0.08)] dark:shadow-none',
                    isPopular
                      ? 'bg-muted/25 dark:bg-card ring-border/80 ring-1'
                      : 'bg-card'
                  )}
                >
                  {isPopular && (
                    <div className='absolute -top-3 left-1/2 -translate-x-1/2 rounded-sm bg-[#be1e44] px-3.5 py-0.5 text-[11px] font-semibold tracking-wide whitespace-nowrap text-white shadow-sm'>
                      {t('Best Value')}
                    </div>
                  )}

                  <div className='px-5 pt-7 pb-5 text-center'>
                    <h4 className='text-foreground truncate text-base font-bold tracking-tight'>
                      {plan.title || t('Subscription Plans')}
                    </h4>

                    <div className='mt-4 flex items-start justify-center gap-0.5'>
                      {priceParts.prefix && (
                        <span className='text-foreground mt-1 text-base font-bold'>
                          {priceParts.prefix}
                        </span>
                      )}
                      <span className='text-foreground text-4xl leading-none font-bold tracking-tight tabular-nums'>
                        {priceParts.amount}
                      </span>
                      {priceParts.suffix && (
                        <span className='text-foreground mt-1 ml-0.5 text-base font-bold'>
                          {priceParts.suffix}
                        </span>
                      )}
                    </div>

                    <p className='text-muted-foreground mt-1.5 text-xs'>
                      {periodLabel}
                    </p>

                    <p className='text-muted-foreground mt-2 min-h-[1.25rem] truncate text-xs'>
                      {plan.subtitle || ''}
                    </p>

                    {reached ? (
                      <Tooltip>
                        <TooltipTrigger render={<div className='mt-5' />}>
                          <Button variant='outline' className='h-10 w-full' disabled>
                            {t('Limit Reached')}
                          </Button>
                        </TooltipTrigger>
                        <TooltipContent>
                          {t('Purchase limit reached')} ({count}/{limit})
                        </TooltipContent>
                      </Tooltip>
                    ) : (
                      <Button
                        className={cn(
                          'mt-5 h-10 w-full rounded-md text-sm font-semibold text-white transition-colors',
                          isPopular
                            ? 'bg-[#be1e44] hover:bg-[#a31839]'
                            : 'bg-[#526a8b] hover:bg-[#435875] dark:bg-slate-600 dark:hover:bg-slate-500'
                        )}
                        onClick={() => {
                          setSelectedPlan(p)
                          setPurchaseOpen(true)
                        }}
                      >
                        {t('Buy Now')}
                      </Button>
                    )}
                  </div>

                  <div className='border-border/60 flex-1 border-t px-5 py-4'>
                    <ul className='space-y-2.5'>
                      {benefits.map((label) => (
                        <li
                          key={label}
                          className='text-foreground/85 flex items-start gap-2 text-xs leading-snug'
                        >
                          <CheckCircle2 className='mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-500' />
                          <span>{label}</span>
                        </li>
                      ))}
                    </ul>
                  </div>
                </div>
              )
            })}
          </div>
        ) : (
          <p className='text-muted-foreground py-4 text-center text-sm'>
            {t('No plans available')}
          </p>
        )}
      </TitledCard>

      <SubscriptionPurchaseDialog
        open={purchaseOpen}
        onOpenChange={(open) => {
          setPurchaseOpen(open)
          if (!open) {
            fetchSelfSubscription()
          }
        }}
        plan={selectedPlan}
        enableStripe={enableStripe}
        enableCreem={enableCreem}
        enableWaffo={enableWaffo}
        waffoPayMethods={waffoPayMethods}
        enableWaffoPancake={enableWaffoPancake}
        enableShopier={enableShopier}
        enablePayTR={enablePayTR}
        enablePayPal={enablePayPal}
        enableIyzico={enableIyzico}
        enableOnlineTopUp={enableOnlineTopUp}
        epayMethods={epayMethods}
        userQuota={userQuota}
        onPurchaseSuccess={onPurchaseSuccess}
        purchaseLimit={
          selectedPlan?.plan?.max_purchase_per_user
            ? Number(selectedPlan.plan.max_purchase_per_user)
            : undefined
        }
        purchaseCount={
          selectedPlan?.plan?.id
            ? planPurchaseCountMap.get(selectedPlan.plan.id)
            : undefined
        }
      />
    </>
  )
}
