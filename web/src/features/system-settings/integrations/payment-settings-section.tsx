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
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Code2, Eye, Plus, ShieldAlert, Trash2 } from 'lucide-react'
import * as React from 'react'
import { useForm, type Resolver } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as z from 'zod'

import { JsonCodeEditor } from '@/components/json-code-editor'
import { RiskAcknowledgementDialog } from '@/components/risk-acknowledgement-dialog'
import {
  Alert,
  AlertAction,
  AlertDescription,
  AlertTitle,
} from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { VerifiedPaymentSettings } from '@/features/payments/components/verified-payment-settings'
import { useVerifiedPaymentSettingsSave } from '@/features/payments/hooks/use-verified-payment-settings-save'
import { cn } from '@/lib/utils'

import { confirmPaymentCompliance } from '../api'
import {
  SettingsForm,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'
import { safeNumberFieldProps } from '../utils/numeric-field'
import { AdminCryptoDepositsTable } from './admin-crypto-deposits-table'
import { AmountDiscountVisualEditor } from './amount-discount-visual-editor'
import { AmountOptionsVisualEditor } from './amount-options-visual-editor'
import { CreemProductsVisualEditor } from './creem-products-visual-editor'
import { CryptoWalletsVisualEditor } from './crypto-wallets-visual-editor'
import { PaymentMethodsVisualEditor } from './payment-methods-visual-editor'
import {
  formatJsonForEditor,
  getJsonError,
  normalizeJsonForComparison,
  removeTrailingSlash,
} from './utils'
import { saveWaffoPancakeConfig } from './waffo-pancake-api'
import {
  WaffoPancakeSettingsSection,
  type WaffoPancakeBinding,
  type WaffoPancakeSettingsValues,
} from './waffo-pancake-settings-section'
import {
  type PayMethod,
  WaffoSettingsSection,
  type WaffoSettingsValues,
} from './waffo-settings-section'

function isHttpOriginUrl(value: string) {
  const trimmed = value.trim()
  if (!trimmed) return true

  try {
    const url = new URL(trimmed)
    const isHttpProtocol = url.protocol === 'http:' || url.protocol === 'https:'
    const hasNoPath = url.pathname === '' || url.pathname === '/'
    return isHttpProtocol && hasNoPath && !url.search && !url.hash
  } catch {
    return false
  }
}

const paymentSchema = z.object({
  PayAddress: z.string().refine((value) => {
    const trimmed = value.trim()
    if (!trimmed) return true
    return /^https?:\/\//.test(trimmed)
  }, 'Provide a valid callback URL starting with http:// or https://'),
  EpayId: z.string(),
  EpayKey: z.string(),
  EpayProviders: z.string().optional(),
  Price: z.coerce.number().min(0),
  MinTopUp: z.coerce.number().min(0),
  CustomCallbackAddress: z
    .string()
    .refine(
      isHttpOriginUrl,
      'Enter only a top-level callback domain, for example https://api.example.com, without any path.'
    ),
  PayMethods: z.string().superRefine((value, ctx) => {
    const error = getJsonError(value)
    if (error) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: error,
      })
    }
  }),
  AmountOptions: z.string().superRefine((value, ctx) => {
    const error = getJsonError(value, (parsed) => Array.isArray(parsed))
    if (error) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: error,
      })
    }
  }),
  AmountDiscount: z.string().superRefine((value, ctx) => {
    const error = getJsonError(
      value,
      (parsed) =>
        !!parsed && typeof parsed === 'object' && !Array.isArray(parsed)
    )
    if (error) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: error,
      })
    }
  }),
  StripeApiSecret: z.string(),
  StripeWebhookSecret: z.string(),
  StripePriceId: z.string(),
  StripeUnitPrice: z.coerce.number().min(0),
  StripeMinTopUp: z.coerce.number().min(0),
  StripePromotionCodesEnabled: z.boolean(),
  CreemApiKey: z.string(),
  CreemWebhookSecret: z.string(),
  CreemTestMode: z.boolean(),
  CreemProducts: z.string().superRefine((value, ctx) => {
    const error = getJsonError(value, (parsed) => Array.isArray(parsed))
    if (error) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: error,
      })
    }
  }),
  WaffoApiKey: z.string(),
  WaffoPrivateKey: z.string(),
  WaffoPublicCert: z.string(),
  WaffoSandboxPublicCert: z.string(),
  WaffoSandboxApiKey: z.string(),
  WaffoSandboxPrivateKey: z.string(),
  WaffoSandbox: z.boolean(),
  WaffoMerchantId: z.string(),
  WaffoCurrency: z.string(),
  WaffoUnitPrice: z.coerce.number().min(0),
  WaffoMinTopUp: z.coerce.number().min(1),
  WaffoNotifyUrl: z.string(),
  WaffoReturnUrl: z.string(),
  WaffoPancakeMerchantID: z.string(),
  WaffoPancakePrivateKey: z.string(),
  WaffoPancakeReturnURL: z.string(),
  ShopierApiKey: z.string(),
  ShopierApiSecret: z.string(),
  ShopierWebsiteIndex: z.string(),
  PayTRMerchantId: z.string(),
  PayTRMerchantKey: z.string(),
  PayTRMerchantSalt: z.string(),
  PayTRTestMode: z.boolean(),
  PayPalClientId: z.string(),
  PayPalClientSecret: z.string(),
  PayPalMode: z.string(),
  IyzicoApiKey: z.string(),
  IyzicoSecretKey: z.string(),
  IyzicoBaseUrl: z.string(),
  ShopifyStoreDomain: z.string(),
  ShopifyAccessToken: z.string(),
  ShopifyWebhookSecret: z.string(),
  DirectLinkUrl: z.string(),
  DirectLinkDescription: z.string(),
  DirectLinkMinTopup: z.coerce.number().min(0),
  DirectLinkProviders: z.string().optional(),
  CryptoWallets: z.string(),
  CryptoInstructions: z.string(),
  CryptoMinTopup: z.coerce.number().min(0),
})

type PaymentFormValues = z.infer<typeof paymentSchema>
type WaffoFormFieldValues = Omit<WaffoSettingsValues, 'WaffoPayMethods'>
type PaymentBaseFormValues = Omit<
  PaymentFormValues,
  keyof WaffoFormFieldValues | keyof WaffoPancakeSettingsValues
>

const CURRENT_COMPLIANCE_TERMS_VERSION = 'v1'
const paymentTabContentClassName = 'mt-6 min-w-0'

const RESERVED_EPAY_SLUGS = new Set([
  'epay',
  'stripe',
  'waffo',
  'waffo-pancake',
  'waffo_pancake',
  'direct',
  'direct-link',
  'direct_link',
  'crypto',
  'shopier',
  'paytr',
  'paypal',
  'iyzico',
  'shopify',
  'creem',
  'balance',
  'redemption',
])

type PaymentComplianceDefaults = {
  confirmed: boolean
  termsVersion: string
  confirmedAt: number
  confirmedBy: number
}

type PaymentSettingsSectionProps = {
  defaultValues: PaymentBaseFormValues
  waffoDefaultValues: WaffoSettingsValues
  waffoPancakeDefaultValues: WaffoPancakeSettingsValues
  waffoPancakeProvisionedStoreID?: string
  waffoPancakeProvisionedProductID?: string
  complianceDefaults: PaymentComplianceDefaults
}

function parseWaffoPayMethods(value: string): PayMethod[] {
  try {
    const parsed = JSON.parse(value || '[]')
    return Array.isArray(parsed) ? parsed : []
  } catch {
    return []
  }
}

