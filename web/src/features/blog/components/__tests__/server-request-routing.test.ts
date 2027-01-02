import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { blogServerBootstrap } from '../blog-server-bootstrap'

const listeners: EventListener[] = []

beforeEach(() => {
  const addEventListener = document.addEventListener.bind(document)
  vi.spyOn(document, 'addEventListener').mockImplementation(
    (type, callback, options) => {
      if (type === 'DOMContentLoaded' && typeof callback === 'function') {
        listeners.push(callback)
      }
      addEventListener(type, callback, options)
    }
  )
})

afterEach(() => {
  for (const listener of listeners.splice(0)) {
    document.removeEventListener('DOMContentLoaded', listener)
  }
  document.body.innerHTML = ''
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

it('routes URL and relative fetches without credentials and rejects a different origin', async () => {
  const fetch = vi.fn().mockResolvedValue({})
  const observer = vi.fn()
  vi.stubGlobal(
    'MutationObserver',
    class {
      observe = observer
    }
  )
  vi.stubGlobal('window', { fetch, addEventListener: vi.fn() })
  new Function(
    blogServerBootstrap(
      'https://blog.example.org',
      'https://api.example.org',
      'a'.repeat(43)
    )
  )()
  await window.fetch(new URL('https://api.example.org/v1/echo'), {
    credentials: 'include',
  })
  await window.fetch('/relative')
  await expect(window.fetch('https://other.example.org/')).rejects.toThrow(
    'outside this blog block'
  )
  expect(fetch).toHaveBeenCalledTimes(2)
  expect(fetch).toHaveBeenNthCalledWith(
    1,
    `https://blog.example.org/api/blog/proxy?cap=${'a'.repeat(43)}&url=${encodeURIComponent('https://api.example.org/v1/echo')}`,
    expect.objectContaining({ credentials: 'omit', redirect: 'error' })
  )
  expect(fetch).toHaveBeenNthCalledWith(
    2,
    expect.stringContaining(
      encodeURIComponent('https://api.example.org/relative')
    ),
    expect.objectContaining({ credentials: 'omit' })
  )
})

it('rewrites only the published origin iframe, not unrelated HTTPS embeds', () => {
  document.body.innerHTML =
    '<iframe src="https://api.example.org/embed"></iframe><iframe src="https://www.google.com/maps/embed"></iframe>'
  vi.stubGlobal('window', { addEventListener: vi.fn() })
  vi.stubGlobal(
    'MutationObserver',
    class {
      observe() {}
    }
  )
  new Function(
    blogServerBootstrap(
      'https://blog.example.org',
      'https://api.example.org',
      'a'.repeat(43)
    )
  )()
  const frames = document.querySelectorAll('iframe')
  expect(frames[0].src).toContain('/api/blog/proxy?cap=')
  expect(frames[0].src).toContain('&render=1')
  expect(frames[1].src).toBe('https://www.google.com/maps/embed')
})
