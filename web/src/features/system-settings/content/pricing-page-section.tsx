import { useQuery } from '@tanstack/react-query'
import { Check, Save } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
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
  parsePricingPageConfig,
  type PricingPageConfig,
} from '@/lib/console-content-config'

import { SettingsSwitchField } from '../components/settings-form-layout'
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

export function PricingPageSection({ config }: PricingPageSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const parsed = useMemo(() => parsePricingPageConfig(config), [config])
  const [draft, setDraft] = useState<PricingPageConfig | null>(null)

  const current = draft ?? parsed
  const hasUnsaved = draft !== null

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

  const handleSave = async () => {
    try {
      await updateOption.mutateAsync({
        key: 'console_setting.pricing_page_config',
        value: JSON.stringify(current),
      })
      setDraft(null)
      toast.success(t('Setting saved'))
    } catch {
      toast.error(t('Failed to save setting'))
    }
  }

  return (
    <div className='space-y-6'>
      <SettingsSection
        title={t('Subscriptions Pricing Page')}
        description={t(
          'Customize the public /plans page, optional Free Plan card, and per-plan feature checkmarks shown on both /plans and Wallet.'
        )}
        actions={
          <Button
            size='sm'
            onClick={handleSave}
            disabled={!hasUnsaved || updateOption.isPending}
          >
            <Save className='mr-1.5 size-4' />
            {t('Save')}
          </Button>
        }
      >
        <div className='grid grid-cols-1 gap-4 sm:grid-cols-2'>
          <div className='space-y-1.5'>
            <Label>{t('Page headline')}</Label>
            <Input
              value={current.headline}
              onChange={(e) =>
                updateDraft((prev) => ({ ...prev, headline: e.target.value }))
              }
              placeholder={t('Simple, transparent pricing')}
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
                <SelectValue placeholder={t('Automatic (first plan)')} />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  <SelectItem value='auto'>
                    {t('Automatic (first plan)')}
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
            value={current.subtitle}
            onChange={(e) =>
              updateDraft((prev) => ({ ...prev, subtitle: e.target.value }))
            }
            placeholder={t(
              'Choose the plan that fits your API usage and scale anytime.'
            )}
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
                  value={current.free_plan_title}
                  onChange={(e) =>
                    updateDraft((prev) => ({
                      ...prev,
                      free_plan_title: e.target.value,
                    }))
                  }
                  placeholder={t('Free Plan')}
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
                  value={current.free_plan_cta}
                  onChange={(e) =>
                    updateDraft((prev) => ({
                      ...prev,
                      free_plan_cta: e.target.value,
                    }))
                  }
                  placeholder={t('Get Started')}
                />
              </div>
            </div>

            <div className='space-y-1.5'>
              <Label>{t('Free plan subtitle')}</Label>
              <Input
                value={current.free_plan_subtitle}
                onChange={(e) =>
                  updateDraft((prev) => ({
                    ...prev,
                    free_plan_subtitle: e.target.value,
                  }))
                }
                placeholder={t(
                  'Get started with pay-as-you-go access and core models.'
                )}
              />
            </div>

            <div className='space-y-1.5'>
              <Label>{t('Free plan features (one per line)')}</Label>
              <Textarea
                rows={4}
                value={current.free_plan_features.join('\n')}
                onChange={(e) =>
                  updateDraft((prev) => ({
                    ...prev,
                    free_plan_features: e.target.value
                      .split('\n')
                      .map((line) => line.trim())
                      .filter(Boolean),
                  }))
                }
                placeholder={t(
                  'Pay-as-you-go API access\nAccess to standard models and playground'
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
                const lines = current.plan_features[String(p.id)] ?? []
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
                        <Check className='size-3.5 text-sky-500' />
                        {lines.length} {t('items')}
                      </span>
                    </div>
                    <Textarea
                      rows={3}
                      value={lines.join('\n')}
                      onChange={(e) => {
                        const nextLines = e.target.value
                          .split('\n')
                          .map((line) => line.trim())
                          .filter(Boolean)
                        updateDraft((prev) => ({
                          ...prev,
                          plan_features: {
                            ...prev.plan_features,
                            [String(p.id)]: nextLines,
                          },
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
