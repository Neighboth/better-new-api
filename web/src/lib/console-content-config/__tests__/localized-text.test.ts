import { expect, test } from 'vitest'

import {
  resolveLocalizedLines,
  resolveLocalizedText,
} from '../../console-content-config'

test('a model suffix description falls back to another available locale when the current locale and English are missing', () => {
  expect(
    resolveLocalizedText({ fr: '   ', tr: 'Daha hızlı yanıtlar' }, '', 'ja')
  ).toBe('Daha hızlı yanıtlar')
})

test('locale selection preserves regional matching, English and legacy fallback priority', () => {
  const translations = {
    'zh-TW': '繁體說明',
    en: 'English description',
    tr: 'Türkçe açıklama',
  }
  expect(
    resolveLocalizedText(translations, 'Legacy description', 'zh-Hant-HK')
  ).toBe('繁體說明')
  expect(resolveLocalizedText(translations, 'Legacy description', 'ja')).toBe(
    'English description'
  )
  expect(
    resolveLocalizedText({ tr: 'Türkçe açıklama' }, 'Legacy description', 'ja')
  ).toBe('Legacy description')
  expect(resolveLocalizedText(undefined, '', 'ja')).toBe('')
})

test('localized feature lines skip empty translations and use another available locale', () => {
  expect(
    resolveLocalizedLines(
      { fr: ['  '], tr: [' Hızlı yanıtlar ', ''] },
      [],
      'ja'
    )
  ).toEqual(['Hızlı yanıtlar'])
  expect(resolveLocalizedLines(undefined, ['Legacy feature'], 'ja')).toEqual([
    'Legacy feature',
  ])
})
