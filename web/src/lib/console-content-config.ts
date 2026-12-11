export const SUPPORTED_CONTENT_LOCALES = [
  'en',
  'tr',
  'zh',
  'zh-TW',
  'fr',
  'ja',
  'ru',
  'vi',
] as const

export type ContentLocale = (typeof SUPPORTED_CONTENT_LOCALES)[number]

export type ContentTranslations = Record<
  string,
  Record<string, string | undefined>
>

export function parseContentTranslations(raw: string): ContentTranslations {
  try {
    return sanitizeNestedStringRecord(JSON.parse(raw))
  } catch {
    return {}
  }
}

export function resolveContentTranslation(
  translations: ContentTranslations | undefined,
  field: string,
  fallback: string | undefined,
  lang?: string
): string {
  const values: Record<string, string> = {}
  for (const [locale, fields] of Object.entries(translations ?? {})) {
    const value = fields?.[field]
    if (typeof value === 'string') values[locale] = value
  }
  return resolveLocalizedText(values, fallback ?? '', lang)
}

export const CONTENT_LOCALE_LABELS: Record<ContentLocale, string> = {
  en: 'English',
  tr: 'Türkçe',
  zh: '简体中文',
  'zh-TW': '繁體中文',
  fr: 'Français',
  ja: '日本語',
  ru: 'Русский',
  vi: 'Tiếng Việt',
}

export function normalizeContentLocale(lang?: string): ContentLocale {
  if (!lang) return 'en'
  const lower = lang.trim().toLowerCase()
  if (
    lower === 'zh-tw' ||
    lower === 'zh-hk' ||
    lower === 'zh-mo' ||
    lower.startsWith('zh-hant')
  ) {
    return 'zh-TW'
  }
  if (lower.startsWith('zh')) return 'zh'
  if (lower.startsWith('tr')) return 'tr'
  if (lower.startsWith('fr')) return 'fr'
  if (lower.startsWith('ja')) return 'ja'
  if (lower.startsWith('ru')) return 'ru'
  if (lower.startsWith('vi')) return 'vi'
  return 'en'
}

export function resolveLocalizedText(
  i18nMap: Record<string, string> | undefined,
  fallback: string,
  lang?: string
): string {
  const locale = normalizeContentLocale(lang)
  const exact = i18nMap?.[locale]?.trim()
  if (exact) return exact
  const en = i18nMap?.en?.trim()
  if (en) return en
  if (fallback.trim()) return fallback.trim()
  // Keep partial content configurations visible even when they only contain a
  // different language. Use a stable order, independent of JSON property order.
  for (const key of Object.keys(i18nMap ?? {}).sort()) {
    const available = i18nMap?.[key]?.trim()
    if (available) return available
  }
  return ''
}

export function resolveLocalizedLines(
  i18nMap: Record<string, string[]> | undefined,
  fallback: string[],
  lang?: string
): string[] {
  const locale = normalizeContentLocale(lang)
  const candidates = [i18nMap?.[locale], i18nMap?.en, fallback]
  for (const key of Object.keys(i18nMap ?? {}).sort()) {
    candidates.push(i18nMap?.[key])
  }
  for (const candidate of candidates) {
    const lines = sanitizeLines(candidate)
    if (lines.length > 0) return lines
  }
  return []
}

function sanitizeStringRecord(raw: unknown): Record<string, string> {
  if (!raw || typeof raw !== 'object') return {}
  const out: Record<string, string> = {}
  for (const [k, v] of Object.entries(raw as Record<string, unknown>)) {
    if (typeof v === 'string' && v.trim()) {
      out[k] = v.trim()
    }
  }
  return out
}

function sanitizeNestedStringRecord(
  raw: unknown
): Record<string, Record<string, string>> {
  if (!raw || typeof raw !== 'object') return {}
  const out: Record<string, Record<string, string>> = {}
  for (const [k, v] of Object.entries(raw as Record<string, unknown>)) {
    const inner = sanitizeStringRecord(v)
    if (Object.keys(inner).length > 0) {
      out[k] = inner
    }
  }
  return out
}

function sanitizeLines(raw: unknown): string[] {
  if (!Array.isArray(raw)) return []
  return raw
    .filter((line): line is string => typeof line === 'string')
    .map((line) => line.trim())
    .filter(Boolean)
}

function sanitizeLinesRecord(raw: unknown): Record<string, string[]> {
  if (!raw || typeof raw !== 'object') return {}
  const out: Record<string, string[]> = {}
  for (const [k, v] of Object.entries(raw as Record<string, unknown>)) {
    const lines = sanitizeLines(v)
    if (lines.length > 0) {
      out[k] = lines
    }
  }
  return out
}

function sanitizeNestedLinesRecord(
  raw: unknown
): Record<string, Record<string, string[]>> {
  if (!raw || typeof raw !== 'object') return {}
  const out: Record<string, Record<string, string[]>> = {}
  for (const [k, v] of Object.entries(raw as Record<string, unknown>)) {
    const inner = sanitizeLinesRecord(v)
    if (Object.keys(inner).length > 0) {
      out[k] = inner
    }
  }
  return out
}

export interface CustomModelTag {
  id: string
  tag: string
  description: string
  descriptions_i18n?: Record<string, string>
  enabled: boolean
}

export interface ModelTagsConfig {
  disabled_builtins: string[]
  builtin_descriptions: Record<string, string>
  builtin_descriptions_i18n: Record<string, Record<string, string>>
  custom_tags: CustomModelTag[]
}

export interface BuiltinModelTagSpec {
  tag: string
  defaultDescriptionKey: string
  requiresWebSearch?: boolean
}

