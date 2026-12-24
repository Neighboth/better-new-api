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
  createPlaygroundDownloadFile,
  executePlaygroundCode,
  fetchWebpage,
  generateImages,
  generateVideo,
  searchWeb,
} from '../../api'
import { ERROR_MESSAGES } from '../../constants'
import type {
  DownloadCardItem,
  MessageAttachment,
  ModelOption,
  PlaygroundConfig,
  PlaygroundRuntimeConfig,
  PlaygroundToolId,
} from '../../types'
import { toGeneratedImageAttachments } from '../message/image-message-utils'
import { isImageCapableModel, pickImageModel } from '../model-capabilities'
import {
  parseRequestErrorDetails,
  stopsModelRetry,
} from '../streaming/request-error-utils'
import {
  getNumberArg,
  getStringArg,
  parseToolArguments,
} from './tool-call-utils'
import {
  pollVideoTask,
  resolveSubmittedTaskIdWithLookup,
} from './video-task-utils'

export interface ArtifactToolActions {
  createProject: (
    title: string,
    files: Record<string, string>,
    env?: Record<string, string>
  ) => void
  updateFile: (path: string, content: string) => void
  deleteFile: (path: string) => void
  clearAll: () => void
  setEnv: (key: string, value: string, remove?: boolean) => void
  getEnv: () => Record<string, string>
}

export interface ToolExecutionOutcome {
  /** JSON or text payload sent back to the model as the tool message content. */
  content: string
  /** Short human-readable summary shown on the tool event badge. */
  summary?: string
  /** Generated images/videos attached to the assistant message. */
  attachments?: MessageAttachment[]
  /** Claude-style downloadable file cards attached to the assistant message. */
  downloads?: DownloadCardItem[]
  /** Search hit links surfaced in the message sources block. */
  sources?: { href: string; title: string }[]
  /** Reasoning text recorded by the think tool, shown as a thought block. */
  thought?: string
}

export interface ToolExecutionContext {
  config: PlaygroundConfig
  chatUUID?: string
  /** Available chat models, used to fall back to an image-capable one. */
  models?: ModelOption[]
  /** Administrator configuration of the media models and the tools. */
  runtime?: PlaygroundRuntimeConfig
  /** Live callbacks mutating the split-screen Artifacts workspace. */
  artifactActions?: ArtifactToolActions
  signal?: AbortSignal
}

function requireArgs(argumentsJson: string): Record<string, unknown> {
  const args = parseToolArguments(argumentsJson)
  if (!args) {
    throw new Error(ERROR_MESSAGES.TOOL_ARGS_INVALID)
  }
  return args
}

async function executeGenerateImage(
  args: Record<string, unknown>,
  ctx: ToolExecutionContext
): Promise<ToolExecutionOutcome> {
  const prompt = getStringArg(args, 'prompt')
  if (!prompt) {
    throw new Error(ERROR_MESSAGES.IMAGE_PROMPT_REQUIRED)
  }

  const candidates = [ctx.config.model]
  const fallbackModel = pickImageModel(ctx.models ?? [], ctx.config.model)
  if (fallbackModel && fallbackModel !== ctx.config.model) {
    candidates.push(fallbackModel)
  }

  let lastError: unknown = null
  for (const model of candidates) {
    try {
      const response = await generateImages(
        { model, group: ctx.config.group, prompt, n: 1 },
        ctx.signal
      )
      const attachments = toGeneratedImageAttachments(response, prompt)
      if (attachments.length === 0) {
        throw new Error(ERROR_MESSAGES.IMAGE_EMPTY_RESULT)
      }

      return {
        content: JSON.stringify({
          note: 'The generated image is displayed to the user in the chat.',
          model,
          images: attachments.map((attachment) =>
            attachment.url.startsWith('data:')
              ? '[inline image]'
              : attachment.url
          ),
        }),
        summary: prompt,
        attachments,
      }
    } catch (error) {
      const { status, errorCode } = parseRequestErrorDetails(error)
      if (ctx.signal?.aborted || stopsModelRetry(status, errorCode)) {
        throw error
      }
      lastError = error
    }
  }

  if (!fallbackModel && !isImageCapableModel(ctx.config.model)) {
    throw new Error(ERROR_MESSAGES.IMAGE_MODEL_UNAVAILABLE)
  }

  const { errorMessage } = parseRequestErrorDetails(lastError)
  throw new Error(errorMessage)
}

