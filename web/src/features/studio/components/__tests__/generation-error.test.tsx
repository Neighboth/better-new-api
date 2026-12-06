import { act, cleanup, render, screen } from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterEach, expect, it } from 'vitest'

import en from '@/i18n/locales/en.json'
import tr from '@/i18n/locales/tr.json'

import { StudioGenerationError } from '../studio-generation-error'

afterEach(cleanup)

it('translates an existing video error after switching the UI language', async () => {
  const i18n = createInstance()
  await i18n.init({ lng: 'en', fallbackLng: 'en', resources: { en, tr } })
  render(
    <I18nextProvider i18n={i18n}>
      <p>
        <StudioGenerationError error='The video task could not be found' />
      </p>
    </I18nextProvider>
  )
  expect(
    screen.getByText('The video task could not be found')
  ).toBeInTheDocument()
  await act(async () => {
    await i18n.changeLanguage('tr')
  })
  expect(screen.getByText('Video görevi bulunamadı')).toBeInTheDocument()
})

it('preserves an unknown upstream error rather than replacing its diagnostic', async () => {
  const i18n = createInstance()
  await i18n.init({ lng: 'tr', resources: { tr } })
  render(
    <I18nextProvider i18n={i18n}>
      <StudioGenerationError error='Provider: unsupported 4K mode' />
    </I18nextProvider>
  )
  expect(screen.getByText('Provider: unsupported 4K mode')).toBeInTheDocument()
})
