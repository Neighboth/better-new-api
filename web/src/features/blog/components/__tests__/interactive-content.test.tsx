import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it } from 'vitest'

import { BlogMarkdown } from '../blog-markdown'

beforeEach(() => {
  Object.defineProperty(HTMLIFrameElement.prototype, 'credentialless', {
    configurable: true,
    value: false,
  })
})
afterEach(() => {
  cleanup()
  Reflect.deleteProperty(HTMLIFrameElement.prototype, 'credentialless')
})

it('runs an explicit interactive HTML fence only after reader consent and stops it on request', () => {
  const html =
    '<button onclick="this.textContent=\'clicked\'">Try me</button><script>window.example = true</script>'
  const view = render(
    <BlogMarkdown
      content={'Before\n\n```interactive-html\n' + html + '\n```\n\nAfter'}
    />
  )
  expect(screen.queryByTitle('Interactive example')).not.toBeInTheDocument()
  fireEvent.click(
    screen.getByRole('button', { name: 'Run interactive example' })
  )
  const frame = screen.getByTitle('Interactive example')
  expect(frame).toHaveAttribute('sandbox', 'allow-scripts')
  expect(frame).toHaveAttribute('credentialless')
  expect(frame).toHaveAttribute('referrerpolicy', 'no-referrer')
  expect(frame.getAttribute('srcdoc')).toContain(html)
  expect(frame.getAttribute('srcdoc')).toContain("default-src 'none'")
  expect(frame.getAttribute('srcdoc')).toContain("connect-src 'none'")
  expect(frame.getAttribute('srcdoc')).toContain("form-action 'none'")
  expect(frame.getAttribute('srcdoc')).toContain("base-uri 'none'")
  expect(view.container.querySelector('script')).toBeNull()
  expect(screen.getByText('Before')).toBeInTheDocument()
  expect(screen.getByText('After')).toBeInTheDocument()
  fireEvent.click(
    screen.getByRole('button', { name: 'Stop interactive example' })
  )
  expect(screen.queryByTitle('Interactive example')).not.toBeInTheDocument()
})

it('fails closed when the browser cannot isolate frame credentials', () => {
  Reflect.deleteProperty(HTMLIFrameElement.prototype, 'credentialless')
  render(
    <BlogMarkdown
      content={'```interactive-html\n<button>Example</button>\n```'}
    />
  )
  expect(
    screen.getByRole('button', { name: 'Run interactive example' })
  ).toBeDisabled()
  expect(screen.queryByTitle('Interactive example')).not.toBeInTheDocument()
})

it('requires fresh consent when the article changes its interactive example', () => {
  const view = render(
    <BlogMarkdown
      content={'```interactive-html\n<button>First</button>\n```'}
    />
  )
  fireEvent.click(
    screen.getByRole('button', { name: 'Run interactive example' })
  )
  expect(screen.getByTitle('Interactive example')).toBeInTheDocument()
  view.rerender(
    <BlogMarkdown
      content={'```interactive-html\n<button>Second</button>\n```'}
    />
  )
  expect(screen.queryByTitle('Interactive example')).not.toBeInTheDocument()
  expect(
    screen.getByRole('button', { name: 'Run interactive example' })
  ).toHaveAttribute('aria-expanded', 'false')
  view.rerender(
    <BlogMarkdown
      content={'```interactive-html\n<button>First</button>\n```'}
    />
  )
  expect(screen.queryByTitle('Interactive example')).not.toBeInTheDocument()
})

it('leaves ordinary HTML code fences inert', () => {
  render(
    <BlogMarkdown
      content={'```html\n<button>Sample</button><script>alert(1)</script>\n```'}
    />
  )
  expect(
    screen.queryByRole('button', { name: 'Run interactive example' })
  ).not.toBeInTheDocument()
  expect(document.querySelector('iframe')).toBeNull()
  expect(document.querySelector('script')).toBeNull()
})

it('does not execute an unclosed or oversized interactive fence', () => {
  const view = render(
    <BlogMarkdown content={'```interactive-html\n<script>alert(1)</script>'} />
  )
  expect(
    screen.queryByRole('button', { name: 'Run interactive example' })
  ).not.toBeInTheDocument()
  view.rerender(
    <BlogMarkdown
      content={'```interactive-html\n' + 'x'.repeat(256 * 1024 + 1) + '\n```'}
    />
  )
  expect(
    screen.queryByRole('button', { name: 'Run interactive example' })
  ).not.toBeInTheDocument()
})

it('applies the interactive size limit to UTF-8 bytes rather than character count', () => {
  render(
    <BlogMarkdown
      content={`\`\`\`interactive-html\n${'界'.repeat(90000)}\n\`\`\``}
    />
  )
  expect(
    screen.queryByRole('button', { name: 'Run interactive example' })
  ).not.toBeInTheDocument()
})
