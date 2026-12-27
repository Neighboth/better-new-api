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

import {
  generateImages as submitImages,
  generateVideo as submitVideo,
} from '@/features/playground/api'
import type {
  ImageGenerationRequest,
  ImageGenerationResponse,
  VideoGenerationRequest,
  VideoGenerationResponse,
} from '@/features/playground/types'
import { api } from '@/lib/api'

import { isStudioItem } from './lib/studio-sync'
import type { StudioItem } from './types'

export { getPlaygroundRuntimeConfig } from '@/features/playground/api'
export {
  pollVideoTask,
  resolveSubmittedTaskId,
  resolveSubmittedTaskIdWithLookup,
} from '@/features/playground/lib/tools/video-task-utils'

/** Poll durable account history rather than holding the submission HTTP open.
 * This also works after remounting or reopening Studio on another device. */
export async function pollStudioGeneration(
  itemId: string,
  signal?: AbortSignal,
  untilTask = false,
  maxMissingPolls = 0
): Promise<StudioItem> {
  const deadline = Date.now() + 45 * 60 * 1000
  let missingPolls = 0
  while (Date.now() < deadline) {
    signal?.throwIfAborted()
    let found = false
    try {
      const response = await api.get('/api/studio/items', {
        params: { item_id: itemId },
        signal,
        skipErrorHandler: true,
      } as Record<string, unknown>)
      const item: unknown = response.data?.data?.items?.[0]?.payload
      if (isStudioItem(item)) {
        found = true
        missingPolls = 0
        if (item.status !== 'pending' || (untilTask && item.taskId)) return item
      }
    } catch {
      // A lost poll response is not a failed (or a new) billable generation.
      signal?.throwIfAborted()
    }
    if (!found) {
      missingPolls += 1
      if (maxMissingPolls > 0 && missingPolls >= maxMissingPolls) {
        throw new Error('The studio item could not be found')
      }
    }
    await new Promise<void>((resolve, reject) => {
      const onAbort = () => {
        clearTimeout(timer)
        reject(new DOMException('Aborted', 'AbortError'))
      }
      const timer = setTimeout(() => {
        signal?.removeEventListener('abort', onAbort)
        resolve()
      }, 4000)
      signal?.addEventListener('abort', onAbort, { once: true })
    })
  }
  throw new Error(
    'The generation is still processing. Check Previous Generations.'
  )
}

export async function generateImages(
  payload: ImageGenerationRequest,
  signal?: AbortSignal
): Promise<ImageGenerationResponse> {
  const response = await submitStudioGeneration(payload, submitImages, signal)
  if (!('studio_item_id' in response)) return response
  const item = await pollStudioGeneration(
    String(response.studio_item_id),
    signal
  )
  if (item.status === 'error') {
    throw new Error(item.error || 'The generation failed')
  }
  return {
    created: Math.floor(item.createdAt / 1000),
    data: item.urls.map((url) => ({ url })),
  }
}

export async function generateVideo(
  payload: VideoGenerationRequest,
  signal?: AbortSignal
): Promise<VideoGenerationResponse> {
  const response = await submitStudioGeneration(payload, submitVideo, signal)
  if (!('studio_item_id' in response)) return response
  const item = await pollStudioGeneration(
    String(response.studio_item_id),
    signal,
    true
  )
  if (item.status === 'error') {
    throw new Error(item.error || 'The generation failed')
  }
  return { task_id: item.taskId }
}

/** A lost acknowledgement is ambiguous, not permission to bill again. Only
 * recover by the caller's exact id; explicit server rejections still fail. */
async function submitStudioGeneration<
  T extends ImageGenerationRequest | VideoGenerationRequest,
  R,
>(
  payload: T,
  submit: (payload: T, signal?: AbortSignal) => Promise<R>,
  signal?: AbortSignal
): Promise<R | { studio_item_id: string }> {
  try {
    return await submit(payload, signal)
  } catch (error) {
    signal?.throwIfAborted()
    const itemId = payload.metadata?.studio_item_id
    if (
      payload.metadata?.studio_async === true &&
      typeof itemId === 'string' &&
      itemId !== '' &&
      axios.isAxiosError(error) &&
      (!error.response || [502, 504].includes(error.response.status)) &&
      !axios.isCancel(error)
    ) {
      return { studio_item_id: itemId }
    }
    throw error
  }
}

export type StudioReferenceTarget = { model: string; mode: 'image' | 'video' }

export async function uploadStudioReference(
  file: File,
  target?: StudioReferenceTarget
): Promise<string> {
  const formData = new FormData()
  formData.append('file', file)
  const query = target ? `?${new URLSearchParams(target)}` : ''
  const response = await api.post(`/api/studio/references${query}`, formData, {
    skipErrorHandler: true,
  } as Record<string, unknown>)
  const url = response.data?.data?.url
  if (response.data?.success !== true || typeof url !== 'string' || !url) {
    throw new Error(response.data?.message || 'Reference upload failed')
  }
  return url
}

export async function ensureDurableStudioMedia(
  url: string,
  kind: 'image' | 'video' | 'audio',
  target?: StudioReferenceTarget
): Promise<string> {
  if (!url.startsWith('blob:') && !url.startsWith('data:')) return url
  const response = await fetch(url)
  if (!response.ok) throw new Error('Local media is no longer available')
  const blob = await response.blob()
  const mediaType = blob.type.split(';', 1)[0].toLowerCase()
  if (!mediaType.startsWith(`${kind}/`)) {
    throw new Error('Local media type is not supported')
  }
  const extensions: Record<string, string> = {
    'image/png': 'png',
    'image/jpeg': 'jpg',
    'image/webp': 'webp',
    'image/gif': 'gif',
    'video/mp4': 'mp4',
    'video/webm': 'webm',
    'video/quicktime': 'mov',
    'audio/mpeg': 'mp3',
    'audio/mp3': 'mp3',
    'audio/wav': 'wav',
    'audio/wave': 'wav',
    'audio/x-wav': 'wav',
    'audio/ogg': 'ogg',
    'audio/mp4': 'm4a',
  }
  const extension = extensions[mediaType]
  if (!extension) throw new Error('Local media type is not supported')
  const file = new File([blob], `studio-reuse.${extension}`, {
    type: mediaType,
  })
  return uploadStudioReference(file, target)
}
