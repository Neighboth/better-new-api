import { render, screen } from '@testing-library/react'
import { expect, it } from 'vitest'

import { HighlightedCode } from '../highlighted-code'

it('highlights known languages with token spans', () => {
  const view = render(
    <HighlightedCode
      code={'curl -X POST "https://example.org"'}
      language='bash'
    />
  )
  const code = view.container.querySelector('pre.hljs code')
  expect(code).not.toBeNull()
  expect(code?.querySelectorAll('span').length).toBeGreaterThan(0)
  expect(screen.getByText(/curl/)).toBeInTheDocument()
})

it('escapes unknown language code as plain text', () => {
  const view = render(
    <HighlightedCode
      code={'<script>alert(1)</script>'}
      language='unknown-lang'
    />
  )
  expect(view.container.querySelector('script')).toBeNull()
  expect(view.container.querySelector('code')?.textContent).toBe(
    '<script>alert(1)</script>'
  )
})
