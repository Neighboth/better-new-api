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
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import type { NavGroup, NavItem } from '@/components/layout/types'
import { useStatus } from '@/hooks/use-status'

type SidebarSectionConfig = {
  enabled: boolean
  [key: string]: boolean
}

type SidebarModulesAdminConfig = Record<string, SidebarSectionConfig>

/** Locales offered by the settings UI for custom sidebar labels. */
export const SIDEBAR_LABEL_LOCALES = [
  'en',
  'tr',
  'fr',
  'ja',
  'ru',
  'vi',
  'zh',
  'zh-TW',
] as const

export type SidebarLabelLocale = (typeof SIDEBAR_LABEL_LOCALES)[number]

export type SidebarModuleLabelConfig = Record<
  string,
  Partial<Record<SidebarLabelLocale, string>>
>

/**
 * Default sidebar modules configuration
 */
const DEFAULT_SIDEBAR_MODULES: SidebarModulesAdminConfig = {
  chat: {
    enabled: true,
    playground: true,
    studio: true,
    chat: true,
  },
  console: {
    enabled: true,
    detail: true,
    token: true,
    custom_models: true,
    log: true,
    midjourney: true,
    task: true,
  },
  personal: {
    enabled: true,
    topup: true,
    personal: true,
    ticket: true,
    byog: true,
  },
  admin: {
    enabled: true,
    channel: true,
    models: true,
    user: true,
    blog: true,
    redemption: true,
    subscription: true,
    ticket: true,
    reseller: true,
    byog: true,
    proxy_pool: true,
    statistics: true,
    system_info: true,
    setting: true,
  },
}

const mergeWithDefaultSidebarModules = (
  config: SidebarModulesAdminConfig
): SidebarModulesAdminConfig => {
  const merged: SidebarModulesAdminConfig = { ...config }

  Object.entries(DEFAULT_SIDEBAR_MODULES).forEach(
    ([sectionKey, defaultSection]) => {
      const existingSection = merged[sectionKey]
      if (!existingSection) {
        merged[sectionKey] = { ...defaultSection }
        return
      }

      merged[sectionKey] = { ...defaultSection, ...existingSection }
      Object.keys(defaultSection).forEach((moduleKey) => {
        if (merged[sectionKey][moduleKey] === undefined) {
          merged[sectionKey][moduleKey] = defaultSection[moduleKey]
        }
      })
    }
  )

  return merged
}

/**
 * Mapping from URL to configuration keys
 */
const URL_TO_CONFIG_MAP: Record<string, { section: string; module: string }> = {
  '/playground': { section: 'chat', module: 'playground' },
  '/studio': { section: 'chat', module: 'studio' },
  '/dashboard': { section: 'console', module: 'detail' },
  '/dashboard/overview': { section: 'console', module: 'detail' },
  '/dashboard/models': { section: 'console', module: 'detail' },
  '/dashboard/users': { section: 'console', module: 'detail' },
  '/dashboard/byog': { section: 'personal', module: 'byog' },
  '/keys': { section: 'console', module: 'token' },
  '/custom-models': { section: 'console', module: 'custom_models' },
  '/usage-logs': { section: 'console', module: 'log' },
  '/usage-logs/common': { section: 'console', module: 'log' },
  '/usage-logs/drawing': { section: 'console', module: 'midjourney' },
  '/usage-logs/task': { section: 'console', module: 'task' },
  '/wallet': { section: 'personal', module: 'topup' },
  '/profile': { section: 'personal', module: 'personal' },
  '/tickets': { section: 'personal', module: 'ticket' },
  '/admin-tickets': { section: 'admin', module: 'ticket' },
  '/channels': { section: 'admin', module: 'channel' },
  '/proxy-pool': { section: 'admin', module: 'proxy_pool' },
  '/models': { section: 'admin', module: 'models' },
  '/models/metadata': { section: 'admin', module: 'models' },
  '/models/deployments': { section: 'admin', module: 'models' },
  '/users': { section: 'admin', module: 'user' },
  '/redemption-codes': { section: 'admin', module: 'redemption' },
  '/subscriptions': { section: 'admin', module: 'subscription' },
  '/byog-admin': { section: 'admin', module: 'byog' },
  '/reseller': { section: 'admin', module: 'reseller' },
  '/blog-management': { section: 'admin', module: 'blog' },
  '/statistics': { section: 'admin', module: 'statistics' },
  '/system-info': { section: 'admin', module: 'system_info' },
  '/system-settings': { section: 'admin', module: 'setting' },
  '/system-settings/site': { section: 'admin', module: 'setting' },
}

