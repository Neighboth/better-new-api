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
import { useCallback, useEffect, useRef, useState } from 'react'

import { findLatestVideoTask } from '@/features/playground/api'
import { toGeneratedImageAttachments } from '@/features/playground/lib/message/image-message-utils'
import { parseRequestErrorDetails } from '@/features/playground/lib/streaming/request-error-utils'
import { api } from '@/lib/api'

import {
  generateImages as submitImageGeneration,
  generateVideo as submitVideoGeneration,
  pollVideoTask,
  pollStudioGeneration,
  resolveSubmittedTaskIdWithLookup,
} from '../api'
import { putStudioVideo, deleteStudioVideo } from '../lib/studio-indexeddb'
import {
  mergeStudioItems,
  isStudioItem,
  stripVolatileMediaFields,
  STUDIO_ITEMS_PURGED_EVENT,
} from '../lib/studio-sync'
import type { StudioItem, StudioItemDetails } from '../types'

/** Streams a remote or same-origin media URL into this browser's IndexedDB. */
async function importVideoToIndexedDB(
  itemId: string,
  url: string
): Promise<boolean> {
  try {
    if (!url) return false
    let target = url
    if (!url.startsWith('/') && url.startsWith('http')) {
      target = `/api/media/cache?nostore=1&url=${encodeURIComponent(url)}`
    }
    const response = await fetch(target)
    if (!response.ok) return false
    const blob = await response.blob()
    if (blob.size === 0) return false
    await putStudioVideo(itemId, blob)
    // Free the server-side copy so the user's quota is not consumed.
    if (url.startsWith('/uploads/')) {
      try {
        await api.delete('/api/media/file', { params: { url } })
      } catch {
        // best effort - the file remains on the server but playback still works from IndexedDB
      }
    }
    return true
  } catch {
    return false
  }
}

/** Downloads a video into IndexedDB when the user's server-side storage is
 * full (or the server copy is gone), so new generations survive even though
 * they will not be stored on the server. */
async function storageStatsFull(): Promise<boolean> {
  try {
    const res = await api.get('/api/media/storage', {
      skipErrorHandler: true,
    } as Record<string, unknown>)
    const used = Number(res?.data?.data?.used_bytes ?? 0)
    const limit = Number(res?.data?.data?.limit_bytes ?? 0)
    return limit > 0 && used >= limit
  } catch {
    return false
  }
}

/** When the user is over the storage cap, import the finished video into this
 * browser's IndexedDB and drop the server-side reference. Returns true when
 * the item now lives in IndexedDB. */
async function maybePersistLocalOnly(
  itemId: string,
  urls: string[]
): Promise<string[] | null> {
  if (urls.length === 0) return null
  if (!(await storageStatsFull())) return null
  const target = urls[0]
  if (typeof target !== 'string' || !target) return null
  const ok = await importVideoToIndexedDB(itemId, target)
  return ok ? [] : null
}

type ImageParams = {
  prompt: string
  model: string
  mode?: StudioItem['mode']
  group?: string
  size?: string
  quality?: string
  ratio?: string
  count?: number
  /** Reference images attached by the user - they anchor the prompt rewrite. */
  referenceImages?: string[]
  /** Effective cap for reference images (0 = disabled). */
  referenceCap?: number
  /** Extra metadata forwarded to the relay (studio_optimize, optimizer_model…). */
  metadata?: Record<string, unknown>
}

type VideoParams = {
  prompt: string
  model: string
  mode?: StudioItem['mode']
  group?: string
  duration?: number
  ratio?: string
  quality?: string
  imageUrl?: string
  sourceMedia?: StudioItemDetails['sourceMedia']
  startFrame?: string
  endFrame?: string
  /** Image reference images (uploads) - capped by the model's rules. */
  referenceImages?: string[]
  /** Audio reference clips - appended to the job's reference list after images. */
  audioReferences?: string[]
  /** Video reference clips - appended after image and audio references. */
  videoReferences?: string[]
  /** Effective cap for image references from the model's option rules (0 = disabled). */
  referenceCap?: number
  negativePrompt?: string
  /** Extra metadata forwarded to the upstream adapter (audio flag, edit operation…). */
  metadata?: Record<string, unknown>
}

