import { createInstance } from 'i18next'
import { expect, it } from 'vitest'

import en from '@/i18n/locales/en.json'
import fr from '@/i18n/locales/fr.json'
import ja from '@/i18n/locales/ja.json'
import ru from '@/i18n/locales/ru.json'
import tr from '@/i18n/locales/tr.json'
import vi from '@/i18n/locales/vi.json'
import zhTW from '@/i18n/locales/zh-TW.json'
import zh from '@/i18n/locales/zh.json'

it.each(Object.entries({ en, fr, ja, ru, tr, vi, zh, 'zh-TW': zhTW }))(
  'translates archive privacy, controls, errors and permission labels in %s without losing placeholders',
  async (language, resource) => {
    const translations: Record<string, unknown> = resource.translation
    for (const key of [
      'Download user archive',
      'Prepare a retained-data archive for {{username}} (ID: {{id}}).',
      'Sensitive account data, payment records and retained request contents are included. Store the archive securely. This download is audited.',
      'Credentials and authentication secrets are excluded. Deleted, expired, redacted or previously truncated data cannot be recovered. See manifest.json for coverage and omissions.',
      'Usage logs and request payloads are exported as separate English TXT files. Usage files link to their payload file.',
      'ZIP, TAR and TAR.GZ are supported. RAR and 7Z are not available.',
      'Archive format',
      'Preparing the archive may take several minutes. You can cancel before it is saved.',
      'Preparing archive…',
      'Download archive',
      'Choose a supported archive format and try again.',
      'This user is unavailable for archive download.',
      'You do not have permission to download this user archive.',
      'Another archive is being prepared or downloaded. Try again later.',
      'The archive exceeds the export resource limits. No partial archive was produced.',
      'Archive preparation timed out. No partial archive was produced.',
      'Archive preparation was canceled.',
      'The user archive could not be downloaded. Please try again.',
      'Read retained user logs',
      'Download retained usage logs and request payloads in user archives.',
      'Released {{format}} data archive for user {{id}} for download ({{bytes}} bytes)',
    ]) {
      const value = translations[key]
      expect(value, key).toBeTypeOf('string')
      if (typeof value !== 'string') {
        throw new Error(`Invalid translation: ${key}`)
      }
      expect(value, key).not.toBe('')
      if (language !== 'en') expect(value, key).not.toBe(key)
      expect(value.match(/{{\w+}}/g)?.sort() ?? [], key).toEqual(
        key.match(/{{\w+}}/g)?.sort() ?? []
      )
    }
    const instance = createInstance()
    await instance.init({
      lng: language,
      resources: { [language]: resource },
      keySeparator: false,
    })
    const title = instance.t(
      'Prepare a retained-data archive for {{username}} (ID: {{id}}).',
      { username: 'Archived User', id: 42 }
    )
    expect(title).toContain('Archived User')
    expect(title).toContain('42')
    expect(title).not.toContain('{{')
  }
)
