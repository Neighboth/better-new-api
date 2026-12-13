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
import axios from 'axios'
import { t } from 'i18next'

import { api } from '@/lib/api'

import { API_ENDPOINTS } from './constants'
import {
  EMPTY_PLAYGROUND_RUNTIME_CONFIG,
  type ChatCompletionRequest,
  type ChatCompletionResponse,
  type ImageGenerationRequest,
  type ImageGenerationResponse,
  type ModelOption,
  type GroupOption,
  type PlaygroundRuntimeConfig,
  type VideoGenerationRequest,
  type VideoGenerationResponse,
  type VideoTaskState,
  type WebSearchResponse,
} from './types'

/**
 * Send chat completion request (non-streaming)
 */
export async function sendChatCompletion(
  payload: ChatCompletionRequest,
  signal?: AbortSignal,
  timeout?: number
): Promise<ChatCompletionResponse> {
  const config: Record<string, unknown> = {
    signal,
    skipErrorHandler: true,
  }
  if (timeout) {
    config.timeout = timeout
  }
  const res = await api.post(API_ENDPOINTS.CHAT_COMPLETIONS, payload, config)
  return res.data
}

/**
 * Generate images from a prompt
 */
export async function generateImages(
  payload: ImageGenerationRequest,
  signal?: AbortSignal
): Promise<ImageGenerationResponse> {
  const res = await api.post(API_ENDPOINTS.IMAGE_GENERATIONS, payload, {
    signal,
    skipErrorHandler: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Get user available models
 */
export async function getUserModels(group: string): Promise<ModelOption[]> {
  const res = await api.get(API_ENDPOINTS.USER_MODELS, {
    params: { group },
  })
  const { data } = res

  if (!data.success || !Array.isArray(data.data)) {
    return []
  }

  return data.data.map((model: string) => ({
    label: model,
    value: model,
  }))
}

/**
 * Get user groups
 */
export async function getUserGroups(): Promise<GroupOption[]> {
  const res = await api.get(API_ENDPOINTS.USER_GROUPS)
  const { data } = res

  if (!data.success || !data.data) {
    return []
  }

  const groupData = data.data as Record<string, { desc: string; ratio: number }>

  // label is for button display (name only); desc is for dropdown content
  return Object.entries(groupData).map(([group, info]) => ({
    label: group,
    value: group,
    ratio: info.ratio,
    desc: info.desc,
  }))
}

/**
 * Runtime configuration of the playground, the studio and the tool toggles.
 * Falls back to the local defaults when the request fails so the playground
 * keeps working on older backends.
 */
export async function getPlaygroundRuntimeConfig(
  signal?: AbortSignal
): Promise<PlaygroundRuntimeConfig> {
  try {
    const res = await api.get('/api/playground/config', { signal })
    const data = res?.data?.data as Partial<PlaygroundRuntimeConfig> | undefined
    if (!data) return EMPTY_PLAYGROUND_RUNTIME_CONFIG
    return {
      web_search: {
        ...EMPTY_PLAYGROUND_RUNTIME_CONFIG.web_search,
        ...(data.web_search ?? {}),
      },
      image: {
        ...EMPTY_PLAYGROUND_RUNTIME_CONFIG.image,
        ...(data.image ?? {}),
      },
      video: {
        ...EMPTY_PLAYGROUND_RUNTIME_CONFIG.video,
        ...(data.video ?? {}),
      },
      studio: {
        ...EMPTY_PLAYGROUND_RUNTIME_CONFIG.studio,
        ...(data.studio ?? {}),
      },
      music: {
        enabled: Boolean(
          data.music?.enabled ??
          EMPTY_PLAYGROUND_RUNTIME_CONFIG.music?.enabled ??
          true
        ),
        models:
          data.music?.models ??
          EMPTY_PLAYGROUND_RUNTIME_CONFIG.music?.models ??
          [],
      },
      upscale: {
        enabled: Boolean(
          data.upscale?.enabled ??
          EMPTY_PLAYGROUND_RUNTIME_CONFIG.upscale?.enabled ??
          true
        ),
        models:
          data.upscale?.models ??
          EMPTY_PLAYGROUND_RUNTIME_CONFIG.upscale?.models ??
          [],
      },
      playground: {
        default_model: data.playground?.default_model ?? '',
        hidden_models: Array.isArray(data.playground?.hidden_models)
          ? data.playground.hidden_models
          : [],
        model_display_names:
          data.playground?.model_display_names &&
          typeof data.playground.model_display_names === 'object'
            ? data.playground.model_display_names
            : {},
      },
      code_execution: {
        ...EMPTY_PLAYGROUND_RUNTIME_CONFIG.code_execution,
        ...(data.code_execution ?? {}),
        enabled: Boolean(
          data.code_execution?.enabled ??
          EMPTY_PLAYGROUND_RUNTIME_CONFIG.code_execution?.enabled ??
          true
        ),
      },
    }
  } catch {
    return EMPTY_PLAYGROUND_RUNTIME_CONFIG
  }
}

/** Cloudflare answers an overloaded origin with 502 and a retry hint. */
function videoRetryDelayMs(error: unknown, attempt: number): number | null {
  if (!axios.isAxiosError(error)) return null
  const status = error.response?.status
  if (!status || ![429, 502, 503, 504].includes(status)) return null
  const headers = error.response?.headers as Record<string, unknown> | undefined
  const body = error.response?.data as Record<string, unknown> | undefined
  const nestedError = body?.error as Record<string, unknown> | undefined
  const raw =
    headers?.['retry-after'] ??
    headers?.['Retry-After'] ??
    body?.retry_after ??
    nestedError?.retry_after
  const seconds = Number.parseInt(String(raw ?? ''), 10)
  if (Number.isFinite(seconds) && seconds > 0) {
    return Math.min(seconds, 60) * 1000
  }
  return Math.min(2000 * 2 ** attempt, 15000)
}

async function postVideoWithRetry(
  payload: VideoGenerationRequest,
  signal?: AbortSignal
) {
  // Durable Studio submission is idempotent by item id, but a lost response
  // must be recovered from history, not automatically POSTed again.
  const maxAttempts = payload.metadata?.studio_async === true ? 1 : 3
  let lastError: unknown
  for (let attempt = 0; attempt < maxAttempts; attempt++) {
    try {
      return await api.post('/pg/videos/generations', payload, {
        signal,
        skipErrorHandler: true,
      } as Record<string, unknown>)
    } catch (error) {
      lastError = error
      if (signal?.aborted) throw error
      const delay = videoRetryDelayMs(error, attempt)
      if (delay === null || attempt === maxAttempts - 1) throw error
      await new Promise<void>((resolve, reject) => {
        const timer = setTimeout(resolve, delay)
        signal?.addEventListener(
          'abort',
          () => {
            clearTimeout(timer)
            reject(new DOMException('Aborted', 'AbortError'))
          },
          { once: true }
        )
      })
    }
  }
  throw lastError
}

/** Submit a video generation task (session authenticated). */
export async function generateVideo(
  payload: VideoGenerationRequest,
  signal?: AbortSignal
): Promise<VideoGenerationResponse> {
  const res = await postVideoWithRetry(payload, signal)
  const data = (res.data ?? {}) as VideoGenerationResponse & {
    code?: string
    message?: string
    success?: boolean
    error?: { message?: string }
  }

  // The task relay answers a failed submit with the task error envelope
  // ({code, message, status_code}) and an HTTP status the axios error path
  // treats as success (202/200). Surface it instead of pretending a task id is
  // missing.
  if (
    data.success === false ||
    data.error ||
    (data.code && data.code !== 'success')
  ) {
    throw new Error(
      data.error?.message || data.message || 'The video could not be submitted'
    )
  }

  // The upstream body carries the id of the provider, while the task is
  // polled by the id of this installation. The relay publishes it in a
  // header, without it the poll always misses the task ("the video task has
  // no id").
  const headers = res.headers as
    | { get?: (name: string) => string | null; [key: string]: unknown }
    | undefined
  const headerTaskId = String(
    headers?.get?.('x-new-api-task-id') ??
      headers?.['x-new-api-task-id'] ??
      headers?.['X-New-Api-Task-Id'] ??
      ''
  ).trim()
  if (headerTaskId) {
    data.task_id = headerTaskId
  }
  return data
}

/** Read one of the tasks of the current user. */
export async function getVideoTask(
  taskId: string,
  signal?: AbortSignal
): Promise<VideoTaskState | null> {
  const res = await api.get('/api/task/self', {
    params: { task_id: taskId, p: 1, page_size: 1 },
    signal,
  })
  const items = (res?.data?.data?.items ?? []) as VideoTaskState[]
  return items[0] ?? null
}

/**
 * Finds the video task the current user just submitted.
 *
 * Some deployments (a reverse proxy that strips unknown headers, a cached
 * response, a provider that answers without any id) never deliver the task id
 * to the browser. The task row itself always exists though, so the studio can
 * look it up: the newest video task of the user created after the submit call.
 */
export async function findLatestVideoTask(
  options: {
    model?: string
    studioItemId?: string
    sinceMs?: number
    signal?: AbortSignal
    minCreatedAt?: number
  } = {}
): Promise<VideoTaskState | null> {
  if (options.studioItemId) {
    const res = await api.get('/api/studio/items', {
      params: { item_id: options.studioItemId },
      signal: options.signal,
      skipErrorHandler: true,
    } as Record<string, unknown>)
    const rows = res.data?.data?.items as
      | Array<{ item_id: string; payload?: { taskId?: string } }>
      | undefined
    const taskId = rows?.find((row) => row.item_id === options.studioItemId)
      ?.payload?.taskId
    return taskId ? { task_id: taskId, status: 'pending' } : null
  }
  const res = await api.get('/api/task/self', {
    params: { p: 1, page_size: 10 },
    signal: options.signal,
    skipErrorHandler: true,
  } as Record<string, unknown>)
  const items = (res?.data?.data?.items ?? []) as Array<
    VideoTaskState & { properties?: { origin_model_name?: string } }
  >
  const since = (options.sinceMs ?? 0) / 1000
  const candidates = items.filter((item) => {
    if (!item?.task_id) return false
    const createdAt = Number(item.created_at ?? 0)
    if (since > 0 && createdAt > 0 && createdAt < since - 120) return false
    if (options.minCreatedAt && options.minCreatedAt > 0) {
      // A task row created before the anchor we already polled belongs to an
      // older submission; never rescue onto it.
      if (!(createdAt > 0) || createdAt < options.minCreatedAt - 1) {
        return false
      }
    }
    if (!options.model) return true
    const origin = item.properties?.origin_model_name
    return !origin || origin === options.model || item.action === 'video'
  })
  return candidates[0] ?? null
}

/** Run a web search through the SearXNG instance of the installation. */
export async function searchWeb(
  query: string,
  maxResults?: number,
  signal?: AbortSignal
): Promise<WebSearchResponse> {
  const res = await api.post(
    '/pg/web-search',
    { query, max_results: maxResults },
    { signal, skipErrorHandler: true } as Record<string, unknown>
  )
  if (res.data?.success === false) {
    throw new Error(res.data?.message || 'Web search failed')
  }
  const unwrapped = res.data?.data ?? res.data
  return unwrapped as WebSearchResponse
}

/** One fetched page, converted to readable markdown. */
export interface WebpageFetchResult {
  url: string
  title: string
  markdown: string
  bytes: number
  fetched: number
}

/**
 * Fetch one public page and read it as markdown. Only available when the
 * installation enables the blog research toggle (`web_search_blog` in the
 * runtime configuration). Use it to read pages found by `web_search`.
 */
export async function fetchWebpage(
  url: string,
  signal?: AbortSignal
): Promise<WebpageFetchResult> {
  const res = await api.post('/api/playground/fetch-webpage', { url }, {
    signal,
    skipErrorHandler: true,
  } as Record<string, unknown>)
  if (res.data?.success === false) {
    throw new Error(res.data?.message || 'Could not fetch the page')
  }
  const data = res.data?.data as WebpageFetchResult
  return data
}

export interface PlaygroundChatSummary {
  id: number
  chat_uuid: string
  title: string
  model: string
  share_id?: string
  last_accessed_at?: number
  created_at?: number
  updated_at?: number
}

export interface PlaygroundChatRecord extends PlaygroundChatSummary {
  messages_json: string
  artifact_files_json: string
  artifact_env_json: string
}

export async function listPlaygroundChats(): Promise<PlaygroundChatSummary[]> {
  try {
    const res = await api.get<{
      success?: boolean
      data?: PlaygroundChatSummary[]
    }>('/api/playground/chats', { skipErrorHandler: true } as Record<
      string,
      unknown
    >)
    return Array.isArray(res.data?.data) ? res.data.data : []
  } catch {
    return []
  }
}

export async function getPlaygroundChat(
  chatUUID: string
): Promise<PlaygroundChatRecord | null> {
  try {
    const res = await api.get<{
      success?: boolean
      data?: PlaygroundChatRecord
    }>(`/api/playground/chats/${encodeURIComponent(chatUUID)}`, {
      skipErrorHandler: true,
    } as Record<string, unknown>)
    return res.data?.data ?? null
  } catch {
    return null
  }
}

export async function savePlaygroundChat(payload: {
  chat_uuid: string
  title: string
  model: string
  messages_json: string
  artifact_files_json: string
  artifact_env_json: string
}): Promise<{
  chat_uuid: string
  share_id?: string
  share_url?: string
} | null> {
  try {
    const res = await api.post<{
      success?: boolean
      data?: { chat_uuid: string; share_id?: string; share_url?: string }
    }>('/api/playground/chats', payload, {
      skipErrorHandler: true,
    } as Record<string, unknown>)
    return res.data?.data ?? null
  } catch {
    return null
  }
}

export async function deletePlaygroundChat(chatUUID: string): Promise<boolean> {
  try {
    const res = await api.delete<{ success?: boolean }>(
      `/api/playground/chats/${encodeURIComponent(chatUUID)}`,
      { skipErrorHandler: true } as Record<string, unknown>
    )
    return Boolean(res.data?.success)
  } catch {
    return false
  }
}

export interface ExtractedDocumentImage {
  filename: string
  mime_type: string
  data_url: string
  size: number
}

export interface PlaygroundUploadedFile {
  filename: string
  size: number
  kind: string
  workspace_path: string
  extracted_text: string
  truncated?: boolean
  images?: ExtractedDocumentImage[]
}

export async function uploadPlaygroundFile(
  file: File,
  chatUUID: string
): Promise<PlaygroundUploadedFile> {
  const form = new FormData()
  form.append('file', file)
  form.append('filename', file.name)
  form.append('chat_uuid', chatUUID)
  try {
    const res = await api.post<{
      success?: boolean
      message?: string
      data?: PlaygroundUploadedFile
    }>('/api/playground/upload', form, {
      skipErrorHandler: true,
    } as Record<string, unknown>)
    if (!res.data?.success || !res.data.data) {
      throw new Error(res.data?.message || 'File upload failed')
    }
    return res.data.data
  } catch (error) {
    // The attachment menu shows err.message and this request opts out of the
    // global interceptor, so normalize the status here. Otherwise a proxy 413
    // surfaces as a raw "Request failed with status code 413" string.
    if (axios.isAxiosError(error)) {
      const body = error.response?.data as
        | { message?: string; error?: { message?: string } }
        | undefined
      if (error.response?.status === 413) {
        throw new Error(
          t('The file is too large. Please choose a smaller file.')
        )
      }
      const serverMessage = body?.error?.message || body?.message
      if (serverMessage) throw new Error(serverMessage)
    }
    throw error
  }
}

export async function downloadPlaygroundArtifactZip(
  chatUUID: string,
  fallbackTitle?: string
): Promise<void> {
  const res = await api.get<Blob>(
    `/api/playground/chats/${encodeURIComponent(chatUUID)}/artifact.zip`,
    {
      responseType: 'blob',
      skipErrorHandler: true,
    } as Record<string, unknown>
  )
  const blob =
    res.data instanceof Blob
      ? res.data
      : new Blob([res.data], { type: 'application/zip' })
  const url = URL.createObjectURL(blob)
  try {
    const cleanName = (fallbackTitle || `artifact-${chatUUID}`)
      .replaceAll(/[\\/:*?"<>|]+/g, '_')
      .trim()
    const filename = cleanName.toLowerCase().endsWith('.zip')
      ? cleanName
      : `${cleanName || 'artifact'}.zip`
    const a = document.createElement('a')
    a.href = url
    a.download = filename
    document.body.appendChild(a)
    a.click()
    a.remove()
  } finally {
    window.setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
}

export interface ArtifactRenderResponse {
  html: string
  stdout: string
  stderr: string
  exit_code: number
  content_type: string
  duration_ms: number
  runtime_tier?: string
}

export async function renderPlaygroundArtifact(payload: {
  chat_uuid: string
  files: Record<string, string>
  env?: Record<string, string>
  entry?: string
  /** Emulated request used when a PHP page submits a form or follows a link. */
  method?: string
  path?: string
  query?: Record<string, string>
  body?: Record<string, string>
}): Promise<ArtifactRenderResponse> {
  const res = await api.post<{
    success?: boolean
    message?: string
    data?: ArtifactRenderResponse
  }>('/api/playground/artifacts/render', payload, {
    skipErrorHandler: true,
  } as Record<string, unknown>)
  if (!res.data?.success || !res.data.data) {
    throw new Error(res.data?.message || 'Artifact execution failed')
  }
  return res.data.data
}

export async function renderPublicPlaygroundArtifact(
  shareId: string,
  entry?: string,
  request?: {
    method?: string
    path?: string
    query?: Record<string, string>
    body?: Record<string, string>
  }
): Promise<ArtifactRenderResponse> {
  const res = await api.post<{
    success?: boolean
    message?: string
    data?: ArtifactRenderResponse
  }>(
    `/api/public/artifacts/${encodeURIComponent(shareId)}/render`,
    { entry, ...request },
    { skipErrorHandler: true } as Record<string, unknown>
  )
  if (!res.data?.success || !res.data.data) {
    throw new Error(res.data?.message || 'Artifact execution failed')
  }
  return res.data.data
}

export interface SandboxExecutionResponse {
  language: string
  stdout: string
  stderr: string
  exit_code: number
  duration_ms: number
  files_created?: string[]
  truncated?: boolean
}

export async function executePlaygroundCode(
  payload: {
    chat_uuid: string
    language: string
    code: string
    wasm_base64?: string
    env?: Record<string, string>
  },
  signal?: AbortSignal
): Promise<SandboxExecutionResponse> {
  const res = await api.post<{
    success?: boolean
    message?: string
    data?: SandboxExecutionResponse
  }>('/api/playground/execute', payload, {
    signal,
    skipErrorHandler: true,
  } as Record<string, unknown>)
  if (!res.data?.success || !res.data.data) {
    throw new Error(res.data?.message || 'Code execution failed')
  }
  return res.data.data
}

export async function createPlaygroundDownloadFile(
  payload: {
    chat_uuid: string
    filename: string
    content?: string
    content_base64?: string
    workspace_path?: string
    zip_files?: Record<string, string>
    mime_type?: string
  },
  signal?: AbortSignal
): Promise<{
  file_uuid: string
  filename: string
  size_bytes: number
  mime_type?: string
  download_url: string
  expires_at?: number
}> {
  const res = await api.post<{
    success?: boolean
    message?: string
    data?: {
      file_uuid: string
      filename: string
      size_bytes: number
      mime_type?: string
      download_url: string
      expires_at?: number
    }
  }>('/api/playground/downloads/create', payload, {
    signal,
    skipErrorHandler: true,
  } as Record<string, unknown>)
  if (!res.data?.success || !res.data.data) {
    throw new Error(res.data?.message || 'Failed to create downloadable file')
  }
  return res.data.data
}
