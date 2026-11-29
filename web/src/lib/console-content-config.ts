export interface CustomModelTag {
  id: string
  tag: string
  description: string
  enabled: boolean
}

export interface ModelTagsConfig {
  disabled_builtins: string[]
  builtin_descriptions: Record<string, string>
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
    custom_tags: [],
  }
  if (!raw) return fallback
  try {
    const parsed = JSON.parse(raw) as Partial<ModelTagsConfig>
    return {
      disabled_builtins: Array.isArray(parsed.disabled_builtins)
        ? parsed.disabled_builtins.filter((v): v is string => typeof v === 'string')
        : [],
      builtin_descriptions:
        parsed.builtin_descriptions &&
        typeof parsed.builtin_descriptions === 'object'
          ? parsed.builtin_descriptions
          : {},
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
              description: typeof item.description === 'string' ? item.description : '',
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
  subtitle: string
  show_free_plan: boolean
  free_plan_title: string
  free_plan_subtitle: string
  free_plan_price_label: string
  free_plan_cta: string
  free_plan_features: string[]
  popular_plan_id: number | null
  plan_features: Record<string, string[]>
}

export const DEFAULT_PRICING_PAGE_CONFIG: PricingPageConfig = {
  headline: '',
  subtitle: '',
  show_free_plan: false,
  free_plan_title: '',
  free_plan_subtitle: '',
  free_plan_price_label: '$0',
  free_plan_cta: '',
  free_plan_features: [],
  popular_plan_id: null,
  plan_features: {},
}

export function parsePricingPageConfig(raw?: string): PricingPageConfig {
  if (!raw) return { ...DEFAULT_PRICING_PAGE_CONFIG }
  try {
    const parsed = JSON.parse(raw) as Partial<PricingPageConfig>
    const planFeatures: Record<string, string[]> = {}
    if (parsed.plan_features && typeof parsed.plan_features === 'object') {
      for (const [k, v] of Object.entries(parsed.plan_features)) {
        if (Array.isArray(v)) {
          planFeatures[k] = v
            .filter((line): line is string => typeof line === 'string')
            .map((line) => line.trim())
            .filter(Boolean)
        }
      }
    }
    return {
      headline: typeof parsed.headline === 'string' ? parsed.headline : '',
      subtitle: typeof parsed.subtitle === 'string' ? parsed.subtitle : '',
      show_free_plan: Boolean(parsed.show_free_plan),
      free_plan_title:
        typeof parsed.free_plan_title === 'string' ? parsed.free_plan_title : '',
      free_plan_subtitle:
        typeof parsed.free_plan_subtitle === 'string'
          ? parsed.free_plan_subtitle
          : '',
      free_plan_price_label:
        typeof parsed.free_plan_price_label === 'string' &&
        parsed.free_plan_price_label.trim()
          ? parsed.free_plan_price_label
          : '$0',
      free_plan_cta:
        typeof parsed.free_plan_cta === 'string' ? parsed.free_plan_cta : '',
      free_plan_features: Array.isArray(parsed.free_plan_features)
        ? parsed.free_plan_features
            .filter((line): line is string => typeof line === 'string')
            .map((line) => line.trim())
            .filter(Boolean)
        : [],
      popular_plan_id:
        typeof parsed.popular_plan_id === 'number' && parsed.popular_plan_id > 0
          ? parsed.popular_plan_id
          : null,
      plan_features: planFeatures,
    }
  } catch {
    return { ...DEFAULT_PRICING_PAGE_CONFIG }
  }
}
