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
// Message types
export type MessageRole = 'user' | 'assistant' | 'system'

export type MessageStatus = 'loading' | 'streaming' | 'complete' | 'error'

export type PlaygroundMessageLayoutMode = 'alternating' | 'left'

export interface MessageVersion {
  id: string
  content: string
}

export interface MessageAttachment {
  url: string
  mediaType?: string
  filename?: string
}

export interface UploadedDocumentAttachment {
  id: string
  filename: string
  size: number
  kind: string
  workspace_path: string
  extracted_text: string
  truncated?: boolean
  image_count?: number
}

export interface DownloadCardItem {
  file_uuid: string
  filename: string
  size_bytes: number
  mime_type?: string
  download_url: string
  expires_at?: number
}

// Playground tool types
export type PlaygroundToolId =
  | 'generate_image'
  | 'generate_video'
  | 'web_search'
  | 'fetch_webpage'
  | 'execute_code'
  | 'artifacts'
  | 'create_download_file'
  | 'artifact_create'
  | 'artifact_update_file'
  | 'artifact_delete_file'
  | 'artifact_delete_all'
  | 'artifact_set_env'
  | 'artifact_diagram'
  | 'think'

// Toggleable user-facing Playground tools in the unified Tools popover.
export type AlwaysOnToolId =
  | 'generate_image'
  | 'generate_video'
  | 'web_search'
  | 'fetch_webpage'
  | 'execute_code'
  | 'artifacts'
  | 'create_download_file'

export type PlaygroundToolsEnabled = Record<AlwaysOnToolId, boolean>

export type ThinkingLevel = 'lite' | 'low' | 'medium' | 'high' | 'ultra'

export type ToolEventStatus = 'running' | 'done' | 'error'

export interface ToolEvent {
  id: string
  /** Tool name as called by the model; may be an unknown tool. */
  name: string
  status: ToolEventStatus
  summary?: string
  error?: string
  startedAt?: number
  completedAt?: number
  /** Monotonic order among reasoning and tool events at the same text offset. */
  timelineOrder?: number
  /**
   * Character offset into the assistant content where the call happened, so
   * transient indicators render at the usage position instead of the top.
   */
  anchor?: number
  /** Raw arguments JSON of the call, kept for API transcript replay. */
  arguments?: string
  /** Tool result payload sent back to the model, kept for transcript replay. */
  result?: string
}

/** A think-tool thought rendered exactly like a native reasoning block. */
export interface ThoughtBlock {
  id: string
  content: string
  /** Character offset into the assistant content where the thought occurred. */
  anchor: number
  startedAt?: number
  completedAt?: number
  /** Monotonic order among reasoning and tool events at the same text offset. */
  timelineOrder?: number
}

export interface Message {
  key: string
  from: MessageRole
  versions: MessageVersion[]
  attachments?: MessageAttachment[]
  documents?: UploadedDocumentAttachment[]
  downloads?: DownloadCardItem[]
  createdAt?: number
  startedAt?: number
  completedAt?: number
  durationMs?: number
  sources?: { href: string; title: string }[]
  toolEvents?: ToolEvent[]
  thoughts?: ThoughtBlock[]
  activeTool?: string | null
  reasoning?: {
    content: string
    duration: number
    startedAt?: number
    completedAt?: number
    durationMs?: number
    timelineOrder?: number
  }
  isReasoningStreaming?: boolean
  isReasoningComplete?: boolean
  isContentComplete?: boolean
  status?: MessageStatus
  errorCode?: string | null
}

// API payload types
export interface ToolCallFunction {
  name: string
  arguments: string
}

export interface ToolCall {
  id: string
  type: 'function'
  function: ToolCallFunction
}

export interface ChatCompletionMessage {
  role: MessageRole | 'tool'
  content: string | ContentPart[] | null
  tool_calls?: ToolCall[]
  tool_call_id?: string
  name?: string
}

export interface ChatCompletionTool {
  type: 'function'
  function: {
    name: string
    description: string
    parameters: Record<string, unknown>
  }
}

export interface ContentPart {
  type: 'text' | 'image_url'
  text?: string
  image_url?: {
    url: string
  }
}

