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
export type HeaderNavAccessConfig = {
  enabled: boolean
  requireAuth: boolean
}

export type HeaderNavModulesConfig = {
  home: boolean
  console: boolean
  pricing: HeaderNavAccessConfig
  rankings: HeaderNavAccessConfig
  docs: boolean
  about: boolean
  [key: string]: boolean | HeaderNavAccessConfig
}

export type SidebarSectionConfig = {
  enabled: boolean
  [key: string]: boolean
}

export type SidebarModulesAdminConfig = Record<string, SidebarSectionConfig>

export const HEADER_NAV_DEFAULT: HeaderNavModulesConfig = {
  home: true,
  console: true,
  pricing: {
    enabled: true,
    requireAuth: false,
  },
  rankings: {
    enabled: true,
    requireAuth: false,
  },
  docs: true,
  about: true,
}

export const SIDEBAR_MODULES_DEFAULT: SidebarModulesAdminConfig = {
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

const toBoolean = (value: unknown, fallback: boolean): boolean => {
  if (typeof value === 'boolean') return value
  if (typeof value === 'number') return value === 1
  if (typeof value === 'string') {
    const normalized = value.trim().toLowerCase()
    if (normalized === 'true' || normalized === '1') return true
    if (normalized === 'false' || normalized === '0') return false
  }
  return fallback
}

const cloneHeaderNavDefault = (): HeaderNavModulesConfig => ({
  ...HEADER_NAV_DEFAULT,
  pricing: { ...HEADER_NAV_DEFAULT.pricing },
  rankings: { ...HEADER_NAV_DEFAULT.rankings },
})

const parseAccessModule = (
  raw: unknown,
  fallback: HeaderNavAccessConfig
): HeaderNavAccessConfig => {
  if (
    typeof raw === 'boolean' ||
    typeof raw === 'string' ||
    typeof raw === 'number'
  ) {
    return {
      enabled: toBoolean(raw, fallback.enabled),
      requireAuth: fallback.requireAuth,
    }
  }
  if (raw && typeof raw === 'object') {
    const record = raw as Record<string, unknown>
    return {
      enabled: toBoolean(record.enabled, fallback.enabled),
      requireAuth: toBoolean(record.requireAuth, fallback.requireAuth),
    }
  }
  return { ...fallback }
}

const cloneSidebarDefault = (): SidebarModulesAdminConfig =>
  Object.entries(SIDEBAR_MODULES_DEFAULT).reduce<SidebarModulesAdminConfig>(
    (acc, [section, config]) => {
      acc[section] = { ...config }
      return acc
    },
    {}
  )

export function parseHeaderNavModules(
  value: string | null | undefined
): HeaderNavModulesConfig {
  const base = cloneHeaderNavDefault()
  if (!value) {
    return base
  }
  try {
    const parsed = JSON.parse(value) as Record<string, unknown>
    const result: HeaderNavModulesConfig = {
      ...base,
      pricing: { ...base.pricing },
      rankings: { ...base.rankings },
    }

    Object.entries(parsed).forEach(([key, raw]) => {
      if (key === 'pricing') {
        result.pricing = parseAccessModule(raw, base.pricing)
        return
      }
      if (key === 'rankings') {
        result.rankings = parseAccessModule(raw, base.rankings)
        return
      }

      if (typeof raw === 'boolean') {
        result[key] = raw
        return
      }
      if (typeof raw === 'string' || typeof raw === 'number') {
        result[key] = toBoolean(raw, Boolean(base[key]))
        return
      }
    })

    return result
  } catch {
    return base
  }
}

export function serializeHeaderNavModules(
  config: HeaderNavModulesConfig
): string {
  return JSON.stringify(config)
}

const parseSidebarSection = (
  sectionKey: string,
  raw: unknown,
  defaults: SidebarModulesAdminConfig
): SidebarSectionConfig => {
  const defaultSection = defaults[sectionKey] ?? { enabled: true }
  const rawRecord =
    raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {}
  const sectionConfig: SidebarSectionConfig = {
    enabled: toBoolean(rawRecord.enabled, defaultSection.enabled ?? true),
  }
  // Modules are emitted in the canonical default order first; stored-only
  // modules (unknown legacy keys) are appended so nothing is dropped.
  Object.entries(defaultSection).forEach(([moduleKey, defaultValue]) => {
    if (moduleKey === 'enabled') return
    sectionConfig[moduleKey] = toBoolean(
      rawRecord[moduleKey],
      defaultValue === undefined ? true : defaultValue
    )
  })
  Object.entries(rawRecord).forEach(([moduleKey, moduleValue]) => {
    if (
      moduleKey === 'enabled' ||
      Object.prototype.hasOwnProperty.call(sectionConfig, moduleKey)
    ) {
      return
    }
    sectionConfig[moduleKey] = toBoolean(moduleValue, true)
  })
  return sectionConfig
}

export function parseSidebarModulesAdmin(
  value: string | null | undefined
): SidebarModulesAdminConfig {
  const defaults = cloneSidebarDefault()
  // If empty string, null, or undefined, use default config
  if (!value || value.trim() === '') return defaults

  try {
    const parsed = JSON.parse(value) as Record<string, unknown>
    const result: SidebarModulesAdminConfig = {}

    // Sections follow the canonical default order; stored-only legacy
    // sections are appended at the end instead of re-ordering the console.
    Object.keys(defaults).forEach((sectionKey) => {
      result[sectionKey] = parseSidebarSection(sectionKey, parsed[sectionKey], defaults)
    })
    Object.entries(parsed).forEach(([sectionKey, raw]) => {
      if (result[sectionKey]) return
      if (!raw || typeof raw !== 'object') return
      const sectionConfig: SidebarSectionConfig = { enabled: true }
      Object.entries(raw as Record<string, unknown>).forEach(
        ([moduleKey, moduleValue]) => {
          if (moduleKey === 'enabled') {
            sectionConfig.enabled = toBoolean(moduleValue, true)
            return
          }
          sectionConfig[moduleKey] = toBoolean(moduleValue, true)
        }
      )
      result[sectionKey] = sectionConfig
    })

    return result
  } catch {
    return defaults
  }
}

export function serializeSidebarModulesAdmin(
  config: SidebarModulesAdminConfig
): string {
  return JSON.stringify(config)
}

export type SidebarModuleTagValue = string | Record<string, string>
export type SidebarModuleTagsConfig = Record<string, SidebarModuleTagValue>

export const SIDEBAR_TAG_LANGUAGES = [
  { code: 'en', label: 'English' },
  { code: 'tr', label: 'Türkçe' },
  { code: 'zh', label: '简体中文' },
  { code: 'zh-TW', label: '繁體中文' },
  { code: 'fr', label: 'Français' },
  { code: 'ja', label: '日本語' },
  { code: 'ru', label: 'Русский' },
  { code: 'vi', label: 'Tiếng Việt' },
] as const

export const DEFAULT_SIDEBAR_TAG_COLOR = '#3b82f6'

export const SIDEBAR_TAG_COLOR_PRESETS = [
  { label: 'Blue', value: '#3b82f6' },
  { label: 'Indigo', value: '#6366f1' },
  { label: 'Violet', value: '#8b5cf6' },
  { label: 'Cyan', value: '#06b6d4' },
  { label: 'Emerald', value: '#10b981' },
  { label: 'Amber', value: '#f59e0b' },
  { label: 'Rose', value: '#f43f5e' },
  { label: 'Slate', value: '#64748b' },
] as const

const HEX_COLOR_RE = /^#[0-9a-fA-F]{6}$/

export function normalizeSidebarTagColor(
  value: string | null | undefined
): string {
  if (!value) return DEFAULT_SIDEBAR_TAG_COLOR
  const trimmed = value.trim()
  if (HEX_COLOR_RE.test(trimmed)) {
    return trimmed.toLowerCase()
  }
  return DEFAULT_SIDEBAR_TAG_COLOR
}

export function normalizeSidebarTagLang(lang: string | null | undefined): string {
  const raw = (lang ?? 'en').trim()
  if (!raw) return 'en'
  const lower = raw.toLowerCase()
  if (lower === 'zh-tw' || lower === 'zh-hk' || lower === 'zh-hant') return 'zh-TW'
  const base = lower.split('-')[0]
  if (SIDEBAR_TAG_LANGUAGES.some((l) => l.code === base)) return base
  return 'en'
}

export function resolveSidebarModuleTag(
  tags: SidebarModuleTagsConfig,
  moduleKey: string,
  lang?: string
): string {
  const entry = tags[moduleKey]
  if (!entry) return ''
  if (typeof entry === 'string') return entry.trim()
  const norm = normalizeSidebarTagLang(lang)
  if (entry[norm]?.trim()) return entry[norm].trim()
  if (entry.en?.trim()) return entry.en.trim()
  for (const val of Object.values(entry)) {
    if (val?.trim()) return val.trim()
  }
  return ''
}

export function getSidebarModuleTagForLang(
  tags: SidebarModuleTagsConfig,
  moduleKey: string,
  lang: string
): string {
  const entry = tags[moduleKey]
  if (!entry) return ''
  const norm = normalizeSidebarTagLang(lang)
  if (typeof entry === 'string') {
    return norm === 'en' ? entry : ''
  }
  return entry[norm] ?? ''
}

export function setSidebarModuleTagForLang(
  tags: SidebarModuleTagsConfig,
  moduleKey: string,
  lang: string,
  value: string
): SidebarModuleTagsConfig {
  const norm = normalizeSidebarTagLang(lang)
  const existing = tags[moduleKey]
  const map: Record<string, string> =
    typeof existing === 'string'
      ? existing.trim()
        ? { en: existing.trim() }
        : {}
      : existing && typeof existing === 'object'
        ? { ...existing }
        : {}
  const trimmed = value.slice(0, 24)
  if (trimmed.trim()) {
    map[norm] = trimmed
  } else {
    delete map[norm]
  }
  const next: SidebarModuleTagsConfig = { ...tags }
  if (Object.keys(map).length === 0) {
    delete next[moduleKey]
  } else {
    next[moduleKey] = map
  }
  return next
}

export function parseSidebarModuleTags(
  value: string | null | undefined
): SidebarModuleTagsConfig {
  if (!value || value.trim() === '') return {}
  try {
    const parsed = JSON.parse(value) as unknown
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return {}
    }
    const result: SidebarModuleTagsConfig = {}
    Object.entries(parsed as Record<string, unknown>).forEach(([key, raw]) => {
      if (typeof raw === 'string') {
        const trimmed = raw.trim().slice(0, 24)
        if (trimmed) {
          result[key] = trimmed
        }
        return
      }
      if (raw && typeof raw === 'object' && !Array.isArray(raw)) {
        const langMap: Record<string, string> = {}
        Object.entries(raw as Record<string, unknown>).forEach(([langKey, langVal]) => {
          if (typeof langVal !== 'string') return
          const trimmed = langVal.trim().slice(0, 24)
          if (trimmed) {
            langMap[langKey] = trimmed
          }
        })
        if (Object.keys(langMap).length > 0) {
          result[key] = langMap
        }
      }
    })
    return result
  } catch {
    return {}
  }
}

export function serializeSidebarModuleTags(
  tags: SidebarModuleTagsConfig
): string {
  const cleaned: SidebarModuleTagsConfig = {}
  Object.keys(tags)
    .sort()
    .forEach((key) => {
      const entry = tags[key]
      if (typeof entry === 'string') {
        const trimmed = entry.trim().slice(0, 24)
        if (trimmed) {
          cleaned[key] = trimmed
        }
        return
      }
      if (entry && typeof entry === 'object') {
        const langMap: Record<string, string> = {}
        Object.keys(entry)
          .sort()
          .forEach((langKey) => {
            const trimmed = (entry[langKey] ?? '').trim().slice(0, 24)
            if (trimmed) {
              langMap[langKey] = trimmed
            }
          })
        if (Object.keys(langMap).length > 0) {
          cleaned[key] = langMap
        }
      }
    })
  if (Object.keys(cleaned).length === 0) return ''
  return JSON.stringify(cleaned)
}
