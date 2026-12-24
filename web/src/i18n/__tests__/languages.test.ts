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
import { describe, expect, it } from 'vitest'

import {
  interfaceLanguageHreflang,
  interfaceLanguageQueryCode,
  normalizeInterfaceLanguage,
} from '../languages'

describe('interface language SEO tags', () => {
  it.each([
    ['zh_CN', 'zhCN', 'zh-CN', 'zh_CN'],
    ['zh-cn', 'zhCN', 'zh-CN', 'zh_CN'],
    ['zh-Hans', 'zhCN', 'zh-CN', 'zh_CN'],
    ['zh_TW', 'zhTW', 'zh-TW', 'zh_TW'],
    ['zh-Hant', 'zhTW', 'zh-TW', 'zh_TW'],
    ['zhTW', 'zhTW', 'zh-TW', 'zh_TW'],
    ['tr-TR', 'tr', 'tr', 'tr'],
  ])(
    'maps %s to internal, BCP-47 and query codes',
    (input, internal, hreflang, query) => {
      expect(normalizeInterfaceLanguage(input)).toBe(internal)
      expect(interfaceLanguageHreflang(input)).toBe(hreflang)
      expect(interfaceLanguageQueryCode(input)).toBe(query)
    }
  )
})