export interface ChatCompletionRequest {
  model: string
  group?: string
  messages: ChatCompletionMessage[]
  stream: boolean
  temperature?: number
  top_p?: number
  max_tokens?: number
  frequency_penalty?: number
  presence_penalty?: number
  seed?: number
  tools?: ChatCompletionTool[]
  tool_choice?: 'auto'
  reasoning_effort?: 'none' | 'minimal' | 'low' | 'medium' | 'high'
  enable_thinking?: boolean
  thinking?: { type: 'enabled' | 'disabled'; budget_tokens?: number }
  chat_template_kwargs?: Record<string, unknown>
  think?: boolean
  response_format?: { type: 'json_object' | 'text' }
}

export interface ToolCallDelta {
  index: number
  id?: string
  type?: string
  function?: {
    name?: string
    arguments?: string
  }
}

export interface ChatCompletionChunk {
  id: string
  object: string
  created: number
  model: string
  choices: Array<{
    index: number
    delta: {
      role?: MessageRole
      content?: string
      reasoning_content?: string
      tool_calls?: ToolCallDelta[]
    }
    finish_reason: string | null
  }>
}

export interface ChatCompletionResponse {
  id: string
  object: string
  created: number
  model: string
  choices: Array<{
    index: number
    message: {
      role: MessageRole
      content: string
      reasoning_content?: string
      tool_calls?: ToolCall[]
    }
    finish_reason: string
  }>
  usage?: {
    prompt_tokens: number
    completion_tokens: number
    total_tokens: number
  }
}

export interface ImageGenerationRequest {
  model: string
  group?: string
  prompt: string
  n?: number
  size?: string
  quality?: string
  aspect_ratio?: string
  metadata?: Record<string, unknown>
}

export interface ImageGenerationResponse {
  created?: number
  data?: Array<{
    url?: string
    b64_json?: string
    revised_prompt?: string
  }>
}

export interface VideoGenerationRequest {
  model: string
  group?: string
  prompt: string
  duration?: number
  ratio?: string
  quality?: string
  image_url?: string
  metadata?: Record<string, unknown>
  start_frame?: string
  end_frame?: string
  reference_images?: string[]
  negative_prompt?: string
}

/** Submit response of the video endpoints (task based, polled afterwards). */
export interface VideoGenerationResponse {
  task_id?: string
  id?: string
  status?: string
  [key: string]: unknown
}

/** One task row of `/api/task/self`, used to poll a submitted video. */
export interface VideoTaskState {
  task_id: string
  status: string
  progress?: string
  result_url?: string
  fail_reason?: string
  /** Unix seconds, present on the rows of `/api/task/self`. */
  created_at?: number
  action?: string
  /** 1-based position in the Aepi capacity queue while status is `queued`. */
  queue_position?: number
  properties?: {
    input?: string
    origin_model_name?: string
    upstream_model_name?: string
  }
}

export interface WebSearchHit {
  title: string
  url: string
  content: string
}

export interface WebSearchResponse {
  query: string
  count: number
  results: WebSearchHit[]
  charged_quota?: number
}

/**
 * One image or video model with the options the administrator configured for
 * it. The studio shows exactly the options of the selected model.
 */
export interface MediaModelRuntime {
  custom_controls?: StudioCustomControl[]
  reference_file_limits?: import('@/features/studio/lib/reference-files').ReferenceFileLimits
  reference_image_weight?: number
  reference_audio_weight?: number
  reference_video_weight?: number
  model: string
  display_name?: string
  tag?: string
  sizes?: string[]
  qualities?: string[]
  ratios?: string[]
  durations?: number[]
  reference_image?: boolean
  /** Max reference images for this model (uploads + web-search-discovered combined). */
  max_reference_images?: number
  max_total_references?: number
  max_prompt_length?: number
  /** Conditional option rules, applied in order, last matching rule wins per field. */
  constraints?: MediaModelConstraintRuntime[]
  /** 'none' = no video edit, 'supported' = may edit an input video, 'only' = edit-only. */
  edit_mode?: 'none' | 'supported' | 'only'
  /** The model generates an audio track with the video. */
  audio?: boolean
  /** The model accepts audio reference clips/tracks. */
  audio_reference?: boolean
  max_audio_references?: number
  /** The model accepts video reference clips. */
  video_reference?: boolean
  max_video_references?: number
  default_size?: string
  default_quality?: string
  default_ratio?: string
  default_duration?: number
}

export type StudioCustomControl = {
  id: string
  label: string
  target: 'body' | 'header'
  name: string
  options: { label: string; value: unknown }[]
}

