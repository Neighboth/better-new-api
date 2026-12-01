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
import { nanoid } from 'nanoid'

import type {
  DownloadCardItem,
  Message,
  MessageAttachment,
  ToolEvent,
} from '../../types'
import { getCurrentVersion } from './message-utils'

/**
 * Record a tool call that just started executing on the assistant message and
 * flag the tool as actively used so the UI can show a "using tool" indicator.
 * The anchor pins the call to its position in the streamed content.
 */
export function applyToolEventStart(
  message: Message,
  event: ToolEvent
): Message {
  const contentLength = getCurrentVersion(message).content.length
  const existing = (message.toolEvents ?? []).find(
    (item) => item.id === event.id
  )
  if (existing) {
    // The streaming delta already created a placeholder so the user sees the
    // indicator while the call is still arriving; keep its original anchor and
    // fill in the final arguments/name without duplicating the row.
    return {
      ...message,
      toolEvents: (message.toolEvents ?? []).map((item) =>
        item.id === event.id
          ? {
              ...item,
              ...event,
              anchor: item.anchor ?? event.anchor ?? contentLength,
              startedAt: item.startedAt ?? event.startedAt,
            }
          : item
      ),
      activeTool: event.name,
    }
  }
  return {
    ...message,
    toolEvents: [
      ...(message.toolEvents ?? []),
      { ...event, anchor: event.anchor ?? contentLength },
    ],
    activeTool: event.name,
  }
}

export type ToolEventFinish = {
  status: 'done' | 'error'
  summary?: string
  error?: string
  attachments?: MessageAttachment[]
  downloads?: DownloadCardItem[]
  sources?: { href: string; title: string }[]
  thought?: string
  /** Result payload sent to the model, kept for transcript replay. */
  result?: string
}

/**
 * Resolve a running tool event with its outcome. Generated media, download
 * cards, and search sources are folded into the message here.
 */
export function applyToolEventFinish(
  message: Message,
  toolCallId: string,
  finish: ToolEventFinish
): Message {
  const toolEvents = (message.toolEvents ?? []).map((event) =>
    event.id === toolCallId
      ? {
          ...event,
          status: finish.status,
          summary: finish.summary ?? event.summary,
          error: finish.error,
          completedAt: Date.now(),
          result: finish.result ?? event.result,
        }
      : event
  )

  const updated: Message = { ...message, toolEvents }

  if (finish.thought) {
    const event = toolEvents.find((item) => item.id === toolCallId)
    updated.thoughts = [
      ...(message.thoughts ?? []),
      {
        id: nanoid(),
        content: finish.thought,
        anchor: event?.anchor ?? getCurrentVersion(message).content.length,
        startedAt: event?.startedAt,
        completedAt: event?.completedAt,
      },
    ]
  }
  if (finish.attachments?.length) {
    updated.attachments = [
      ...(message.attachments ?? []),
      ...finish.attachments,
    ]
  }
  if (finish.downloads?.length) {
    const existingIds = new Set(
      (message.downloads ?? []).map((item) => item.file_uuid)
    )
    updated.downloads = [
      ...(message.downloads ?? []),
      ...finish.downloads.filter((item) => !existingIds.has(item.file_uuid)),
    ]
  }
  if (finish.sources?.length) {
    const existingHrefs = new Set(
      (message.sources ?? []).map((source) => source.href)
    )
    updated.sources = [
      ...(message.sources ?? []),
      ...finish.sources.filter((source) => !existingHrefs.has(source.href)),
    ]
  }

  return updated
}

/**
 * Short human-readable summary of a tool call shown next to its badge while
 * the call is still running (before the outcome summary is known).
 */
export function summarizeToolCallArguments(
  args: Record<string, unknown> | null
): string | undefined {
  if (!args) {
    return undefined
  }

  const value = args.prompt ?? args.query ?? args.url
  if (typeof value === 'string' && value.trim()) {
    const trimmed = value.trim()
    return trimmed.length > 80 ? `${trimmed.slice(0, 80)}…` : trimmed
  }

  return undefined
}
