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
import type { Message, ThoughtBlock, ToolEvent } from '../../types'

export type MessageRenderItem =
  | { kind: 'text'; key: string; text: string }
  | { kind: 'thought'; key: string; thought: ThoughtBlock }
  | { kind: 'tool-running'; key: string; event: ToolEvent }
  | { kind: 'tool-group'; key: string; events: ToolEvent[] }

function clampAnchor(
  anchor: number | undefined,
  contentLength: number
): number {
  if (anchor === undefined || Number.isNaN(anchor)) {
    return contentLength
  }
  return Math.max(0, Math.min(anchor, contentLength))
}

function thoughtTime(thought: ThoughtBlock): number {
  return thought.completedAt ?? thought.startedAt ?? 0
}

function toolTime(event: ToolEvent): number {
  return event.startedAt ?? event.completedAt ?? 0
}

/**
 * Merge thoughts that are only separated by whitespace. A tool call between
 * two thinking passes always keeps them apart: the second pass happened after
 * the tool ran and must render as its own block, not be appended to the first.
 */
export function mergeAdjacentThoughts(
  content: string,
  thoughts: ThoughtBlock[],
  toolEvents: ToolEvent[] = []
): ThoughtBlock[] {
  const sorted = [...thoughts].sort((a, b) => {
    const anchorDifference = a.anchor - b.anchor
    if (anchorDifference !== 0) return anchorDifference
    if (a.timelineOrder !== undefined && b.timelineOrder !== undefined) {
      return a.timelineOrder - b.timelineOrder
    }
    return thoughtTime(a) - thoughtTime(b)
  })
  const merged: ThoughtBlock[] = []

  for (const thought of sorted) {
    const previous = merged.at(-1)
    if (!previous) {
      merged.push({ ...thought })
      continue
    }

    const between = content.slice(previous.anchor, thought.anchor).trim()
    const toolSeparates = toolEvents.some((event) => {
      const anchor = clampAnchor(event.anchor, content.length)
      if (anchor > previous.anchor && anchor < thought.anchor) return true
      if (anchor === previous.anchor || anchor === thought.anchor) {
        if (
          previous.timelineOrder !== undefined &&
          event.timelineOrder !== undefined &&
          thought.timelineOrder !== undefined
        ) {
          return (
            event.timelineOrder > previous.timelineOrder &&
            event.timelineOrder < thought.timelineOrder
          )
        }
        const previousEnd = previous.completedAt ?? previous.startedAt ?? 0
        const nextStart =
          thought.startedAt ?? thought.completedAt ?? Number.MAX_SAFE_INTEGER
        const eventTime = toolTime(event)
        return eventTime >= previousEnd && eventTime <= nextStart
      }
      return false
    })

    if (between === '' && !toolSeparates) {
      previous.content = `${previous.content}\n\n${thought.content}`
      previous.completedAt = thought.completedAt ?? previous.completedAt
    } else {
      merged.push({ ...thought })
    }
  }

  return merged
}

/**
 * Split the assistant content at tool/thought anchors into an ordered list of
 * render items, so blocks appear exactly where the model produced them.
 */
export function buildMessageRenderItems(message: Message): MessageRenderItem[] {
  const content = message.versions[0]?.content ?? ''
  const nonThinkTools = (message.toolEvents ?? []).filter(
    (event) => event.name !== 'think'
  )
  const thoughts = mergeAdjacentThoughts(
    content,
    message.thoughts ?? [],
    nonThinkTools
  )
  const runningEvents = nonThinkTools.filter(
    (event) => event.status === 'running'
  )
  const finishedEvents = nonThinkTools.filter(
    (event) => event.status !== 'running'
  )

  type Positioned = {
    anchor: number
    time: number
    order: number
    timelineOrder?: number
    item: MessageRenderItem | { kind: 'tool-finished'; event: ToolEvent }
  }
  const positioned: Positioned[] = [
    ...thoughts.map((thought, order) => ({
      anchor: clampAnchor(thought.anchor, content.length),
      time: thoughtTime(thought),
      order,
      timelineOrder: thought.timelineOrder,
      item: { kind: 'thought' as const, key: thought.id, thought },
    })),
    ...finishedEvents.map((event, order) => ({
      anchor: clampAnchor(event.anchor, content.length),
      time: toolTime(event),
      order: thoughts.length + order,
      timelineOrder: event.timelineOrder,
      item: { kind: 'tool-finished' as const, event },
    })),
    ...runningEvents.map((event, order) => ({
      anchor: clampAnchor(event.anchor, content.length),
      time: toolTime(event),
      order: thoughts.length + finishedEvents.length + order,
      timelineOrder: event.timelineOrder,
      item: { kind: 'tool-running' as const, key: event.id, event },
    })),
  ]
  const hasCompleteTimeline = positioned.every(
    (entry) => entry.timelineOrder !== undefined
  )
  positioned.sort((a, b) => {
    const anchorDifference = a.anchor - b.anchor
    if (anchorDifference !== 0) return anchorDifference
    if (
      hasCompleteTimeline &&
      a.timelineOrder !== undefined &&
      b.timelineOrder !== undefined
    ) {
      return a.timelineOrder - b.timelineOrder
    }
    return a.time - b.time || a.order - b.order
  })

  const items: MessageRenderItem[] = []
  let cursor = 0
  for (let index = 0; index < positioned.length; index += 1) {
    const entry = positioned[index]
    const text = content.slice(cursor, entry.anchor)
    if (text) {
      items.push({ kind: 'text', key: `text-${cursor}`, text })
    }
    if (entry.item.kind === 'tool-finished') {
      const events = [entry.item.event]
      while (true) {
        const next = positioned[index + 1]
        if (
          !next ||
          next.anchor !== entry.anchor ||
          next.item.kind !== 'tool-finished'
        ) {
          break
        }
        events.push(next.item.event)
        index += 1
      }
      items.push({
        kind: 'tool-group',
        key: `tools-${entry.anchor}-${events.map((event) => event.id).join('-')}`,
        events,
      })
    } else {
      items.push(entry.item)
    }
    cursor = entry.anchor
  }

  const rest = content.slice(cursor)
  if (rest) {
    items.push({ kind: 'text', key: `text-${cursor}`, text: rest })
  }

  return items
}