type ChainContext = {
  controller: AbortController
  itemId: string
  patchItem: (id: string, patch: Partial<StudioItem>) => void
  model: string
  group?: string
  ratio?: string
  imageUrl?: string
  referenceImages?: string[]
  negativePrompt?: string
  metadata?: Record<string, unknown>
}

class PendingVideoTaskError extends Error {}

async function runVideoChunk(
  ctx: ChainContext,
  chunkPrompt: string,
  chunkStartFrame: string | undefined,
  chunkEndFrame: string | undefined,
  preferredDuration: string | number | undefined,
  preferredQuality: string | undefined,
  negativePrompt?: string,
  referenceImages?: string[]
): Promise<{ url: string; duration: number; quality: string }> {
  const { controller, itemId, patchItem } = ctx
  // A failed submit must not silently change the user's settings (or submit
  // several billable jobs when the first response merely lost its task id).
  const preferredNum = Number(preferredDuration)
  const curDuration =
    Number.isFinite(preferredNum) && preferredNum > 0
      ? Math.floor(preferredNum)
      : undefined
  const curQuality = preferredQuality
  const referenceImagesForChunk = referenceImages ?? ctx.referenceImages
  if (controller.signal.aborted) {
    throw new Error('Cancelled')
  }

  const submittedAt = Date.now()
  const submitted = await submitVideoGeneration(
    {
      model: ctx.model,
      group: ctx.group,
      prompt: chunkPrompt,
      duration: curDuration,
      ratio: ctx.ratio,
      quality: curQuality,
      image_url: ctx.imageUrl,
      start_frame: chunkStartFrame,
      end_frame: chunkEndFrame,
      reference_images: referenceImagesForChunk,
      negative_prompt: negativePrompt ?? ctx.negativePrompt,
      metadata: {
        ...ctx.metadata,
        start_frame: chunkStartFrame,
        end_frame: chunkEndFrame,
        reference_images: referenceImagesForChunk,
        negative_prompt: negativePrompt ?? ctx.negativePrompt,
      },
    },
    controller.signal
  )

  const taskId = await resolveSubmittedTaskIdWithLookup(submitted, {
    model: ctx.model,
    studioItemId: itemId,
    submittedAt,
    signal: controller.signal,
  })

  if (!taskId) {
    throw new PendingVideoTaskError('The video task is being recovered')
  }

  patchItem(itemId, { taskId })

  const finished = await pollVideoTask(
    taskId,
    controller.signal,
    (minCreatedAt) =>
      resolveSubmittedTaskIdWithLookup(submitted, {
        model: ctx.model,
        studioItemId: itemId,
        submittedAt,
        signal: controller.signal,
        minCreatedAt,
      }),
    (progress) => {
      const parsed = Number.parseFloat(String(progress))
      const clamped = Number.isFinite(parsed)
        ? Math.min(Math.max(parsed, 0), 99)
        : 0
      patchItem(itemId, { progress: `${clamped}%` })
    },
    0,
    (status, queuePosition) => {
      patchItem(itemId, {
        queuePosition: status === 'queued' ? queuePosition : undefined,
      })
    }
  )

  if (finished.result_url) {
    return {
      url: finished.result_url,
      duration: curDuration ?? 0,
      quality: curQuality ?? '',
    }
  }

  throw new Error(finished.fail_reason || 'Video chunk failed')
}

function errorMessageOf(error: unknown): string {
  const { errorMessage } = parseRequestErrorDetails(error)
  return errorMessage || 'The generation failed'
}

const STORAGE_KEY = 'better_studio_generations'
const SYNCED_IDS_KEY = 'better_studio_synced_ids'
const NAVIGATION_ABORT = 'studio-navigation'

