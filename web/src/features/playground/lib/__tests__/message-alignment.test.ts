import { expect, test } from 'vitest'

import type { Message } from '../../types'
import {
  getMessageAlignment,
  getMessageAlignmentClass,
} from '../message/message-layout-utils'

test('a right-positioned user bubble keeps its multiline text left aligned', () => {
  const message: Message = {
    key: 'user-1',
    from: 'user',
    versions: [{ id: 'v1', content: 'First line\nSecond line' }],
  }
  const alignment = getMessageAlignment(message, 'alternating')
  expect(alignment).toBe('right')
  expect(getMessageAlignmentClass(alignment).split(' ')).toEqual(
    expect.arrayContaining(['items-end', 'text-left'])
  )
})

test('the left layout and assistant bubbles keep left-positioned, left-aligned content', () => {
  const message: Message = {
    key: 'user-1',
    from: 'user',
    versions: [{ id: 'v1', content: 'A message' }],
  }
  expect(getMessageAlignment(message, 'left')).toBe('left')
  expect(
    getMessageAlignment({ ...message, from: 'assistant' }, 'alternating')
  ).toBe('left')
  expect(getMessageAlignmentClass('left').split(' ')).toEqual(
    expect.arrayContaining(['items-start', 'text-left'])
  )
})
