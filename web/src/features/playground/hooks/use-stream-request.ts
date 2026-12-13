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
import { useCallback, useEffect, useRef, useState } from 'react'
import { SSE } from 'sse.js'

import { getFreshAuthHeaders } from '@/lib/api'

import { API_ENDPOINTS, ERROR_MESSAGES } from '../constants'
import {
  getStreamReadyStateError,
  isStreamClosedReadyState,
  isStreamDoneMessage,
  parseStreamErrorDetails,
  parseStreamMessageUpdates,
  parseStreamToolCallDeltas,
  stopsModelRetry,
} from '../lib'
import type { ChatCompletionRequest, ToolCallDelta } from '../types'

export interface StreamEventSource {
  readyState?: number
  autoReconnect?: boolean
  retryCount?: number
  maxRetries?: number | null
  lastEventId?: string
  addEventListener: (
    type: string,
    listener: (
      event: Event & {
        data?: string
        readyState?: number
        responseCode?: number
      }
    ) => void
  ) => void
  close: () => void
  stream: () => void
}

interface StreamRequestCallbacks {
  onUpdate: (type: 'reasoning' | 'content', chunk: string) => void
  onComplete: () => void
  onError: (
    error: string,
    errorCode?: string,
    status?: number,
    restrictedModel?: string
  ) => void
  onToolCallDelta?: (deltas: ToolCallDelta[]) => void
}

interface StreamRequestControllerRuntime {
  getHeaders: () => Promise<Record<string, string>>
  createSource: (
    payload: ChatCompletionRequest,
    headers: Record<string, string>,
    options?: { continuation?: boolean }
  ) => StreamEventSource
  setStreaming: (streaming: boolean) => void
}

const MAX_CONTINUATION_ATTEMPTS = 2

// Sent as a hidden user turn when the buffered resume window is gone (session
// expired, gateway restarted, another node served the reconnect). The new
// request is routed to a fresh channel, and the model is told to continue the
// interrupted answer without repeating what the user already saw.
const CONTINUATION_INSTRUCTION =
  'The previous response was interrupted by a network error. Continue exactly from the point where it stopped. Do not repeat or rephrase anything already written, do not add a preamble, and do not mention this instruction.'

