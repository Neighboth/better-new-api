import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it } from 'vitest'

import { BlogInteractiveGuide } from '../blog-interactive-guide'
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

it('requires separate reader consent for each external origin and retains the sandbox for forms and frames', () => {
  const html =
    '<form></form><iframe></iframe><script>document.title="Example"</script>'
  const content = (endpoint: string) =>
    `~~~interactive-html ${endpoint}\n${html}\n~~~`
  const view = render(
    <BlogMarkdown content={content('https://docs.example.org')} />
  )
  expect(screen.getByText('https://docs.example.org')).toBeVisible()
  expect(document.querySelector('iframe')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'Run online example' }))
  const frame = screen.getByTitle('Interactive example')
  expect(frame).toHaveAttribute('credentialless')
  expect(frame).toHaveAttribute('sandbox', 'allow-scripts allow-forms')
  expect(frame).toHaveAttribute('referrerpolicy', 'no-referrer')
  const doc = frame.getAttribute('srcdoc')
  for (const directive of ['connect-src', 'frame-src', 'form-action']) {
    expect(doc).toContain(`${directive} https://docs.example.org;`)
  }
  expect(doc).toContain(html)
  expect(view.container.querySelector('form, script')).toBeNull()
  view.rerender(<BlogMarkdown content={content('https://other.example.org')} />)
  expect(document.querySelector('iframe')).toBeNull()
  view.rerender(<BlogMarkdown content={content('https://docs.example.org')} />)
  expect(document.querySelector('iframe')).toBeNull()
})

it('offers a separate API tester with the endpoint visible before consent and treats the post body as data', () => {
  const endpoint = 'https://api.example.org/v1/echo'
  const content = `\`\`\`api-tester ${endpoint}\n{"label":"</textarea><b>not markup</b>"}\n\`\`\``
  const view = render(<BlogMarkdown content={content} />)
  expect(screen.getByText(endpoint)).toBeVisible()
  expect(document.querySelector('iframe')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'Open API tester' }))
  const frame = screen.getByTitle('API tester')
  expect(frame).toHaveAttribute('credentialless')
  expect(frame).toHaveAttribute('sandbox', 'allow-scripts')
  const doc = new DOMParser().parseFromString(
    frame.getAttribute('srcdoc') ?? '',
    'text/html'
  )
  expect(
    doc.querySelector<HTMLInputElement>('input[type=password]')?.value
  ).toBe('')
  expect(doc.querySelector('textarea')?.value).toBe(
    '{"label":"</textarea><b>not markup</b>"}'
  )
  expect(doc.querySelector('b')).toBeNull()
  expect(view.container.querySelector('input')).toBeNull()
  fireEvent.click(
    screen.getByRole('button', { name: 'Stop interactive example' })
  )
  expect(document.querySelector('iframe')).toBeNull()
})

it.each([
  `https://${window.location.hostname}`,
  'http://example.org',
  'https://*.example.org',
  'https://user@example.org',
  'https://example.org;',
  'https://example.org https://other.example.org',
  'https://127.0.0.1',
  'https://example.org/path?key=sensitive',
])('keeps invalid online targets inert: %s', (url) => {
  render(
    <BlogMarkdown
      content={`~~~api-tester ${url}\n~~~\n~~~interactive-html ${url}\n<button>Example</button>\n~~~`}
    />
  )
  expect(
    screen.queryByRole('button', {
      name: /Open API tester|Run online example|Run interactive example/,
    })
  ).toBeNull()
  expect(document.querySelector('iframe')).toBeNull()
})

it('disables both online modes without credentialless support', () => {
  Reflect.deleteProperty(HTMLIFrameElement.prototype, 'credentialless')
  render(
    <BlogMarkdown
      content={
        '```api-tester https://api.example.org/models\n```\n```interactive-html https://docs.example.org\n<p>Example</p>\n```'
      }
    />
  )
  expect(screen.getByRole('button', { name: 'Open API tester' })).toBeDisabled()
  expect(
    screen.getByRole('button', { name: 'Run online example' })
  ).toBeDisabled()
})

it('explains online permissions and gives copyable tester and online fences in the Blog API guide', () => {
  render(<BlogInteractiveGuide />)
  expect(screen.getByText(/```api-tester https:/)).toBeInTheDocument()
  expect(screen.getByText(/```interactive-html https:/)).toBeInTheDocument()
  expect(screen.getByText(/Origin: null/)).toBeInTheDocument()
})

it('does not activate a sample nested in a longer documentation fence', () => {
  render(
    <BlogMarkdown
      content={
        '````markdown\n```html\n```\n```api-tester https://api.example.org/v1/echo\n```\n````'
      }
    />
  )
  expect(screen.queryByRole('button', { name: 'Open API tester' })).toBeNull()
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