/** Parse the SidebarModuleLabels option (labels[moduleKey][locale]). */
export function parseSidebarModuleLabels(
  value: unknown
): SidebarModuleLabelConfig {
  if (!value || String(value).trim() === '') return {}
  try {
    const parsed =
      typeof value === 'string'
        ? (JSON.parse(value) as unknown)
        : (value as unknown)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return {}
    }
    const result: SidebarModuleLabelConfig = {}
    for (const [key, raw] of Object.entries(parsed as Record<string, unknown>)) {
      if (!raw || typeof raw !== 'object' || Array.isArray(raw)) continue
      const labels: Partial<Record<SidebarLabelLocale, string>> = {}
      for (const locale of SIDEBAR_LABEL_LOCALES) {
        const label = (raw as Record<string, unknown>)[locale]
        if (typeof label === 'string' && label.trim()) {
          labels[locale] = label.trim()
        }
      }
      if (Object.keys(labels).length > 0) {
        result[key] = labels
      }
    }
    return result
  } catch {
    return {}
  }
}

function resolveModuleKey(url: string): string | null {
  const mapping = URL_TO_CONFIG_MAP[url]
  return mapping ? `${mapping.section}.${mapping.module}` : null
}

function resolveSidebarLabel(
  labels: SidebarModuleLabelConfig,
  navItem: NavItem,
  language: string
): string | null {
  let urls: Array<string | undefined> = []
  if ('configUrls' in navItem && navItem.configUrls?.length) {
    urls = navItem.configUrls
  } else if ('url' in navItem && navItem.url) {
    urls = [navItem.url]
  }
  for (const url of urls) {
    const key = resolveModuleKey(url as string)
    if (!key) continue
    const entry = labels[key]
    if (!entry) continue
    const locale = (language.split('-')[0] || 'en') as SidebarLabelLocale
    const exact = entry[language as SidebarLabelLocale] ?? entry[locale]
    if (exact && exact.trim()) return exact.trim()
    const fallback = entry.en ?? entry.tr
    if (fallback && fallback.trim()) return fallback.trim()
    const first = SIDEBAR_LABEL_LOCALES.map((item) => entry[item]).find(
      (item) => typeof item === 'string' && item.trim()
    )
    if (first) return first.trim()
  }
  return null
}

/** Apply admin-configured, per-locale labels to the sidebar navigation tree. */
export function applySidebarLabels(
  navGroups: NavGroup[],
  labels: SidebarModuleLabelConfig,
  language: string
): NavGroup[] {
  if (Object.keys(labels).length === 0) return navGroups
  return navGroups.map((group) => ({
    ...group,
    items: group.items.map((item) => {
      const label = resolveSidebarLabel(labels, item, language)
      if ('items' in item && item.items) {
        return {
          ...item,
          title: label ?? item.title,
          items: item.items.map((subItem) => {
            const subLabel = resolveSidebarLabel(labels, subItem, language)
            return subLabel ? { ...subItem, title: subLabel } : subItem
          }),
        }
      }
      return label ? { ...item, title: label } : item
    }),
  }))
}

/**
 * Parse backend SidebarModulesAdmin configuration
 */
function parseSidebarConfig(
  value: string | null | undefined
): SidebarModulesAdminConfig {
  // If empty string, null, or undefined, use default config
  if (!value || value.trim() === '') {
    return DEFAULT_SIDEBAR_MODULES
  }

  try {
    const parsed = JSON.parse(value) as SidebarModulesAdminConfig
    return mergeWithDefaultSidebarModules(parsed)
  } catch {
    // eslint-disable-next-line no-console
    console.error('Failed to parse sidebar modules configuration')
    return DEFAULT_SIDEBAR_MODULES
  }
}

