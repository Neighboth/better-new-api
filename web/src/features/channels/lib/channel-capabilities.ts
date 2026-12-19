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
import type { ChannelCapabilities } from '../types'

const CHAT_ENDPOINT_TYPES = new Set(['auto', 'openai', 'anthropic'])
const RESPONSES_ENDPOINT_TYPES = new Set([
  'openai-response',
  'openai-response-compact',
])

export function parseChannelCapabilities(
  setting: string | null | undefined
): ChannelCapabilities {
  if (!setting) return {}
  try {
    const parsed = JSON.parse(setting) as { capabilities?: unknown }
    const raw = parsed?.capabilities
    if (!raw || typeof raw !== 'object') return {}
    const value = raw as Record<string, unknown>
    const mode = value.endpoint_mode
    const capabilities: ChannelCapabilities = {}
    if (mode === 'chat_only' || mode === 'responses_only') {
      capabilities.endpoint_mode = mode
    }
    if (value.stream_only === true) {
      capabilities.stream_only = true
    }
    if (value.agent_only === true) {
      capabilities.agent_only = true
    }
    if (
      typeof value.max_context_tokens === 'number' &&
      Number.isInteger(value.max_context_tokens) &&
      value.max_context_tokens > 0
    ) {
      capabilities.max_context_tokens = value.max_context_tokens
    }
    return capabilities
  } catch {
    return {}
  }
}

/**
 * Returns whether an endpoint type in the channel test dialog is compatible
 * with the channel's configured capabilities.
 */
export function isEndpointAllowedByCapabilities(
  endpointType: string,
  capabilities: ChannelCapabilities
): boolean {
  if (endpointType === 'auto') {
    return true
  }
  const mode = capabilities.endpoint_mode ?? 'both'
  if (mode === 'chat_only' && !CHAT_ENDPOINT_TYPES.has(endpointType)) {
    return false
  }
  if (
    mode === 'responses_only' &&
    !RESPONSES_ENDPOINT_TYPES.has(endpointType)
  ) {
    return false
  }
  return true
}