function executeThink(args: Record<string, unknown>): ToolExecutionOutcome {
  const thought = getStringArg(args, 'thought')
  if (!thought) {
    throw new Error(ERROR_MESSAGES.TOOL_ARGS_INVALID)
  }

  return {
    content: JSON.stringify({ recorded: true }),
    thought,
  }
}

async function executeGenerateVideo(
  args: Record<string, unknown>,
  ctx: ToolExecutionContext
): Promise<ToolExecutionOutcome> {
  const prompt = getStringArg(args, 'prompt')
  if (!prompt) {
    throw new Error(ERROR_MESSAGES.VIDEO_PROMPT_REQUIRED)
  }

  const submittedAt = Date.now()
  const videoConfig = ctx.runtime?.video
  const model = videoConfig?.model?.trim() || ctx.config.model
  const minDuration = videoConfig?.min_duration || 1
  const maxDuration = videoConfig?.max_duration || 60
  const duration = getNumberArg(
    args,
    'duration',
    videoConfig?.default_duration || minDuration,
    minDuration,
    maxDuration
  )
  const ratioArg = getStringArg(args, 'ratio')
  const ratio =
    ratioArg &&
    (!videoConfig?.ratios?.length || videoConfig.ratios.includes(ratioArg))
      ? ratioArg
      : videoConfig?.default_ratio || ''

  const submitted = await generateVideo(
    {
      model,
      group: ctx.config.group,
      prompt,
      duration,
      ratio: ratio || undefined,
      quality: videoConfig?.default_quality || undefined,
    },
    ctx.signal
  )

  const taskId = await resolveSubmittedTaskIdWithLookup(submitted, {
    model,
    submittedAt,
    signal: ctx.signal,
  })
  if (!taskId) {
    throw new Error(ERROR_MESSAGES.VIDEO_TASK_FAILED)
  }

  const finished = await pollVideoTask(taskId, ctx.signal, (minCreatedAt) =>
    resolveSubmittedTaskIdWithLookup(submitted, {
      model,
      submittedAt,
      signal: ctx.signal,
      minCreatedAt,
    })
  )
  if (!finished.result_url) {
    throw new Error(finished.fail_reason || ERROR_MESSAGES.VIDEO_TASK_FAILED)
  }

  const attachments: MessageAttachment[] = [
    {
      url: finished.result_url,
      mediaType: 'video/mp4',
      filename: `${prompt.slice(0, 60) || 'video'}.mp4`,
    },
  ]

  return {
    content: JSON.stringify({
      note: 'The generated video is displayed to the user in the chat.',
      model,
      duration,
      ratio: ratio || null,
      url: finished.result_url,
    }),
    summary: prompt,
    attachments,
  }
}

async function executeWebSearch(
  args: Record<string, unknown>,
  ctx: ToolExecutionContext
): Promise<ToolExecutionOutcome> {
  const query = getStringArg(args, 'query')
  if (!query) {
    throw new Error(ERROR_MESSAGES.SEARCH_QUERY_REQUIRED)
  }
  const maxResults = getNumberArg(args, 'max_results', 5, 1, 10)

  let payload
  try {
    payload = await searchWeb(query, maxResults, ctx.signal)
  } catch (error) {
    if (ctx.signal?.aborted) throw error
    const { errorMessage } = parseRequestErrorDetails(error)
    throw new Error(errorMessage || ERROR_MESSAGES.WEB_SEARCH_FAILED)
  }

  const results = Array.isArray(payload?.results) ? payload.results : []
  if (results.length === 0) {
    return {
      content: JSON.stringify({ query, results: [], note: 'No result found.' }),
      summary: query,
    }
  }

  const lines = results.map((hit, index) =>
    `[${index + 1}] ${hit.title}\n${hit.url}\n${hit.content || ''}`.trim()
  )

  return {
    content: `Web search results for "${query}":\n\n${lines.join('\n\n')}`,
    summary: query,
    sources: results.map((hit) => ({ href: hit.url, title: hit.title })),
  }
}