function loadSyncedIds(): Set<string> {
  try {
    const raw = localStorage.getItem(SYNCED_IDS_KEY)
    if (!raw) return new Set()
    const parsed = JSON.parse(raw)
    return Array.isArray(parsed)
      ? new Set(parsed.filter((id): id is string => typeof id === 'string'))
      : new Set()
  } catch {
    return new Set()
  }
}

function persistSyncedIds(ids: Set<string>) {
  try {
    localStorage.setItem(SYNCED_IDS_KEY, JSON.stringify([...ids]))
  } catch {
    // ignore storage error
  }
}

export function useStudioGeneration() {
  const [items, setItems] = useState<StudioItem[]>(() => {
    try {
      const saved = localStorage.getItem(STORAGE_KEY)
      return saved ? JSON.parse(saved) : []
    } catch {
      return []
    }
  })
  // Mirrors the items state so the stop() callback can read the freshest
  // taskId without being recreated on every progress tick.
  const itemsRef = useRef(items)
  useEffect(() => {
    itemsRef.current = items
  }, [items])
  const [isGenerating, setIsGenerating] = useState(false)
  const abortRef = useRef<AbortController | null>(null)
  const controllersRef = useRef<Map<string, AbortController>>(new Map())
  const activePollingTasks = useRef<Set<string>>(new Set())
  const syncedIdsRef = useRef<Set<string>>(new Set())

  useEffect(() => {
    const controllers = controllersRef.current
    const pollingTasks = activePollingTasks.current
    return () => {
      // Navigation only abandons this tab's observation, never the durable
      // job. Flush the latest snapshot before the debounce is torn down.
      try {
        localStorage.setItem(STORAGE_KEY, JSON.stringify(itemsRef.current))
      } catch {
        // Server history still owns acknowledged work.
      }
      controllers.forEach((controller) => controller.abort(NAVIGATION_ABORT))
      controllers.clear()
      pollingTasks.clear()
    }
  }, [])

  // Seed the tombstone watermark from the previous session.
  useEffect(() => {
    syncedIdsRef.current = loadSyncedIds()
  }, [])

  // Debounced persistence to avoid lag on frequent progress updates. The
  // local copy keeps working offline; the server copy is the account-wide
  // truth so the history follows the user across browsers and devices.
  // Progress itself is pushed sparsely (at most once per 10 s per item) so
  // a second browser sees near-live progress instead of starting at 0 while
  // a fresh PUT per poll tick would hammer the endpoint.
  const lastSyncedRef = useRef<Map<string, string>>(new Map())
  const lastProgressPushRef = useRef<Map<string, number>>(new Map())
  useEffect(() => {
    const timer = setTimeout(() => {
      try {
        localStorage.setItem(STORAGE_KEY, JSON.stringify(items))
      } catch {
        // ignore storage error
      }
      const changed: StudioItem[] = []
      for (const item of items) {
        if (!item?.id) continue
        const payload = stripVolatileMediaFields(item)
        const serialized = JSON.stringify(payload)
        const baseChanged = lastSyncedRef.current.get(item.id) !== serialized
        const hasLiveProgress =
          item.status === 'pending' &&
          typeof item.progress === 'string' &&
          item.progress !== ''
        const progressDue =
          hasLiveProgress &&
          Date.now() - (lastProgressPushRef.current.get(item.id) ?? 0) > 10_000
        if (!baseChanged && !progressDue) {
          continue
        }
        if (hasLiveProgress) {
          payload.progress = item.progress
          if (item.queuePosition !== undefined) {
            payload.queuePosition = item.queuePosition
          }
        }
        changed.push(payload)
        lastSyncedRef.current.set(item.id, serialized)
        if (hasLiveProgress) {
          lastProgressPushRef.current.set(item.id, Date.now())
        }
      }
      if (changed.length > 0) {
        const remaining = [...changed]
        while (remaining.length > 0) {
          const batch = remaining.splice(0, 50)
          for (const item of batch) {
            syncedIdsRef.current.add(item.id)
          }
          persistSyncedIds(syncedIdsRef.current)
          void api.put('/api/studio/items', { items: batch }).catch(() => {
            // Sync is best-effort; the next edit re-sends the payload.
          })
        }
      }
    }, 600)
    return () => clearTimeout(timer)
  }, [items])

  // On mount: pull the account-wide history and merge it with the local
  // working set. Union by id; the server copy wins when both exist.
  const hasFetchedRemoteRef = useRef(false)
  useEffect(() => {
    if (hasFetchedRemoteRef.current) return
    hasFetchedRemoteRef.current = true
    // The response is a snapshot from before any local completion/new job that
    // happens while this request is pending. Do not apply it over newer work.
    const localAtFetch = new Map(
      itemsRef.current.map((item) => [item.id, item])
    )
    const syncedAtFetch = new Set(syncedIdsRef.current)
    void (async () => {
      try {
        const res = await api.get('/api/studio/items', {
          skipErrorHandler: true,
        } as Record<string, unknown>)
        const rows = (res?.data?.data?.items ?? res?.data?.items) as
          | Array<{ item_id?: string; payload?: unknown }>
          | undefined
        const remote = Array.isArray(rows)
          ? rows
              .filter((row) => isStudioItem(row.payload))
              .map((row) => ({
                item_id: row.item_id ?? String((row.payload as StudioItem).id),
                payload: row.payload as StudioItem,
              }))
          : []
        const remoteIds = new Set(remote.map((row) => row.item_id))
        setItems((prev) => {
          // Local items that were synced before but are absent from the server
          // were deleted on another device - drop them here as well. Items
          // never synced stay local.
          const doomed = prev.filter(
            (item) =>
              syncedAtFetch.has(item.id) &&
              localAtFetch.get(item.id) === item &&
              !remoteIds.has(item.id) &&
              !controllersRef.current.has(item.id)
          )
          for (const item of doomed) {
            syncedIdsRef.current.delete(item.id)
          }
          for (const id of remoteIds) {
            syncedIdsRef.current.add(id)
          }
          persistSyncedIds(syncedIdsRef.current)
          const next = prev.filter(
            (item) => !doomed.some((d) => d.id === item.id)
          )
          const current = new Map(next.map((item) => [item.id, item]))
          const freshRemote = remote.filter((row) => {
            const existing = current.get(row.item_id)
            if (!existing) return !localAtFetch.has(row.item_id)
            return existing === localAtFetch.get(row.item_id)
          })
          return mergeStudioItems(next, freshRemote)
        })
      } catch {
        // offline or endpoint unavailable - local history still works
      }
    })()
  }, [])

  // Server-side quota sweeps dispatch this event with the removed URLs -
  // drop the matching local cards so the popup is consistent immediately.
  useEffect(() => {
    const handler = (event: Event) => {
      const detail = (event as CustomEvent<{ urls?: string[] }>).detail
      const urls = Array.isArray(detail?.urls) ? detail.urls : []
      if (urls.length === 0) return
      const urlSet = new Set(urls)
      setItems((prev) => {
        const removed = prev.filter((item) =>
          item.urls.some((u) => u && urlSet.has(u))
        )
        for (const item of removed) {
          syncedIdsRef.current.delete(item.id)
          lastSyncedRef.current.delete(item.id)
          if (item.localOnly) {
            void deleteStudioVideo(item.id).catch(() => {})
          }
        }
        if (removed.length > 0) {
          persistSyncedIds(syncedIdsRef.current)
        }
        return prev.filter((item) => !item.urls.some((u) => u && urlSet.has(u)))
      })
    }
    window.addEventListener(STUDIO_ITEMS_PURGED_EVENT, handler)
    return () => window.removeEventListener(STUDIO_ITEMS_PURGED_EVENT, handler)
  }, [])

  const patchItem = useCallback((id: string, patch: Partial<StudioItem>) => {
    setItems((prev) => {
      const replacesId =
        patch.status === 'ready'
          ? prev.find((item) => item.id === id)?.replacesItemId
          : undefined
      if (replacesId) {
        lastSyncedRef.current.delete(replacesId)
        if (prev.find((item) => item.id === replacesId)?.localOnly) {
          void deleteStudioVideo(replacesId).catch(() => {})
        }
      }
      return prev
        .filter((item) => item.id !== replacesId)
        .map((item) => (item.id === id ? { ...item, ...patch } : item))
    })
  }, [])

  // Auto-resume background polling for any pending video items whenever items load
  // (including asynchronously hydrated items fetched from /api/studio/items).
  // activePollingTasks and controllersRef deduplicate each item individually.
  useEffect(() => {
    const pendingVideos = items.filter(
      (item) =>
        item.status === 'pending' &&
        (item.mode === 'video' || item.serverManaged)
    )

    if (pendingVideos.length > 0) {
      setIsGenerating(true)
    }

    pendingVideos.forEach((item) => {
      if (activePollingTasks.current.has(item.id)) return
      // Items started in this tab are already tracked in controllersRef -
      // their generation is in flight locally and a second poller would
      // fight the in-flight one over the progress value.
      if (controllersRef.current.has(item.id)) return
      activePollingTasks.current.add(item.id)
      // Stale items whose submit never reached the server would otherwise
      // poll /api/task/self for 45 minutes - give them a clear error
      // immediately instead.
      const itemAgeMs = Date.now() - (item.createdAt ?? Date.now())
      if (
        !item.serverManaged &&
        !item.taskId &&
        itemAgeMs > 2 * 60 * 60 * 1000
      ) {
        patchItem(item.id, {
          status: 'error',
          error:
            'The generation was interrupted before the video task was created',
        })
        activePollingTasks.current.delete(item.id)
        return
      }

      const controller = new AbortController()
      controllersRef.current.set(item.id, controller)

      const resumePolling = async () => {
        try {
          if (item.serverManaged) {
            const finished = await pollStudioGeneration(
              item.id,
              controller.signal
            )
            patchItem(item.id, finished)
            return
          }
          let currentTaskId = item.taskId
          if (!currentTaskId) {
            // The task may take a long time to become visible - the network can
            // be down for hours (airplane mode) and the submit may have
            // finished upstream while the id never reached this item. Keep the
            // card pending and watch for the task row instead of failing fast:
            // after ~45 minutes of uninterrupted misses it still reports the
            // honest "could not be found" outcome.
            const lookupDeadline = Date.now() + 45 * 60 * 1000
            while (
              !controller.signal.aborted &&
              !currentTaskId &&
              Date.now() < lookupDeadline
            ) {
              try {
                const foundTask = await findLatestVideoTask({
                  model: item.settings?.model as string,
                  studioItemId: item.id,
                  sinceMs: item.createdAt,
                  signal: controller.signal,
                  minCreatedAt: Math.floor(
                    (item.createdAt ?? Date.now()) / 1000
                  ),
                })
                if (foundTask?.task_id) {
                  currentTaskId = foundTask.task_id
                  patchItem(item.id, { taskId: currentTaskId })
                  break
                }
              } catch {
                // network not ready; keep waiting
              }
              await new Promise((resolve) => setTimeout(resolve, 5000))
            }
          }

          if (!currentTaskId) {
            patchItem(item.id, {
              status: 'error',
              error: 'The video task could not be found',
            })
            return
          }

          const initialProg = item.progress
            ? Number.parseFloat(item.progress)
            : 0
          const finished = await pollVideoTask(
            currentTaskId,
            controller.signal,
            undefined,
            (progress) => patchItem(item.id, { progress }),
            initialProg,
            (status, queuePosition) => {
              patchItem(item.id, {
                queuePosition: status === 'queued' ? queuePosition : undefined,
              })
            }
          )

          if (finished.result_url) {
            const previousUrls = Array.isArray(item.urls)
              ? item.urls.filter((url) => typeof url === 'string' && url)
              : []
            const mergedUrls = previousUrls.includes(finished.result_url)
              ? previousUrls
              : [...previousUrls, finished.result_url]
            patchItem(item.id, { status: 'ready', urls: mergedUrls })
          } else {
            const isStillRunning = [
              'in_progress',
              'running',
              'pending',
              'queued',
            ].includes((finished.status || '').toLowerCase())
            patchItem(item.id, {
              status: 'error',
              error:
                finished.fail_reason ||
                (isStillRunning
                  ? 'Video is still processing upstream. You can check it under Previous Generations.'
                  : 'The video could not be generated'),
            })
          }
        } catch {
          if (controller.signal.aborted) {
            if (controller.signal.reason === NAVIGATION_ABORT) return
            patchItem(item.id, { status: 'error', error: 'Cancelled' })
            return
          }
        } finally {
          if (controllersRef.current.get(item.id) === controller) {
            activePollingTasks.current.delete(item.id)
            controllersRef.current.delete(item.id)
          }
          setIsGenerating(false)
        }
      }

      void resumePolling()
    })
  }, [items, patchItem])

  const startItem = useCallback(
    (item: Omit<StudioItem, 'id' | 'createdAt' | 'status' | 'urls'>) => {
      const id = nanoid()
      const newItem: StudioItem = {
        ...item,
        inputs: {
          prompt: item.prompt,
          settings: { ...item.settings },
          details: item.details ? { ...item.details } : undefined,
        },
        id,
        createdAt: Date.now(),
        status: 'pending',
        serverManaged: true,
        urls: [],
      }
      const nextItems = [newItem, ...itemsRef.current]
      itemsRef.current = nextItems
      setItems(nextItems)
      try {
        localStorage.setItem(STORAGE_KEY, JSON.stringify(nextItems))
      } catch {
        // The request can still proceed if browser storage is unavailable.
      }
      const payload = stripVolatileMediaFields(newItem)
      const serialized = JSON.stringify(payload)
      lastSyncedRef.current.set(id, serialized)
      syncedIdsRef.current.add(id)
      persistSyncedIds(syncedIdsRef.current)
      void api.put('/api/studio/items', { items: [payload] }).catch(() => {
        // The normal debounced sync will retry if this immediate write fails.
        lastSyncedRef.current.delete(id)
      })
      return id
    },
    []
  )

  const generateImage = useCallback(
    async (params: ImageParams, onStarted?: (id: string) => void) => {
      const id = startItem({
        mode: params.mode || 'image',
        replacesItemId:
          typeof params.metadata?.studio_replaces_item_id === 'string'
            ? params.metadata.studio_replaces_item_id
            : undefined,
        prompt: params.prompt,
        settings: {
          model: params.model,
          size: params.size,
          quality: params.quality,
          ratio: params.ratio,
          count: params.count,
        },
        details: {
          engine:
            typeof params.metadata?.engine === 'string'
              ? params.metadata.engine
              : undefined,
          seed:
            typeof params.metadata?.seed === 'number'
              ? params.metadata.seed
              : undefined,
          optimizerModel:
            typeof params.metadata?.optimizer_model === 'string'
              ? params.metadata.optimizer_model
              : undefined,
          referenceImages: params.referenceImages?.length
            ? params.referenceImages
            : undefined,
        },
      })
      onStarted?.(id)
      const controller = new AbortController()
      abortRef.current = controller
      controllersRef.current.set(id, controller)
      setIsGenerating(true)

      try {
        // Server-side optimizer: the browser just calls the relay and waits.
        const referenceCap = Math.max(0, params.referenceCap ?? 5)
        const imageRefs =
          referenceCap === 0 ? [] : (params.referenceImages ?? [])
        const response = await submitImageGeneration(
          {
            model: params.model,
            group: params.group,
            prompt: params.prompt,
            n: params.count && params.count > 0 ? params.count : 1,
            size: params.size,
            quality: params.quality,
            aspect_ratio: params.ratio,
            metadata: {
              ...params.metadata,
              studio_optimize: true,
              studio_async: true,
              studio_item_id: id,
              reference_images: imageRefs,
              reference_image_count: imageRefs.length,
            },
          },
          controller.signal
        )
        const attachments = toGeneratedImageAttachments(response, params.prompt)
        if (attachments.length === 0) {
          patchItem(id, {
            status: 'error',
            error: 'The model did not return an image',
          })
          return
        }
        const urls = attachments
          .map((attachment) => attachment.url)
          .filter(Boolean)
        patchItem(id, {
          status: 'ready',
          urls,
        })
        return id
      } catch (error) {
        if (controller.signal.aborted) {
          if (controller.signal.reason === NAVIGATION_ABORT) return id
          patchItem(id, { status: 'error', error: 'Cancelled' })
          return id
        }
        patchItem(id, { status: 'error', error: errorMessageOf(error) })
        return id
      } finally {
        setIsGenerating(false)
        abortRef.current = null
        controllersRef.current.delete(id)
      }
    },
    [patchItem, startItem]
  )

  const generateVideo = useCallback(
    async (params: VideoParams, onStarted?: (id: string) => void) => {
      const id = startItem({
        mode: params.mode || 'video',
        replacesItemId:
          typeof params.metadata?.studio_replaces_item_id === 'string'
            ? params.metadata.studio_replaces_item_id
            : undefined,
        prompt: params.prompt,
        settings: {
          model: params.model,
          duration: params.duration,
          ratio: params.ratio,
          quality: params.quality,
        },
        details: {
          engine:
            typeof params.metadata?.engine === 'string'
              ? params.metadata.engine
              : undefined,
          seed:
            typeof params.metadata?.seed === 'number'
              ? params.metadata.seed
              : undefined,
          sourceMedia: params.sourceMedia,
          audioEnabled:
            typeof params.metadata?.audio === 'boolean'
              ? params.metadata.audio
              : undefined,
          optimizerModel:
            typeof params.metadata?.optimizer_model === 'string'
              ? params.metadata.optimizer_model
              : undefined,
          negativePrompt: params.negativePrompt?.trim() || undefined,
          startFrame: params.startFrame,
          endFrame: params.endFrame,
          referenceImages: params.referenceImages?.length
            ? params.referenceImages
            : undefined,
          referenceAudios: params.audioReferences?.length
            ? params.audioReferences
            : undefined,
          referenceVideos: params.videoReferences?.length
            ? params.videoReferences
            : undefined,
        },
      })
      onStarted?.(id)
      const controller = new AbortController()
      abortRef.current = controller
      controllersRef.current.set(id, controller)
      setIsGenerating(true)

      try {
        // The prompt optimization, web/image search and the reference upload
        // wiring all happen server-side now - the browser only polls the
        // task. Cap the reference lists client-side too so we never POST
        // more than the model accepts; the server enforces the same caps.
        const referenceCap = Math.max(0, params.referenceCap ?? 5)
        const imageRefs =
          referenceCap === 0 ? [] : (params.referenceImages ?? [])
        const audioRefs = params.audioReferences ?? []
        const videoRefs = params.videoReferences ?? []
        const allReferences = [...imageRefs, ...audioRefs, ...videoRefs]
        const result = await runVideoChunk(
          {
            controller,
            itemId: id,
            patchItem,
            model: params.model,
            group: params.group,
            ratio: params.ratio,
            imageUrl: params.imageUrl,
            referenceImages: allReferences,
            negativePrompt: params.negativePrompt?.trim() || undefined,
            metadata: {
              ...params.metadata,
              studio_optimize: true,
              studio_async: true,
              studio_item_id: id,
              reference_images: allReferences,
              reference_image_count: imageRefs.length,
              reference_audio_count: audioRefs.length,
              reference_video_count: videoRefs.length,
            },
          },
          params.prompt,
          params.startFrame,
          params.endFrame,
          params.duration,
          params.quality,
          params.negativePrompt?.trim() || undefined,
          allReferences
        )

        const localOnlyUrls = await maybePersistLocalOnly(id, [result.url])
        patchItem(id, {
          status: 'ready',
          urls: localOnlyUrls ?? [result.url],
          localOnly: localOnlyUrls !== null,
          progress: '100%',
        })
        return id
      } catch (error) {
        if (error instanceof PendingVideoTaskError) {
          patchItem(id, { status: 'pending', error: undefined })
          return id
        }
        if (controller.signal.aborted) {
          if (controller.signal.reason === NAVIGATION_ABORT) return id
          patchItem(id, { status: 'error', error: 'Cancelled' })
          return id
        }
        patchItem(id, { status: 'error', error: errorMessageOf(error) })
        return id
      } finally {
        setIsGenerating(false)
        abortRef.current = null
        controllersRef.current.delete(id)
      }
    },
    [patchItem, startItem]
  )

  const stop = useCallback(
    (id?: string) => {
      // Best-effort: ask the server to cancel the task if it never started.
      // The endpoint only allows QUEUED (never admitted) tasks - jobs already
      // running upstream return 409 and their result will still be stored,
      // which the caller sees as the final history item.
      const cancelTaskOnServer = (taskId?: string) => {
        if (!taskId) return
        void api
          .post(`/api/task/self/${encodeURIComponent(taskId)}/cancel`)
          .catch(() => {})
      }
      if (id) {
        const item = itemsRef.current.find((entry) => entry.id === id)
        cancelTaskOnServer(item?.taskId)
        controllersRef.current.get(id)?.abort()
        controllersRef.current.delete(id)
        activePollingTasks.current.delete(id)
        patchItem(id, { status: 'error', error: 'Cancelled' })
      } else {
        for (const item of itemsRef.current) {
          cancelTaskOnServer(item.taskId)
        }
        abortRef.current?.abort()
        controllersRef.current.forEach((ctrl) => ctrl.abort())
        controllersRef.current.clear()
        activePollingTasks.current.clear()
      }
      setIsGenerating(false)
    },
    [patchItem]
  )

  const removeItem = useCallback(async (id: string) => {
    const response = await api.delete(
      `/api/studio/items/${encodeURIComponent(id)}`
    )
    if (response.data?.success === false) {
      throw new Error('Could not delete generation')
    }
    controllersRef.current.get(id)?.abort()
    controllersRef.current.delete(id)
    activePollingTasks.current.delete(id)
    setIsGenerating(false)
    lastSyncedRef.current.delete(id)
    syncedIdsRef.current.delete(id)
    persistSyncedIds(syncedIdsRef.current)
    setItems((prev) => {
      const itemToDelete = prev.find((item) => item.id === id)
      if (itemToDelete?.localOnly) {
        void deleteStudioVideo(id).catch(() => {})
      }
      return prev.filter((item) => item.id !== id)
    })
  }, [])

  const clearItems = useCallback(
    (mode?: StudioItem['mode']) => {
      setIsGenerating(false)
      if (mode) {
        items
          .filter((i) => i.mode === mode)
          .forEach((i) => {
            controllersRef.current.get(i.id)?.abort()
            controllersRef.current.delete(i.id)
            activePollingTasks.current.delete(i.id)
            lastSyncedRef.current.delete(i.id)
            syncedIdsRef.current.delete(i.id)
            persistSyncedIds(syncedIdsRef.current)
            if (i.localOnly) void deleteStudioVideo(i.id).catch(() => {})
            void api
              .delete(`/api/studio/items/${encodeURIComponent(i.id)}`)
              .catch(() => {})
          })
        setItems((prev) => prev.filter((item) => item.mode !== mode))
      } else {
        controllersRef.current.forEach((ctrl) => ctrl.abort())
        controllersRef.current.clear()
        activePollingTasks.current.clear()
        lastSyncedRef.current.clear()
        items.forEach((i) => {
          syncedIdsRef.current.delete(i.id)
          if (i.localOnly) void deleteStudioVideo(i.id).catch(() => {})
          void api
            .delete(`/api/studio/items/${encodeURIComponent(i.id)}`)
            .catch(() => {})
        })
        persistSyncedIds(syncedIdsRef.current)
        setItems([])
      }
    },
    [items]
  )

  return {
    items,
    isGenerating,
    generateImage,
    generateVideo,
    stop,
    removeItem,
    clearItems,
  }
}
