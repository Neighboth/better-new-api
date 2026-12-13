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
export type StudioMode = 'video' | 'image'

export type StudioItemStatus = 'pending' | 'ready' | 'error'

/** Generation details shown in the Previous Generations details view. */
export type StudioItemDetails = {
  sourceMedia?: { url: string; type: 'image' | 'video' | 'audio'; name: string }
  audioEnabled?: boolean
  optimizerModel?: string
  /** Optimized prompt negative prompt handed to the engine, if any. */
  negativePrompt?: string
  /** Start frame used for the (only) shot, as URL or data URI. */
  startFrame?: string
  /** End frame for the shot, when set. */
  endFrame?: string
  /** Character/style reference images passed to the engine. */
  referenceImages?: string[]
  /** Audio reference clips passed to the engine. */
  referenceAudios?: string[]
  /** Video reference clips passed to the engine. */
  referenceVideos?: string[]
  /** Engine/model variant selected, if set. */
  engine?: string
  /** Sampling seed, when the provider exposes one. */
  seed?: number
}

export type StudioItem = {
  id: string
  mode: StudioMode
  prompt: string
  createdAt: number
  status: StudioItemStatus
  /** Acknowledged work and its result are owned by the server, not this tab. */
  serverManaged?: boolean
  /** Recreate keeps the previous result until this generation succeeds. */
  replacesItemId?: string
  /** Image or video source. Local #/uploads paths play as-is; remote URLs are
   * proxied through /api/media/cache for playback. Empty when the video lives
   * in this browser's IndexedDB (localOnly). */
  urls: string[]
  error?: string
  /** Video task ID for asynchronous polling across sessions and page reloads. */
  taskId?: string
  /** While the task is queued at the upstream, its 1-based FIFO position. */
  queuePosition?: number
  /** Raw progress string of a video task ("0%", "42%", "100%"). */
  progress?: string
  /** Settings used for the generation, shown under the result. */
  settings: Record<string, string | number | undefined>
  /** Generation details for the details view (start/end frames, references,
   * negative prompt, engine, seed). */
  details?: StudioItemDetails
  /** Original submitted inputs, separate from the optimizer's derived details. */
  inputs?: {
    prompt: string
    settings: StudioItem['settings']
    details?: StudioItemDetails
  }
  /** True when the bytes live in this browser's IndexedDB (server storage full). */
  localOnly?: boolean
}
