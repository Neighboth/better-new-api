import type { MediaModelRuntime } from '@/features/playground/types'

import type { StudioItem } from '../types'
import { resolveEffectiveModelOptions } from './model-constraints'

export type StudioReuseAction = 'recreate' | 'edit'
export type StudioReuseInputs = NonNullable<StudioItem['inputs']>

/** Reuse submitted inputs, never optimizer-added references or generated text. */
export function getStudioReuseInputs(
  item: StudioItem,
  action: StudioReuseAction,
  resultUrl?: string
): StudioReuseInputs {
  const saved = item.inputs ?? item
  const details = { ...saved.details }
  if (action === 'edit' && resultUrl) {
    if (item.mode === 'video') {
      details.sourceMedia = { url: resultUrl, type: 'video', name: item.id }
    } else {
      details.referenceImages = [
        ...new Set([resultUrl, ...(details.referenceImages ?? [])]),
      ]
    }
  }
  return { prompt: saved.prompt, settings: { ...saved.settings }, details }
}

/** A model must keep every saved input; incompatible choices never drop files. */
export function getEligibleStudioModels(
  inputs: StudioReuseInputs,
  mode: StudioItem['mode'],
  models: MediaModelRuntime[],
  checkPrompt = true
): MediaModelRuntime[] {
  const details = inputs.details
  const settings = inputs.settings
  const duration =
    settings.duration === undefined ? undefined : Number(settings.duration)
  const quality =
    typeof settings.quality === 'string' ? settings.quality : undefined
  const ratio = typeof settings.ratio === 'string' ? settings.ratio : undefined
  const size = typeof settings.size === 'string' ? settings.size : undefined
  return models.filter((model) => {
    const source = details?.sourceMedia
    if (mode === 'video') {
      if (
        source?.type === 'video' &&
        model.edit_mode !== 'supported' &&
        model.edit_mode !== 'only'
      ) {
        return false
      }
      if (source?.type !== 'video' && model.edit_mode === 'only') return false
      if (details?.audioEnabled && !model.audio) return false
    }
    const options = resolveEffectiveModelOptions(
      model,
      duration,
      quality,
      ratio,
      {
        images: details?.referenceImages?.length ?? 0,
        audio: details?.referenceAudios?.length ?? 0,
        video: details?.referenceVideos?.length ?? 0,
      }
    )
    if (
      checkPrompt &&
      (!inputs.prompt.trim() || inputs.prompt.length > options.maxPromptLength)
    ) {
      return false
    }
    if (
      duration !== undefined &&
      (!Number.isFinite(duration) ||
        (model.durations?.length && !options.durations.includes(duration)))
    ) {
      return false
    }
    if (
      quality &&
      model.qualities?.length &&
      !options.qualities.includes(quality)
    ) {
      return false
    }
    if (ratio && model.ratios?.length && !options.ratios.includes(ratio)) {
      return false
    }
    if (size && model.sizes?.length && !model.sizes.includes(size)) return false
    const imageCount = details?.referenceImages?.length ?? 0
    const audioCount = details?.referenceAudios?.length ?? 0
    const videoCount = details?.referenceVideos?.length ?? 0
    if (
      imageCount > options.maxReferenceImages ||
      audioCount > options.maxAudioReferences ||
      videoCount > options.maxVideoReferences
    ) {
      return false
    }
    if (
      (details?.startFrame || details?.endFrame || source?.type === 'image') &&
      !model.reference_image
    ) {
      return false
    }
    return (
      options.maxTotalReferences <= 0 ||
      imageCount * options.referenceImageWeight +
        audioCount * options.referenceAudioWeight +
        videoCount * options.referenceVideoWeight <=
        options.maxTotalReferences
    )
  })
}