async function executeFetchWebpage(
  args: Record<string, unknown>,
  ctx: ToolExecutionContext
): Promise<ToolExecutionOutcome> {
  const targetUrl = getStringArg(args, 'url')
  if (!targetUrl) {
    throw new Error(ERROR_MESSAGES.PAGE_URL_INVALID)
  }
  try {
    const page = await fetchWebpage(targetUrl, ctx.signal)
    return {
      content: JSON.stringify({
        url: page.url,
        title: page.title,
        markdown: page.markdown,
        requires_javascript: page.requires_javascript === true,
      }),
      summary: page.title || targetUrl,
      sources: [{ href: page.url, title: page.title || page.url }],
    }
  } catch (error) {
    if (ctx.signal?.aborted) throw error
    const { errorMessage } = parseRequestErrorDetails(error)
    throw new Error(errorMessage || ERROR_MESSAGES.PAGE_FETCH_FAILED)
  }
}

async function executeCodeTool(
  args: Record<string, unknown>,
  ctx: ToolExecutionContext
): Promise<ToolExecutionOutcome> {
  const language = getStringArg(args, 'language') || 'javascript'
  const code = getStringArg(args, 'code')
  if (!code) {
    throw new Error(ERROR_MESSAGES.TOOL_ARGS_INVALID)
  }
  const env = ctx.artifactActions?.getEnv() ?? {}
  const res = await executePlaygroundCode(
    {
      chat_uuid: ctx.chatUUID || 'default',
      language,
      code,
      env,
    },
    ctx.signal
  )
  return {
    content: JSON.stringify(res),
    summary: `${res.language} (exit ${res.exit_code}, ${res.duration_ms}ms)`,
  }
}

function executeArtifactCreate(
  args: Record<string, unknown>,
  ctx: ToolExecutionContext
): ToolExecutionOutcome {
  const title = getStringArg(args, 'title') || 'Artifact'
  const rawFiles = args.files
  const files: Record<string, string> = {}
  if (rawFiles && typeof rawFiles === 'object' && !Array.isArray(rawFiles)) {
    for (const [k, v] of Object.entries(rawFiles as Record<string, unknown>)) {
      if (typeof v === 'string') {
        files[k.replace(/^\/+/, '')] = v
      }
    }
  }
  if (Object.keys(files).length === 0) {
    throw new Error('At least one file is required to create an artifact')
  }
  const env: Record<string, string> | undefined =
    args.env && typeof args.env === 'object' && !Array.isArray(args.env)
      ? Object.fromEntries(
          Object.entries(args.env as Record<string, unknown>).map(([k, v]) => [
            k,
            String(v ?? ''),
          ])
        )
      : undefined
  ctx.artifactActions?.createProject(title, files, env)
  return {
    content: JSON.stringify({
      ok: true,
      title,
      files: Object.keys(files),
      note: 'Artifact is now open in the live split-screen preview pane.',
    }),
    summary: `${title} (${Object.keys(files).length} files)`,
  }
}

function executeArtifactUpdateFile(
  args: Record<string, unknown>,
  ctx: ToolExecutionContext
): ToolExecutionOutcome {
  const path = getStringArg(args, 'path')?.replace(/^\/+/, '')
  const content = typeof args.content === 'string' ? args.content : ''
  if (!path) throw new Error('path is required')
  ctx.artifactActions?.updateFile(path, content)
  return {
    content: JSON.stringify({ ok: true, path, bytes: content.length }),
    summary: path,
  }
}

function executeArtifactDeleteFile(
  args: Record<string, unknown>,
  ctx: ToolExecutionContext
): ToolExecutionOutcome {
  const path = getStringArg(args, 'path')?.replace(/^\/+/, '')
  if (!path) throw new Error('path is required')
  ctx.artifactActions?.deleteFile(path)
  return {
    content: JSON.stringify({ ok: true, deleted: path }),
    summary: path,
  }
}

function executeArtifactDeleteAll(
  ctx: ToolExecutionContext
): ToolExecutionOutcome {
  ctx.artifactActions?.clearAll()
  return {
    content: JSON.stringify({ ok: true, cleared: true }),
    summary: 'Cleared artifact',
  }
}

