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
import { renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { useSeoMeta } from '../use-seo-meta'

const languageMock = vi.hoisted(() => ({ current: 'tr' }))

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    i18n: {
      language: languageMock.current,
      resolvedLanguage: languageMock.current,
    },
  }),
}))

function alternateMap(): Record<string, string> {
  const result: Record<string, string> = {}
  document
    .querySelectorAll<HTMLLinkElement>('link[rel="alternate"][hreflang]')
    .forEach((link) => {
      const hreflang = link.getAttribute('hreflang')
      if (hreflang) result[hreflang] = link.getAttribute('href') ?? ''
    })
  return result
}

describe('useSeoMeta', () => {
  beforeEach(() => {
    languageMock.current = 'tr'
    document.head.innerHTML =
      '<meta name="description" content="Default description" />' +
      '<meta name="google" content="notranslate" />'
    document.documentElement.lang = 'en'
    document.title = 'Default title'
    window.history.replaceState({}, '', '/blog/7?lang=zh_CN&utm_source=test')
  })

  afterEach(() => {
    window.history.replaceState({}, '', '/')
  })

  it('updates localized title, html lang, canonical and valid hreflang alternates', () => {
    languageMock.current = 'zhCN'
    const view = renderHook(() =>
      useSeoMeta({
        title: 'English title',
        description: 'English description',
        keywords: 'ai, gateway',
        localizedTitles: {
          en: 'English title',
          zhCN: '中文标题',
          zhTW: '繁體標題',
        },
        localizedDescriptions: { zhCN: '中文描述' },
      })
    )

    expect(document.title).toBe('中文标题')
    expect(document.documentElement.lang).toBe('zh-CN')
    expect(
      document
        .querySelector<HTMLMetaElement>('meta[name="description"]')
        ?.getAttribute('content')
    ).toBe('中文描述')
    expect(
      document
        .querySelector<HTMLMetaElement>('meta[name="keywords"]')
        ?.getAttribute('content')
    ).toBe('ai, gateway')
    expect(
      document
        .querySelector<HTMLMetaElement>('meta[property="og:title"]')
        ?.getAttribute('content')
    ).toBe('中文标题')
    expect(
      document.querySelector('meta[name="google"]')
    ).not.toBeInTheDocument()

    const expectedCanonical = new URL(window.location.href)
    expectedCanonical.searchParams.set('lang', 'zh_CN')
    expect(
      document
        .querySelector<HTMLLinkElement>('link[rel="canonical"]')
        ?.getAttribute('href')
    ).toBe(expectedCanonical.toString())

    const alternates = alternateMap()
    expect(Object.keys(alternates).sort()).toEqual([
      'en',
      'fr',
      'ja',
      'ru',
      'tr',
      'vi',
      'x-default',
      'zh-CN',
      'zh-TW',
    ])
    expect(alternates['zh-CN']).toContain('lang=zh_CN')
    expect(alternates['zh-TW']).toContain('lang=zh_TW')
    expect(alternates['en']).toContain('lang=en')
    const xDefault = new URL(alternates['x-default'])
    expect(xDefault.searchParams.has('lang')).toBe(false)
    expect(xDefault.searchParams.get('utm_source')).toBe('test')

    languageMock.current = 'zhTW'
    view.rerender()
    expect(document.title).toBe('繁體標題')
    expect(document.documentElement.lang).toBe('zh-TW')
    expect(
      document
        .querySelector<HTMLMetaElement>('meta[name="description"]')
        ?.getAttribute('content')
    ).toBe('English description')
    expect(
      document
        .querySelector<HTMLLinkElement>('link[rel="canonical"]')
        ?.getAttribute('href')
    ).toContain('lang=zh_TW')

    view.unmount()
    expect(document.title).toBe('Default title')
    expect(document.documentElement.lang).toBe('en')
    expect(
      document
        .querySelector<HTMLMetaElement>('meta[name="description"]')
        ?.getAttribute('content')
    ).toBe('Default description')
    expect(document.querySelector('meta[name="google"]')).toBeInTheDocument()
    expect(document.querySelector('link[rel="canonical"]')).toBeNull()
    expect(
      document.querySelectorAll('link[rel="alternate"][hreflang]')
    ).toHaveLength(0)
  })

  it('keeps the base URL canonical and x-default when no lang query is present', () => {
    window.history.replaceState({}, '', '/blog')
    languageMock.current = 'fr'
    const view = renderHook(() =>
      useSeoMeta({
        title: 'Blog',
        description: 'News',
        localizedTitles: { fr: 'Blog français' },
      })
    )

    const base = new URL(window.location.href)
    expect(document.title).toBe('Blog français')
    expect(document.documentElement.lang).toBe('fr')
    expect(
      document
        .querySelector<HTMLLinkElement>('link[rel="canonical"]')
        ?.getAttribute('href')
    ).toBe(base.toString())
    const alternates = alternateMap()
    expect(alternates['x-default']).toBe(base.toString())
    expect(alternates.fr).toContain('lang=fr')
    view.unmount()
  })
})
