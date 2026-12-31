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
// ----------------------------------------------------------------------------
// Pricing Types
// ----------------------------------------------------------------------------

export type PricingVendor = {
  id: number
  name: string
  icon?: string
  description?: string
}

export type PricingChannel = {
  id: number
  name: string
  type: number
  group: string
  input_price: number
  output_price: number
  cache_price?: number
  response_time: number
  tps?: number
  ttft?: number
  uptime?: number
  /**
   * Measured success rate of every hour of the last day, oldest first.
   *
   * One entry per hour of the window: the entry of an hour without requests is
   * null and keeps its place, so the strip draws the traffic of the day on the
   * hours that measured it instead of sliding it to the newest slots.
   */
  uptime_history?: (number | null)[]
}

export type PricingModel = {
  try_target?: 'playground' | 'studio' | ''
  id?: number
  model_name: string
  display_name?: string
  tagline?: string
  property_boxes?: string
  channels?: PricingChannel[]
  rank?: number
  description?: string
  icon?: string
  vendor_id?: number
  vendor_name?: string
  vendor_icon?: string
  vendor_description?: string
  quota_type: number
  model_ratio: number
  // The price of a cached request, the models that cache keep it here.
  cache_price?: number
  completion_ratio: number
  model_price?: number
  cache_ratio?: number | null
  create_cache_ratio?: number | null
  image_ratio?: number | null
  audio_ratio?: number | null
  audio_completion_ratio?: number | null
  enable_groups: string[]
  tags?: string
  supported_endpoint_types?: string[]
  key?: string
  group_ratio?: Record<string, number>
  /** Billing mode (e.g. "tiered_expr") used to flag dynamic pricing */
  video_second_prices?: Record<string, number>
  billing_mode?: string
  /** Raw expression describing dynamic / tiered billing */
  billing_expr?: string
  /** Pricing version returned by backend, useful for cache busting */
  pricing_version?: string
  /** Whether model is pinned to the top of Model Square */
  is_pinned?: boolean
  /** Custom sort order for pinned models */
  pin_order?: number
  /** Highlight color scheme or 'none' for pinned model card */
  pin_color?: string
  /** Model-specific announcement bar configuration */
  announcement_bar?: string
  artificial_analysis_id?: string
  artificial_analysis_disabled?: boolean
  official_status_provider?: string
  official_status_component?: string
  /**
   * The virtual Auto Model: it has no price of its own, the request is billed
   * as the model the router picks for it.
   */
  auto_model?: boolean
  /** Served only by agent-only channels (coding CLI clients). */
  agent_only?: boolean
  anonymous?: boolean
  /**
   * Optional model metadata fields reserved for backend-provided catalog data.
   * Keep them data-driven; do not synthesize display values on the client.
   */
  context_length?: number
  max_output_tokens?: number
  knowledge_cutoff?: string
  release_date?: string
  parameter_count?: string
  input_modalities?: Modality[]
  output_modalities?: Modality[]
  capabilities?: ModelCapability[]
}

/** Input/output modalities supported by a model. */
export type Modality = 'text' | 'image' | 'audio' | 'video' | 'file'

/** Functional capabilities a model exposes. */
export type ModelCapability =
  | 'function_calling'
  | 'streaming'
  | 'vision'
  | 'json_mode'
  | 'structured_output'
  | 'reasoning'
  | 'tools'
  | 'system_prompt'
  | 'web_search'
  | 'code_interpreter'
  | 'caching'
  | 'embeddings'

export type PricingData = {
  success: boolean
  message?: string
  data: PricingModel[]
  vendors: PricingVendor[]
  group_ratio: Record<string, number>
  usable_group: Record<string, { desc: string; ratio: number }>
  supported_endpoint: Record<string, string>
  auto_groups: string[]
  always_cache_hit?: boolean
}

export type TokenUnit = 'M' | 'K'
export type PriceType =
  | 'input'
  | 'output'
  | 'cache'
  | 'create_cache'
  | 'image'
  | 'audio_input'
  | 'audio_output'
export type QuotaType = 0 | 1 // 0: token-based, 1: per-request
