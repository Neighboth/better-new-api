/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

For commercial licensing, please contact support@quantumnous.com
*/
import { useQuery } from '@tanstack/react-query'
import { Layers, Gift, Wallet as WalletIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { TitledCard } from '@/components/ui/titled-card'
import { getPricing } from '@/features/pricing/api'
import { formatQuota } from '@/lib/format'

import type { UserBalancePackage } from '../api'
import type { UserWalletData } from '../types'

interface WalletBreakdownCardProps {
  user: UserWalletData | null
  packages?: UserBalancePackage[]
}

/**
 * Balance breakdown for the wallet page.
 * Shows topped-up balance, invitation rewards (and which channels they
 * cannot use) and the available total. Visual language matches the
 * "Add Funds" card: icon badge on the left, title + description to the
 * right.
 */
export function WalletBreakdownCard({
  user,
  packages,
}: WalletBreakdownCardProps) {
  const { t } = useTranslation()
  const pricing = useQuery({
    queryKey: ['wallet', 'model-display-names'],
    queryFn: getPricing,
    enabled: !!packages?.some((pkg) => pkg.models?.trim()),
    staleTime: 60000,
  })
  const names = new Map(
    (pricing.data?.data ?? []).map((model) => [
      model.model_name,
      model.display_name || model.model_name,
    ])
  )

  const quota = user?.quota ?? 0
  const referralQuota = user?.referral_quota ?? 0
  const referralDisplay = user?.referral_display ?? 0
  const totalDisplay = quota + referralDisplay

  return (
    <TitledCard
      title={t('Balance Breakdown')}
      description={t('Where the displayed balance comes from')}
      icon={<Layers className='h-4 w-4' />}
      iconTone='chart-2'
      disableHoverEffect
    >
      <dl className='grid gap-3 text-sm sm:grid-cols-3'>
        <div className='flex items-start gap-2'>
          <WalletIcon className='text-muted-foreground mt-0.5 h-4 w-4 shrink-0' />
          <div className='min-w-0'>
            <dt className='text-muted-foreground text-[11px] font-medium tracking-wider uppercase'>
              {t('Topped-up balance')}
            </dt>
            <dd className='font-mono text-base font-bold'>
              {formatQuota(quota)}
            </dd>
            <p className='text-muted-foreground text-[11px]'>
              {t('usable for all models')}
            </p>
          </div>
        </div>
        <div className='flex items-start gap-2'>
          <Gift className='text-muted-foreground mt-0.5 h-4 w-4 shrink-0' />
          <div className='min-w-0'>
            <dt className='text-muted-foreground text-[11px] font-medium tracking-wider uppercase'>
              {t('Invitation rewards')}
            </dt>
            <dd className='font-mono text-base font-bold'>
              {formatQuota(
                referralDisplay > 0 ? referralDisplay : referralQuota
              )}
            </dd>
            <p className='text-muted-foreground text-[11px]'>
              {t('Spent before topped-up balance.')}
            </p>
          </div>
        </div>
        <div className='flex items-start gap-2'>
          <div className='bg-primary/10 text-primary mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded-sm text-[10px]'>
            Σ
          </div>
          <div className='min-w-0'>
            <dt className='text-muted-foreground text-[11px] font-medium tracking-wider uppercase'>
              {t('Total available')}
            </dt>
            <dd className='font-mono text-base font-bold'>
              {formatQuota(totalDisplay)}
            </dd>
          </div>
        </div>
      </dl>

      <div className='mt-3 border-t pt-3'>
        <div className='flex items-center justify-between gap-2'>
          <div className='text-muted-foreground text-[11px] font-medium tracking-wider uppercase'>
            {t('Redemption packages')}
          </div>
          {packages && packages.length > 0 ? (
            <Badge variant='outline' className='text-[10px] uppercase'>
              {packages.length} {t('Active')}
            </Badge>
          ) : null}
        </div>
        {packages && packages.length > 0 ? (
          <ul className='mt-2 grid gap-2 text-xs'>
            {packages.map((pkg) => (
              <li
                key={pkg.id}
                className='bg-muted/20 rounded-md border px-3 py-2'
              >
                <div className='flex items-center justify-between gap-2'>
                  <span className='truncate font-medium'>{pkg.name}</span>
                  <Badge
                    variant={
                      pkg.model_filter_mode === 'whitelist'
                        ? 'default'
                        : 'secondary'
                    }
                    className='font-mono text-[10px] uppercase'
                  >
                    {pkg.model_filter_mode}
                  </Badge>
                </div>
                <div className='mt-1 font-mono text-[13px] font-semibold'>
                  {pkg.type === 0
                    ? formatQuota(pkg.remaining_amount)
                    : `${pkg.remaining_amount.toLocaleString()} ${pkg.type === 1 ? t('requests') : t('tokens')}`}
                  <span className='text-muted-foreground ml-2 text-[10px] font-normal'>
                    /{' '}
                    {pkg.type === 0
                      ? formatQuota(pkg.initial_amount)
                      : pkg.initial_amount.toLocaleString()}
                  </span>
                </div>
                <div className='text-muted-foreground mt-1 line-clamp-2'>
                  <span className='font-semibold'>{t('Models')}:</span>{' '}
                  {pkg.models
                    .split(',')
                    .map((id) => names.get(id.trim()) || id.trim())
                    .join(', ')}
                </div>
              </li>
            ))}
          </ul>
        ) : (
          <p className='text-muted-foreground mt-1 text-xs'>{t('None')}</p>
        )}
      </div>
    </TitledCard>
  )
}
