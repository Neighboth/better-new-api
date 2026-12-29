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
import {
  useMutation,
  useQueryClient,
  type QueryClient,
} from '@tanstack/react-query'
import i18next from 'i18next'
import { toast } from 'sonner'

import { updateSystemOption, updateSystemOptionsBulk } from '../api'
import type { SystemOptionsResponse, UpdateOptionRequest } from '../types'

// Configuration keys that require status refresh
const VALIDATION_CODE_MESSAGES: Record<string, string> = {
  'oauth.github_config_required':
    'Cannot enable GitHub OAuth. Enter the GitHub Client ID and Client Secret first.',
  'oauth.oidc_config_required':
    'Cannot enable OIDC login. Enter the OIDC Client ID and Client Secret first.',
  'oauth.linuxdo_config_required':
    'Cannot enable LinuxDO OAuth. Enter the LinuxDO Client ID and Client Secret first.',
  'oauth.wechat_config_required':
    'Cannot enable WeChat login. Enter the WeChat login configuration first.',
  'oauth.telegram_config_required':
    'Cannot enable Telegram OAuth. Enter the Telegram Bot Token first.',
  'settings.email_domain_restriction_required':
    'Cannot enable email domain restriction. Enter the allowed email domains first.',
  'settings.turnstile_config_required':
    'Cannot enable Turnstile verification. Enter the Turnstile configuration first.',
  'settings.theme_classic_removed':
    'The Classic frontend has been removed; the theme can only be set to default.',
  'settings.payment_compliance_field_forbidden':
    'Compliance confirmation fields cannot be modified through the general settings endpoint.',
}

const STATUS_RELATED_KEYS = new Set([
  'SystemName',
  'Footer',
  'Logo',
  'LogoDark',
  'Favicon',
  'HideHeaderSiteName',
  'HeaderLogoHeight',
  'ServerAddress',
  'general_setting.system_name',
  'general_setting.footer',
  'HeaderNavModules',
  'SidebarModulesAdmin',
  'SidebarModuleTags',
  'SidebarModuleTagColor',
  'CustomNavItems',
  'Notice',
  'NoticeTranslations',
  'console_setting.faq',
  'console_setting.announcements',
  'console_setting.api_info',
  'console_setting.api_info_enabled',
  'console_setting.announcements_enabled',
  'console_setting.faq_enabled',
  'console_setting.model_tags_config',
  'console_setting.model_tags_box_enabled',
  'LogConsumeEnabled',
  'QuotaPerUnit',
  'USDExchangeRate',
  'DisplayInCurrencyEnabled',
  'DisplayTokenStatEnabled',
  'general_setting.quota_display_type',
  'general_setting.custom_currency_symbol',
  'general_setting.custom_currency_exchange_rate',
  'general_setting.display_currencies',
  'general_setting.auto_exchange_rates',
  'oidc.display_name',
  'byog_setting.enabled',
  'AnnouncementBars',
])

const isStatusRelated = (key: string) =>
  key === 'discord.enabled' ||
  STATUS_RELATED_KEYS.has(key) ||
  key.startsWith('SystemName_') ||
  key.startsWith('Footer_')

function normalizeOptionValue(raw: string | boolean | number): string {
  if (typeof raw === 'boolean') return raw ? 'true' : 'false'
  return String(raw)
}

/**
 * Writes the saved values into the cached option list before the refetch
 * finishes.
 *
 * The settings cards read their values from the `system-options` query, so a
 * save that only invalidates the query leaves the page showing the previous
 * response until the request comes back - the switch visually flipped back
 * ("the save bounces"). Updating the cache first makes the saved value the
 * visible one immediately, and the refetch then confirms it.
 */