export function createStreamRequestController(
  runtime: StreamRequestControllerRuntime
) {
  let source: StreamEventSource | null = null
  let generation = 0

  const closeActiveSource = (target: StreamEventSource) => {
    target.close()
    if (source === target) {
      source = null
      runtime.setStreaming(false)
    }
  }

  const send = async (
    payload: ChatCompletionRequest,
    callbacks: StreamRequestCallbacks
  ) => {
    const requestGeneration = generation + 1
    generation = requestGeneration
    const previousSource = source
    source = null
    previousSource?.close()
    runtime.setStreaming(false)

    let headers: Record<string, string>
    try {
      headers = await runtime.getHeaders()
    } catch (error: unknown) {
      if (generation !== requestGeneration) return
      callbacks.onError(
        error instanceof Error
          ? error.message
          : ERROR_MESSAGES.STREAM_START_ERROR
      )
      return
    }
    if (generation !== requestGeneration) return

    let completed = false
    let continuationAttempts = 0
    // Every content delta seen so far, across attempts. This is what the
    // continuation request sends back so the next model resumes instead of
    // starting over.
    let partialText = ''

    const collectPartial = (data: string) => {
      try {
        const parsed = JSON.parse(data) as {
          choices?: Array<{ delta?: { content?: unknown } }>
        }
        const content = parsed.choices?.[0]?.delta?.content
        if (typeof content === 'string' && content) {
          partialText += content
        }
      } catch {
        // Malformed frames are reported by the regular SSE parser below.
      }
    }

    const startAttempt = (
      attemptPayload: ChatCompletionRequest,
      continuation: boolean
    ) => {
      if (generation !== requestGeneration) return

      const nextSource = runtime.createSource(attemptPayload, headers, {
        continuation,
      })
      source = nextSource
      runtime.setStreaming(true)

      const isCurrent = () =>
        generation === requestGeneration && source === nextSource

      // sse.js retries a broken stream with the Last-Event-ID header; the
      // gateway replays only the missed frames and continues the generation.
      // Surface an error only when the retry budget is exhausted or the server
      // rejected the request outright.
      const willAutoReconnect = () => {
        if (!nextSource.autoReconnect) return false
        if (nextSource.maxRetries == null) return true
        return (nextSource.retryCount ?? 0) < nextSource.maxRetries
      }

      const handleError: StreamRequestCallbacks['onError'] = (
        errorMessage,
        errorCode,
        status,
        restrictedModel
      ) => {
        if (!isCurrent() || completed) return
        completed = true
        closeActiveSource(nextSource)
        callbacks.onError(errorMessage, errorCode, status, restrictedModel)
      }

      // The replay window is gone (410) or retries were exhausted. Instead of
      // failing, resend the whole conversation plus the partial answer to a
      // fresh channel and ask it to continue from the cut-off point.
      const continueWithPartial = () => {
        if (!isCurrent() || completed) return
        if (
          !partialText.trim() ||
          continuationAttempts >= MAX_CONTINUATION_ATTEMPTS
        ) {
          handleError(ERROR_MESSAGES.CONNECTION_CLOSED)
          return
        }
        continuationAttempts += 1
        nextSource.close()
        if (source === nextSource) {
          source = null
        }
        const continuationPayload: ChatCompletionRequest = {
          ...payload,
          messages: [
            ...payload.messages,
            { role: 'assistant', content: partialText },
            { role: 'user', content: CONTINUATION_INSTRUCTION },
          ],
        }
        startAttempt(continuationPayload, true)
      }

      nextSource.addEventListener('open', (event) => {
        if (!isCurrent() || completed) return
        if (nextSource.lastEventId) return
        const responseHeaders = (
          event as Event & {
            headers?: Record<string, string[]>
          }
        ).headers
        const sessionId = responseHeaders?.['x-stream-session']?.[0]
        if (sessionId) {
          // Remember the session before the first frame arrives so a drop
          // during the first token can still resume from the beginning.
          nextSource.lastEventId = `${sessionId}:0`
        }
      })

      nextSource.addEventListener('message', (event) => {
        if (!isCurrent() || completed) return
        const data = event.data ?? ''
        if (isStreamDoneMessage(data)) {
          completed = true
          closeActiveSource(nextSource)
          callbacks.onComplete()
          return
        }

        collectPartial(data)

        try {
          const updates = parseStreamMessageUpdates(data)

          for (const update of updates) {
            callbacks.onUpdate(update.type, update.chunk)
          }

          const toolCallDeltas = parseStreamToolCallDeltas(data)
          if (toolCallDeltas.length > 0) {
            callbacks.onToolCallDelta?.(toolCallDeltas)
          }
        } catch (error) {
          // eslint-disable-next-line no-console
          console.error('Failed to parse SSE message:', error)
          handleError(ERROR_MESSAGES.PARSE_ERROR)
        }
      })

      nextSource.addEventListener('error', (event) => {
        if (!isCurrent() || completed) return
        const responseCode = event.responseCode
        if (responseCode === 410) {
          continueWithPartial()
          return
        }
        const { errorCode, errorMessage, restrictedModel } =
          parseStreamErrorDetails(event.data)
        if (
          stopsModelRetry(responseCode, errorCode) ||
          (responseCode && responseCode >= 400 && responseCode < 500)
        ) {
          handleError(errorMessage, errorCode, responseCode, restrictedModel)
          return
        }
        if (willAutoReconnect()) {
          // Keep the UI in the streaming state; sse.js opens a new request
          // with Last-Event-ID and the gateway replays the missed frames.
          return
        }
        if (!isStreamClosedReadyState(nextSource.readyState)) {
          // eslint-disable-next-line no-console
          console.error('SSE Error:', event)
          handleError(errorMessage, errorCode, responseCode, restrictedModel)
        }
      })

      nextSource.addEventListener('readystatechange', (event) => {
        if (!isCurrent() || completed) return
        if (isStreamClosedReadyState(event.readyState)) {
          // While a retry is pending, a closed ready state is expected;
          // sse.js re-opens the request with Last-Event-ID and the gateway
          // replays the missed frames. Once the retry budget is gone, let
          // another channel finish the answer.
          if (willAutoReconnect()) return
          continueWithPartial()
          return
        }
        const errorMessage = getStreamReadyStateError(
          event.readyState,
          nextSource
        )

        if (errorMessage) {
          handleError(errorMessage)
        }
      })

      try {
        if (!isCurrent()) return
        nextSource.stream()
      } catch (error: unknown) {
        if (!isCurrent() || completed) return
        // eslint-disable-next-line no-console
        console.error('Failed to start SSE stream:', error)
        handleError(ERROR_MESSAGES.STREAM_START_ERROR)
      }
    }

    startAttempt(payload, false)
  }

  const cancel = (notify: boolean) => {
    generation += 1
    const activeSource = source
    source = null
    activeSource?.close()
    if (notify) runtime.setStreaming(false)
  }

  const stop = () => cancel(true)
  const dispose = () => cancel(false)

  return { send, stop, dispose }
}

/**
 * Hook for handling streaming chat completion requests
 */
export function useStreamRequest() {
  const [isStreaming, setIsStreaming] = useState(false)
  const controllerRef = useRef<ReturnType<
    typeof createStreamRequestController
  > | null>(null)
  if (!controllerRef.current) {
    controllerRef.current = createStreamRequestController({
      getHeaders: getFreshAuthHeaders,
      createSource: (payload, headers, options) =>
        new SSE(API_ENDPOINTS.CHAT_COMPLETIONS, {
          headers: {
            ...headers,
            'X-Stream-Resume': '1',
            ...(options?.continuation ? { 'X-Stream-Continuation': '1' } : {}),
          },
          method: 'POST',
          payload: JSON.stringify(payload),
          autoReconnect: true,
          reconnectDelay: 1200,
          maxRetries: 4,
          useLastEventId: true,
        }) as StreamEventSource,
      setStreaming: setIsStreaming,
    })
  }

  const sendStreamRequest = useCallback(
    (
      payload: ChatCompletionRequest,
      onUpdate: (type: 'reasoning' | 'content', chunk: string) => void,
      onComplete: () => void,
      onError: StreamRequestCallbacks['onError'],
      onToolCallDelta?: (deltas: ToolCallDelta[]) => void
    ) =>
      controllerRef.current?.send(payload, {
        onUpdate,
        onComplete,
        onError,
        onToolCallDelta,
      }),
    []
  )

  const stopStream = useCallback(() => {
    controllerRef.current?.stop()
  }, [])

  useEffect(
    () => () => {
      controllerRef.current?.dispose()
    },
    []
  )

  return {
    sendStreamRequest,
    stopStream,
    isStreaming,
  }
}
