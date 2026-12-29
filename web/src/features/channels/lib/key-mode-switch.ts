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

export type EditableKeyMode = 'single' | 'multi'

export type KeyModeUpdateFields = {
  is_multi_key?: boolean
  multi_key_mode?: 'random' | 'polling'
  key_mode?: 'append' | 'replace'
  keep_key_index?: number
}

export type KeyModeValidationResult =
  | { errorKey: string; errorField: 'key' | 'keep_key_index' }
  | null
  | undefined

/**
 * Split a textarea value into the individual key lines used by multi-key mode.
 */
export function splitKeyLines(raw: string | undefined): string[] {
  return String(raw || '')
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean)
}

/**
 * Validate an edit-time single-key/multi-key mode switch before submit.
 * Switching from multi-key to single-key must never silently drop keys.
 */
export function validateKeyModeSwitch(input: {
  originalIsMultiKey: boolean
  targetMode: EditableKeyMode
  hasNewKey: boolean
  keyText?: string
  keepKeyIndex?: number
}): KeyModeValidationResult {
  if (!input.originalIsMultiKey || input.targetMode !== 'single') {
    return null
  }
  if (input.hasNewKey) {
    const trimmed = String(input.keyText || '').trim()
    if (!trimmed.startsWith('{') && splitKeyLines(trimmed).length !== 1) {
      return {
        errorKey:
          'Single-key mode accepts only one key. Choose a key to keep or enter a single key.',
        errorField: 'key',
      }
    }
    return null
  }
  if (input.keepKeyIndex === undefined || input.keepKeyIndex === null) {
    return {
      errorKey:
        'Select which key to keep before switching to single-key mode.',
      errorField: 'keep_key_index',
    }
  }
  return null
}

/**
 * Build the backend update fields for an edit-time key mode change.
 */
export function buildKeyModeUpdateFields(input: {
  originalIsMultiKey: boolean
  targetMode: EditableKeyMode
  multiKeyType?: 'random' | 'polling'
  keyMode?: 'append' | 'replace'
  hasNewKey: boolean
  keepKeyIndex?: number
}): KeyModeUpdateFields {
  const targetIsMulti = input.targetMode === 'multi'

  if (targetIsMulti) {
    const fields: KeyModeUpdateFields = {
      multi_key_mode:
        input.multiKeyType === 'polling' ? 'polling' : 'random',
    }
    if (!input.originalIsMultiKey) {
      fields.is_multi_key = true
    } else if (input.hasNewKey) {
      fields.key_mode = input.keyMode === 'replace' ? 'replace' : 'append'
    }
    return fields
  }

  if (input.originalIsMultiKey) {
    const fields: KeyModeUpdateFields = { is_multi_key: false }
    if (
      !input.hasNewKey &&
      input.keepKeyIndex !== undefined &&
      input.keepKeyIndex !== null
    ) {
      fields.keep_key_index = input.keepKeyIndex
    }
    return fields
  }

  return {}
}
