import { cleanup, render, screen } from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterEach, expect, it } from 'vitest'

import en from '@/i18n/locales/en.json'
import fr from '@/i18n/locales/fr.json'
import ja from '@/i18n/locales/ja.json'
import ru from '@/i18n/locales/ru.json'
import tr from '@/i18n/locales/tr.json'
import vi from '@/i18n/locales/vi.json'
import zhTW from '@/i18n/locales/zh-TW.json'
import zh from '@/i18n/locales/zh.json'

import { StudioGenerationError } from '../studio-generation-error'

afterEach(cleanup)

const errors = [
  'The generated video exceeds the server asset size limit; ask an administrator to check the video storage settings.',
  'The generated video could not be saved to disk; ask an administrator to check disk space and upload directory permissions.',
  'The generated video could not be recorded; ask an administrator to check database connectivity.',
  'The generated video could not be downloaded; ask an administrator to check the channel proxy configuration.',
  'The generated video URL was rejected; ask an administrator to check the provider URL and fetch protection settings.',
  'The generated video download timed out; ask an administrator to check outbound connectivity and download timeouts.',
  'The generated video download was rejected by the provider; ask an administrator to check provider access and rate limits.',
  'The generated video download failed; ask an administrator to check outbound connectivity and provider availability.',
  'Video storage quota is full; free space in Storage before generating another video.',
] as const

it.each(Object.entries({ en, tr, fr, ja, ru, vi, zh, 'zh-TW': zhTW }))(
  'localizes the Studio reference size limit error with its limit in %s',
  async (locale, resource) => {
    const i18n = createInstance()
    await i18n.init({
      lng: locale,
      fallbackLng: false,
      resources: { [locale]: resource },
    })
    render(
      <I18nextProvider i18n={i18n}>
        <StudioGenerationError error="Studio reference exceeds the selected model's size limit (2 MiB)" />
      </I18nextProvider>
    )
    const template =
      resource.translation[
        "Studio reference exceeds the selected model's size limit ({{limit}})"
      ]
    expect(
      screen.getByText(template.replace('{{limit}}', '2 MiB'))
    ).toBeInTheDocument()
    if (locale !== 'en') {
      expect(template).not.toBe(
        "Studio reference exceeds the selected model's size limit ({{limit}})"
      )
    }
  }
)

it.each(Object.entries({ en, tr, fr, ja, ru, vi, zh, 'zh-TW': zhTW }))(
  'displays actionable saved storage errors in %s without falling back to English',
  async (locale, resource) => {
    const i18n = createInstance()
    await i18n.init({
      lng: locale,
      fallbackLng: false,
      resources: { [locale]: resource },
    })
    render(
      <I18nextProvider i18n={i18n}>
        {errors.map((error) => (
          <p key={error}>
            <StudioGenerationError error={error} />
          </p>
        ))}
      </I18nextProvider>
    )
    for (const error of errors) {
      const translated = resource.translation[error]
      expect(screen.getByText(translated)).toBeInTheDocument()
      if (locale !== 'en') expect(translated).not.toBe(error)
    }
  }
)