export function PaymentSettingsSection({
  defaultValues,
  waffoDefaultValues,
  waffoPancakeDefaultValues,
  waffoPancakeProvisionedStoreID,
  waffoPancakeProvisionedProductID,
  complianceDefaults,
}: PaymentSettingsSectionProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const updateOption = useUpdateOption()
  const verifiedPaymentSettings = useVerifiedPaymentSettingsSave()
  const initialFormValues = React.useMemo<PaymentFormValues>(
    () => ({
      ...defaultValues,
      ...waffoDefaultValues,
      ...waffoPancakeDefaultValues,
    }),
    [defaultValues, waffoDefaultValues, waffoPancakeDefaultValues]
  )
  const initialRef = React.useRef(initialFormValues)
  const defaultsSignature = React.useMemo(
    () => JSON.stringify(initialFormValues),
    [initialFormValues]
  )

  const [payMethodsVisualMode, setPayMethodsVisualMode] = React.useState(true)
  const [amountOptionsVisualMode, setAmountOptionsVisualMode] =
    React.useState(true)
  const [amountDiscountVisualMode, setAmountDiscountVisualMode] =
    React.useState(true)
  const [creemProductsVisualMode, setCreemProductsVisualMode] =
    React.useState(true)
  const [showComplianceDialog, setShowComplianceDialog] = React.useState(false)
  const [waffoPayMethods, setWaffoPayMethods] = React.useState<PayMethod[]>(
    () => parseWaffoPayMethods(waffoDefaultValues.WaffoPayMethods)
  )
  const [waffoPancakeSelection, setWaffoPancakeSelection] =
    React.useState<WaffoPancakeBinding>({
      storeID: waffoPancakeProvisionedStoreID ?? '',
      productID: waffoPancakeProvisionedProductID ?? '',
    })
  const [waffoPancakeSavedBinding, setWaffoPancakeSavedBinding] =
    React.useState<WaffoPancakeBinding>({
      storeID: waffoPancakeProvisionedStoreID ?? '',
      productID: waffoPancakeProvisionedProductID ?? '',
    })

  React.useEffect(() => {
    setWaffoPayMethods(parseWaffoPayMethods(waffoDefaultValues.WaffoPayMethods))
  }, [waffoDefaultValues.WaffoPayMethods])

  React.useEffect(() => {
    const nextBinding = {
      storeID: waffoPancakeProvisionedStoreID ?? '',
      productID: waffoPancakeProvisionedProductID ?? '',
    }
    setWaffoPancakeSelection(nextBinding)
    setWaffoPancakeSavedBinding(nextBinding)
  }, [waffoPancakeProvisionedProductID, waffoPancakeProvisionedStoreID])

  const complianceStatements = React.useMemo(
    () => [
      t(
        'You have legally obtained authorization for the connected model APIs, accounts, keys, and quotas.'
      ),
      t(
        'You commit to using upstream APIs, accounts, keys, quotas, and service capabilities only within the scope of lawful authorization obtained from upstream service providers, model service providers, or relevant rights holders, and will not conduct unauthorized resale, trafficking, distribution, or other non-compliant commercialization.'
      ),
      t(
        'If you provide generative AI services to the public in mainland China, you will fulfill legal obligations including filing, security assessment, content safety, complaint handling, generated content labeling, log retention, and personal information protection.'
      ),
      t(
        'You commit not to use this system to implement, assist with, or indirectly implement acts that violate applicable laws and regulations, regulatory requirements, platform rules, public interests, or the lawful rights and interests of third parties.'
      ),
      t(
        'You understand and independently bear legal responsibility arising from deployment, operation, and charging behavior.'
      ),
      t(
        'You understand this compliance reminder is only for risk notice and does not constitute legal advice, a compliance review conclusion, or a guarantee of the legality of your use of this system; you should consult professional legal or compliance advisors based on your actual business scenario.'
      ),
    ],
    [t]
  )

  const complianceRequiredText = t(
    'I have read and understood the above compliance reminder, acknowledge the related legal risks, and confirm that I bear legal responsibility arising from deployment, operation, and charging behavior.'
  )
  const complianceRequiredTextParts = React.useMemo(
    () => [
      {
        type: 'input' as const,
        text: t('I have read and understood the above compliance reminder'),
      },
      { type: 'static' as const, text: t('，') },
      {
        type: 'input' as const,
        text: t('acknowledge the related legal risks'),
      },
      { type: 'static' as const, text: t('，and ') },
      {
        type: 'input' as const,
        text: t(
          'confirm that I bear legal responsibility arising from deployment'
        ),
      },
      { type: 'static' as const, text: t('、') },
      {
        type: 'input' as const,
        text: t('operation and charging behavior'),
      },
    ],
    [t]
  )

  const complianceConfirmed =
    complianceDefaults.confirmed &&
    complianceDefaults.termsVersion === CURRENT_COMPLIANCE_TERMS_VERSION

  const confirmComplianceMutation = useMutation({
    mutationFn: confirmPaymentCompliance,
    onSuccess: (data) => {
      if (data.success) {
        toast.success(t('Compliance confirmed successfully'))
        setShowComplianceDialog(false)
        queryClient.invalidateQueries({ queryKey: ['system-options'] })
      } else {
        toast.error(data.message || t('Failed to confirm compliance'))
      }
    },
    onError: (error: Error) => {
      toast.error(error.message || t('Failed to confirm compliance'))
    },
  })

  const form = useForm<PaymentFormValues>({
    resolver: zodResolver(paymentSchema) as Resolver<PaymentFormValues>,
    mode: 'onChange', // Enable real-time validation
    defaultValues: {
      ...initialFormValues,
      PayMethods: formatJsonForEditor(initialFormValues.PayMethods),
      AmountOptions: formatJsonForEditor(initialFormValues.AmountOptions),
      AmountDiscount: formatJsonForEditor(initialFormValues.AmountDiscount),
      CreemProducts: formatJsonForEditor(initialFormValues.CreemProducts),
    },
  })

  const { isSubmitting } = form.formState

  const setPaymentValue = React.useCallback(
    (
      key: keyof PaymentFormValues,
      value: PaymentFormValues[keyof PaymentFormValues]
    ) => {
      form.setValue(
        key as Parameters<typeof form.setValue>[0],
        value as Parameters<typeof form.setValue>[1],
        {
          shouldDirty: true,
          shouldValidate: true,
        }
      )
    },
    [form]
  )

  const setWaffoValue = React.useCallback(
    <K extends keyof WaffoFormFieldValues>(
      key: K,
      value: WaffoFormFieldValues[K]
    ) => {
      setPaymentValue(
        key as keyof PaymentFormValues,
        value as PaymentFormValues[keyof PaymentFormValues]
      )
    },
    [setPaymentValue]
  )

  const setWaffoPancakeValue = React.useCallback(
    <K extends keyof WaffoPancakeSettingsValues>(
      key: K,
      value: WaffoPancakeSettingsValues[K]
    ) => {
      setPaymentValue(
        key as keyof PaymentFormValues,
        value as PaymentFormValues[keyof PaymentFormValues]
      )
    },
    [setPaymentValue]
  )

  React.useEffect(() => {
    const parsedDefaults = JSON.parse(defaultsSignature) as PaymentFormValues
    initialRef.current = parsedDefaults
    form.reset({
      ...parsedDefaults,
      PayMethods: formatJsonForEditor(parsedDefaults.PayMethods),
      AmountOptions: formatJsonForEditor(parsedDefaults.AmountOptions),
      AmountDiscount: formatJsonForEditor(parsedDefaults.AmountDiscount),
      CreemProducts: formatJsonForEditor(parsedDefaults.CreemProducts),
    })
  }, [defaultsSignature, form])

  const rawEpayProviders = form.watch('EpayProviders')
  const epayProvidersList = React.useMemo<
    {
      id: string
      name?: string
      pay_address: string
      partner_id: string
      key: string
    }[]
  >(() => {
    try {
      const parsed = JSON.parse(rawEpayProviders || '[]')
      return Array.isArray(parsed) ? parsed : []
    } catch {
      return []
    }
  }, [rawEpayProviders])

  const handleAddEpayProvider = React.useCallback(() => {
    const next = [
      ...epayProvidersList,
      {
        id: `epay-${Date.now().toString(36)}`,
        pay_address: '',
        partner_id: '',
        key: '',
      },
    ]
    form.setValue('EpayProviders', JSON.stringify(next), {
      shouldDirty: true,
      shouldValidate: true,
    })
  }, [epayProvidersList, form])

  const handleRemoveEpayProvider = React.useCallback(
    (index: number) => {
      const next = epayProvidersList.filter((_, i) => i !== index)
      form.setValue('EpayProviders', JSON.stringify(next), {
        shouldDirty: true,
        shouldValidate: true,
      })
    },
    [epayProvidersList, form]
  )

  const handleUpdateEpayProvider = React.useCallback(
    (index: number, field: string, value: string) => {
      const next = epayProvidersList.map((p, i) =>
        i === index ? { ...p, [field]: value } : p
      )
      form.setValue('EpayProviders', JSON.stringify(next), {
        shouldDirty: true,
        shouldValidate: true,
      })
    },
    [epayProvidersList, form]
  )

  const rawDirectLinkProviders = form.watch('DirectLinkProviders')
  const directLinkProvidersList = React.useMemo<
    { id: string; url: string; min_topup?: number; description?: string }[]
  >(() => {
    try {
      const parsed = JSON.parse(rawDirectLinkProviders || '[]')
      return Array.isArray(parsed) ? parsed : []
    } catch {
      return []
    }
  }, [rawDirectLinkProviders])

  const handleAddDirectLinkProvider = React.useCallback(() => {
    const next = [
      ...directLinkProvidersList,
      {
        id: `direct-${Date.now().toString(36)}`,
        url: '',
        min_topup: 1,
        description: '',
      },
    ]
    form.setValue('DirectLinkProviders', JSON.stringify(next), {
      shouldDirty: true,
      shouldValidate: true,
    })
  }, [directLinkProvidersList, form])

  const handleRemoveDirectLinkProvider = React.useCallback(
    (index: number) => {
      const next = directLinkProvidersList.filter((_, i) => i !== index)
      form.setValue('DirectLinkProviders', JSON.stringify(next), {
        shouldDirty: true,
        shouldValidate: true,
      })
    },
    [directLinkProvidersList, form]
  )

  const handleUpdateDirectLinkProvider = React.useCallback(
    (index: number, field: string, value: string | number) => {
      const next = directLinkProvidersList.map((p, i) =>
        i === index ? { ...p, [field]: value } : p
      )
      form.setValue('DirectLinkProviders', JSON.stringify(next), {
        shouldDirty: true,
        shouldValidate: true,
      })
    },
    [directLinkProvidersList, form]
  )

  const getDirectLinkSlugError = React.useCallback(
    (index: number, id: string): string | null => {
      const cleanId = (id || '').trim().toLowerCase()
      if (!cleanId) {
        return t('Slug / ID cannot be empty')
      }
      if (RESERVED_EPAY_SLUGS.has(cleanId)) {
        return t(
          'This slug ("{{slug}}") is reserved and cannot be used (belongs to primary provider or system methods).',
          { slug: id }
        )
      }
      const duplicateIndex = directLinkProvidersList.findIndex(
        (p, i) => i !== index && (p.id || '').trim().toLowerCase() === cleanId
      )
      if (duplicateIndex !== -1) {
        return t(
          'This slug ("{{slug}}") is already in use by another provider.',
          {
            slug: id,
          }
        )
      }
      return null
    },
    [directLinkProvidersList, t]
  )

  const getEpaySlugError = React.useCallback(
    (index: number, id: string): string | null => {
      const cleanId = (id || '').trim().toLowerCase()
      if (!cleanId) {
        return t('Slug / ID cannot be empty')
      }
      if (RESERVED_EPAY_SLUGS.has(cleanId)) {
        return t(
          'This slug ("{{slug}}") is reserved and cannot be used (belongs to primary provider or system methods).',
          { slug: id }
        )
      }
      const duplicateIndex = epayProvidersList.findIndex(
        (p, i) => i !== index && (p.id || '').trim().toLowerCase() === cleanId
      )
      if (duplicateIndex !== -1) {
        return t(
          'This slug ("{{slug}}") is already in use by another provider.',
          {
            slug: id,
          }
        )
      }
      return null
    },
    [epayProvidersList, t]
  )

  const onSubmit = async (values: PaymentFormValues) => {
    for (let i = 0; i < epayProvidersList.length; i++) {
      const err = getEpaySlugError(i, epayProvidersList[i].id || '')
      if (err) {
        toast.error(err)
        return
      }
    }
    for (let i = 0; i < directLinkProvidersList.length; i++) {
      const err = getDirectLinkSlugError(i, directLinkProvidersList[i].id || '')
      if (err) {
        toast.error(err)
        return
      }
    }

    const sanitized = {
      PayAddress: removeTrailingSlash(values.PayAddress),
      EpayId: values.EpayId.trim(),
      EpayKey: values.EpayKey.trim(),
      EpayProviders: (values.EpayProviders || '').trim(),
      Price: values.Price,
      MinTopUp: values.MinTopUp,
      CustomCallbackAddress: removeTrailingSlash(values.CustomCallbackAddress),
      PayMethods: values.PayMethods.trim(),
      AmountOptions: values.AmountOptions.trim(),
      AmountDiscount: values.AmountDiscount.trim(),
      StripeApiSecret: values.StripeApiSecret.trim(),
      StripeWebhookSecret: values.StripeWebhookSecret.trim(),
      StripePriceId: values.StripePriceId.trim(),
      StripeUnitPrice: values.StripeUnitPrice,
      StripeMinTopUp: values.StripeMinTopUp,
      StripePromotionCodesEnabled: values.StripePromotionCodesEnabled,
      CreemApiKey: values.CreemApiKey.trim(),
      CreemWebhookSecret: values.CreemWebhookSecret.trim(),
      CreemTestMode: values.CreemTestMode,
      CreemProducts: values.CreemProducts.trim(),
      WaffoSandbox: values.WaffoSandbox,
      WaffoMerchantId: values.WaffoMerchantId.trim(),
      WaffoCurrency: values.WaffoCurrency.trim() || 'USD',
      WaffoUnitPrice: values.WaffoUnitPrice,
      WaffoMinTopUp: values.WaffoMinTopUp,
      WaffoNotifyUrl: values.WaffoNotifyUrl.trim(),
      WaffoReturnUrl: values.WaffoReturnUrl.trim(),
      WaffoPublicCert: values.WaffoPublicCert.trim(),
      WaffoSandboxPublicCert: values.WaffoSandboxPublicCert.trim(),
      WaffoApiKey: values.WaffoApiKey.trim(),
      WaffoPrivateKey: values.WaffoPrivateKey.trim(),
      WaffoSandboxApiKey: values.WaffoSandboxApiKey.trim(),
      WaffoSandboxPrivateKey: values.WaffoSandboxPrivateKey.trim(),
      WaffoPayMethods: JSON.stringify(waffoPayMethods),
      WaffoPancakeMerchantID: values.WaffoPancakeMerchantID.trim(),
      WaffoPancakePrivateKey: values.WaffoPancakePrivateKey.trim(),
      WaffoPancakeReturnURL: removeTrailingSlash(
        values.WaffoPancakeReturnURL.trim()
      ),
      ShopierApiKey: values.ShopierApiKey.trim(),
      ShopierApiSecret: values.ShopierApiSecret.trim(),
      ShopierWebsiteIndex: values.ShopierWebsiteIndex.trim(),
      PayTRMerchantId: values.PayTRMerchantId.trim(),
      PayTRMerchantKey: values.PayTRMerchantKey.trim(),
      PayTRMerchantSalt: values.PayTRMerchantSalt.trim(),
      PayTRTestMode: values.PayTRTestMode,
      PayPalClientId: values.PayPalClientId.trim(),
      PayPalClientSecret: values.PayPalClientSecret.trim(),
      PayPalMode: values.PayPalMode.trim(),
      IyzicoApiKey: values.IyzicoApiKey.trim(),
      IyzicoSecretKey: values.IyzicoSecretKey.trim(),
      IyzicoBaseUrl: values.IyzicoBaseUrl.trim(),
      ShopifyStoreDomain: values.ShopifyStoreDomain.trim(),
      ShopifyAccessToken: values.ShopifyAccessToken.trim(),
      ShopifyWebhookSecret: values.ShopifyWebhookSecret.trim(),
      DirectLinkUrl: removeTrailingSlash(values.DirectLinkUrl?.trim() || ''),
      DirectLinkDescription: (values.DirectLinkDescription || '').trim(),
      DirectLinkMinTopup: values.DirectLinkMinTopup || 1,
      DirectLinkProviders: (values.DirectLinkProviders || '').trim(),
      CryptoWallets: (values.CryptoWallets || '[]').trim(),
      CryptoInstructions: (values.CryptoInstructions || '').trim(),
      CryptoMinTopup: values.CryptoMinTopup || 1,
    }

    const initial = {
      PayAddress: removeTrailingSlash(initialRef.current.PayAddress),
      EpayId: initialRef.current.EpayId.trim(),
      EpayKey: initialRef.current.EpayKey.trim(),
      EpayProviders: (initialRef.current.EpayProviders || '').trim(),
      Price: initialRef.current.Price,
      MinTopUp: initialRef.current.MinTopUp,
      CustomCallbackAddress: removeTrailingSlash(
        initialRef.current.CustomCallbackAddress
      ),
      PayMethods: initialRef.current.PayMethods.trim(),
      AmountOptions: initialRef.current.AmountOptions.trim(),
      AmountDiscount: initialRef.current.AmountDiscount.trim(),
      StripeApiSecret: initialRef.current.StripeApiSecret.trim(),
      StripeWebhookSecret: initialRef.current.StripeWebhookSecret.trim(),
      StripePriceId: initialRef.current.StripePriceId.trim(),
      StripeUnitPrice: initialRef.current.StripeUnitPrice,
      StripeMinTopUp: initialRef.current.StripeMinTopUp,
      StripePromotionCodesEnabled:
        initialRef.current.StripePromotionCodesEnabled,
      CreemApiKey: initialRef.current.CreemApiKey.trim(),
      CreemWebhookSecret: initialRef.current.CreemWebhookSecret.trim(),
      CreemTestMode: initialRef.current.CreemTestMode,
      CreemProducts: initialRef.current.CreemProducts.trim(),
      WaffoSandbox: initialRef.current.WaffoSandbox,
      WaffoMerchantId: initialRef.current.WaffoMerchantId.trim(),
      WaffoCurrency: initialRef.current.WaffoCurrency.trim() || 'USD',
      WaffoUnitPrice: initialRef.current.WaffoUnitPrice,
      WaffoMinTopUp: initialRef.current.WaffoMinTopUp,
      WaffoNotifyUrl: initialRef.current.WaffoNotifyUrl.trim(),
      WaffoReturnUrl: initialRef.current.WaffoReturnUrl.trim(),
      WaffoPublicCert: initialRef.current.WaffoPublicCert.trim(),
      WaffoSandboxPublicCert: initialRef.current.WaffoSandboxPublicCert.trim(),
      WaffoApiKey: initialRef.current.WaffoApiKey.trim(),
      WaffoPrivateKey: initialRef.current.WaffoPrivateKey.trim(),
      WaffoSandboxApiKey: initialRef.current.WaffoSandboxApiKey.trim(),
      WaffoSandboxPrivateKey: initialRef.current.WaffoSandboxPrivateKey.trim(),
      WaffoPayMethods: JSON.stringify(
        parseWaffoPayMethods(waffoDefaultValues.WaffoPayMethods)
      ),
      WaffoPancakeMerchantID: initialRef.current.WaffoPancakeMerchantID.trim(),
      WaffoPancakePrivateKey: initialRef.current.WaffoPancakePrivateKey.trim(),
      WaffoPancakeReturnURL: removeTrailingSlash(
        initialRef.current.WaffoPancakeReturnURL.trim()
      ),
      ShopierApiKey: (initialRef.current.ShopierApiKey || '').trim(),
      ShopierApiSecret: (initialRef.current.ShopierApiSecret || '').trim(),
      ShopierWebsiteIndex: (
        initialRef.current.ShopierWebsiteIndex || ''
      ).trim(),
      PayTRMerchantId: (initialRef.current.PayTRMerchantId || '').trim(),
      PayTRMerchantKey: (initialRef.current.PayTRMerchantKey || '').trim(),
      PayTRMerchantSalt: (initialRef.current.PayTRMerchantSalt || '').trim(),
      PayTRTestMode: Boolean(initialRef.current.PayTRTestMode),
      PayPalClientId: (initialRef.current.PayPalClientId || '').trim(),
      PayPalClientSecret: (initialRef.current.PayPalClientSecret || '').trim(),
      PayPalMode: (initialRef.current.PayPalMode || 'sandbox').trim(),
      IyzicoApiKey: (initialRef.current.IyzicoApiKey || '').trim(),
      IyzicoSecretKey: (initialRef.current.IyzicoSecretKey || '').trim(),
      IyzicoBaseUrl: (
        initialRef.current.IyzicoBaseUrl || 'https://sandbox-api.iyzipay.com'
      ).trim(),
      ShopifyStoreDomain: (initialRef.current.ShopifyStoreDomain || '').trim(),
      ShopifyAccessToken: (initialRef.current.ShopifyAccessToken || '').trim(),
      ShopifyWebhookSecret: (
        initialRef.current.ShopifyWebhookSecret || ''
      ).trim(),
      DirectLinkUrl: removeTrailingSlash(
        initialRef.current.DirectLinkUrl?.trim() || ''
      ),
      DirectLinkDescription: (
        initialRef.current.DirectLinkDescription || ''
      ).trim(),
      DirectLinkMinTopup: initialRef.current.DirectLinkMinTopup || 1,
      DirectLinkProviders: (
        initialRef.current.DirectLinkProviders || ''
      ).trim(),
      CryptoWallets: (initialRef.current.CryptoWallets || '[]').trim(),
      CryptoInstructions: (initialRef.current.CryptoInstructions || '').trim(),
      CryptoMinTopup: initialRef.current.CryptoMinTopup || 1,
    }

    const updates: Array<{ key: string; value: string | number | boolean }> = []

    if (sanitized.PayAddress !== initial.PayAddress) {
      updates.push({ key: 'PayAddress', value: sanitized.PayAddress })
    }

    if (sanitized.EpayId !== initial.EpayId) {
      updates.push({ key: 'EpayId', value: sanitized.EpayId })
    }

    if (sanitized.EpayKey && sanitized.EpayKey !== initial.EpayKey) {
      updates.push({ key: 'EpayKey', value: sanitized.EpayKey })
    }

    if (sanitized.EpayProviders !== initial.EpayProviders) {
      updates.push({ key: 'EpayProviders', value: sanitized.EpayProviders })
    }

    if (sanitized.Price !== initial.Price) {
      updates.push({ key: 'Price', value: sanitized.Price })
    }

    if (sanitized.MinTopUp !== initial.MinTopUp) {
      updates.push({ key: 'MinTopUp', value: sanitized.MinTopUp })
    }

    if (sanitized.CustomCallbackAddress !== initial.CustomCallbackAddress) {
      updates.push({
        key: 'CustomCallbackAddress',
        value: sanitized.CustomCallbackAddress,
      })
    }

    if (
      normalizeJsonForComparison(sanitized.PayMethods) !==
      normalizeJsonForComparison(initial.PayMethods)
    ) {
      updates.push({ key: 'PayMethods', value: sanitized.PayMethods })
    }

    if (
      normalizeJsonForComparison(sanitized.AmountOptions) !==
      normalizeJsonForComparison(initial.AmountOptions)
    ) {
      updates.push({
        key: 'payment_setting.amount_options',
        value: sanitized.AmountOptions,
      })
    }

    if (
      normalizeJsonForComparison(sanitized.AmountDiscount) !==
      normalizeJsonForComparison(initial.AmountDiscount)
    ) {
      updates.push({
        key: 'payment_setting.amount_discount',
        value: sanitized.AmountDiscount,
      })
    }

    if (
      sanitized.StripeApiSecret &&
      sanitized.StripeApiSecret !== initial.StripeApiSecret
    ) {
      updates.push({ key: 'StripeApiSecret', value: sanitized.StripeApiSecret })
    }

    if (
      sanitized.StripeWebhookSecret &&
      sanitized.StripeWebhookSecret !== initial.StripeWebhookSecret
    ) {
      updates.push({
        key: 'StripeWebhookSecret',
        value: sanitized.StripeWebhookSecret,
      })
    }

    if (sanitized.StripePriceId !== initial.StripePriceId) {
      updates.push({ key: 'StripePriceId', value: sanitized.StripePriceId })
    }

    if (sanitized.StripeUnitPrice !== initial.StripeUnitPrice) {
      updates.push({ key: 'StripeUnitPrice', value: sanitized.StripeUnitPrice })
    }

    if (sanitized.StripeMinTopUp !== initial.StripeMinTopUp) {
      updates.push({ key: 'StripeMinTopUp', value: sanitized.StripeMinTopUp })
    }

    if (
      sanitized.StripePromotionCodesEnabled !==
      initial.StripePromotionCodesEnabled
    ) {
      updates.push({
        key: 'StripePromotionCodesEnabled',
        value: sanitized.StripePromotionCodesEnabled,
      })
    }

    if (
      sanitized.CreemApiKey &&
      sanitized.CreemApiKey !== initial.CreemApiKey
    ) {
      updates.push({ key: 'CreemApiKey', value: sanitized.CreemApiKey })
    }

    if (
      sanitized.CreemWebhookSecret &&
      sanitized.CreemWebhookSecret !== initial.CreemWebhookSecret
    ) {
      updates.push({
        key: 'CreemWebhookSecret',
        value: sanitized.CreemWebhookSecret,
      })
    }

    if (sanitized.CreemTestMode !== initial.CreemTestMode) {
      updates.push({ key: 'CreemTestMode', value: sanitized.CreemTestMode })
    }

    if (
      normalizeJsonForComparison(sanitized.CreemProducts) !==
      normalizeJsonForComparison(initial.CreemProducts)
    ) {
      updates.push({ key: 'CreemProducts', value: sanitized.CreemProducts })
    }

    if (sanitized.WaffoSandbox !== initial.WaffoSandbox) {
      updates.push({ key: 'WaffoSandbox', value: sanitized.WaffoSandbox })
    }

    if (sanitized.WaffoMerchantId !== initial.WaffoMerchantId) {
      updates.push({ key: 'WaffoMerchantId', value: sanitized.WaffoMerchantId })
    }

    if (sanitized.WaffoCurrency !== initial.WaffoCurrency) {
      updates.push({ key: 'WaffoCurrency', value: sanitized.WaffoCurrency })
    }

    if (sanitized.WaffoUnitPrice !== initial.WaffoUnitPrice) {
      updates.push({ key: 'WaffoUnitPrice', value: sanitized.WaffoUnitPrice })
    }

    if (sanitized.WaffoMinTopUp !== initial.WaffoMinTopUp) {
      updates.push({ key: 'WaffoMinTopUp', value: sanitized.WaffoMinTopUp })
    }

    if (sanitized.WaffoNotifyUrl !== initial.WaffoNotifyUrl) {
      updates.push({ key: 'WaffoNotifyUrl', value: sanitized.WaffoNotifyUrl })
    }

    if (sanitized.WaffoReturnUrl !== initial.WaffoReturnUrl) {
      updates.push({ key: 'WaffoReturnUrl', value: sanitized.WaffoReturnUrl })
    }

    if (sanitized.WaffoPublicCert !== initial.WaffoPublicCert) {
      updates.push({ key: 'WaffoPublicCert', value: sanitized.WaffoPublicCert })
    }

    if (sanitized.WaffoSandboxPublicCert !== initial.WaffoSandboxPublicCert) {
      updates.push({
        key: 'WaffoSandboxPublicCert',
        value: sanitized.WaffoSandboxPublicCert,
      })
    }

    if (sanitized.WaffoApiKey) {
      updates.push({ key: 'WaffoApiKey', value: sanitized.WaffoApiKey })
    }

    if (sanitized.WaffoPrivateKey) {
      updates.push({ key: 'WaffoPrivateKey', value: sanitized.WaffoPrivateKey })
    }

    if (sanitized.WaffoSandboxApiKey) {
      updates.push({
        key: 'WaffoSandboxApiKey',
        value: sanitized.WaffoSandboxApiKey,
      })
    }

    if (sanitized.WaffoSandboxPrivateKey) {
      updates.push({
        key: 'WaffoSandboxPrivateKey',
        value: sanitized.WaffoSandboxPrivateKey,
      })
    }

    if (
      normalizeJsonForComparison(sanitized.WaffoPayMethods) !==
      normalizeJsonForComparison(initial.WaffoPayMethods)
    ) {
      updates.push({ key: 'WaffoPayMethods', value: sanitized.WaffoPayMethods })
    }

    if (sanitized.ShopierApiKey !== initial.ShopierApiKey) {
      updates.push({ key: 'ShopierApiKey', value: sanitized.ShopierApiKey })
    }
    if (
      sanitized.ShopierApiSecret &&
      sanitized.ShopierApiSecret !== initial.ShopierApiSecret
    ) {
      updates.push({
        key: 'ShopierApiSecret',
        value: sanitized.ShopierApiSecret,
      })
    }
    if (sanitized.ShopierWebsiteIndex !== initial.ShopierWebsiteIndex) {
      updates.push({
        key: 'ShopierWebsiteIndex',
        value: sanitized.ShopierWebsiteIndex,
      })
    }

    if (sanitized.PayTRMerchantId !== initial.PayTRMerchantId) {
      updates.push({ key: 'PayTRMerchantId', value: sanitized.PayTRMerchantId })
    }
    if (
      sanitized.PayTRMerchantKey &&
      sanitized.PayTRMerchantKey !== initial.PayTRMerchantKey
    ) {
      updates.push({
        key: 'PayTRMerchantKey',
        value: sanitized.PayTRMerchantKey,
      })
    }
    if (
      sanitized.PayTRMerchantSalt &&
      sanitized.PayTRMerchantSalt !== initial.PayTRMerchantSalt
    ) {
      updates.push({
        key: 'PayTRMerchantSalt',
        value: sanitized.PayTRMerchantSalt,
      })
    }
    if (sanitized.PayTRTestMode !== initial.PayTRTestMode) {
      updates.push({ key: 'PayTRTestMode', value: sanitized.PayTRTestMode })
    }

    if (sanitized.PayPalClientId !== initial.PayPalClientId) {
      updates.push({ key: 'PayPalClientId', value: sanitized.PayPalClientId })
    }
    if (
      sanitized.PayPalClientSecret &&
      sanitized.PayPalClientSecret !== initial.PayPalClientSecret
    ) {
      updates.push({
        key: 'PayPalClientSecret',
        value: sanitized.PayPalClientSecret,
      })
    }
    if (sanitized.PayPalMode !== initial.PayPalMode) {
      updates.push({ key: 'PayPalMode', value: sanitized.PayPalMode })
    }

    if (sanitized.IyzicoApiKey !== initial.IyzicoApiKey) {
      updates.push({ key: 'IyzicoApiKey', value: sanitized.IyzicoApiKey })
    }
    if (
      sanitized.IyzicoSecretKey &&
      sanitized.IyzicoSecretKey !== initial.IyzicoSecretKey
    ) {
      updates.push({ key: 'IyzicoSecretKey', value: sanitized.IyzicoSecretKey })
    }
    if (sanitized.IyzicoBaseUrl !== initial.IyzicoBaseUrl) {
      updates.push({ key: 'IyzicoBaseUrl', value: sanitized.IyzicoBaseUrl })
    }

    if (sanitized.ShopifyStoreDomain !== initial.ShopifyStoreDomain) {
      updates.push({
        key: 'ShopifyStoreDomain',
        value: sanitized.ShopifyStoreDomain,
      })
    }
    if (
      sanitized.ShopifyAccessToken &&
      sanitized.ShopifyAccessToken !== initial.ShopifyAccessToken
    ) {
      updates.push({
        key: 'ShopifyAccessToken',
        value: sanitized.ShopifyAccessToken,
      })
    }
    if (
      sanitized.ShopifyWebhookSecret &&
      sanitized.ShopifyWebhookSecret !== initial.ShopifyWebhookSecret
    ) {
      updates.push({
        key: 'ShopifyWebhookSecret',
        value: sanitized.ShopifyWebhookSecret,
      })
    }

    if (sanitized.DirectLinkUrl !== initial.DirectLinkUrl) {
      updates.push({ key: 'DirectLinkUrl', value: sanitized.DirectLinkUrl })
    }
    if (sanitized.DirectLinkDescription !== initial.DirectLinkDescription) {
      updates.push({
        key: 'DirectLinkDescription',
        value: sanitized.DirectLinkDescription,
      })
    }
    if (sanitized.DirectLinkMinTopup !== initial.DirectLinkMinTopup) {
      updates.push({
        key: 'DirectLinkMinTopup',
        value: sanitized.DirectLinkMinTopup,
      })
    }
    if (sanitized.DirectLinkProviders !== initial.DirectLinkProviders) {
      updates.push({
        key: 'DirectLinkProviders',
        value: sanitized.DirectLinkProviders,
      })
    }

    if (sanitized.CryptoWallets !== initial.CryptoWallets) {
      updates.push({ key: 'CryptoWallets', value: sanitized.CryptoWallets })
    }
    if (sanitized.CryptoInstructions !== initial.CryptoInstructions) {
      updates.push({
        key: 'CryptoInstructions',
        value: sanitized.CryptoInstructions,
      })
    }
    if (sanitized.CryptoMinTopup !== initial.CryptoMinTopup) {
      updates.push({ key: 'CryptoMinTopup', value: sanitized.CryptoMinTopup })
    }

    const hasWaffoPancakeChanges =
      sanitized.WaffoPancakeMerchantID !== initial.WaffoPancakeMerchantID ||
      sanitized.WaffoPancakePrivateKey.length > 0 ||
      sanitized.WaffoPancakeReturnURL !== initial.WaffoPancakeReturnURL ||
      waffoPancakeSelection.storeID !== waffoPancakeSavedBinding.storeID ||
      waffoPancakeSelection.productID !== waffoPancakeSavedBinding.productID

    const verifiedResult = await verifiedPaymentSettings.save()
    if (!verifiedResult.success) return

    if (updates.length === 0 && !hasWaffoPancakeChanges) {
      if (!verifiedResult.changed) toast.info(t('No changes to save'))
      return
    }

    for (const update of updates) {
      await updateOption.mutateAsync(update)
    }

    if (!hasWaffoPancakeChanges) {
      return
    }

    if (!sanitized.WaffoPancakeMerchantID) {
      toast.error(t('Merchant ID is required'))
      return
    }

    if (!waffoPancakeSelection.storeID || !waffoPancakeSelection.productID) {
      toast.error(t('Pick or create both a store and a product before saving.'))
      return
    }

    try {
      const body = await saveWaffoPancakeConfig({
        merchantID: sanitized.WaffoPancakeMerchantID,
        privateKey: sanitized.WaffoPancakePrivateKey,
        returnURL: sanitized.WaffoPancakeReturnURL,
        storeID: waffoPancakeSelection.storeID,
        productID: waffoPancakeSelection.productID,
      })

      if (
        body?.message === 'success' &&
        typeof body.data === 'object' &&
        body.data
      ) {
        const saved = body.data as { product_id: string; store_id: string }
        const savedBinding = {
          storeID: saved.store_id,
          productID: saved.product_id,
        }
        setWaffoPancakeSavedBinding(savedBinding)
        setWaffoPancakeSelection(savedBinding)
        queryClient.invalidateQueries({ queryKey: ['system-options'] })
        toast.success(t('Waffo Pancake settings saved'))
        return
      }

      const reason = typeof body?.data === 'string' ? body.data : undefined
      toast.error(
        reason
          ? `${t('Waffo Pancake save failed')}: ${reason}`
          : t('Waffo Pancake save failed')
      )
    } catch (error) {
      toast.error(
        `${t('Waffo Pancake save failed')}: ${
          error instanceof Error ? error.message : String(error)
        }`
      )
    }
  }

  const currentFormValues = form.watch()
  const waffoValues: WaffoSettingsValues = {
    WaffoApiKey: currentFormValues.WaffoApiKey,
    WaffoPrivateKey: currentFormValues.WaffoPrivateKey,
    WaffoPublicCert: currentFormValues.WaffoPublicCert,
    WaffoSandboxPublicCert: currentFormValues.WaffoSandboxPublicCert,
    WaffoSandboxApiKey: currentFormValues.WaffoSandboxApiKey,
    WaffoSandboxPrivateKey: currentFormValues.WaffoSandboxPrivateKey,
    WaffoSandbox: currentFormValues.WaffoSandbox,
    WaffoMerchantId: currentFormValues.WaffoMerchantId,
    WaffoCurrency: currentFormValues.WaffoCurrency,
    WaffoUnitPrice: currentFormValues.WaffoUnitPrice,
    WaffoMinTopUp: currentFormValues.WaffoMinTopUp,
    WaffoNotifyUrl: currentFormValues.WaffoNotifyUrl,
    WaffoReturnUrl: currentFormValues.WaffoReturnUrl,
    WaffoPayMethods: JSON.stringify(waffoPayMethods),
  }
  const waffoPancakeValues: WaffoPancakeSettingsValues = {
    WaffoPancakeMerchantID: currentFormValues.WaffoPancakeMerchantID,
    WaffoPancakePrivateKey: currentFormValues.WaffoPancakePrivateKey,
    WaffoPancakeReturnURL: currentFormValues.WaffoPancakeReturnURL,
  }

  return (
    <SettingsSection title={t('Payment Gateway')}>
      {!complianceConfirmed ? (
        <Alert variant='destructive' className='mb-6'>
          <ShieldAlert className='h-4 w-4' />
          <AlertTitle>{t('Compliance confirmation required')}</AlertTitle>
          <AlertDescription>
            <div className='space-y-3'>
              <p>
                {t(
                  'Payment, redemption codes, subscription plans, and invitation rewards are locked until the root administrator confirms the compliance terms.'
                )}
              </p>
              <ol className='list-decimal space-y-1 pl-5'>
                {complianceStatements.map((statement) => (
                  <li key={statement}>{statement}</li>
                ))}
              </ol>
            </div>
          </AlertDescription>
          <AlertAction>
            <Button
              type='button'
              size='sm'
              variant='destructive'
              onClick={() => setShowComplianceDialog(true)}
            >
              {t('Confirm compliance')}
            </Button>
          </AlertAction>
        </Alert>
      ) : (
        <Alert className='mb-6'>
          <AlertTitle>{t('Compliance confirmed')}</AlertTitle>
          <AlertDescription>
            {t('Confirmed at {{time}} by user #{{userId}}', {
              time: complianceDefaults.confirmedAt
                ? new Date(
                    complianceDefaults.confirmedAt * 1000
                  ).toLocaleString()
                : '-',
              userId: complianceDefaults.confirmedBy || '-',
            })}
          </AlertDescription>
        </Alert>
      )}

      <RiskAcknowledgementDialog
        open={showComplianceDialog}
        onOpenChange={setShowComplianceDialog}
        title={t('Confirm compliance terms')}
        description={t(
          'This confirmation unlocks payment, redemption code, subscription plan, and invitation reward features. Please read the statements carefully.'
        )}
        items={complianceStatements}
        requiredText={complianceRequiredText}
        requiredTextParts={complianceRequiredTextParts}
        inputPrompt={t('Please type the following text to confirm:')}
        inputPlaceholder={t('Type the confirmation text here')}
        mismatchHint={t('The entered text does not match the required text.')}
        confirmText={t('Confirm and enable')}
        isLoading={confirmComplianceMutation.isPending}
        onConfirm={() => confirmComplianceMutation.mutate()}
      />

      <Form {...form}>
        <SettingsForm
          onSubmit={form.handleSubmit(onSubmit)}
          className={cn(
            'gap-y-8',
            !complianceConfirmed && 'pointer-events-none opacity-40'
          )}
          data-no-autosubmit='true'
        >
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={
              updateOption.isPending ||
              isSubmitting ||
              verifiedPaymentSettings.isSaving
            }
            saveLabel={t('Save all settings')}
          />
          <Tabs defaultValue='general' className='min-w-0'>
            <div className='overflow-x-auto pb-1'>
              <TabsList className='grid min-w-[110rem] grid-cols-17'>
                <TabsTrigger value='general'>{t('General')}</TabsTrigger>
                <TabsTrigger value='epay'>{t('EPay')}</TabsTrigger>
                <TabsTrigger value='stripe'>{t('Stripe')}</TabsTrigger>
                <TabsTrigger value='shopier'>{t('Shopier')}</TabsTrigger>
                <TabsTrigger value='paytr'>{t('PayTR')}</TabsTrigger>
                <TabsTrigger value='paypal'>{t('PayPal')}</TabsTrigger>
                <TabsTrigger value='iyzico'>{t('iyzico')}</TabsTrigger>
                <TabsTrigger value='shopify'>{t('Shopify')}</TabsTrigger>
                <TabsTrigger value='creem'>{t('Creem')}</TabsTrigger>
                <TabsTrigger value='waffo-pancake'>
                  {t('Waffo Pancake')}
                </TabsTrigger>
                <TabsTrigger value='waffo'>{t('Waffo')}</TabsTrigger>
                <TabsTrigger value='direct'>{t('Direct Link')}</TabsTrigger>
                <TabsTrigger value='crypto'>{t('Crypto')}</TabsTrigger>
                {(
                  ['paygate', 'cryptonow', 'nowpayments', 'epayvista'] as const
                ).map((provider) => (
                  <TabsTrigger key={provider} value={provider}>
                    {
                      {
                        paygate: 'PayGate.to',
                        cryptonow: 'CryptoNow',
                        nowpayments: 'NOWPayments',
                        epayvista: 'ePayVista',
                      }[provider]
                    }
                  </TabsTrigger>
                ))}
              </TabsList>
            </div>

            <TabsContent value='general' className={paymentTabContentClassName}>
              <div className='space-y-4'>
                <div>
                  <h3 className='text-lg font-medium'>
                    {t('General Settings')}
                  </h3>
                  <p className='text-muted-foreground text-sm'>
                    {t('Shared configuration for all payment gateways')}
                  </p>
                </div>

                <div className='grid gap-6 md:grid-cols-2'>
                  <FormField
                    control={form.control}
                    name='Price'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>
                          {t('Price (local currency / USD)')}
                        </FormLabel>
                        <FormControl>
                          <Input
                            type='number'
                            step='0.01'
                            min={0}
                            {...safeNumberFieldProps(field)}
                          />
                        </FormControl>
                        <FormDescription>
                          {t(
                            'How much to charge for each US dollar of balance (Epay)'
                          )}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='MinTopUp'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Minimum top-up (USD)')}</FormLabel>
                        <FormControl>
                          <Input
                            type='number'
                            step='0.01'
                            min={0}
                            {...safeNumberFieldProps(field)}
                          />
                        </FormControl>
                        <FormDescription>
                          {t('Smallest USD amount users can recharge (Epay)')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>

                <FormField
                  control={form.control}
                  name='PayMethods'
                  render={({ field }) => (
                    <FormItem>
                      <div className='mb-2 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between'>
                        <FormLabel>{t('Payment methods')}</FormLabel>
                        <Button
                          type='button'
                          variant='outline'
                          size='sm'
                          onClick={() =>
                            setPayMethodsVisualMode(!payMethodsVisualMode)
                          }
                          className='w-full sm:w-auto'
                        >
                          {payMethodsVisualMode ? (
                            <>
                              <Code2 className='mr-2 h-3 w-3' />
                              {t('JSON Editor')}
                            </>
                          ) : (
                            <>
                              <Eye className='mr-2 h-3 w-3' />
                              {t('Visual Editor')}
                            </>
                          )}
                        </Button>
                      </div>
                      <FormControl>
                        {payMethodsVisualMode ? (
                          <PaymentMethodsVisualEditor
                            value={field.value}
                            onChange={field.onChange}
                          />
                        ) : (
                          <JsonCodeEditor
                            value={field.value}
                            onChange={field.onChange}
                            name={field.name}
                            onBlur={field.onBlur}
                            textareaRef={field.ref}
                            placeholder={t(
                              '[{"name":"支付宝","type":"alipay","icon":"SiAlipay"}]'
                            )}
                            heightClassName='h-40 min-h-40 max-h-40'
                            aria-invalid={Boolean(
                              form.formState.errors.PayMethods
                            )}
                          />
                        )}
                      </FormControl>
                      <FormDescription>
                        {t(
                          'Configured as PayMethods JSON. The type value decides which payment flow is used: stripe for Stripe, waffo_pancake for Waffo Pancake, waffo for Waffo, direct_link for Direct Link, crypto for Crypto, and other values are sent to Epay as the type parameter.'
                        )}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <div className='grid gap-6 md:grid-cols-2 md:items-start'>
                  <FormField
                    control={form.control}
                    name='AmountOptions'
                    render={({ field }) => (
                      <FormItem>
                        <div className='mb-2 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between'>
                          <FormLabel>{t('Top-up amount options')}</FormLabel>
                          <Button
                            type='button'
                            variant='outline'
                            size='sm'
                            onClick={() =>
                              setAmountOptionsVisualMode(
                                !amountOptionsVisualMode
                              )
                            }
                            className='w-full sm:w-auto'
                          >
                            {amountOptionsVisualMode ? (
                              <>
                                <Code2 className='mr-2 h-3 w-3' />
                                {t('JSON Editor')}
                              </>
                            ) : (
                              <>
                                <Eye className='mr-2 h-3 w-3' />
                                {t('Visual Editor')}
                              </>
                            )}
                          </Button>
                        </div>
                        <FormControl>
                          {amountOptionsVisualMode ? (
                            <AmountOptionsVisualEditor
                              value={field.value}
                              onChange={field.onChange}
                            />
                          ) : (
                            <JsonCodeEditor
                              value={field.value}
                              onChange={field.onChange}
                              name={field.name}
                              onBlur={field.onBlur}
                              textareaRef={field.ref}
                              placeholder='[10, 20, 50, 100]'
                              heightClassName='h-40 min-h-40 max-h-40'
                              aria-invalid={Boolean(
                                form.formState.errors.AmountOptions
                              )}
                            />
                          )}
                        </FormControl>
                        <FormDescription>
                          {t('Preset recharge amounts (JSON array)')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='AmountDiscount'
                    render={({ field }) => (
                      <FormItem>
                        <div className='mb-2 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between'>
                          <FormLabel>{t('Amount discount')}</FormLabel>
                          <Button
                            type='button'
                            variant='outline'
                            size='sm'
                            onClick={() =>
                              setAmountDiscountVisualMode(
                                !amountDiscountVisualMode
                              )
                            }
                            className='w-full sm:w-auto'
                          >
                            {amountDiscountVisualMode ? (
                              <>
                                <Code2 className='mr-2 h-3 w-3' />
                                {t('JSON Editor')}
                              </>
                            ) : (
                              <>
                                <Eye className='mr-2 h-3 w-3' />
                                {t('Visual Editor')}
                              </>
                            )}
                          </Button>
                        </div>
                        <FormControl>
                          {amountDiscountVisualMode ? (
                            <AmountDiscountVisualEditor
                              value={field.value}
                              onChange={field.onChange}
                            />
                          ) : (
                            <JsonCodeEditor
                              value={field.value}
                              onChange={field.onChange}
                              name={field.name}
                              onBlur={field.onBlur}
                              textareaRef={field.ref}
                              placeholder='{"100":0.95,"200":0.9}'
                              heightClassName='h-40 min-h-40 max-h-40'
                              aria-invalid={Boolean(
                                form.formState.errors.AmountDiscount
                              )}
                            />
                          )}
                        </FormControl>
                        <FormDescription>
                          {t('Discount map by recharge amount (JSON object)')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>
              </div>
            </TabsContent>

            <TabsContent value='epay' className={paymentTabContentClassName}>
              <div className='space-y-4'>
                <div>
                  <h3 className='text-lg font-medium'>{t('Epay Gateway')}</h3>
                  <p className='text-muted-foreground text-sm'>
                    {t('Configuration for Epay payment integration')}
                  </p>
                </div>

                <Alert>
                  <ShieldAlert className='h-4 w-4' />
                  <AlertTitle>{t('Epay safety reminder')}</AlertTitle>
                  <AlertDescription>
                    {t(
                      'Epay is a payment protocol, not a specific official website. Verify the provider yourself and do not trust random third-party Epay deployments.'
                    )}
                  </AlertDescription>
                </Alert>

                <div className='flex items-center justify-between border-b pt-2 pb-3'>
                  <div className='flex items-center gap-2'>
                    <h4 className='text-sm font-semibold'>
                      {t('Primary EPay Provider')}
                    </h4>
                    <Badge
                      variant='outline'
                      className='text-muted-foreground font-mono text-[10px]'
                    >
                      slug: epay
                    </Badge>
                  </div>
                  <span className='text-muted-foreground text-xs'>
                    {t('Default primary gateway')}
                  </span>
                </div>

                <div className='grid gap-6 md:grid-cols-2'>
                  <FormField
                    control={form.control}
                    name='PayAddress'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Epay endpoint')}</FormLabel>
                        <FormControl>
                          <Input
                            placeholder={t('https://pay.example.com')}
                            {...field}
                            onChange={(event) =>
                              field.onChange(event.target.value)
                            }
                          />
                        </FormControl>
                        <FormDescription>
                          {t('Base address provided by your Epay service')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='CustomCallbackAddress'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Callback address')}</FormLabel>
                        <FormControl>
                          <Input
                            placeholder={t('https://gateway.example.com')}
                            {...field}
                            onChange={(event) =>
                              field.onChange(event.target.value)
                            }
                          />
                        </FormControl>
                        <FormDescription>
                          {t(
                            'Only enter the site origin, for example https://api.example.com. Do not include any path such as /api/user/epay/notify. Leave blank to use the server address.'
                          )}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>

                <div className='grid gap-6 md:grid-cols-2'>
                  <FormField
                    control={form.control}
                    name='EpayId'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Epay merchant ID')}</FormLabel>
                        <FormControl>
                          <Input
                            placeholder='10001'
                            autoComplete='off'
                            {...field}
                            onChange={(event) =>
                              field.onChange(event.target.value)
                            }
                          />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='EpayKey'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Epay secret key')}</FormLabel>
                        <FormControl>
                          <Input
                            type='password'
                            placeholder={t('Enter new key to update')}
                            autoComplete='new-password'
                            {...field}
                            onChange={(event) =>
                              field.onChange(event.target.value)
                            }
                          />
                        </FormControl>
                        <FormDescription>
                          {t('Leave blank unless rotating the secret')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>

                <div className='mt-8 space-y-4 border-t pt-6'>
                  <div className='flex items-center justify-between'>
                    <div>
                      <h4 className='text-sm font-semibold'>
                        {t('Other EPay Providers (optional)')}
                      </h4>
                      <p className='text-muted-foreground text-xs'>
                        {t(
                          'Configure additional EPay merchants or payment channels for your users.'
                        )}
                      </p>
                    </div>
                    <Button
                      type='button'
                      variant='outline'
                      size='sm'
                      onClick={handleAddEpayProvider}
                    >
                      <Plus className='mr-1.5 h-4 w-4' />
                      {t('Add Provider')}
                    </Button>
                  </div>

                  {epayProvidersList.length === 0 ? (
                    <div className='text-muted-foreground rounded-md border border-dashed p-6 text-center text-xs'>
                      {t(
                        'No additional EPay providers configured. The default provider above will be used.'
                      )}
                    </div>
                  ) : (
                    <div className='space-y-3'>
                      {epayProvidersList.map((provider, index) => {
                        const slugErr = getEpaySlugError(
                          index,
                          provider.id || ''
                        )
                        const providerKey = provider.id || `epay-${index}`
                        return (
                          <div
                            key={providerKey}
                            className={cn(
                              'rounded-lg border p-4 bg-muted/20 space-y-3',
                              slugErr &&
                                'border-destructive/60 bg-destructive/5'
                            )}
                          >
                            <div className='flex items-center justify-between'>
                              <div className='flex items-center gap-2'>
                                <span className='text-muted-foreground text-sm font-semibold'>
                                  #{index + 1} {provider.id || t('Provider')}
                                </span>
                                {slugErr && (
                                  <Badge
                                    variant='destructive'
                                    className='px-1.5 py-0 text-[10px]'
                                  >
                                    {t('Slug Error')}
                                  </Badge>
                                )}
                              </div>
                              <Button
                                type='button'
                                variant='ghost'
                                size='icon'
                                className='text-destructive hover:bg-destructive/10 h-7 w-7'
                                onClick={() => handleRemoveEpayProvider(index)}
                              >
                                <Trash2 className='h-3.5 w-3.5' />
                              </Button>
                            </div>
                            <div className='grid gap-3 sm:grid-cols-2 md:grid-cols-3'>
                              <div>
                                <label className='text-muted-foreground text-[11px] font-medium'>
                                  {t('ID / Slug')}
                                </label>
                                <Input
                                  placeholder='epay-1'
                                  value={provider.id || ''}
                                  className={cn(
                                    'h-8 text-xs font-mono',
                                    slugErr &&
                                      'border-destructive focus-visible:ring-destructive'
                                  )}
                                  onChange={(e) =>
                                    handleUpdateEpayProvider(
                                      index,
                                      'id',
                                      e.target.value
                                    )
                                  }
                                />
                                {slugErr && (
                                  <p className='text-destructive mt-1 text-[10px] leading-tight font-medium'>
                                    {slugErr}
                                  </p>
                                )}
                              </div>
                              <div>
                                <label className='text-muted-foreground text-[11px] font-medium'>
                                  {t('Gateway URL')}
                                </label>
                                <Input
                                  placeholder='https://pay.example.com'
                                  value={provider.pay_address || ''}
                                  className='h-8 text-xs'
                                  onChange={(e) =>
                                    handleUpdateEpayProvider(
                                      index,
                                      'pay_address',
                                      e.target.value
                                    )
                                  }
                                />
                              </div>
                              <div>
                                <label className='text-muted-foreground text-[11px] font-medium'>
                                  {t('Merchant ID')}
                                </label>
                                <Input
                                  placeholder='10002'
                                  value={provider.partner_id || ''}
                                  className='h-8 text-xs'
                                  onChange={(e) =>
                                    handleUpdateEpayProvider(
                                      index,
                                      'partner_id',
                                      e.target.value
                                    )
                                  }
                                />
                              </div>
                            </div>
                            <div>
                              <label className='text-muted-foreground text-[11px] font-medium'>
                                {t('Secret Key')}
                              </label>
                              <Input
                                type='password'
                                placeholder={t('Secret Key')}
                                value={provider.key || ''}
                                className='h-8 text-xs'
                                onChange={(e) =>
                                  handleUpdateEpayProvider(
                                    index,
                                    'key',
                                    e.target.value
                                  )
                                }
                              />
                            </div>
                          </div>
                        )
                      })}
                    </div>
                  )}
                </div>
              </div>
            </TabsContent>

            <TabsContent value='stripe' className={paymentTabContentClassName}>
              <div className='space-y-4'>
                <div>
                  <div className='flex items-center gap-2'>
                    <h3 className='text-lg font-medium'>
                      {t('Stripe Gateway')}
                    </h3>
                    <Badge
                      variant='outline'
                      className='text-muted-foreground font-mono text-[10px]'
                    >
                      slug: stripe
                    </Badge>
                  </div>
                  <p className='text-muted-foreground text-sm'>
                    {t('Configuration for Stripe payment integration')}
                  </p>
                </div>

                <div className='rounded-md bg-blue-50 p-4 text-sm text-blue-900 dark:bg-blue-950 dark:text-blue-100'>
                  <p className='mb-2 font-medium'>
                    {t('Webhook Configuration:')}
                  </p>
                  <ul className='list-inside list-disc space-y-1'>
                    <li>
                      {t('Webhook URL:')}{' '}
                      <code className='rounded bg-blue-100 px-1 py-0.5 text-xs dark:bg-blue-900'>
                        {'<ServerAddress>/api/stripe/webhook'}
                      </code>
                    </li>
                    <li>
                      {t('Required events:')}{' '}
                      <code className='rounded bg-blue-100 px-1 py-0.5 text-xs dark:bg-blue-900'>
                        {t('checkout.session.completed')}
                      </code>{' '}
                      {t('and')}{' '}
                      <code className='rounded bg-blue-100 px-1 py-0.5 text-xs dark:bg-blue-900'>
                        {t('checkout.session.expired')}
                      </code>
                    </li>
                    <li>
                      {t('Configure at:')}{' '}
                      <a
                        href='https://dashboard.stripe.com/developers'
                        target='_blank'
                        rel='noreferrer'
                        className='underline hover:no-underline'
                      >
                        {t('Stripe Dashboard')}
                      </a>
                    </li>
                  </ul>
                </div>

                <div className='grid gap-6 md:grid-cols-3'>
                  <FormField
                    control={form.control}
                    name='StripeApiSecret'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('API secret')}</FormLabel>
                        <FormControl>
                          <Input
                            type='password'
                            placeholder={t('sk_xxx or rk_xxx')}
                            autoComplete='new-password'
                            {...field}
                            onChange={(event) =>
                              field.onChange(event.target.value)
                            }
                          />
                        </FormControl>
                        <FormDescription>
                          {t('Stripe API key (leave blank unless updating)')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='StripeWebhookSecret'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Webhook secret')}</FormLabel>
                        <FormControl>
                          <Input
                            type='password'
                            placeholder={t('whsec_xxx')}
                            autoComplete='new-password'
                            {...field}
                            onChange={(event) =>
                              field.onChange(event.target.value)
                            }
                          />
                        </FormControl>
                        <FormDescription>
                          {t(
                            'Webhook signing secret (leave blank unless updating)'
                          )}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='StripePriceId'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Price ID')}</FormLabel>
                        <FormControl>
                          <Input
                            placeholder={t('price_xxx')}
                            {...field}
                            onChange={(event) =>
                              field.onChange(event.target.value)
                            }
                          />
                        </FormControl>
                        <FormDescription>
                          {t('Stripe product price ID')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>

                <div className='grid gap-6 md:grid-cols-3'>
                  <FormField
                    control={form.control}
                    name='StripeUnitPrice'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>
                          {t('Unit price (local currency / USD)')}
                        </FormLabel>
                        <FormControl>
                          <Input
                            type='number'
                            step='0.01'
                            min={0}
                            {...safeNumberFieldProps(field)}
                          />
                        </FormControl>
                        <FormDescription>
                          {t('e.g., 8 means 8 local currency per USD')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='StripeMinTopUp'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Minimum top-up (USD)')}</FormLabel>
                        <FormControl>
                          <Input
                            type='number'
                            step='0.01'
                            min={0}
                            {...safeNumberFieldProps(field)}
                          />
                        </FormControl>
                        <FormDescription>
                          {t('Minimum recharge amount in USD')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='StripePromotionCodesEnabled'
                    render={({ field }) => (
                      <SettingsSwitchItem>
                        <SettingsSwitchContent>
                          <FormLabel>{t('Promotion codes')}</FormLabel>
                          <FormDescription>
                            {t('Allow users to enter promo codes')}
                          </FormDescription>
                        </SettingsSwitchContent>
                        <FormControl>
                          <Switch
                            checked={field.value}
                            onCheckedChange={field.onChange}
                          />
                        </FormControl>
                      </SettingsSwitchItem>
                    )}
                  />
                </div>
              </div>
            </TabsContent>

            <TabsContent value='shopier' className={paymentTabContentClassName}>
              <div className='space-y-4'>
                <div>
                  <div className='flex items-center gap-2'>
                    <h3 className='text-lg font-medium'>
                      {t('Shopier Gateway')}
                    </h3>
                    <Badge
                      variant='outline'
                      className='text-muted-foreground font-mono text-[10px]'
                    >
                      slug: shopier
                    </Badge>
                  </div>
                  <p className='text-muted-foreground text-sm'>
                    {t('Configuration for Shopier payment integration')}
                  </p>
                </div>

                <div className='rounded-md bg-blue-50 p-4 text-sm text-blue-900 dark:bg-blue-950 dark:text-blue-100'>
                  <p className='font-medium'>
                    {t('Shopier Callback / Notification URL:')}
                  </p>
                  <code className='rounded bg-blue-100 px-1 py-0.5 text-xs dark:bg-blue-900'>
                    {'<ServerAddress>/api/user/shopier/notify'}
                  </code>
                </div>

                <div className='grid gap-6 md:grid-cols-2'>
                  <FormField
                    control={form.control}
                    name='ShopierApiKey'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Shopier API Key')}</FormLabel>
                        <FormControl>
                          <Input
                            placeholder='Shopier API Key'
                            {...field}
                            onChange={(e) => field.onChange(e.target.value)}
                          />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='ShopierWebsiteIndex'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Shopier Website Index')}</FormLabel>
                        <FormControl>
                          <Input
                            placeholder='1'
                            {...field}
                            onChange={(e) => field.onChange(e.target.value)}
                          />
                        </FormControl>
                        <FormDescription>
                          {t('Website Index defined in your Shopier dashboard')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>

                <div className='grid gap-6 md:grid-cols-2'>
                  <FormField
                    control={form.control}
                    name='ShopierApiSecret'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Shopier API Secret')}</FormLabel>
                        <FormControl>
                          <Input
                            type='password'
                            placeholder={t('Enter new secret to update')}
                            autoComplete='new-password'
                            {...field}
                            onChange={(e) => field.onChange(e.target.value)}
                          />
                        </FormControl>
                        <FormDescription>
                          {t('Leave blank unless rotating the secret')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>
              </div>
            </TabsContent>

            <TabsContent value='paytr' className={paymentTabContentClassName}>
              <div className='space-y-4'>
                <div>
                  <div className='flex items-center gap-2'>
                    <h3 className='text-lg font-medium'>
                      {t('PayTR Gateway')}
                    </h3>
                    <Badge
                      variant='outline'
                      className='text-muted-foreground font-mono text-[10px]'
                    >
                      slug: paytr
                    </Badge>
                  </div>
                  <p className='text-muted-foreground text-sm'>
                    {t('Configuration for PayTR payment integration')}
                  </p>
                </div>

                <div className='rounded-md bg-blue-50 p-4 text-sm text-blue-900 dark:bg-blue-950 dark:text-blue-100'>
                  <p className='font-medium'>{t('PayTR Notification URL:')}</p>
                  <code className='rounded bg-blue-100 px-1 py-0.5 text-xs dark:bg-blue-900'>
                    {'<ServerAddress>/api/user/paytr/notify'}
                  </code>
                </div>

                <div className='grid gap-6 md:grid-cols-3'>
                  <FormField
                    control={form.control}
                    name='PayTRMerchantId'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Merchant ID')}</FormLabel>
                        <FormControl>
                          <Input
                            placeholder='Merchant ID'
                            {...field}
                            onChange={(e) => field.onChange(e.target.value)}
                          />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='PayTRMerchantKey'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Merchant Key')}</FormLabel>
                        <FormControl>
                          <Input
                            type='password'
                            placeholder={t('Enter new key to update')}
                            autoComplete='new-password'
                            {...field}
                            onChange={(e) => field.onChange(e.target.value)}
                          />
                        </FormControl>
                        <FormDescription>
                          {t('Leave blank unless rotating')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='PayTRMerchantSalt'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Merchant Salt')}</FormLabel>
                        <FormControl>
                          <Input
                            type='password'
                            placeholder={t('Enter new salt to update')}
                            autoComplete='new-password'
                            {...field}
                            onChange={(e) => field.onChange(e.target.value)}
                          />
                        </FormControl>
                        <FormDescription>
                          {t('Leave blank unless rotating')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>

                <FormField
                  control={form.control}
                  name='PayTRTestMode'
                  render={({ field }) => (
                    <FormItem className='flex flex-row items-center justify-between rounded-lg border p-4'>
                      <div className='space-y-0.5'>
                        <FormLabel className='text-base'>
                          {t('PayTR Test Mode')}
                        </FormLabel>
                        <FormDescription>
                          {t('Enable test transactions without real payments')}
                        </FormDescription>
                      </div>
                      <FormControl>
                        <Switch
                          checked={field.value}
                          onCheckedChange={field.onChange}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />
              </div>
            </TabsContent>

            <TabsContent value='paypal' className={paymentTabContentClassName}>
              <div className='space-y-4'>
                <div>
                  <div className='flex items-center gap-2'>
                    <h3 className='text-lg font-medium'>
                      {t('PayPal Gateway')}
                    </h3>
                    <Badge
                      variant='outline'
                      className='text-muted-foreground font-mono text-[10px]'
                    >
                      slug: paypal
                    </Badge>
                  </div>
                  <p className='text-muted-foreground text-sm'>
                    {t('Configuration for PayPal REST API payment integration')}
                  </p>
                </div>

                <div className='rounded-md bg-blue-50 p-4 text-sm text-blue-900 dark:bg-blue-950 dark:text-blue-100'>
                  <p className='font-medium'>{t('PayPal Return URL:')}</p>
                  <code className='rounded bg-blue-100 px-1 py-0.5 text-xs dark:bg-blue-900'>
                    {'<ServerAddress>/api/user/paypal/capture'}
                  </code>
                </div>

                <div className='grid gap-6 md:grid-cols-3'>
                  <FormField
                    control={form.control}
                    name='PayPalClientId'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Client ID')}</FormLabel>
                        <FormControl>
                          <Input
                            placeholder='PayPal Client ID'
                            {...field}
                            onChange={(e) => field.onChange(e.target.value)}
                          />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='PayPalClientSecret'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Client Secret')}</FormLabel>
                        <FormControl>
                          <Input
                            type='password'
                            placeholder={t('Enter new secret to update')}
                            autoComplete='new-password'
                            {...field}
                            onChange={(e) => field.onChange(e.target.value)}
                          />
                        </FormControl>
                        <FormDescription>
                          {t('Leave blank unless rotating')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='PayPalMode'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('PayPal Environment')}</FormLabel>
                        <Select
                          value={field.value || 'sandbox'}
                          onValueChange={field.onChange}
                        >
                          <FormControl>
                            <SelectTrigger>
                              <SelectValue
                                placeholder={t('Select Environment')}
                              />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent>
                            <SelectItem value='sandbox'>
                              {t('Sandbox (Test)')}
                            </SelectItem>
                            <SelectItem value='live'>
                              {t('Production (Live)')}
                            </SelectItem>
                          </SelectContent>
                        </Select>
                        <FormDescription>
                          {t(
                            'Select sandbox for testing or live for production'
                          )}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>
              </div>
            </TabsContent>

            <TabsContent value='iyzico' className={paymentTabContentClassName}>
              <div className='space-y-4'>
                <div>
                  <div className='flex items-center gap-2'>
                    <h3 className='text-lg font-medium'>
                      {t('iyzico Gateway')}
                    </h3>
                    <Badge
                      variant='outline'
                      className='text-muted-foreground font-mono text-[10px]'
                    >
                      slug: iyzico
                    </Badge>
                  </div>
                  <p className='text-muted-foreground text-sm'>
                    {t('Configuration for iyzico Checkout Form integration')}
                  </p>
                </div>

                <div className='rounded-md bg-blue-50 p-4 text-sm text-blue-900 dark:bg-blue-950 dark:text-blue-100'>
                  <p className='font-medium'>{t('iyzico Callback URL:')}</p>
                  <code className='rounded bg-blue-100 px-1 py-0.5 text-xs dark:bg-blue-900'>
                    {'<ServerAddress>/api/user/iyzico/callback'}
                  </code>
                </div>

                <div className='grid gap-6 md:grid-cols-3'>
                  <FormField
                    control={form.control}
                    name='IyzicoApiKey'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('API Key')}</FormLabel>
                        <FormControl>
                          <Input
                            placeholder='iyzico API Key'
                            {...field}
                            onChange={(e) => field.onChange(e.target.value)}
                          />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='IyzicoSecretKey'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Secret Key')}</FormLabel>
                        <FormControl>
                          <Input
                            type='password'
                            placeholder={t('Enter new key to update')}
                            autoComplete='new-password'
                            {...field}
                            onChange={(e) => field.onChange(e.target.value)}
                          />
                        </FormControl>
                        <FormDescription>
                          {t('Leave blank unless rotating')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='IyzicoBaseUrl'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Environment / Base URL')}</FormLabel>
                        <Select
                          value={
                            field.value || 'https://sandbox-api.iyzipay.com'
                          }
                          onValueChange={field.onChange}
                        >
                          <FormControl>
                            <SelectTrigger>
                              <SelectValue
                                placeholder={t('Select Environment')}
                              />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent>
                            <SelectItem value='https://sandbox-api.iyzipay.com'>
                              {t('Sandbox (Test)')} -
                              https://sandbox-api.iyzipay.com
                            </SelectItem>
                            <SelectItem value='https://api.iyzipay.com'>
                              {t('Production (Live)')} - https://api.iyzipay.com
                            </SelectItem>
                          </SelectContent>
                        </Select>
                        <FormDescription>
                          {t(
                            'Select sandbox for testing or production for live transactions'
                          )}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>
              </div>
            </TabsContent>

            <TabsContent value='shopify' className={paymentTabContentClassName}>
              <div className='space-y-4'>
                <div>
                  <div className='flex items-center gap-2'>
                    <h3 className='text-lg font-medium'>
                      {t('Shopify Integration')}
                    </h3>
                    <Badge
                      variant='outline'
                      className='text-muted-foreground font-mono text-[10px]'
                    >
                      slug: shopify
                    </Badge>
                  </div>
                  <p className='text-muted-foreground text-sm'>
                    {t(
                      'Configuration for Shopify store orders and webhook synchronization'
                    )}
                  </p>
                </div>

                <div className='rounded-md bg-blue-50 p-4 text-sm text-blue-900 dark:bg-blue-950 dark:text-blue-100'>
                  <p className='font-medium'>
                    {t('Shopify Webhook URL (Topic: orders/paid):')}
                  </p>
                  <code className='rounded bg-blue-100 px-1 py-0.5 text-xs dark:bg-blue-900'>
                    {'<ServerAddress>/api/user/shopify/webhook'}
                  </code>
                </div>

                <div className='grid gap-6 md:grid-cols-3'>
                  <FormField
                    control={form.control}
                    name='ShopifyStoreDomain'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Store Domain')}</FormLabel>
                        <FormControl>
                          <Input
                            placeholder='store-name.myshopify.com'
                            {...field}
                            onChange={(e) => field.onChange(e.target.value)}
                          />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='ShopifyAccessToken'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Admin API Access Token')}</FormLabel>
                        <FormControl>
                          <Input
                            type='password'
                            placeholder={t('shpat_xxx')}
                            autoComplete='new-password'
                            {...field}
                            onChange={(e) => field.onChange(e.target.value)}
                          />
                        </FormControl>
                        <FormDescription>
                          {t('Leave blank unless rotating')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='ShopifyWebhookSecret'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Webhook Signing Secret')}</FormLabel>
                        <FormControl>
                          <Input
                            type='password'
                            placeholder={t('Enter new secret to update')}
                            autoComplete='new-password'
                            {...field}
                            onChange={(e) => field.onChange(e.target.value)}
                          />
                        </FormControl>
                        <FormDescription>
                          {t('Leave blank unless rotating')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>
              </div>
            </TabsContent>

            <TabsContent value='creem' className={paymentTabContentClassName}>
              <div className='space-y-4'>
                <div>
                  <div className='flex items-center gap-2'>
                    <h3 className='text-lg font-medium'>
                      {t('Creem Gateway')}
                    </h3>
                    <Badge
                      variant='outline'
                      className='text-muted-foreground font-mono text-[10px]'
                    >
                      slug: creem
                    </Badge>
                  </div>
                  <p className='text-muted-foreground text-sm'>
                    {t('Configuration for Creem payment integration')}
                  </p>
                </div>

                <div className='rounded-md bg-blue-50 p-4 text-sm text-blue-900 dark:bg-blue-950 dark:text-blue-100'>
                  <p className='mb-2 font-medium'>
                    {t('Webhook Configuration:')}
                  </p>
                  <ul className='list-inside list-disc space-y-1'>
                    <li>
                      {t('Webhook URL:')}{' '}
                      <code className='rounded bg-blue-100 px-1 py-0.5 text-xs dark:bg-blue-900'>
                        {'<ServerAddress>/api/creem/webhook'}
                      </code>
                    </li>
                    <li>{t('Configure in your Creem dashboard')}</li>
                  </ul>
                </div>

                <div className='grid gap-6 md:grid-cols-2'>
                  <FormField
                    control={form.control}
                    name='CreemApiKey'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('API Key')}</FormLabel>
                        <FormControl>
                          <Input
                            type='password'
                            placeholder={t('Enter Creem API key')}
                            autoComplete='new-password'
                            {...field}
                            onChange={(event) =>
                              field.onChange(event.target.value)
                            }
                          />
                        </FormControl>
                        <FormDescription>
                          {t('Creem API key (leave blank unless updating)')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='CreemWebhookSecret'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Webhook Secret')}</FormLabel>
                        <FormControl>
                          <Input
                            type='password'
                            placeholder={t('Enter webhook secret')}
                            autoComplete='new-password'
                            {...field}
                            onChange={(event) =>
                              field.onChange(event.target.value)
                            }
                          />
                        </FormControl>
                        <FormDescription>
                          {t(
                            'Webhook signing secret (leave blank unless updating)'
                          )}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>

                <FormField
                  control={form.control}
                  name='CreemTestMode'
                  render={({ field }) => (
                    <SettingsSwitchItem>
                      <SettingsSwitchContent>
                        <FormLabel>{t('Test Mode')}</FormLabel>
                        <FormDescription>
                          {t('Enable test mode for Creem payments')}
                        </FormDescription>
                      </SettingsSwitchContent>
                      <FormControl>
                        <Switch
                          checked={field.value}
                          onCheckedChange={field.onChange}
                        />
                      </FormControl>
                    </SettingsSwitchItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='CreemProducts'
                  render={({ field }) => (
                    <FormItem>
                      <div className='mb-2 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between'>
                        <FormLabel>{t('Products')}</FormLabel>
                        <Button
                          type='button'
                          variant='outline'
                          size='sm'
                          onClick={() =>
                            setCreemProductsVisualMode(!creemProductsVisualMode)
                          }
                          className='w-full sm:w-auto'
                        >
                          {creemProductsVisualMode ? (
                            <>
                              <Code2 className='mr-2 h-3 w-3' />
                              {t('JSON Editor')}
                            </>
                          ) : (
                            <>
                              <Eye className='mr-2 h-3 w-3' />
                              {t('Visual Editor')}
                            </>
                          )}
                        </Button>
                      </div>
                      <FormControl>
                        {creemProductsVisualMode ? (
                          <CreemProductsVisualEditor
                            value={field.value}
                            onChange={field.onChange}
                          />
                        ) : (
                          <JsonCodeEditor
                            value={field.value}
                            onChange={field.onChange}
                            name={field.name}
                            onBlur={field.onBlur}
                            textareaRef={field.ref}
                            placeholder='[{"name":"Basic","productId":"prod_xxx","price":10,"quota":500000,"currency":"USD"}]'
                            heightClassName='h-40 min-h-40 max-h-40'
                            aria-invalid={Boolean(
                              form.formState.errors.CreemProducts
                            )}
                          />
                        )}
                      </FormControl>
                      <FormDescription>
                        {t('Configure Creem products. Provide a JSON array.')}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>
            </TabsContent>

            <TabsContent
              value='waffo-pancake'
              className={paymentTabContentClassName}
            >
              <WaffoPancakeSettingsSection
                defaultValues={waffoPancakeDefaultValues}
                values={waffoPancakeValues}
                onValueChange={setWaffoPancakeValue}
                selectedBinding={waffoPancakeSelection}
                savedBinding={waffoPancakeSavedBinding}
                onSelectedBindingChange={setWaffoPancakeSelection}
              />
            </TabsContent>

            <TabsContent value='waffo' className={paymentTabContentClassName}>
              <WaffoSettingsSection
                values={waffoValues}
                onValueChange={setWaffoValue}
                payMethods={waffoPayMethods}
                onPayMethodsChange={setWaffoPayMethods}
              />
            </TabsContent>

            <TabsContent value='direct' className={paymentTabContentClassName}>
              <div className='space-y-6'>
                <div>
                  <div className='flex items-center gap-2'>
                    <h3 className='text-lg font-medium'>
                      {t('Direct Link Gateway')}
                    </h3>
                  </div>
                  <p className='text-muted-foreground text-sm'>
                    {t(
                      'Configure direct links to redirect users to an external payment page or shop.'
                    )}
                  </p>
                </div>

                <div className='flex items-center justify-between border-b pt-2 pb-3'>
                  <div className='flex items-center gap-2'>
                    <h4 className='text-sm font-semibold'>
                      {t('Primary Direct Link Provider')}
                    </h4>
                    <Badge
                      variant='outline'
                      className='text-muted-foreground font-mono text-[10px]'
                    >
                      slug: direct_link
                    </Badge>
                  </div>
                  <span className='text-muted-foreground text-xs'>
                    {t('Default primary direct link')}
                  </span>
                </div>

                <div className='space-y-6'>
                  <div className='grid gap-6 md:grid-cols-2'>
                    <FormField
                      control={form.control}
                      name='DirectLinkUrl'
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t('Payment Link (URL)')} *</FormLabel>
                          <FormControl>
                            <Input
                              placeholder='https://shop.example.com/pay'
                              {...field}
                              onChange={(e) => field.onChange(e.target.value)}
                            />
                          </FormControl>
                          <FormDescription>
                            {t(
                              'The external payment page address users will be redirected to.'
                            )}
                          </FormDescription>
                          <FormMessage />
                        </FormItem>
                      )}
                    />

                    <FormField
                      control={form.control}
                      name='DirectLinkMinTopup'
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t('Minimum Amount ($)')}</FormLabel>
                          <FormControl>
                            <Input
                              type='number'
                              min='0'
                              {...field}
                              {...safeNumberFieldProps(field)}
                            />
                          </FormControl>
                          <FormDescription>
                            {t(
                              'Minimum topup amount required to select this payment method.'
                            )}
                          </FormDescription>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                  </div>

                  <FormField
                    control={form.control}
                    name='DirectLinkDescription'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Description / Note')}</FormLabel>
                        <FormControl>
                          <Input
                            placeholder={t('Secure external payment page')}
                            {...field}
                            onChange={(e) => field.onChange(e.target.value)}
                          />
                        </FormControl>
                        <FormDescription>
                          {t(
                            'Optional short description shown under the payment method in the wallet.'
                          )}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>

                <div className='mt-8 space-y-4 border-t pt-6'>
                  <div className='flex items-center justify-between'>
                    <div>
                      <h4 className='text-sm font-semibold'>
                        {t('Other Direct Link Providers (optional)')}
                      </h4>
                      <p className='text-muted-foreground text-xs'>
                        {t(
                          'Configure additional direct links or external payment shops.'
                        )}
                      </p>
                    </div>
                    <Button
                      type='button'
                      variant='outline'
                      size='sm'
                      onClick={handleAddDirectLinkProvider}
                    >
                      <Plus className='mr-1.5 h-4 w-4' />
                      {t('Add Direct Link Provider')}
                    </Button>
                  </div>

                  {directLinkProvidersList.length === 0 ? (
                    <div className='text-muted-foreground rounded-md border border-dashed p-6 text-center text-xs'>
                      {t(
                        'No additional direct link providers configured. The default direct link above will be used.'
                      )}
                    </div>
                  ) : (
                    <div className='space-y-3'>
                      {directLinkProvidersList.map((provider, index) => {
                        const slugErr = getDirectLinkSlugError(
                          index,
                          provider.id || ''
                        )
                        const providerKey = provider.id || `direct-${index}`
                        return (
                          <div
                            key={providerKey}
                            className={cn(
                              'rounded-lg border p-4 bg-muted/20 space-y-3',
                              slugErr &&
                                'border-destructive/60 bg-destructive/5'
                            )}
                          >
                            <div className='flex items-center justify-between'>
                              <div className='flex items-center gap-2'>
                                <span className='text-muted-foreground text-sm font-semibold'>
                                  #{index + 1} {provider.id || t('Provider')}
                                </span>
                                {slugErr && (
                                  <Badge
                                    variant='destructive'
                                    className='px-1.5 py-0 text-[10px]'
                                  >
                                    {t('Slug Error')}
                                  </Badge>
                                )}
                              </div>
                              <Button
                                type='button'
                                variant='ghost'
                                size='icon'
                                className='text-destructive hover:bg-destructive/10 h-7 w-7'
                                onClick={() =>
                                  handleRemoveDirectLinkProvider(index)
                                }
                              >
                                <Trash2 className='h-3.5 w-3.5' />
                              </Button>
                            </div>
                            <div className='grid gap-3 sm:grid-cols-2 md:grid-cols-3'>
                              <div>
                                <label className='text-muted-foreground text-[11px] font-medium'>
                                  {t('ID / Slug')}
                                </label>
                                <Input
                                  placeholder='direct-1'
                                  value={provider.id || ''}
                                  className={cn(
                                    'h-8 text-xs font-mono',
                                    slugErr &&
                                      'border-destructive focus-visible:ring-destructive'
                                  )}
                                  onChange={(e) =>
                                    handleUpdateDirectLinkProvider(
                                      index,
                                      'id',
                                      e.target.value
                                    )
                                  }
                                />
                                {slugErr && (
                                  <p className='text-destructive mt-1 text-[10px] leading-tight font-medium'>
                                    {slugErr}
                                  </p>
                                )}
                              </div>
                              <div>
                                <label className='text-muted-foreground text-[11px] font-medium'>
                                  {t('Payment Link (URL)')}
                                </label>
                                <Input
                                  placeholder='https://shop.example.com/pay'
                                  value={provider.url || ''}
                                  className='h-8 text-xs'
                                  onChange={(e) =>
                                    handleUpdateDirectLinkProvider(
                                      index,
                                      'url',
                                      e.target.value
                                    )
                                  }
                                />
                              </div>
                              <div>
                                <label className='text-muted-foreground text-[11px] font-medium'>
                                  {t('Minimum Amount ($)')}
                                </label>
                                <Input
                                  type='number'
                                  min='0'
                                  placeholder='1'
                                  value={provider.min_topup ?? 1}
                                  className='h-8 text-xs'
                                  onChange={(e) =>
                                    handleUpdateDirectLinkProvider(
                                      index,
                                      'min_topup',
                                      Number(e.target.value) || 0
                                    )
                                  }
                                />
                              </div>
                            </div>
                            <div>
                              <label className='text-muted-foreground text-[11px] font-medium'>
                                {t('Description / Note')}
                              </label>
                              <Input
                                placeholder={t('Secure external payment page')}
                                value={provider.description || ''}
                                className='h-8 text-xs'
                                onChange={(e) =>
                                  handleUpdateDirectLinkProvider(
                                    index,
                                    'description',
                                    e.target.value
                                  )
                                }
                              />
                            </div>
                          </div>
                        )
                      })}
                    </div>
                  )}
                </div>
              </div>
            </TabsContent>

            <TabsContent value='crypto' className={paymentTabContentClassName}>
              <div className='space-y-6'>
                <div>
                  <div className='flex items-center gap-2'>
                    <h3 className='text-lg font-medium'>
                      {t('Crypto Payment Gateway')}
                    </h3>
                    <Badge
                      variant='outline'
                      className='text-muted-foreground font-mono text-[10px]'
                    >
                      slug: crypto
                    </Badge>
                  </div>
                  <p className='text-muted-foreground text-sm'>
                    {t(
                      'Configure cryptocurrency wallets and deposit verification management here.'
                    )}
                  </p>
                </div>

                <div className='space-y-6'>
                  <div className='grid gap-6 md:grid-cols-2'>
                    <FormField
                      control={form.control}
                      name='CryptoMinTopup'
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>
                            {t('Minimum Crypto Topup Amount ($)')}
                          </FormLabel>
                          <FormControl>
                            <Input
                              type='number'
                              min='0'
                              {...field}
                              {...safeNumberFieldProps(field)}
                            />
                          </FormControl>
                          <FormDescription>
                            {t(
                              'Minimum amount accepted for cryptocurrency topups.'
                            )}
                          </FormDescription>
                          <FormMessage />
                        </FormItem>
                      )}
                    />

                    <FormField
                      control={form.control}
                      name='CryptoInstructions'
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t('User Instructions')}</FormLabel>
                          <FormControl>
                            <Input
                              placeholder={t(
                                'Please enter your TxID after transferring to the specified address.'
                              )}
                              {...field}
                              onChange={(e) => field.onChange(e.target.value)}
                            />
                          </FormControl>
                          <FormDescription>
                            {t(
                              'Custom instructions displayed to users inside the crypto payment modal.'
                            )}
                          </FormDescription>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                  </div>

                  <div className='mt-6 border-t pt-6'>
                    <CryptoWalletsVisualEditor
                      value={form.watch('CryptoWallets') || '[]'}
                      onChange={(val) =>
                        form.setValue('CryptoWallets', val, {
                          shouldDirty: true,
                          shouldValidate: true,
                        })
                      }
                    />
                  </div>
                </div>

                <AdminCryptoDepositsTable />
              </div>
            </TabsContent>
            {(
              ['paygate', 'cryptonow', 'nowpayments', 'epayvista'] as const
            ).map((provider) => (
              <TabsContent
                key={provider}
                value={provider}
                keepMounted
                className={paymentTabContentClassName}
              >
                <VerifiedPaymentSettings
                  provider={provider}
                  disabled={!complianceConfirmed}
                  registerSave={verifiedPaymentSettings.register}
                />
              </TabsContent>
            ))}
          </Tabs>
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