function executeArtifactSetEnv(
  args: Record<string, unknown>,
  ctx: ToolExecutionContext
): ToolExecutionOutcome {
  const key = getStringArg(args, 'key')
  if (!key) throw new Error('key is required')
  const value = typeof args.value === 'string' ? args.value : ''
  const remove = Boolean(args.remove)
  ctx.artifactActions?.setEnv(key, value, remove)
  return {
    content: JSON.stringify({ ok: true, key, removed: remove }),
    summary: remove ? `Removed ${key}` : `Set ${key}`,
  }
}

function executeArtifactDiagram(
  args: Record<string, unknown>,
  ctx: ToolExecutionContext
): ToolExecutionOutcome {
  const title = getStringArg(args, 'title') || 'Diagram'
  const mermaid = getStringArg(args, 'mermaid')
  if (!mermaid) throw new Error('mermaid diagram definition is required')
  ctx.artifactActions?.createProject(title, { 'diagram.mmd': mermaid })
  return {
    content: JSON.stringify({
      ok: true,
      title,
      file: 'diagram.mmd',
      note: 'Mermaid diagram is now rendered in the live Artifacts preview pane.',
    }),
    summary: title,
  }
}

async function executeCreateDownloadFile(
  args: Record<string, unknown>,
  ctx: ToolExecutionContext
): Promise<ToolExecutionOutcome> {
  const filename = getStringArg(args, 'filename')
  if (!filename) throw new Error('filename is required')
  const content = typeof args.content === 'string' ? args.content : undefined
  const workspacePath = getStringArg(args, 'workspace_path') || undefined
  const zipFiles =
    args.zip_files &&
    typeof args.zip_files === 'object' &&
    !Array.isArray(args.zip_files)
      ? Object.fromEntries(
          Object.entries(args.zip_files as Record<string, unknown>).map(
            ([k, v]) => [k, String(v ?? '')]
          )
        )
      : undefined

  const created = await createPlaygroundDownloadFile(
    {
      chat_uuid: ctx.chatUUID || 'default',
      filename,
      content,
      workspace_path: workspacePath,
      zip_files: zipFiles,
    },
    ctx.signal
  )

  const origin =
    typeof window !== 'undefined' && window.location?.origin
      ? window.location.origin
      : ''
  const fullDownloadUrl = origin
    ? `${origin}${created.download_url}`
    : created.download_url
  const inlinePlaceholder = `[[download:${created.file_uuid}]]`

  return {
    content: JSON.stringify({
      ok: true,
      ...created,
      full_download_url: fullDownloadUrl,
      inline_placeholder: inlinePlaceholder,
      note: `File created successfully. Place the token ${inlinePlaceholder} at the exact position in your response where you want the clickable download card to render inline (otherwise it will appear at the end of your message). Direct download URL: ${fullDownloadUrl}`,
    }),
    summary: created.filename,
    downloads: [created],
  }
}

/**
 * Execute a playground tool call on the client. Throws an Error whose message
 * is forwarded to the model as the tool error payload.
 */
export async function executePlaygroundTool(
  name: PlaygroundToolId,
  argumentsJson: string,
  ctx: ToolExecutionContext
): Promise<ToolExecutionOutcome> {
  const args = requireArgs(argumentsJson)

  switch (name) {
    case 'generate_image':
      return executeGenerateImage(args, ctx)
    case 'generate_video':
      return executeGenerateVideo(args, ctx)
    case 'web_search':
      return executeWebSearch(args, ctx)
    case 'fetch_webpage':
      return executeFetchWebpage(args, ctx)
    case 'execute_code':
      return executeCodeTool(args, ctx)
    case 'artifact_create':
      return executeArtifactCreate(args, ctx)
    case 'artifact_update_file':
      return executeArtifactUpdateFile(args, ctx)
    case 'artifact_delete_file':
      return executeArtifactDeleteFile(args, ctx)
    case 'artifact_delete_all':
      return executeArtifactDeleteAll(ctx)
    case 'artifact_set_env':
      return executeArtifactSetEnv(args, ctx)
    case 'artifact_diagram':
      return executeArtifactDiagram(args, ctx)
    case 'create_download_file':
      return executeCreateDownloadFile(args, ctx)
    case 'think':
      return executeThink(args)
    case 'artifacts':
      throw new Error(ERROR_MESSAGES.TOOL_ARGS_INVALID)
  }
}