/** One conditional option rule for a model - see MediaModelConstraint in the backend. */
export interface MediaModelConstraintRuntime {
  min_image_references?: number
  min_audio_references?: number
  min_video_references?: number
  reference_image_weight?: number
  reference_audio_weight?: number
  reference_video_weight?: number
  durations?: number[]
  qualities?: string[]
  ratios?: string[]
  durations_only?: number[]
  qualities_only?: string[]
  ratios_only?: string[]
  /** 0 = no override, -1 = reference images disabled, >=1 = cap override. */
  max_reference_images?: number
  max_total_references?: number
  max_prompt_length?: number
  max_audio_references?: number
  max_video_references?: number
}

/**
 * Runtime configuration published by the administrator for the playground,
 * the studio and the web-search toggles.
 */
export interface PlaygroundRuntimeConfig {
  web_search: {
    playground: boolean
    discord: boolean
    live: boolean
    /** The blog AI generator may use web research when the administrator turns this on. */
    blog?: boolean
    /** The Studio prompt optimizer may search the web and the image index. */
    studio?: boolean
    configured: boolean
    price_per_search: number
    max_results: number
  }
  image: {
    enabled: boolean
    model: string
    /** Every configured image model with its own options. */
    models: MediaModelRuntime[]
    sizes: string[]
    default_size: string
    qualities: string[]
    default_quality: string
    default_count: number
  }
  video: {
    enabled: boolean
    model: string
    /** Every configured video model with its own options. */
    models: MediaModelRuntime[]
    durations: number[]
    default_duration: number
    ratios: string[]
    default_ratio: string
    qualities: string[]
    default_quality: string
    reference_image: boolean
    max_duration: number
    min_duration: number
  }
  studio: {
    enabled: boolean
    default_model?: string
    prompt_optimizer_enabled?: boolean
    /** First configured optimizer model - the default selector value. */
    prompt_optimizer_model?: string
    /** Every configured optimizer model in order; the first is the default. */
    prompt_optimizer_models?: string[]
    prompt_optimizer_system_prompt?: string
  }
  music: {
    enabled: boolean
    /** Models that may compose music in the playground. */
    models: MediaModelRuntime[]
  }
  upscale: {
    enabled: boolean
    /** Models that may upscale media in the playground. */
    models: MediaModelRuntime[]
  }
  playground?: {
    default_model?: string
    hidden_models?: string[]
    model_display_names?: Record<string, string>
  }
  code_execution?: {
    enabled: boolean
    per_container_ram_mb?: number
    per_container_storage_mb?: number
    per_container_cpu_percent?: number
    timeout_value?: number
    timeout_unit?: string
    global_max_ram_mb?: number
    global_max_storage_mb?: number
    global_max_cpu_percent?: number
    downloads_max_global_gb?: number
    downloads_retention_hours?: number
  }
}

export const EMPTY_PLAYGROUND_RUNTIME_CONFIG: PlaygroundRuntimeConfig = {
  web_search: {
    playground: false,
    discord: false,
    live: false,
    blog: false,
    studio: false,
    configured: false,
    price_per_search: 0,
    max_results: 5,
  },
  image: {
    enabled: true,
    model: '',
    models: [],
    sizes: ['1024x1024', '1024x1792', '1792x1024'],
    default_size: '1024x1024',
    qualities: ['standard', 'hd'],
    default_quality: 'standard',
    default_count: 1,
  },
  video: {
    enabled: false,
    model: '',
    models: [],
    durations: [5, 10],
    default_duration: 5,
    ratios: ['16:9', '9:16', '1:1'],
    default_ratio: '16:9',
    qualities: ['standard', 'high'],
    default_quality: 'standard',
    reference_image: false,
    min_duration: 5,
    max_duration: 10,
  },
  studio: {
    enabled: true,
    prompt_optimizer_models: [],
  },
  music: {
    enabled: true,
    models: [],
  },
  upscale: {
    enabled: true,
    models: [],
  },
  playground: {
    default_model: '',
    hidden_models: [],
    model_display_names: {},
  },
  code_execution: {
    enabled: true,
  },
}

// Configuration types
export interface PlaygroundConfig {
  model: string
  group: string
  temperature: number
  top_p: number
  max_tokens: number
  frequency_penalty: number
  presence_penalty: number
  seed: number | null
  stream: boolean
}

export interface ParameterEnabled {
  temperature: boolean
  top_p: boolean
  max_tokens: boolean
  frequency_penalty: boolean
  presence_penalty: boolean
  seed: boolean
}

// Model and group options
export interface ModelOption {
  label: string
  value: string
}

export interface GroupOption {
  label: string
  value: string
  ratio: number
  desc?: string
}
