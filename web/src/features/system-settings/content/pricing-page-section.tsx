import { useQuery } from '@tanstack/react-query'
import { Check, Globe } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { api } from '@/lib/api'
import {
  CONTENT_LOCALE_LABELS,
  SUPPORTED_CONTENT_LOCALES,
  normalizeContentLocale,
  parsePricingPageConfig,
  type ContentLocale,
  type PricingPageConfig,
} from '@/lib/console-content-config'
import { cn } from '@/lib/utils'

import { SettingsSwitchField } from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'

interface AdminPlanRow {
  plan?: {
    id: number
    title: string
    price_amount?: number
    enabled?: boolean
  }
  id?: number
  title?: string
  price_amount?: number
  enabled?: boolean
}

interface PricingPageSectionProps {
  config: string
}

function splitCleanLines(raw: string): string[] {
  return raw
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean)
}

export function PricingPageSection({ config }: PricingPageSectionProps) {
  const { t, i18n } = useTranslation()
  const updateOption = useUpdateOption()
  const parsed = useMemo(() => parsePricingPageConfig(config), [config])
  const [draft, setDraft] = useState<PricingPageConfig | null>(null)
  const [activeLocale, setActiveLocale] = useState<ContentLocale>(() =>
    normalizeContentLocale(i18n.language)
  )
  // Raw textarea text buffers keep trailing newlines & blank lines intact while typing (fixes Enter key)
  const [freeFeaturesText, setFreeFeaturesText] = useState<
    Record<string, string>
  >({})
  const [planFeaturesText, setPlanFeaturesText] = useState<
    Record<string, string>
  >({})

  const current = draft ?? parsed
  const hasUnsaved =
    draft !== null ||
    Object.keys(freeFeaturesText).length > 0 ||
    Object.keys(planFeaturesText).length > 0

  const plansQuery = useQuery({
    queryKey: ['admin-subscription-plans-pricing-config'],
    queryFn: async () => {
      const res = await api.get<{
        success: boolean
        data?: AdminPlanRow[] | { items?: AdminPlanRow[] }
      }>('/api/subscription/admin/plans', { skipErrorHandler: true })
      const raw = res.data?.data
      const rows = Array.isArray(raw) ? raw : raw?.items ?? []
      return rows
        .map((row) => ({
          id: row.plan?.id ?? row.id ?? 0,
          title: row.plan?.title ?? row.title ?? '',
          price_amount: row.plan?.price_amount ?? row.price_amount ?? 0,
          enabled: row.plan?.enabled ?? row.enabled ?? true,
        }))
        .filter((p) => p.id > 0)
    },
    staleTime: 60 * 1000,
  })

  const plans = plansQuery.data ?? []

  const updateDraft = (
    updater: (prev: PricingPageConfig) => PricingPageConfig
  ) => {
    setDraft((prev) => updater(prev ?? parsed))
  }

  const getLocaleText = (
    i18nMap: Record<string, string>,
    fallback: string
  ): string => {
    if (typeof i18nMap[activeLocale] === 'string') {
      return i18nMap[activeLocale]
    }
    return activeLocale === 'en' ? fallback : ''
  }

  const setLocaleTextField = (
    field:
      | 'headline'
      | 'subtitle'
      | 'free_plan_title'
      | 'free_plan_subtitle'
      | 'free_plan_cta',
    value: string
  ) => {
    const i18nField = `${field}_i18n` as const
    updateDraft((prev) => {
      const nextMap = { ...prev[i18nField] }
      if (value.trim()) {
        nextMap[activeLocale] = value
      } else {
        delete nextMap[activeLocale]
      }
      return {
        ...prev,
        [field]: activeLocale === 'en' ? value : prev[field],
        [i18nField]: nextMap,
      }
    })
  }

  const getFreeFeaturesValue = (): string => {
    if (typeof freeFeaturesText[activeLocale] === 'string') {
      return freeFeaturesText[activeLocale]
    }
    const existing = current.free_plan_features_i18n[activeLocale]
    if (Array.isArray(existing) && existing.length > 0) {
      return existing.join('\n')
    }
    if (activeLocale === 'en') {
      return current.free_plan_features.join('\n')
    }
    return ''
  }

  const getPlanFeaturesValue = (planId: number): string => {
    const bufKey = `${planId}:${activeLocale}`
    if (typeof planFeaturesText[bufKey] === 'string') {
      return planFeaturesText[bufKey]
    }
    const existing = current.plan_features_i18n[String(planId)]?.[activeLocale]
    if (Array.isArray(existing) && existing.length > 0) {
      return existing.join('\n')
    }
    if (activeLocale === 'en') {
      return (current.plan_features[String(planId)] ?? []).join('\n')
    }
    return ''
  }

  const handleSave = async () => {
    try {
      // Materialize all raw textarea drafts cleanly on save
      const nextConfig: PricingPageConfig = {
        ...current,
        free_plan_features_i18n: { ...current.free_plan_features_i18n },
        plan_features: { ...current.plan_features },
        plan_features_i18n: { ...current.plan_features_i18n },
      }

      for (const [loc, rawText] of Object.entries(freeFeaturesText)) {
        const lines = splitCleanLines(rawText)
        if (lines.length > 0) {
          nextConfig.free_plan_features_i18n[loc] = lines
        } else {
          delete nextConfig.free_plan_features_i18n[loc]
        }
        if (loc === 'en') {
          nextConfig.free_plan_features = lines
        }
      }

      for (const [bufKey, rawText] of Object.entries(planFeaturesText)) {
        const sepIdx = bufKey.indexOf(':')
        if (sepIdx <= 0) continue
        const planIdKey = bufKey.slice(0, sepIdx)
        const loc = bufKey.slice(sepIdx + 1)
        const lines = splitCleanLines(rawText)
        const perPlanMap = { ...(nextConfig.plan_features_i18n[planIdKey] ?? {}) }
        if (lines.length > 0) {
          perPlanMap[loc] = lines
        } else {
          delete perPlanMap[loc]
        }
        if (Object.keys(perPlanMap).length > 0) {
          nextConfig.plan_features_i18n[planIdKey] = perPlanMap
        } else {
          delete nextConfig.plan_features_i18n[planIdKey]
        }
        if (loc === 'en') {
          if (lines.length > 0) {
            nextConfig.plan_features[planIdKey] = lines
          } else {
            delete nextConfig.plan_features[planIdKey]
          }
        }
      }

      await updateOption.mutateAsync({
        key: 'console_setting.pricing_page_config',
        value: JSON.stringify(nextConfig),
      })
      setDraft(null)
      setFreeFeaturesText({})
      setPlanFeaturesText({})
      toast.success(t('Setting saved'))
    } catch {
      toast.error(t('Failed to save setting'))
    }
  }

  return (
    <div className='space-y-6'>
      <SettingsSection title={t('Subscriptions Pricing Page')}>
        <SettingsPageFormActions
          onSave={handleSave}
          isSaving={updateOption.isPending}
          isSaveDisabled={!hasUnsaved}
        />

        <div className='bg-muted/30 flex flex-wrap items-center gap-2 rounded-xl border p-2.5'>
          <span className='text-muted-foreground inline-flex items-center gap-1.5 px-1.5 text-xs font-medium'>
            <Globe className='size-3.5' />
            {t('Editing language')}:
          </span>
          <div className='flex flex-wrap items-center gap-1'>
            {SUPPORTED_CONTENT_LOCALES.map((loc) => (
              <button
                key={loc}
                type='button'
                onClick={() => setActiveLocale(loc)}
                className={cn(
                  'cursor-pointer rounded-md px-2.5 py-1 text-xs font-medium transition-colors',
                  activeLocale === loc
                    ? 'bg-primary text-primary-foreground shadow-xs'
                    : 'text-muted-foreground hover:bg-muted hover:text-foreground'
                )}
              >
                {CONTENT_LOCALE_LABELS[loc]}
              </button>
            ))}
          </div>
        </div>

        <div className='grid grid-cols-1 gap-4 sm:grid-cols-2'>
          <div className='space-y-1.5'>
            <Label>{t('Page headline')}</Label>
            <Input
              value={getLocaleText(current.headline_i18n, current.headline)}
              onChange={(e) => setLocaleTextField('headline', e.target.value)}
              placeholder={`${CONTENT_LOCALE_LABELS[activeLocale]}: ${t('Choose your pricing plan')}`}
            />
          </div>
          <div className='space-y-1.5'>
            <Label>{t('Highlighted plan')}</Label>
            <Select
              value={
                current.popular_plan_id ? String(current.popular_plan_id) : 'auto'
              }
              onValueChange={(val) =>
                updateDraft((prev) => ({
                  ...prev,
                  popular_plan_id:
                    val && val !== 'auto' ? Number(val) : null,
                }))
              }
            >
              <SelectTrigger>
                <SelectValue placeholder={t('Automatic (middle plan)')} />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  <SelectItem value='auto'>
                    {t('Automatic (middle plan)')}
                  </SelectItem>
                  {plans.map((p) => (
                    <SelectItem key={p.id} value={String(p.id)}>
                      {p.title} (#{p.id})
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
          </div>
        </div>

        <div className='space-y-1.5'>
          <Label>{t('Page subtitle')}</Label>
          <Input
            value={getLocaleText(current.subtitle_i18n, current.subtitle)}
            onChange={(e) => setLocaleTextField('subtitle', e.target.value)}
            placeholder={`${CONTENT_LOCALE_LABELS[activeLocale]}: ${t('Choose the plan that fits your API usage and scale anytime.')}`}
          />
        </div>

        <SettingsSwitchField
          label={t('Show Free Plan card')}
          description={t(
            'Display an optional Free / Pay-as-you-go tier alongside your paid subscription plans.'
          )}
          checked={current.show_free_plan}
          onCheckedChange={(checked) =>
            updateDraft((prev) => ({ ...prev, show_free_plan: checked }))
          }
        />

        {current.show_free_plan && (
          <div className='bg-muted/20 space-y-4 rounded-xl border p-4'>
            <div className='grid grid-cols-1 gap-3 sm:grid-cols-3'>
              <div className='space-y-1.5'>
                <Label>{t('Free plan title')}</Label>
                <Input
                  value={getLocaleText(
                    current.free_plan_title_i18n,
                    current.free_plan_title
                  )}
                  onChange={(e) =>
                    setLocaleTextField('free_plan_title', e.target.value)
                  }
                  placeholder={`${CONTENT_LOCALE_LABELS[activeLocale]}: ${t('Free Plan')}`}
                />
              </div>
              <div className='space-y-1.5'>
                <Label>{t('Price label')}</Label>
                <Input
                  value={current.free_plan_price_label}
                  onChange={(e) =>
                    updateDraft((prev) => ({
                      ...prev,
                      free_plan_price_label: e.target.value,
                    }))
                  }
                  placeholder='$0'
                />
              </div>
              <div className='space-y-1.5'>
                <Label>{t('Button label')}</Label>
                <Input
                  value={getLocaleText(
                    current.free_plan_cta_i18n,
                    current.free_plan_cta
                  )}
                  onChange={(e) =>
                    setLocaleTextField('free_plan_cta', e.target.value)
                  }
                  placeholder={`${CONTENT_LOCALE_LABELS[activeLocale]}: ${t('Get Started')}`}
                />
              </div>
            </div>

            <div className='space-y-1.5'>
              <Label>{t('Free plan subtitle')}</Label>
              <Input
                value={getLocaleText(
                  current.free_plan_subtitle_i18n,
                  current.free_plan_subtitle
                )}
                onChange={(e) =>
                  setLocaleTextField('free_plan_subtitle', e.target.value)
                }
                placeholder={`${CONTENT_LOCALE_LABELS[activeLocale]}: ${t('Get started with pay-as-you-go access and core models.')}`}
              />
            </div>

            <div className='space-y-1.5'>
              <Label>{t('Free plan features (one per line)')}</Label>
              <Textarea
                rows={4}
                value={getFreeFeaturesValue()}
                onChange={(e) => {
                  const rawValue = e.target.value
                  setFreeFeaturesText((prev) => ({
                    ...prev,
                    [activeLocale]: rawValue,
                  }))
                }}
                placeholder={t(
                  'One feature per line, e.g. Pay-as-you-go API access'
                )}
              />
            </div>
          </div>
        )}

        <div className='space-y-3 pt-2'>
          <Label className='text-sm font-medium'>
            {t('Per-plan feature checkmarks (one per line)')}
          </Label>
          {plans.length === 0 ? (
            <p className='text-muted-foreground text-xs'>
              {t(
                'Create at least one subscription plan under Subscriptions to customize its feature bullets here.'
              )}
            </p>
          ) : (
            <div className='space-y-3'>
              {plans.map((p) => {
                const rawVal = getPlanFeaturesValue(p.id)
                const lineCount = splitCleanLines(rawVal).length
                return (
                  <div
                    key={p.id}
                    className='bg-muted/20 space-y-2 rounded-xl border p-3.5'
                  >
                    <div className='flex items-center justify-between gap-2'>
                      <span className='text-sm font-semibold'>
                        {p.title}{' '}
                        <span className='text-muted-foreground font-mono text-xs'>
                          (${Number(p.price_amount || 0).toFixed(2)})
                        </span>
                      </span>
                      <span className='text-muted-foreground inline-flex items-center gap-1 text-xs'>
                        <Check className='size-3.5 text-emerald-500' />
                        {lineCount} {t('items')} ({CONTENT_LOCALE_LABELS[activeLocale]})
                      </span>
                    </div>
                    <Textarea
                      rows={4}
                      value={rawVal}
                      onChange={(e) => {
                        const rawValue = e.target.value
                        const bufKey = `${p.id}:${activeLocale}`
                        setPlanFeaturesText((prev) => ({
                          ...prev,
                          [bufKey]: rawValue,
                        }))
                      }}
                      placeholder={t(
                        'Leave empty to show default plan quota details, or enter one custom feature per line'
                      )}
                    />
                  </div>
                )
              })}
            </div>
          )}
        </div>
      </SettingsSection>
    </div>
  )
}
