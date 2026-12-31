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
import { Copy, Pin } from 'lucide-react'
import {
  memo,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { useTranslation } from 'react-i18next'

import { Markdown } from '@/components/ui/markdown'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { pickLocalizedValue } from '@/lib/content-language'
import { getLobeIcon } from '@/lib/lobe-icon'
import { getPinColorStyle } from '@/lib/pin-color'
import { cn } from '@/lib/utils'

import { DEFAULT_TOKEN_UNIT } from '../constants'
import { isTokenBasedModel, getDisplayGroupRatio } from '../lib/model-helpers'
import { formatPrice, formatRequestPrice } from '../lib/price'
import type { PricingModel, TokenUnit } from '../types'
import { ModelBillingModeBadge } from './model-billing-mode-badge'
import { ModelCardTelemetry, type ModelPerfBadgeData } from './model-perf-badge'
import { VideoResolutionPrices } from './video-resolution-prices'

export interface ModelCardProps {
  model: PricingModel
  onClick: () => void
  priceRate?: number
  usdExchangeRate?: number
  tokenUnit?: TokenUnit
  showRechargePrice?: boolean
  selectedGroup?: string
  perf?: ModelPerfBadgeData
  alwaysCacheHit?: boolean
}

function ModelAnnouncementHeader({
  bg,
  color,
  text,
}: {
  bg: string
  color: string
  text: string
}) {
  const containerRef = useRef<HTMLDivElement>(null)
  const textRef = useRef<HTMLSpanElement>(null)
  const [isOverflowing, setIsOverflowing] = useState(false)

  useEffect(() => {
    const check = () => {
      if (containerRef.current && textRef.current) {
        setIsOverflowing(
          textRef.current.scrollWidth > containerRef.current.clientWidth
        )
      }
    }
    check()
    window.addEventListener('resize', check)
    return () => window.removeEventListener('resize', check)
  }, [text])

  return (
    <div
      style={{ backgroundColor: bg, color }}
      className='-mx-3.5 -mt-3.5 mb-3 flex items-center justify-center overflow-hidden rounded-t-xl px-3 py-1.5 text-xs font-semibold shadow-xs select-none sm:-mx-5 sm:-mt-5'
    >
      <div
        ref={containerRef}
        className='flex w-full items-center justify-center overflow-hidden'
      >
        {isOverflowing ? (
          <div className='w-full overflow-hidden whitespace-nowrap group-hover:[animation-play-state:paused]'>
            <div className='animate-marquee inline-flex items-center'>
              <span ref={textRef} className='pr-8'>
                {text}
              </span>
              <span className='pr-8' aria-hidden='true'>
                {text}
              </span>
            </div>
          </div>
        ) : (
          <span ref={textRef} className='truncate text-center'>
            {text}
          </span>
        )}
      </div>
    </div>
  )
}

export const ModelCard = memo(function ModelCard(props: ModelCardProps) {
  const { t, i18n } = useTranslation()
  const { copyToClipboard } = useCopyToClipboard()
  const tokenUnit = props.tokenUnit ?? DEFAULT_TOKEN_UNIT
  const priceRate = props.priceRate ?? 1
  const usdExchangeRate = props.usdExchangeRate ?? 1
  const showRechargePrice = props.showRechargePrice ?? false
  const isTokenBased = isTokenBasedModel(props.model)
  const announcement = useMemo(() => {
    if (!props.model.announcement_bar?.trim()) return null
    try {
      const parsed = JSON.parse(props.model.announcement_bar)
      if (typeof parsed === 'object') {
        const text =
          pickLocalizedValue(parsed.translations, i18n.language) ||
          parsed.text ||
          ''
        if (!text?.trim()) return null
        return {
          text: String(text),
          bg: parsed.bg_color || '#8b5cf6',
          color: parsed.text_color || '#ffffff',
        }
      }
    } catch {
      return {
        text: props.model.announcement_bar,
        bg: '#8b5cf6',
        color: '#ffffff',
      }
    }
    return null
  }, [props.model.announcement_bar, i18n.language])

  const pinStyle = useMemo(
    () => getPinColorStyle(props.model.pin_color),
    [props.model.pin_color]
  )
  const pinClass = props.model.is_pinned ? pinStyle.card : ''
  const propertyBoxes = useMemo(() => {
    if (!props.model.property_boxes) return []
    try {
      const parsed = JSON.parse(props.model.property_boxes)
      return Array.isArray(parsed) ? parsed.slice(0, 8) : []
    } catch {
      return []
    }
  }, [props.model.property_boxes])
  const tokenUnitLabel = tokenUnit === 'K' ? '1K' : '1M'
  const groups = props.model.enable_groups || []
  const endpoints = props.model.supported_endpoint_types || []
  const modelIconKey = props.model.icon || props.model.vendor_icon
  const modelIcon = modelIconKey ? getLobeIcon(modelIconKey, 28) : null
  const initial = props.model.model_name?.charAt(0).toUpperCase() || '?'
  const isDynamicPricing =
    props.model.billing_mode === 'tiered_expr' &&
    Boolean(props.model.billing_expr)

  // Cache price is shown if alwaysCacheHit is enabled or when the model explicitly supports caching
  const hasCachedPrice =
    isTokenBased &&
    (Boolean(props.alwaysCacheHit) ||
      (props.model.cache_ratio != null &&
        Number(props.model.cache_ratio) > 0 &&
        Number(props.model.cache_ratio) < 1) ||
      (props.model.cache_price != null &&
        Number(props.model.cache_price) > 0) ||
      props.model.supported_endpoint_types?.includes('caching' as any))

  const primaryGroup = groups[0]

  const handleCopy = (e: React.MouseEvent) => {
    e.stopPropagation()
    copyToClipboard(props.model.model_name || '')
  }

  const inputPrice = formatPrice(
    props.model,
    'input',
    tokenUnit,
    showRechargePrice,
    priceRate,
    usdExchangeRate,
    props.selectedGroup
  )
  const outputPrice = formatPrice(
    props.model,
    'output',
    tokenUnit,
    showRechargePrice,
    priceRate,
    usdExchangeRate,
    props.selectedGroup
  )
  const cachePrice = formatPrice(
    props.model,
    'cache',
    tokenUnit,
    showRechargePrice,
    priceRate,
    usdExchangeRate,
    props.selectedGroup
  )
  const requestPrice = formatRequestPrice(
    props.model,
    showRechargePrice,
    priceRate,
    usdExchangeRate,
    props.selectedGroup
  )

  const perUnitBilling =
    props.model.billing_mode === 'characters' ||
    props.model.billing_mode === 'duration_second' ||
    props.model.billing_mode === 'duration_minute' ||
    props.model.billing_mode === 'duration_hour'
  let billingUnit = 'hour'
  if (props.model.billing_mode === 'characters') {
    billingUnit = '1M chars'
  } else if (props.model.billing_mode === 'duration_second') {
    billingUnit = 'sec'
  } else if (props.model.billing_mode === 'duration_minute') {
    billingUnit = 'min'
  }

  let pricingContent: ReactNode
  if (props.model.auto_model) {
    // The auto model has no price: the request is billed as the model it
    // picks, and a price on its card would be a number that never applies.
    pricingContent = (
      <p className='text-muted-foreground mt-3 text-xs'>
        {t(
          'No price of its own: every request is billed as the model the router picks for it.'
        )}
      </p>
    )
  } else if (perUnitBilling) {
    pricingContent = (
      <div className='mt-3 flex flex-col gap-0.5'>
        <span className='text-muted-foreground font-sans text-[11px]'>
          {t('Price')}
        </span>
        <div className='flex items-baseline gap-1 font-mono'>
          <span className='text-foreground text-sm font-bold sm:text-base'>
            {isTokenBased ? inputPrice : requestPrice}
          </span>
          <span className='text-muted-foreground/80 text-[11px]'>
            / {billingUnit}
          </span>
        </div>
      </div>
    )
  } else if (isTokenBased) {
    pricingContent = hasCachedPrice ? (
      <div className='mt-3 grid grid-cols-3 gap-2 sm:gap-4'>
        <div className='flex min-w-0 flex-col gap-0.5'>
          <span className='text-muted-foreground truncate font-sans text-[11px]'>
            {t('Input')}
          </span>
          <div className='flex items-baseline gap-1 truncate font-mono'>
            <span className='text-foreground text-sm font-bold sm:text-base'>
              {inputPrice}
            </span>
            <span className='text-muted-foreground/80 shrink-0 text-[11px]'>
              / {tokenUnitLabel}
            </span>
          </div>
        </div>
        <div className='flex min-w-0 flex-col gap-0.5'>
          <span className='text-muted-foreground truncate font-sans text-[11px]'>
            {t('Output')}
          </span>
          <div className='flex items-baseline gap-1 truncate font-mono'>
            <span className='text-foreground text-sm font-bold sm:text-base'>
              {outputPrice}
            </span>
            <span className='text-muted-foreground/80 shrink-0 text-[11px]'>
              / {tokenUnitLabel}
            </span>
          </div>
        </div>
        <div className='flex min-w-0 flex-col gap-0.5'>
          <span className='text-muted-foreground truncate font-sans text-[11px]'>
            {t('Cache Read')}
          </span>
          <div className='flex items-baseline gap-1 truncate font-mono'>
            <span className='text-foreground text-sm font-bold sm:text-base'>
              {cachePrice}
            </span>
            <span className='text-muted-foreground/80 shrink-0 text-[11px]'>
              / {tokenUnitLabel}
            </span>
          </div>
        </div>
      </div>
    ) : (
      <div className='mt-3 grid grid-cols-2 gap-2 sm:gap-4'>
        <div className='flex min-w-0 flex-col gap-0.5'>
          <span className='text-muted-foreground truncate font-sans text-[11px]'>
            {t('Input')}
          </span>
          <div className='flex items-baseline gap-1 truncate font-mono'>
            <span className='text-foreground text-sm font-bold sm:text-base'>
              {inputPrice}
            </span>
            <span className='text-muted-foreground/80 shrink-0 text-[11px]'>
              / {tokenUnitLabel}
            </span>
          </div>
        </div>
        <div className='flex min-w-0 flex-col gap-0.5'>
          <span className='text-muted-foreground truncate font-sans text-[11px]'>
            {t('Output')}
          </span>
          <div className='flex items-baseline gap-1 truncate font-mono'>
            <span className='text-foreground text-sm font-bold sm:text-base'>
              {outputPrice}
            </span>
            <span className='text-muted-foreground/80 shrink-0 text-[11px]'>
              / {tokenUnitLabel}
            </span>
          </div>
        </div>
      </div>
    )
  } else if (props.model.billing_mode === 'input_only') {
    pricingContent = (
      <div className='mt-3 flex flex-col gap-0.5'>
        <span className='text-muted-foreground font-sans text-[11px]'>
          {t('Input')}
        </span>
        <div className='flex items-baseline gap-1 font-mono'>
          <span className='text-foreground text-sm font-bold sm:text-base'>
            {inputPrice}
          </span>
          <span className='text-muted-foreground/80 text-[11px]'>
            / {tokenUnitLabel}
          </span>
        </div>
      </div>
    )
  } else if (props.model.billing_mode === 'output_only') {
    pricingContent = (
      <div className='mt-3 flex flex-col gap-0.5'>
        <span className='text-muted-foreground font-sans text-[11px]'>
          {t('Output')}
        </span>
        <div className='flex items-baseline gap-1 font-mono'>
          <span className='text-foreground text-sm font-bold sm:text-base'>
            {outputPrice}
          </span>
          <span className='text-muted-foreground/80 text-[11px]'>
            / {tokenUnitLabel}
          </span>
        </div>
      </div>
    )
  } else {
    pricingContent = (
      <div className='mt-3 flex flex-col gap-0.5'>
        <span className='text-muted-foreground font-sans text-[11px]'>
          {t('Price')}
        </span>
        <div className='flex items-baseline gap-1 font-mono'>
          <span className='text-foreground text-sm font-bold sm:text-base'>
            {requestPrice}
          </span>
          <span className='text-muted-foreground/80 text-[11px]'>
            / {t('request')}
          </span>
        </div>
      </div>
    )
  }

  return (
    <div
      onClick={props.onClick}
      className={cn(
        'group relative flex flex-col justify-between rounded-xl border p-3.5 transition-colors sm:p-5 cursor-pointer',
        'hover:bg-muted/20',
        pinClass
      )}
    >
      <div>
        {announcement && (
          <ModelAnnouncementHeader
            bg={announcement.bg}
            color={announcement.color}
            text={announcement.text}
          />
        )}

        {/* Header: icon + title + billing mode + id copy */}
        <div className='flex items-start justify-between gap-2.5 sm:gap-3'>
          <div className='flex min-w-0 flex-1 items-start gap-2.5 sm:gap-3'>
            <div className='bg-muted/40 flex size-9 shrink-0 items-center justify-center rounded-lg sm:size-10 sm:rounded-xl'>
              {modelIcon || (
                <span className='text-muted-foreground text-sm font-bold'>
                  {initial}
                </span>
              )}
            </div>
            <div className='min-w-0 flex-1'>
              <div className='flex flex-wrap items-center gap-2'>
                <h3 className='text-foreground truncate font-mono text-[15px] leading-tight font-bold'>
                  {props.model.display_name || props.model.model_name}
                </h3>
                {props.model.is_pinned && (
                  <span
                    className={cn(
                      'inline-flex items-center gap-1 rounded-full px-1.5 py-0.5 text-[10px] font-semibold border shrink-0',
                      pinStyle.badge ||
                        'bg-muted text-muted-foreground border-border'
                    )}
                    title={t('Pinned Model')}
                  >
                    <Pin className='size-2.5 fill-current' />
                    {t('Pinned')}
                  </span>
                )}
                <ModelBillingModeBadge
                  model={props.model}
                  className='h-4.5 shrink-0 px-1.5 py-0 text-[10px]'
                />
                {props.model.agent_only && (
                  <span className='inline-flex shrink-0 items-center rounded-full border border-violet-500/40 bg-violet-500/10 px-1.5 py-0.5 text-[10px] font-semibold text-violet-700 dark:text-violet-300'>
                    {t('Agent Only')}
                  </span>
                )}
                {props.model.anonymous && (
                  <span
                    title={t('This model can be called without an API key.')}
                    className='inline-flex shrink-0 items-center rounded-full border border-teal-500/40 bg-teal-500/10 px-1.5 py-0.5 text-[10px] font-semibold text-teal-700 dark:text-teal-300'
                  >
                    {t('Anonymous')}
                  </span>
                )}
              </div>
              <div className='text-muted-foreground/75 mt-1 flex items-center gap-1.5 font-mono text-xs'>
                <span className='truncate'>{props.model.model_name}</span>
                <button
                  type='button'
                  onClick={handleCopy}
                  className='text-muted-foreground/50 hover:text-foreground inline-flex shrink-0 cursor-pointer items-center rounded p-0.5 transition-colors'
                  title={t('Copy ID')}
                >
                  <Copy className='size-2.5' />
                </button>
              </div>
            </div>
          </div>
        </div>

        {/* Tagline / Extra Text (Shown on top of description or as extra callout) */}
        {props.model.tagline && (
          <div className='text-foreground/80 mt-2.5 line-clamp-1 text-xs font-semibold'>
            {props.model.tagline}
          </div>
        )}

        {/* Description */}
        <div className='text-muted-foreground prose prose-xs dark:prose-invert mt-2 line-clamp-2 max-w-none text-[13px] leading-relaxed'>
          {props.model.description ? (
            <Markdown>{props.model.description}</Markdown>
          ) : (
            t('No description available.')
          )}
        </div>

        {/* Property Boxes (Up to 8 custom boxes) */}
        {propertyBoxes.length > 0 && (
          <div className='mt-2.5 grid grid-cols-2 gap-2 sm:grid-cols-4'>
            {propertyBoxes.map((box) => (
              <div
                key={`${String(box.label)}-${String(box.value)}`}
                className='border-border/60 bg-muted/20 flex flex-col justify-between rounded-xl border px-3 py-2'
              >
                <span className='text-muted-foreground truncate text-[10px] leading-tight font-medium'>
                  {box.label}
                </span>
                <span className='text-foreground mt-1 truncate text-xs leading-tight font-bold'>
                  {box.value}
                </span>
              </div>
            ))}
          </div>
        )}

        {/* Dynamic Pricing Callout (Matching Image 2) */}
        {isDynamicPricing && (
          <div className='mt-2.5 text-xs font-semibold text-amber-600 dark:text-amber-400'>
            {t('Dynamic Pricing')}
          </div>
        )}

        {/* Pricing Grid: Matching Image 2 (Dedicated Input, Output, Cache Read columns) */}
        {props.model.video_second_prices &&
        Object.keys(props.model.video_second_prices).length ? (
          <VideoResolutionPrices
            prices={props.model.video_second_prices}
            groupRatio={getDisplayGroupRatio(props.model, props.selectedGroup)}
          />
        ) : (
          pricingContent
        )}

        {/* Groups & Endpoints row (Matching Image 2) */}
        <div className='text-muted-foreground mt-3 flex items-center justify-between gap-2 font-mono text-xs'>
          <div className='flex shrink-0 items-center gap-1.5'>
            <span className='text-muted-foreground/80'>{t('Groups')}</span>
            <span className='text-foreground font-medium'>
              {primaryGroup || 'default'}
            </span>
            {groups.length > 1 && (
              <span className='text-muted-foreground/60 text-[10px]'>
                +{groups.length - 1}
              </span>
            )}
          </div>
          {endpoints.length > 0 ? (
            <div className='flex min-w-0 items-center gap-1.5 truncate text-right'>
              <span className='text-muted-foreground/80 shrink-0'>
                {t('Endpoints')}
              </span>
              <span className='text-foreground truncate font-medium'>
                {endpoints.join(', ')}
              </span>
            </div>
          ) : (
            <span className='text-muted-foreground/60 shrink-0 text-[11px]'>
              {tokenUnitLabel}
            </span>
          )}
        </div>
      </div>

      <div>
        {/* Divider */}
        <div className='border-border/50 my-2.5 border-t' />

        {/* Footer: OpenRouter style metrics with dense vertical bars below Status */}
        <ModelCardTelemetry
          perf={props.perf}
          channels={props.model.channels}
          onDetailsClick={props.onClick}
        />
      </div>
    </div>
  )
})
