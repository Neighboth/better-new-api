import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useId } from 'react'
import { useForm, type UseFormReturn } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'

import { getPaymentGatewayConfigs, savePaymentGatewayConfig } from '../api'
import type { RegisterPaymentGatewaySave } from '../hooks/use-verified-payment-settings-save'
import { paymentCents } from '../lib/payment-validation'
import {
  paymentProviderNames,
  type PaymentGatewayConfig,
  type PaymentGatewayProfile,
} from '../types'

const profileSchema = z.object({
  api_key: z.string(),
  callback_secret: z.string(),
  api_key_set: z.boolean().optional(),
  callback_secret_set: z.boolean().optional(),
  clear_credentials: z.boolean().optional(),
  callback_origin: z.string(),
  api_origin: z.string(),
  checkout_origin: z.string(),
  payout_address: z.string(),
  pay_currency: z.string(),
  outcome_currency: z.string(),
  network: z.string(),
  paygate_provider: z.string(),
  test_case: z.string(),
})
const configSchema = z
  .object({
    provider: z.enum(['paygate', 'nowpayments', 'epayvista', 'cryptonow']),
    enabled: z.boolean(),
    sandbox: z.boolean(),
    minimum_usd: z.string(),
    maximum_usd: z.string(),
    production: profileSchema,
    test: profileSchema,
  })
  .refine(
    (value) => {
      const minimum = paymentCents(value.minimum_usd)
      const maximum = paymentCents(value.maximum_usd)
      return (
        minimum !== null &&
        maximum !== null &&
        maximum >= minimum &&
        maximum <= 500000n
      )
    },
    {
      path: ['minimum_usd'],
      message: 'Enter an exact USD amount within the provider limits',
    }
  )

function GatewayProfileFields(props: {
  form: UseFormReturn<PaymentGatewayConfig>
  environment: 'production' | 'test'
  provider: PaymentGatewayConfig['provider']
}) {
  const { t } = useTranslation()
  const id = useId()
  const profile = props.form.watch(props.environment)
  const fields: {
    key: keyof PaymentGatewayProfile
    label: string
    secret?: boolean
  }[] = [
    { key: 'callback_origin', label: t('Merchant callback origin') },
    ...(props.provider === 'cryptonow'
      ? []
      : [{ key: 'pay_currency' as const, label: t('Payment currency code') }]),
  ]
  if (props.provider === 'paygate') {
    fields.push(
      { key: 'api_origin', label: t('Dedicated PayGate API origin') },
      { key: 'checkout_origin', label: t('Merchant checkout origin') },
      { key: 'payout_address', label: t('Payout wallet address') },
      { key: 'paygate_provider', label: t('PayGate provider ID') }
    )
  } else {
    fields.push(
      {
        key: 'api_key',
        label:
          props.provider === 'cryptonow'
            ? t('Project public key')
            : t('API key'),
        secret: true,
      },
      {
        key: 'callback_secret',
        label:
          props.provider === 'cryptonow'
            ? t('Project private key')
            : t('Webhook secret'),
        secret: true,
      }
    )
  }
  if (props.provider === 'nowpayments') {
    fields.push({ key: 'outcome_currency', label: t('Outcome currency code') })
  }
  if (props.provider === 'epayvista') {
    fields.push({ key: 'network', label: t('Network code') })
  }

  return (
    <div className='space-y-3'>
      {props.provider === 'epayvista' && (
        <p className='text-muted-foreground text-xs'>
          {t(
            'Network and currency are optional. Leave both blank for the hosted checkout defaults (Base / USDC); the buyer can choose another available payment method.'
          )}
        </p>
      )}
      {props.provider === 'paygate' && (
        <p className='text-muted-foreground text-xs'>
          {t(
            'Enter the dedicated endpoint supplied by PayGate as the API origin. PayGate also requires your payout wallet and your own checkout domain or workers.dev address. No API key is needed. Settlement currency: polygon_usdc.'
          )}
        </p>
      )}
      <div className='grid gap-4 sm:grid-cols-2'>
        {fields.map((field) => {
          const saved =
            field.key === 'api_key'
              ? profile.api_key_set
              : profile.callback_secret_set
          return (
            <div key={field.key} className='space-y-1.5'>
              <Label htmlFor={`${id}-${field.key}`}>{field.label}</Label>
              <Input
                id={`${id}-${field.key}`}
                type={field.secret ? 'password' : 'text'}
                autoComplete='off'
                placeholder={
                  field.secret && saved
                    ? t('Saved; leave blank to keep')
                    : undefined
                }
                {...props.form.register(`${props.environment}.${field.key}`)}
              />
            </div>
          )
        })}
      </div>
      {props.provider !== 'paygate' && (
        <label className='flex items-center gap-2 text-sm'>
          <Switch
            checked={profile.clear_credentials ?? false}
            onCheckedChange={(checked) =>
              props.form.setValue(
                `${props.environment}.clear_credentials`,
                checked,
                { shouldDirty: true }
              )
            }
          />
          {t('Clear credentials for this environment')}
        </label>
      )}
      {props.environment === 'test' && props.provider === 'nowpayments' && (
        <div className='space-y-1.5'>
          <Label htmlFor={`${id}-case`}>{t('Sandbox test case')}</Label>
          <Select
            value={profile.test_case}
            onValueChange={(value) =>
              props.form.setValue('test.test_case', value ?? '', {
                shouldDirty: true,
              })
            }
          >
            <SelectTrigger id={`${id}-case`}>
              <SelectValue placeholder={t('Select')} />
            </SelectTrigger>
            <SelectContent>
              {['success', 'common', 'failed', 'partially_paid'].map(
                (value) => (
                  <SelectItem key={value} value={value}>
                    {value}
                  </SelectItem>
                )
              )}
            </SelectContent>
          </Select>
        </div>
      )}
    </div>
  )
}