export const BUILTIN_MODEL_TAGS: BuiltinModelTagSpec[] = [
  {
    tag: ':online',
    defaultDescriptionKey: 'Enables live web search before answering',
    requiresWebSearch: true,
  },
  {
    tag: ':floor',
    defaultDescriptionKey: 'Routes to the lowest-cost available channel',
  },
  {
    tag: ':nitro',
    defaultDescriptionKey: 'Routes to the fastest low-latency channel',
  },
]

export function parseModelTagsConfig(raw?: string): ModelTagsConfig {
  const fallback: ModelTagsConfig = {
    disabled_builtins: [],
    builtin_descriptions: {},
    builtin_descriptions_i18n: {},
    custom_tags: [],
  }
  if (!raw) return fallback
  try {
    const parsed = JSON.parse(raw) as Partial<ModelTagsConfig>
    return {
      disabled_builtins: Array.isArray(parsed.disabled_builtins)
        ? parsed.disabled_builtins.filter(
            (v): v is string => typeof v === 'string'
          )
        : [],
      builtin_descriptions:
        parsed.builtin_descriptions &&
        typeof parsed.builtin_descriptions === 'object'
          ? parsed.builtin_descriptions
          : {},
      builtin_descriptions_i18n: sanitizeNestedStringRecord(
        parsed.builtin_descriptions_i18n
      ),
      custom_tags: Array.isArray(parsed.custom_tags)
        ? parsed.custom_tags
            .filter(
              (item): item is CustomModelTag =>
                Boolean(item) &&
                typeof item.tag === 'string' &&
                item.tag.trim().length > 0
            )
            .map((item, idx) => ({
              id: item.id || `custom-${idx + 1}`,
              tag: item.tag.trim().startsWith(':')
                ? item.tag.trim()
                : `:${item.tag.trim()}`,
              description:
                typeof item.description === 'string' ? item.description : '',
              descriptions_i18n: sanitizeStringRecord(item.descriptions_i18n),
              enabled: item.enabled !== false,
            }))
        : [],
    }
  } catch {
    return fallback
  }
}

export interface PricingPageConfig {
  headline: string
  headline_i18n: Record<string, string>
  subtitle: string
  subtitle_i18n: Record<string, string>
  show_free_plan: boolean
  free_plan_title: string
  free_plan_title_i18n: Record<string, string>
  free_plan_subtitle: string
  free_plan_subtitle_i18n: Record<string, string>
  free_plan_price_label: string
  free_plan_cta: string
  free_plan_cta_i18n: Record<string, string>
  free_plan_features: string[]
  free_plan_features_i18n: Record<string, string[]>
  popular_plan_id: number | null
  plan_features: Record<string, string[]>
  plan_features_i18n: Record<string, Record<string, string[]>>
}

export const DEFAULT_PRICING_PAGE_CONFIG: PricingPageConfig = {
  headline: '',
  headline_i18n: {},
  subtitle: '',
  subtitle_i18n: {},
  show_free_plan: false,
  free_plan_title: '',
  free_plan_title_i18n: {},
  free_plan_subtitle: '',
  free_plan_subtitle_i18n: {},
  free_plan_price_label: '$0',
  free_plan_cta: '',
  free_plan_cta_i18n: {},
  free_plan_features: [],
  free_plan_features_i18n: {},
  popular_plan_id: null,
  plan_features: {},
  plan_features_i18n: {},
}

export function parsePricingPageConfig(raw?: string): PricingPageConfig {
  if (!raw) return { ...DEFAULT_PRICING_PAGE_CONFIG }
  try {
    const parsed = JSON.parse(raw) as Partial<PricingPageConfig>
    return {
      headline: typeof parsed.headline === 'string' ? parsed.headline : '',
      headline_i18n: sanitizeStringRecord(parsed.headline_i18n),
      subtitle: typeof parsed.subtitle === 'string' ? parsed.subtitle : '',
      subtitle_i18n: sanitizeStringRecord(parsed.subtitle_i18n),
      show_free_plan: Boolean(parsed.show_free_plan),
      free_plan_title:
        typeof parsed.free_plan_title === 'string'
          ? parsed.free_plan_title
          : '',
      free_plan_title_i18n: sanitizeStringRecord(parsed.free_plan_title_i18n),
      free_plan_subtitle:
        typeof parsed.free_plan_subtitle === 'string'
          ? parsed.free_plan_subtitle
          : '',
      free_plan_subtitle_i18n: sanitizeStringRecord(
        parsed.free_plan_subtitle_i18n
      ),
      free_plan_price_label:
        typeof parsed.free_plan_price_label === 'string' &&
        parsed.free_plan_price_label.trim()
          ? parsed.free_plan_price_label
          : '$0',
      free_plan_cta:
        typeof parsed.free_plan_cta === 'string' ? parsed.free_plan_cta : '',
      free_plan_cta_i18n: sanitizeStringRecord(parsed.free_plan_cta_i18n),
      free_plan_features: sanitizeLines(parsed.free_plan_features),
      free_plan_features_i18n: sanitizeLinesRecord(
        parsed.free_plan_features_i18n
      ),
      popular_plan_id:
        typeof parsed.popular_plan_id === 'number' && parsed.popular_plan_id > 0
          ? parsed.popular_plan_id
          : null,
      plan_features: sanitizeLinesRecord(parsed.plan_features),
      plan_features_i18n: sanitizeNestedLinesRecord(parsed.plan_features_i18n),
    }
  } catch {
    return { ...DEFAULT_PRICING_PAGE_CONFIG }
  }
}
