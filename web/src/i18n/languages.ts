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
export const INTERFACE_LANGUAGE_OPTIONS = [
  { code: 'zhCN', flag: '🇨🇳', label: '简体中文' },
  { code: 'en', flag: '🇬🇧', label: 'English' },
  { code: 'fr', flag: '🇫🇷', label: 'Français' },
  { code: 'ru', flag: '🇷🇺', label: 'Русский' },
  { code: 'ja', flag: '🇯🇵', label: '日本語' },
  { code: 'vi', flag: '🇻🇳', label: 'Tiếng Việt' },
  { code: 'zhTW', flag: '🇹🇼', label: '繁體中文' },
  { code: 'tr', flag: '🇹🇷', label: 'Türkçe' },
] as const

export type InterfaceLanguageCode =
  (typeof INTERFACE_LANGUAGE_OPTIONS)[number]['code']

// Deterministic order for hreflang alternates and navigation metadata.
export const INTERFACE_LANGUAGE_CODES: readonly InterfaceLanguageCode[] = [
  'en',
  'tr',
  'zhCN',
  'zhTW',
  'fr',
  'ru',
  'ja',
  'vi',
]

const INTERFACE_LANGUAGE_BCP47: Record<InterfaceLanguageCode, string> = {
  zhCN: 'zh-CN',
  en: 'en',
  fr: 'fr',
  ru: 'ru',
  ja: 'ja',
  vi: 'vi',
  zhTW: 'zh-TW',
  tr: 'tr',
}

const INTERFACE_LANGUAGE_QUERY: Record<InterfaceLanguageCode, string> = {
  zhCN: 'zh_CN',
  en: 'en',
  fr: 'fr',
  ru: 'ru',
  ja: 'ja',
  vi: 'vi',
  zhTW: 'zh_TW',
  tr: 'tr',
}

function asInterfaceLanguageCode(value?: string | null): InterfaceLanguageCode {
  const normalized = normalizeInterfaceLanguage(value)
  return normalized as InterfaceLanguageCode
}

export function interfaceLanguageHreflang(value?: string | null): string {
  return INTERFACE_LANGUAGE_BCP47[asInterfaceLanguageCode(value)] ?? 'en'
}

export function interfaceLanguageQueryCode(value?: string | null): string {
  return INTERFACE_LANGUAGE_QUERY[asInterfaceLanguageCode(value)] ?? 'en'
}

/**
 * Flag emoji for an interface language code. Falls back to a globe so the
 * switcher always renders something meaningful for unknown codes.
 */
export function getInterfaceLanguageFlag(code?: string | null): string {
  const normalized = normalizeInterfaceLanguage(code)
  const option = INTERFACE_LANGUAGE_OPTIONS.find(
    (lang) => lang.code === normalized
  )
  return option?.flag ?? '🌐'
}

export function normalizeInterfaceLanguage(value?: string | null): string {
  if (!value) return 'en'

  const normalized = value.trim().replaceAll('_', '-').toLowerCase()
  if (
    normalized === 'zh-tw' ||
    normalized === 'zh-hk' ||
    normalized === 'zh-mo' ||
    normalized === 'zh-hant' ||
    normalized === 'zhtw'
  ) {
    return 'zhTW'
  }
  if (
    normalized === 'zh-cn' ||
    normalized === 'zh-hans' ||
    normalized === 'zh' ||
    normalized === 'zhcn'
  ) {
    return 'zhCN'
  }

  const exact = INTERFACE_LANGUAGE_OPTIONS.find(
    (lang) => lang.code.toLowerCase() === normalized
  )
  if (exact) return exact.code
  const primary = normalized.split('-')[0]
  const matched = INTERFACE_LANGUAGE_OPTIONS.find(
    (lang) => lang.code.toLowerCase() === primary
  )
  return matched?.code ?? 'en'
}

/**
 * Map a browser-detected locale onto the interface language codes this project
 * uses with i18next (`zhCN` / `zhTW`).
 *
 * Browsers report standard BCP-47 tags (`zh-CN`, `zh-TW`, `zh-Hant`, `zh`, ...),
 * but `supportedLngs`/resources use the non-standard camelCase codes, so without
 * this mapping a Chinese browser would never match and fall back to English.
 * Non-Chinese codes are returned unchanged so i18next's own `supportedLngs`
 * matching still applies (e.g. `fr-FR` -> `fr`, `ja` -> `ja`).
 */
export function convertDetectedLanguage(value: string): string {
  const lower = value.trim().replaceAll('_', '-').toLowerCase()
  if (
    lower === 'zh-tw' ||
    lower === 'zh-hk' ||
    lower === 'zh-mo' ||
    lower.startsWith('zh-hant') ||
    lower === 'zhtw'
  ) {
    return 'zhTW'
  }
  if (lower.startsWith('zh')) {
    return 'zhCN'
  }
  const prefix = lower.split('-')[0]
  if (['en', 'fr', 'ru', 'ja', 'vi', 'tr'].includes(prefix)) {
    return prefix
  }
  return value
}

/**
 * Convert an interface language code (the values i18next uses, such as `zhCN` /
 * `zhTW`) into a valid BCP-47 locale tag that the `Intl.*` APIs accept.
 *
 * `new Intl.NumberFormat('zhCN')` throws `RangeError: Invalid language tag`, so
 * any locale derived from `i18n.language` / `i18n.resolvedLanguage` MUST be run
 * through this before it reaches an `Intl` constructor. Unknown values fall back
 * to `undefined`, which makes `Intl` use the runtime default locale.
 */
export function toIntlLocale(value?: string | null): string | undefined {
  if (!value) return undefined
  switch (value) {
    case 'zhCN':
      return 'zh-CN'
    case 'zhTW':
      return 'zh-TW'
    case 'tr':
      return 'tr-TR'
    default:
      break
  }
  try {
    return Intl.getCanonicalLocales(value)[0]
  } catch {
    return undefined
  }
}
