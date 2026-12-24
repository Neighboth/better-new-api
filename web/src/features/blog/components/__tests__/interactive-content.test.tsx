import { cleanup, render, screen } from '@testing-library/react'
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

it('renders an explicit interactive HTML fence directly in a credentialless sandbox', () => {
  const html =
    '<button onclick="this.textContent=\'clicked\'">Try me</button><script>window.example = true</script>'
  const view = render(
    <BlogMarkdown
      content={'Before\n\n```interactive-html\n' + html + '\n```\n\nAfter'}
    />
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
})

it('renders interactive-html tag blocks directly without exposing fence markers', () => {
  render(
    <BlogMarkdown
      content={
        'Intro\n\n<interactive-html>\n<button>Direct</button>\n</interactive-html>\n\nOutro'
      }
    />
  )
  const frame = screen.getByTitle('Interactive example')
  expect(frame).toHaveAttribute('credentialless')
  expect(frame).toHaveAttribute('sandbox', 'allow-scripts')
  expect(frame.getAttribute('srcdoc')).toContain('<button>Direct</button>')
  expect(screen.getByText('Intro')).toBeInTheDocument()
  expect(screen.getByText('Outro')).toBeInTheDocument()
  expect(screen.queryByText(/interactive-html/)).toBeNull()
})

it('fails closed when the browser cannot isolate frame credentials', () => {
  Reflect.deleteProperty(HTMLIFrameElement.prototype, 'credentialless')
  render(
    <BlogMarkdown
      content={'```interactive-html\n<button>Example</button>\n```'}
    />
  )
  expect(
    screen.getByText(
      'Interactive examples require a browser with credentialless frame support.'
    )
  ).toBeInTheDocument()
  expect(document.querySelector('iframe')).toBeNull()
})

it('re-renders directly when the article changes its interactive example', () => {
  const view = render(
    <BlogMarkdown
      content={'```interactive-html\n<button>First</button>\n```'}
    />
  )
  expect(
    screen.getByTitle('Interactive example').getAttribute('srcdoc')
  ).toContain('<button>First</button>')
  view.rerender(
    <BlogMarkdown
      content={'```interactive-html\n<button>Second</button>\n```'}
    />
  )
  expect(
    screen.getByTitle('Interactive example').getAttribute('srcdoc')
  ).toContain('<button>Second</button>')
})

it('leaves ordinary HTML code fences inert', () => {
  render(
    <BlogMarkdown
      content={'```html\n<button>Sample</button><script>alert(1)</script>\n```'}
    />
  )
  expect(document.querySelector('iframe')).toBeNull()
  expect(document.querySelector('script')).toBeNull()
})

it('keeps the opaque frame sandbox for online tags with forms and frames', () => {
  const html =
    '<form></form><iframe></iframe><script>document.title="Example"</script>'
  const content = (endpoint: string) =>
    `<interactive-html url="${endpoint}">\n${html}\n</interactive-html>`
  const view = render(
    <BlogMarkdown content={content('https://docs.example.org')} />
  )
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
  expect(
    screen.getByTitle('Interactive example').getAttribute('srcdoc')
  ).toContain('connect-src https://other.example.org;')
})

it('offers a direct API tester with the endpoint visible and treats the post body as data', () => {
  const endpoint = 'https://api.example.org/v1/echo'
  const content = `\`\`\`api-tester ${endpoint}\n{"label":"</textarea><b>not markup</b>"}\n\`\`\``
  const view = render(<BlogMarkdown content={content} />)
  const frame = screen.getByTitle('API tester')
  expect(frame).toHaveAttribute('credentialless')
  expect(frame).toHaveAttribute('sandbox', 'allow-scripts')
  const doc = new DOMParser().parseFromString(
    frame.getAttribute('srcdoc') ?? '',
    'text/html'
  )
  expect(doc.querySelector('p code')?.textContent).toBe(endpoint)
  expect(
    doc.querySelector<HTMLInputElement>('input[type=password]')?.value
  ).toBe('')
  expect(doc.querySelector('textarea')?.value).toBe(
    '{"label":"</textarea><b>not markup</b>"}'
  )
  expect(doc.querySelector('b')).toBeNull()
  expect(view.container.querySelector('input')).toBeNull()
})

it('sends API tester requests through the site server by default without forcing a background', () => {
  const endpoint = 'https://api.example.org/v1/echo'
  render(<BlogMarkdown content={`\`\`\`api-tester ${endpoint}\n\`\`\``} />)
  const frame = screen.getByTitle('API tester')
  expect(frame).toHaveClass('bg-transparent')
  expect(frame).not.toHaveClass('bg-white')
  const source = frame.getAttribute('srcdoc') ?? ''
  expect(source).toContain(`connect-src ${window.location.origin};`)
  expect(source).toContain('/api/blog/api-tester')
  expect(source).not.toMatch(/background\s*:\s*(?:#fff|#ffffff|white)/i)
  const doc = new DOMParser().parseFromString(source, 'text/html')
  expect(doc.getElementById('transport')?.textContent).toBe('server')
  expect(doc.querySelector('.transport')?.textContent).toBe(
    'Requests are sent by the server (no CORS requirement).'
  )
})

it('lets a single API tester block opt into browser requests with the client parameter', () => {
  const endpoint = 'https://api.example.org/v1/echo'
  const view = render(
    <BlogMarkdown
      content={`\`\`\`api-tester ${endpoint} client\n{"ok":true}\n\`\`\``}
    />
  )
  const doc = new DOMParser().parseFromString(
    screen.getByTitle('API tester').getAttribute('srcdoc') ?? '',
    'text/html'
  )
  expect(doc.getElementById('transport')?.textContent).toBe('client')
  expect(doc.querySelector('.transport')?.textContent).toBe(
    'Requests are sent from the browser (the endpoint must allow CORS).'
  )
  expect(screen.getByTitle('API tester').getAttribute('srcdoc')).toContain(
    'connect-src https://api.example.org;'
  )

  view.rerender(
    <BlogMarkdown
      content={`<api-tester endpoint="${endpoint}" client>\n{"ok":true}\n</api-tester>`}
    />
  )
  const tagDoc = new DOMParser().parseFromString(
    screen.getByTitle('API tester').getAttribute('srcdoc') ?? '',
    'text/html'
  )
  expect(tagDoc.getElementById('transport')?.textContent).toBe('client')
})

it('renders heredoc blocks with PHP-style markers and hides the markers', () => {
  const content = `Intro

<<<EOF
<interactive-html>
<button onclick="this.textContent = 'done'">Press</button>
</interactive-html>
EOF;

Outro`
  const view = render(<BlogMarkdown content={content} />)
  const frame = screen.getByTitle('Interactive example')
  expect(frame.getAttribute('srcdoc')).toContain(
    '<button onclick="this.textContent = \'done\'">Press</button>'
  )
  expect(view.container.textContent).not.toContain('<<<EOF')
  expect(view.container.textContent).not.toContain('EOF;')
  expect(screen.getByText('Intro')).toBeInTheDocument()
  expect(screen.getByText('Outro')).toBeInTheDocument()
})

it('renders a direct heredoc API tester block with request origin options', () => {
  const view = render(
    <BlogMarkdown
      content={`<<<api-tester https://api.example.org/v1/echo client
{"ok":true}
EOF;`}
    />
  )
  const frame = screen.getByTitle('API tester')
  const doc = new DOMParser().parseFromString(
    frame.getAttribute('srcdoc') ?? '',
    'text/html'
  )
  expect(doc.querySelector('textarea')?.value).toBe('{"ok":true}')
  expect(doc.getElementById('transport')?.textContent).toBe('client')
  expect(view.container.textContent).not.toContain('EOF;')
})

it('supports an api-tester tag with an endpoint attribute', () => {
  render(
    <BlogMarkdown
      content={
        '<api-tester endpoint="https://api.example.org/v1/echo">\n{"ok":true}\n</api-tester>'
      }
    />
  )
  const frame = screen.getByTitle('API tester')
  const doc = new DOMParser().parseFromString(
    frame.getAttribute('srcdoc') ?? '',
    'text/html'
  )
  expect(doc.querySelector('textarea')?.value).toBe('{"ok":true}')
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
  expect(document.querySelector('iframe')).toBeNull()
})

it('fails closed for online modes without credentialless support', () => {
  Reflect.deleteProperty(HTMLIFrameElement.prototype, 'credentialless')
  render(
    <BlogMarkdown
      content={
        '```api-tester https://api.example.org/models\n```\n```interactive-html https://docs.example.org\n<p>Example</p>\n```'
      }
    />
  )
  expect(document.querySelectorAll('iframe')).toHaveLength(0)
  expect(
    screen.getAllByText(
      'Interactive examples require a browser with credentialless frame support.'
    )
  ).toHaveLength(2)
})

it('gives copyable tag examples in the Blog API guide', () => {
  const view = render(<BlogInteractiveGuide />)
  const text = view.container.textContent ?? ''
  expect(text).toContain('<interactive-html>')
  expect(text).toContain('<interactive-html url="https://docs.example.org">')
  expect(text).toContain(
    '<api-tester endpoint="https://api.example.org/v1/echo">'
  )
  expect(text).toContain('<<<EOF')
  expect(text).toContain('EOF;')
  expect(text).toContain('client')
  expect(text).not.toContain('```')
})

it('does not activate a sample nested in a longer documentation fence', () => {
  render(
    <BlogMarkdown
      content={
        '````markdown\n```html\n```\n```api-tester https://api.example.org/v1/echo\n```\n````'
      }
    />
  )
  expect(document.querySelector('iframe')).toBeNull()
})

it('does not execute an unclosed or oversized interactive fence', () => {
  const view = render(
    <BlogMarkdown content={'```interactive-html\n<script>alert(1)</script>'} />
  )
  expect(document.querySelector('iframe')).toBeNull()
  view.rerender(
    <BlogMarkdown
      content={'```interactive-html\n' + 'x'.repeat(256 * 1024 + 1) + '\n```'}
    />
  )
  expect(document.querySelector('iframe')).toBeNull()
  view.rerender(
    <BlogMarkdown
      content={`<interactive-html>\n${'x'.repeat(256 * 1024 + 1)}\n</interactive-html>`}
    />
  )
  expect(document.querySelector('iframe')).toBeNull()
})

it('applies the interactive size limit to UTF-8 bytes rather than character count', () => {
  render(
    <BlogMarkdown
      content={`\`\`\`interactive-html\n${'界'.repeat(90000)}\n\`\`\``}
    />
  )
  expect(document.querySelector('iframe')).toBeNull()
})