function GatewayConfigForm(props: {
  config: PaymentGatewayConfig
  disabled?: boolean
  registerSave: RegisterPaymentGatewaySave
}) {
  const { t } = useTranslation()
  const id = useId()
  const client = useQueryClient()
  const form = useForm<PaymentGatewayConfig>({
    resolver: zodResolver(configSchema),
    defaultValues: props.config,
  })
  const mutation = useMutation({
    mutationFn: savePaymentGatewayConfig,
    retry: false,
    onSuccess: async () => {
      const value = structuredClone(form.getValues())
      for (const environment of ['production', 'test'] as const) {
        const profile = value[environment]
        profile.api_key_set =
          !!profile.api_key ||
          (!profile.clear_credentials && profile.api_key_set)
        profile.callback_secret_set =
          !!profile.callback_secret ||
          (!profile.clear_credentials && profile.callback_secret_set)
        profile.api_key = ''
        profile.callback_secret = ''
        profile.clear_credentials = false
      }
      form.reset(value)
      await client.invalidateQueries({ queryKey: ['payments'] })
    },
  })
  const { isDirty } = form.formState
  const save = mutation.mutateAsync
  const registerSave = props.registerSave
  const provider = props.config.provider
  useEffect(
    () =>
      registerSave(provider, {
        isDirty,
        validate: () => form.trigger(),
        save: () => save(form.getValues()),
      }),
    [form, isDirty, provider, registerSave, save]
  )
  const supportsSandbox =
    props.config.provider === 'nowpayments' ||
    props.config.provider === 'epayvista'

  return (
    <section className='space-y-4' data-no-autosubmit='true'>
      <h3 className='text-lg font-medium'>
        {paymentProviderNames[props.config.provider]}
      </h3>
      <fieldset
        disabled={props.disabled || mutation.isPending}
        className='space-y-4'
      >
        {supportsSandbox && (
          <label className='flex items-center gap-2 text-sm'>
            <Switch
              checked={form.watch('sandbox')}
              onCheckedChange={(checked) =>
                form.setValue('sandbox', checked, { shouldDirty: true })
              }
            />
            {t('Use sandbox environment')}
          </label>
        )}
        <div className='grid gap-4 sm:grid-cols-2'>
          <div className='space-y-1.5'>
            <Label htmlFor={`${id}-min`}>{t('Minimum amount (USD)')}</Label>
            <Input
              id={`${id}-min`}
              inputMode='decimal'
              {...form.register('minimum_usd')}
            />
          </div>
          <div className='space-y-1.5'>
            <Label htmlFor={`${id}-max`}>{t('Maximum amount (USD)')}</Label>
            <Input
              id={`${id}-max`}
              inputMode='decimal'
              {...form.register('maximum_usd')}
            />
          </div>
        </div>
        <Tabs defaultValue='production'>
          <TabsList>
            <TabsTrigger value='production'>
              {t('Production credentials')}
            </TabsTrigger>
            {supportsSandbox && (
              <TabsTrigger value='test'>{t('Sandbox credentials')}</TabsTrigger>
            )}
          </TabsList>
          <TabsContent value='production'>
            <GatewayProfileFields
              form={form}
              provider={props.config.provider}
              environment='production'
            />
          </TabsContent>
          {supportsSandbox && (
            <TabsContent value='test'>
              <GatewayProfileFields
                form={form}
                provider={props.config.provider}
                environment='test'
              />
            </TabsContent>
          )}
        </Tabs>
        {props.config.provider === 'epayvista' && (
          <p className='text-muted-foreground text-xs'>
            {t(
              'Register the matching HTTPS callback URL in the ePayVista merchant portal for each environment.'
            )}
          </p>
        )}
        <a
          className='text-primary text-xs underline'
          href={
            {
              paygate: 'https://paygate.to/docs/payment-gateway-api/',
              epayvista: 'https://pay.epayvista.com/sandbox',
              cryptonow: 'https://cryptnow.io/en/docs-v2/webhooks',
              nowpayments:
                'https://documenter.getpostman.com/view/7907941/2s93JusNJt',
            }[props.config.provider]
          }
          target='_blank'
          rel='noreferrer'
        >
          {t('Official API documentation')}
        </a>
        {props.config.provider === 'nowpayments' && (
          <p className='text-muted-foreground text-xs'>
            {t(
              'NOWPayments warns that its sandbox is not actively synchronized with production. Verify production interoperability separately.'
            )}
          </p>
        )}
        {props.config.provider === 'cryptonow' && (
          <p className='text-muted-foreground text-xs break-all'>{`${form.watch('production.callback_origin').replace(/\/$/, '')}/api/payments/webhook/cryptonow/production`}</p>
        )}
        {supportsSandbox && (
          <p className='text-muted-foreground text-xs'>
            {t(
              'Use separate production and sandbox credentials. Provider minimums are checked again when an order is created.'
            )}
          </p>
        )}
        {form.formState.errors.minimum_usd && (
          <p role='alert'>
            {t('Enter an exact USD amount within the provider limits')}
          </p>
        )}
        {mutation.isError && (
          <p role='alert'>
            {t(
              'Payment settings could not be saved. Check the provider configuration.'
            )}
          </p>
        )}
        {mutation.isSuccess && (
          <p role='status'>{t('Payment settings saved')}</p>
        )}
      </fieldset>
    </section>
  )
}

export function VerifiedPaymentSettings(props: {
  disabled?: boolean
  provider?: PaymentGatewayConfig['provider']
  registerSave: RegisterPaymentGatewaySave
}) {
  const { t } = useTranslation()
  const query = useQuery({
    queryKey: ['payments', 'config'],
    queryFn: getPaymentGatewayConfigs,
    retry: false,
  })
  return (
    <div className='space-y-4'>
      {query.isPending && (
        <p role='status'>{t('Loading payment providers...')}</p>
      )}
      {query.isError && (
        <div role='alert'>
          {t('Payment providers could not be loaded')}{' '}
          <Button type='button' onClick={() => void query.refetch()}>
            {t('Retry')}
          </Button>
        </div>
      )}
      {query.data
        ?.filter(
          (config) => !props.provider || config.provider === props.provider
        )
        .map((config) => (
          <GatewayConfigForm
            key={config.provider}
            config={config}
            disabled={props.disabled}
            registerSave={props.registerSave}
          />
        ))}
    </div>
  )
}