/**
 * Check if a module is enabled. Admin config is the only layer: if admin
 * disables a section/module it is hidden for everyone.
 */
function isModuleEnabled(
  url: string,
  adminConfig: SidebarModulesAdminConfig
): boolean {
  const mapping = URL_TO_CONFIG_MAP[url]
  if (!mapping) {
    // No mapping config, default to visible (e.g. system settings and new features)
    return true
  }

  const { section, module } = mapping
  const adminSection = adminConfig[section]

  return Boolean(
    adminSection && adminSection.enabled && adminSection[module] === true
  )
}

/**
 * Check if a navigation item should be visible
 */
function isNavItemVisible(
  item: NavItem,
  adminConfig: SidebarModulesAdminConfig
): boolean {
  // Handle dynamic chat presets type
  if ('type' in item && item.type === 'chat-presets') {
    const adminChat = adminConfig.chat
    return Boolean(adminChat?.enabled && adminChat.chat === true)
  }

  // Handle direct link type
  if ('url' in item && item.url) {
    const configUrls = item.configUrls ?? [item.url]
    return configUrls.some((url) => isModuleEnabled(url as string, adminConfig))
  }

  // Handle collapsible type (with sub-items)
  if ('items' in item && item.items) {
    // If has sub-items, show this collapsible item if at least one sub-item is visible
    return item.items.some((subItem) =>
      isModuleEnabled(subItem.url as string, adminConfig)
    )
  }

  return true
}

/**
 * Filter navigation items
 */
function filterNavItems(
  items: NavItem[],
  adminConfig: SidebarModulesAdminConfig
): NavItem[] {
  return items
    .map((item) => {
      // If collapsible item, also filter its sub-items
      if ('items' in item && item.items) {
        const filteredSubItems = item.items.filter((subItem) =>
          isModuleEnabled(subItem.url as string, adminConfig)
        )

        return {
          ...item,
          items: filteredSubItems,
        }
      }
      return item
    })
    .filter((item) => isNavItemVisible(item, adminConfig))
}

/**
 * Filter sidebar navigation groups by the admin sidebar_modules config
 * (status.SidebarModulesAdmin). It is the only layer: it falls back to
 * DEFAULT_SIDEBAR_MODULES when empty/invalid, and disabling an entry there
 * hides it for everyone - users cannot restore it.
 */
export function useSidebarConfig(navGroups: NavGroup[]): NavGroup[] {
  const { status } = useStatus()
  const { i18n } = useTranslation()

  const adminConfig = useMemo(
    () =>
      parseSidebarConfig(
        status?.SidebarModulesAdmin as string | null | undefined
      ),
    [status?.SidebarModulesAdmin]
  )
  const labels = useMemo(
    () => parseSidebarModuleLabels(status?.SidebarModuleLabels),
    [status?.SidebarModuleLabels]
  )

  const filteredNavGroups = useMemo(
    () =>
      applySidebarLabels(
        navGroups
          .map((group) => ({
            ...group,
            items: filterNavItems(group.items, adminConfig),
          }))
          .filter((group) => group.items.length > 0), // Only show navigation groups with visible items
        labels,
        i18n.language
      ),
    [navGroups, adminConfig, labels, i18n.language]
  )

  return filteredNavGroups
}

/** Admin-defined per-page labels for the current locale. */
export function useSidebarLabels(): SidebarModuleLabelConfig {
  const { status } = useStatus()
  return useMemo(
    () => parseSidebarModuleLabels(status?.SidebarModuleLabels),
    [status?.SidebarModuleLabels]
  )
}

/**
 * Check whether a single route is visible under the current sidebar_modules
 * config. Used by entries living outside the sidebar (e.g. the profile
 * dropdown's wallet link) so they honour the same "wallet display" toggle.
 */
export function useIsSidebarModuleVisible(url: string): boolean {
  const { status } = useStatus()

  const adminConfig = parseSidebarConfig(
    status?.SidebarModulesAdmin as string | null | undefined
  )

  return isModuleEnabled(url, adminConfig)
}
