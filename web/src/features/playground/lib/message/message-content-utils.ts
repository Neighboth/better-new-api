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
import { MESSAGE_ROLES, MESSAGE_STATUS } from '../../constants'
import type { Message } from '../../types'
import { parseThinkTags } from './message-reasoning-utils'

type MessageContentStateBase = {
  displayContent: string
  hasSources: boolean
  isAssistant: boolean
  showLoader: boolean
  showMessageContent: boolean
  sources: NonNullable<Message['sources']>
}

type MessageContentState = MessageContentStateBase &
  (
    | {
        hasReasoning: true
        reasoningContent: string
      }
    | {
        hasReasoning: false
        reasoningContent: undefined
      }
  )

function shouldShowMessageLoader(
  message: Message,
  isAssistant: boolean,
  versionContent: string
): boolean {
  return (
    isAssistant &&
    !message.isReasoningStreaming &&
    (message.status === MESSAGE_STATUS.LOADING ||
      (message.status === MESSAGE_STATUS.STREAMING && !versionContent))
  )
}

function shouldShowMessageContent(
  _message: Message,
  versionContent: string
): boolean {
  // Visible text must never disappear while a later reasoning pass streams in:
  // hiding the whole message on `isReasoningStreaming` made text between tool
  // calls blink out and reappear seconds later. Think tags are already stripped
  // from the displayed content, so there is nothing to hide.
  return versionContent.length > 0
}

/**
 * User messages keep their literal whitespace (indentation, tabs, repeated
 * spaces, blank lines) unless they contain Markdown the user asked to render.
 * Markdown normalizes leading whitespace, which silently destroyed indented
 * prompts and pasted snippets in the user bubble.
 */
export function shouldRenderUserMarkdown(text: string): boolean {
  return (
    /(^|\n)\s*(```|~~~)/.test(text) ||
    /(^|\n)\s{0,3}#{1,6}\s/.test(text) ||
    /(^|\n)\s{0,3}>\s/.test(text) ||
    /(^|\n)\s{0,3}([-*+]|\d+[.)])\s+/.test(text) ||
    /(^|\n)\s{0,3}([-*_])(?:\s*\2){2,}\s*(\n|$)/.test(text) ||
    /(^|\n)\s*\|?(\s*:?-+:?\s*\|)+\s*:?-+:?\s*\|?\s*(\n|$)/.test(text) ||
    /`[^`\n]+`/.test(text) ||
    /\*\*[^*\n]+\*\*|__[^_\n]+__|~~[^~\n]+~~/.test(text) ||
    /!?\[[^\]\n]+\]\([^)\n]+\)/.test(text) ||
    /<[a-z][a-z0-9-]*(\s[^>]*)?>/i.test(text)
  )
}

function getDisplayContent(message: Message, versionContent: string): string {
  if (message.from !== MESSAGE_ROLES.ASSISTANT) {
    return versionContent
  }

  if (!versionContent.includes('<think>')) {
    return versionContent
  }

  return parseThinkTags(versionContent).visibleContent
}

export function getMessageContentState(
  message: Message,
  versionContent: string
): MessageContentState {
  const isAssistant = message.from === MESSAGE_ROLES.ASSISTANT
  const sources = message.sources ?? []
  const reasoningContent = isAssistant ? message.reasoning?.content : undefined
  const showLoader = shouldShowMessageLoader(
    message,
    isAssistant,
    versionContent
  )
  const showMessageContent = shouldShowMessageContent(message, versionContent)

  const baseState: MessageContentStateBase = {
    displayContent: getDisplayContent(message, versionContent),
    hasSources: sources.length > 0,
    isAssistant,
    showLoader,
    showMessageContent,
    sources,
  }

  if (reasoningContent) {
    return {
      ...baseState,
      hasReasoning: true,
      reasoningContent,
    }
  }

  return {
    ...baseState,
    hasReasoning: false,
    reasoningContent: undefined,
  }
}
