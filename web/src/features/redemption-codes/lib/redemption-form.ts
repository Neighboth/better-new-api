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
import type { TFunction } from 'i18next'
import { z } from 'zod'

import { parseQuotaFromDollars, quotaUnitsToEditableAmount } from '@/lib/format'

import {
  REDEMPTION_VALIDATION,
  getRedemptionFormErrorMessages,
} from '../constants'
import type { RedemptionFormData, Redemption } from '../types'

// ============================================================================
// Form Schema (use getRedemptionFormSchema(t) in components for i18n messages)
// ============================================================================

export function getRedemptionFormSchema(t: TFunction) {
  const msg = getRedemptionFormErrorMessages(t)
  const invalidLimitMessage = t(
    'Distinct-account limit must be an integer between 0 and 2147483647'
  )
  return z
    .object({
      name: z
        .string()
        .min(REDEMPTION_VALIDATION.NAME_MIN_LENGTH, msg.NAME_LENGTH_INVALID)
        .max(REDEMPTION_VALIDATION.NAME_MAX_LENGTH, msg.NAME_LENGTH_INVALID),
      type: z.number().default(0),
      model_filter_mode: z.enum(['none', 'whitelist']).default('none'),
      models: z.array(z.string()).default([]),
      quota_dollars: z.number().min(0, t('Quota must be a positive number')),
      expired_time: z.date().optional(),
      count: z
        .number()
        .min(REDEMPTION_VALIDATION.COUNT_MIN, msg.COUNT_INVALID)
        .max(REDEMPTION_VALIDATION.COUNT_MAX, msg.COUNT_INVALID)
        .optional(),
      max_uses: z
        .number({ error: invalidLimitMessage })
        .int(invalidLimitMessage)
        .min(0, invalidLimitMessage)
        .max(2147483647, invalidLimitMessage)
        .optional(),
    })
    .superRefine((values, context) => {
      if (
        values.model_filter_mode === 'whitelist' &&
        values.models.length === 0
      ) {
        context.addIssue({
          code: z.ZodIssueCode.custom,
          path: ['models'],
          message: t('Select at least one model for a restricted code.'),
        })
      }
    })
}

export type RedemptionFormInput = z.input<
  ReturnType<typeof getRedemptionFormSchema>
>
export type RedemptionFormValues = z.output<
  ReturnType<typeof getRedemptionFormSchema>
>

// ============================================================================
// Form Defaults
// ============================================================================

export const REDEMPTION_FORM_DEFAULT_VALUES: RedemptionFormValues = {
  name: '',
  type: 0,
  model_filter_mode: 'none',
  models: [],
  quota_dollars: 10,
  expired_time: undefined,
  count: 1,
  max_uses: 1,
}

// ============================================================================
// Form Data Transformation
// ============================================================================

/**
 * Transform form data to API payload
 */
export function transformFormDataToPayload(
  data: RedemptionFormValues
): RedemptionFormData {
  const isUnits = data.type === 1 || data.type === 2
  return {
    name: data.name,
    type: data.type || 0,
    model_filter_mode: data.model_filter_mode,
    models: data.model_filter_mode === 'whitelist' ? data.models.join(',') : '',
    quota: isUnits
      ? Math.floor(data.quota_dollars)
      : parseQuotaFromDollars(data.quota_dollars),
    expired_time: data.expired_time
      ? Math.floor(data.expired_time.getTime() / 1000)
      : 0,
    count: data.count || 1,
    max_uses: data.max_uses ?? 1,
  }
}

/**
 * Transform redemption data to form defaults
 */
export function transformRedemptionToFormDefaults(
  redemption: Redemption
): RedemptionFormValues {
  const isUnits = redemption.type === 1 || redemption.type === 2
  return {
    name: redemption.name,
    type: redemption.type || 0,
    model_filter_mode:
      redemption.model_filter_mode === 'whitelist' ? 'whitelist' : 'none',
    models: redemption.models
      ? redemption.models
          .split(',')
          .map((model) => model.trim())
          .filter(Boolean)
      : [],
    quota_dollars: isUnits
      ? redemption.quota
      : quotaUnitsToEditableAmount(redemption.quota),
    expired_time:
      redemption.expired_time > 0
        ? new Date(redemption.expired_time * 1000)
        : undefined,
    count: 1,
    max_uses: redemption.max_uses ?? 1,
  }
}