function applyOptionsToCache(
  queryClient: QueryClient,
  changes: Record<string, string | boolean | number>
) {
  const values = { ...changes }
  if ('discord_bot.token' in values) {
    values['discord_bot.token_configured'] = Boolean(
      String(values['discord_bot.token']).trim()
    )
  }
  if (
    'discord.enabled' in values &&
    String(values['discord.enabled']) === 'false'
  ) {
    values['discord_bot.enabled'] = false
  }
  const hidden = [
    'discord_bot.token',
    'discord_bot.bot_token',
    'discord.client_secret',
  ]
  for (const key of hidden) delete values[key]
  queryClient.setQueryData<SystemOptionsResponse | undefined>(
    ['system-options'],
    (current) => {
      // The cached value is the whole response ({success, message, data}); a
      // previous version treated it as an array and crashed with
      // "e.map is not a function" while saving a settings card.
      if (!current || !Array.isArray(current.data)) return current
      const next = current.data
        .filter((option) => !hidden.includes(option.key))
        .map((option) =>
          option.key in values
            ? { ...option, value: normalizeOptionValue(values[option.key]) }
            : option
        )
      const known = new Set(next.map((option) => option.key))
      for (const [key, value] of Object.entries(values)) {
        if (!known.has(key)) {
          next.push({ key, value: normalizeOptionValue(value) })
        }
      }
      return { ...current, data: next }
    }
  )
}

export function useUpdateOption() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (request: UpdateOptionRequest) => updateSystemOption(request),
    onSuccess: (data, variables) => {
      if (data.success) {
        applyOptionsToCache(queryClient, { [variables.key]: variables.value })
        // Always refresh system-options and system-config
        queryClient.invalidateQueries({ queryKey: ['system-options'] })
        queryClient.invalidateQueries({ queryKey: ['system-config'] })
        if (
          variables.key === 'Notice' ||
          variables.key === 'NoticeTranslations'
        ) {
          queryClient.invalidateQueries({ queryKey: ['notice'] })
        }
        if (variables.key.startsWith('ticket_setting.')) {
          queryClient.invalidateQueries({ queryKey: ['ticket-config'] })
        }

        // If updating frontend-display-related config, also refresh status
        if (isStatusRelated(variables.key)) {
          queryClient.invalidateQueries({ queryKey: ['status'] })
          try {
            window.localStorage.removeItem('status')
          } catch {
            /* empty */
          }
        }

        toast.success(i18next.t('Setting updated successfully'))
      } else {
        const translatedKey = data.code
          ? VALIDATION_CODE_MESSAGES[data.code]
          : undefined
        toast.error(
          (translatedKey && i18next.t(translatedKey)) ||
            data.message ||
            i18next.t('Failed to update setting')
        )
      }
    },
    onError: (error: Error) => {
      toast.error(error.message || i18next.t('Failed to update setting'))
    },
  })
}

/**
 * Saves a whole settings card at once.
 *
 * The per-field mutation fires one request per switch, which is why a card
 * sometimes stored only half of the changes (a request fails, the page
 * refetches the options in between, and the remaining requests write stale
 * values). This mutation sends every key of the card in a single transaction
 * and refetches the caches once at the end.
 */
export function useUpdateOptionsBulk() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: async (options: Record<string, string | boolean | number>) => {
      const data = await updateSystemOptionsBulk(options)
      // The endpoint answers 200 with success:false for a rejected key (for
      // example a payment compliance field). Surface it as a failure so the
      // card shows the error instead of a silent no-op.
      if (!data.success) {
        throw new Error(data.message || i18next.t('Failed to update setting'))
      }
      return data
    },
    onSuccess: (data, variables) => {
      if (data.success) {
        applyOptionsToCache(queryClient, variables)
        queryClient.invalidateQueries({ queryKey: ['system-options'] })
        queryClient.invalidateQueries({ queryKey: ['system-config'] })
        queryClient.invalidateQueries({
          queryKey: ['playground-runtime-config'],
        })
        if ('Notice' in variables || 'NoticeTranslations' in variables) {
          queryClient.invalidateQueries({ queryKey: ['notice'] })
        }
        if (
          Object.keys(variables).some((k) => k.startsWith('ticket_setting.'))
        ) {
          queryClient.invalidateQueries({ queryKey: ['ticket-config'] })
        }
        if (Object.keys(variables).some(isStatusRelated)) {
          queryClient.invalidateQueries({ queryKey: ['status'] })
          try {
            window.localStorage.removeItem('status')
          } catch {
            /* empty */
          }
        }
      }
    },
  })
}
