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
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'

import {
  INTERFACE_LANGUAGE_CODES,
  interfaceLanguageHreflang,
  interfaceLanguageQueryCode,
  normalizeInterfaceLanguage,
} from '@/i18n/languages'

type SeoParams = {
  title: string
  description?: string
  keywords?: string
  /** Per-language localized titles, keyed by locale code. */
  localizedTitles?: Record<string, string>
  /** Per-language localized descriptions, keyed by locale code. */
  localizedDescriptions?: Record<string, string>
}

type MetaRestore = {
  element: HTMLMetaElement
  existed: boolean
  content: string | null
}

function pickLocalized(
  values: Record<string, string> | undefined,
  locale: string
): string | undefined {
  if (!values) return undefined
  if (values[locale]) return values[locale]
  const hreflang = interfaceLanguageHreflang(locale)
  if (values[hreflang]) return values[hreflang]
  for (const [key, value] of Object.entries(values)) {
    if (
      value &&
      normalizeInterfaceLanguage(key) === locale &&
      normalizeInterfaceLanguage(key) !== 'en'
    ) {
      return value
    }
  }
  return locale === 'en' ? values.en : undefined
}

function languageUrl(base: URL, queryCode: string): string {
  const next = new URL(base.href)
  next.hash = ''
  next.searchParams.set('lang', queryCode)
  return next.toString()
}

function defaultUrl(base: URL): string {
  const next = new URL(base.href)
  next.hash = ''
  next.searchParams.delete('lang')
  return next.toString()
}

export function useSeoMeta(params: SeoParams) {
  const { i18n } = useTranslation()
  const currentLocale = normalizeInterfaceLanguage(
    i18n.resolvedLanguage || i18n.language
  )
  const { title, description, keywords } = params
  const localizedTitles = params.localizedTitles
  const localizedDescriptions = params.localizedDescriptions
  const titlesSignature = JSON.stringify(localizedTitles ?? null)
  const descriptionsSignature = JSON.stringify(localizedDescriptions ?? null)

  useEffect(() => {
    const previousTitle = document.title
    const previousHtmlLang = document.documentElement.lang
    const restores: MetaRestore[] = []

    const setMeta = (
      attr: 'name' | 'property',
      key: string,
      content: string | undefined
    ) => {
      if (!content) return
      let element = document.head.querySelector<HTMLMetaElement>(
        `meta[${attr}="${key}"]`
      )
      if (!element) {
        element = document.createElement('meta')
        element.setAttribute(attr, key)
        document.head.appendChild(element)
        restores.push({ element, existed: false, content: null })
      } else {
        restores.push({
          element,
          existed: true,
          content: element.getAttribute('content'),
        })
      }
      element.setAttribute('content', content)
    }

    const selectedTitle = pickLocalized(localizedTitles, currentLocale) || title
    if (selectedTitle) {
      document.title = selectedTitle
    }
    document.documentElement.lang = interfaceLanguageHreflang(currentLocale)

    const selectedDescription =
      pickLocalized(localizedDescriptions, currentLocale) || description
    setMeta('name', 'description', selectedDescription)
    setMeta('name', 'keywords', keywords)
    setMeta('property', 'og:title', selectedTitle)
    setMeta('property', 'og:description', selectedDescription)
    setMeta('name', 'twitter:title', selectedTitle)
    setMeta('name', 'twitter:description', selectedDescription)

    const googleMeta = document.querySelector('meta[name="google"]')
    const googleContent = googleMeta?.getAttribute('content') ?? null
    googleMeta?.remove()

    const currentUrl = new URL(window.location.href)
    const urlHasLanguage = currentUrl.searchParams.has('lang')
    const existingCanonical = document.querySelector<HTMLLinkElement>(
      'link[rel="canonical"]'
    )
    const previousCanonicalHref = existingCanonical?.getAttribute('href')
    const canonical = existingCanonical ?? document.createElement('link')
    if (!existingCanonical) {
      canonical.setAttribute('rel', 'canonical')
      document.head.appendChild(canonical)
    }
    canonical.setAttribute(
      'href',
      urlHasLanguage
        ? languageUrl(currentUrl, interfaceLanguageQueryCode(currentLocale))
        : defaultUrl(currentUrl)
    )

    document
      .querySelectorAll('link[rel="alternate"][hreflang]')
      .forEach((element) => element.remove())

    for (const locale of INTERFACE_LANGUAGE_CODES) {
      const alternate = document.createElement('link')
      alternate.setAttribute('rel', 'alternate')
      alternate.setAttribute('hreflang', interfaceLanguageHreflang(locale))
      alternate.setAttribute(
        'href',
        languageUrl(currentUrl, interfaceLanguageQueryCode(locale))
      )
      document.head.appendChild(alternate)
    }
    const xDefault = document.createElement('link')
    xDefault.setAttribute('rel', 'alternate')
    xDefault.setAttribute('hreflang', 'x-default')
    xDefault.setAttribute('href', defaultUrl(currentUrl))
    document.head.appendChild(xDefault)

    return () => {
      document.title = previousTitle
      document.documentElement.lang = previousHtmlLang
      for (const restore of restores.reverse()) {
        if (restore.existed && restore.content !== null) {
          restore.element.setAttribute('content', restore.content)
        } else if (restore.existed) {
          restore.element.removeAttribute('content')
        } else {
          restore.element.remove()
        }
      }
      if (existingCanonical) {
        if (
          previousCanonicalHref !== null &&
          previousCanonicalHref !== undefined
        ) {
          existingCanonical.setAttribute('href', previousCanonicalHref)
        } else {
          existingCanonical.removeAttribute('href')
        }
      } else {
        canonical.remove()
      }
      document
        .querySelectorAll('link[rel="alternate"][hreflang]')
        .forEach((element) => element.remove())
      if (googleMeta && googleContent !== null) {
        const meta = document.createElement('meta')
        meta.setAttribute('name', 'google')
        meta.setAttribute('content', googleContent)
        document.head.appendChild(meta)
      }
    }
    // Signatures make object params stable while reflecting per-language edits.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    currentLocale,
    title,
    description,
    keywords,
    titlesSignature,
    descriptionsSignature,
  ])
}
