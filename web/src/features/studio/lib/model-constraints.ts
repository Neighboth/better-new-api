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

/**
 * Per-model option rules for the Studio.
 *
 * Administrators can attach conditional rules to a model. Every rule matches
 * on up to three dimensions (selected duration, selected quality, selected
 * aspect ratio); all non-empty dimensions must hold. Effects narrow the
 * offered durations/qualities/ratios and/or override the reference-image cap.
 * Multiple matching rules all apply - a later rule overrides an earlier one
 * per field. `max_reference_images` uses a sentinel: 0 = no override,
 * -1 = reference images disabled, >=1 = override the cap.
 */

export type ModelConstraint = {
  durations?: number[]
  qualities?: string[]
  ratios?: string[]
  durations_only?: number[]
  qualities_only?: string[]
  ratios_only?: string[]
  max_reference_images?: number
  max_total_references?: number
  max_prompt_length?: number
  max_audio_references?: number
  max_video_references?: number
}

export type ModelRuleInput = {
  default_duration?: number
  default_quality?: string
  default_ratio?: string
  reference_image?: boolean
  max_reference_images?: number
  max_total_references?: number
  max_prompt_length?: number
  audio_reference?: boolean
  max_audio_references?: number
  video_reference?: boolean
  max_video_references?: number
  constraints?: ModelConstraint[]
  durations?: number[]
  qualities?: string[]
  ratios?: string[]
}

export type EffectiveModelOptions = {
  durations: number[]
  qualities: string[]
  ratios: string[]
  /** 0 = reference images not allowed for this selection. */
  maxReferenceImages: number
  referencesAllowed: boolean
  maxTotalReferences: number
  maxPromptLength: number
  maxAudioReferences: number
  maxVideoReferences: number
  audioReferencesAllowed: boolean
  videoReferencesAllowed: boolean
}

export const DEFAULT_REFERENCE_IMAGE_CAP = 5
export const DEFAULT_STUDIO_PROMPT_MAX_LENGTH = 15000

export function truncateStudioPrompt(
  prompt: string,
  maxLength: number
): string {
  let used = 0
  let result = ''
  for (const character of prompt) {
    if (used + character.length > maxLength) break
    result += character
    used += character.length
  }
  return result
}

export function getRemainingReferenceCapacity(
  modalityCap: number,
  currentModalityCount: number,
  combinedCap: number,
  totalSelectedCount: number
): number {
  const modalityRoom = Math.max(0, modalityCap - currentModalityCount)
  if (combinedCap <= 0) return modalityRoom
  const sharedRoom = Math.max(0, combinedCap - totalSelectedCount)
  return Math.min(modalityRoom, sharedRoom)
}

function intersectStrings(
  base: string[],
  only: string[] | undefined
): string[] {
  if (!only || only.length === 0) return base
  const allowed = new Set(only)
  return base.filter((value) => allowed.has(value))
}

function intersectNumbers(
  base: number[],
  only: number[] | undefined
): number[] {
  if (!only || only.length === 0) return base
  const allowed = new Set(only)
  return base.filter((value) => allowed.has(value))
}

function ruleMatches(
  rule: ModelConstraint,
  duration: number | undefined,
  quality: string | undefined,
  ratio: string | undefined
): boolean {
  if (rule.durations?.length) {
    if (duration === undefined || !rule.durations.includes(duration)) {
      return false
    }
  }
  if (rule.qualities?.length) {
    if (quality === undefined || !rule.qualities.includes(quality)) return false
  }
  if (rule.ratios?.length) {
    if (ratio === undefined || !rule.ratios.includes(ratio)) return false
  }
  return true
}

export function resolveEffectiveModelOptions(
  model: ModelRuleInput,
  duration?: number,
  quality?: string,
  ratio?: string
): EffectiveModelOptions {
  duration ??= model.default_duration
  quality ||= model.default_quality
  ratio ||= model.default_ratio
  let durations = [...(model.durations ?? [])]
  let qualities = [...(model.qualities ?? [])]
  let ratios = [...(model.ratios ?? [])]
  let maxRefs: number
  if (!model.reference_image) {
    maxRefs = 0
  } else if (
    typeof model.max_reference_images === 'number' &&
    model.max_reference_images > 0
  ) {
    maxRefs = model.max_reference_images
  } else {
    maxRefs = DEFAULT_REFERENCE_IMAGE_CAP
  }
  let maxTotalRefs = Math.max(0, model.max_total_references ?? 0)
  let maxPromptLength =
    model.max_prompt_length && model.max_prompt_length > 0
      ? model.max_prompt_length
      : DEFAULT_STUDIO_PROMPT_MAX_LENGTH
  let maxAudioRefs = 0
  if (model.audio_reference) {
    maxAudioRefs = model.max_audio_references ?? 3
    if (maxAudioRefs <= 0) maxAudioRefs = 3
  }
  let maxVideoRefs = 0
  if (model.video_reference) {
    maxVideoRefs = model.max_video_references ?? 2
    if (maxVideoRefs <= 0) maxVideoRefs = 2
  }

  for (const rule of model.constraints ?? []) {
    if (!ruleMatches(rule, duration, quality, ratio)) continue
    durations = intersectNumbers(durations, rule.durations_only)
    qualities = intersectStrings(qualities, rule.qualities_only)
    ratios = intersectStrings(ratios, rule.ratios_only)
    if (typeof rule.max_reference_images === 'number') {
      if (rule.max_reference_images === -1) maxRefs = 0
      else if (rule.max_reference_images >= 1) {
        maxRefs = rule.max_reference_images
      }
    }
    if (
      typeof rule.max_total_references === 'number' &&
      rule.max_total_references > 0
    ) {
      maxTotalRefs = rule.max_total_references
    }
    if (
      typeof rule.max_prompt_length === 'number' &&
      rule.max_prompt_length > 0
    ) {
      maxPromptLength = rule.max_prompt_length
    }
    if (rule.max_audio_references === -1) maxAudioRefs = 0
    else if (rule.max_audio_references && maxAudioRefs > 0) {
      maxAudioRefs = rule.max_audio_references
    }
    if (rule.max_video_references === -1) maxVideoRefs = 0
    else if (rule.max_video_references && maxVideoRefs > 0) {
      maxVideoRefs = rule.max_video_references
    }
  }
  if (!model.reference_image) maxRefs = 0
  return {
    durations,
    qualities,
    ratios,
    maxReferenceImages: maxRefs,
    referencesAllowed: maxRefs > 0,
    maxTotalReferences: maxTotalRefs,
    maxPromptLength,
    maxAudioReferences: maxAudioRefs,
    maxVideoReferences: maxVideoRefs,
    audioReferencesAllowed: maxAudioRefs > 0,
    videoReferencesAllowed: maxVideoRefs > 0,
  }
}

/** Picks the closest still-valid value for `selected` within `options`,
 * keeping the selection when it is still allowed. Used to auto-correct the
 * studio's duration/quality/ratio selectors when rules narrow the lists. */
export function pickStillValid<T>(
  selected: T | undefined,
  options: T[]
): T | undefined {
  if (selected !== undefined && options.includes(selected)) return selected
  return options[0]
}
