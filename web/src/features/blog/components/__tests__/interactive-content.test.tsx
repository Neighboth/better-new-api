import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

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
  vi.restoreAllMocks()
  Reflect.deleteProperty(HTMLIFrameElement.prototype, 'credentialless')
})

it('renders an explicit interactive HTML fence directly in a credentialless sandbox', () => {
  const html =
    '<button onclick="this.textContent=\'clicked\'">Try me</button><script>window.example = true</script>'
  const view = render(
    <BlogMarkdown
      content={`Before\n\n\`\`\`interactive-html\n${html}\n\`\`\`\n\nAfter`}
    />
  )
  const frame = screen.getByTitle('Interactive example')
  expect(frame).toHaveAttribute('sandbox', 'allow-scripts allow-forms')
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
  expect(frame).toHaveAttribute('sandbox', 'allow-scripts allow-forms')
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
  expect(doc).not.toContain('/api/blog/proxy')
  expect(view.container.querySelector('form, script')).toBeNull()
  view.rerender(<BlogMarkdown content={content('https://other.example.org')} />)
  expect(
    screen.getByTitle('Interactive example').getAttribute('srcdoc')
  ).toContain('connect-src https://other.example.org;')
})

it.each([
  '```interactive-html https://api.example.org server\n<button>Send</button>\n```',
  '<interactive-html url="https://api.example.org" server>\n<button>Send</button>\n</interactive-html>',
  '```interactive-html https://api.example.org mode="server" methods="GET,HEAD"\n<button>Send</button>\n```',
  '<<<interactive-html https://api.example.org server\n<button>Send</button>\nEOF;',
])(
  'loads a published server block with a reader grant: %s',
  async (content) => {
    vi.spyOn(api, 'post').mockResolvedValue({
      data: {
        success: true,
        data: {
          token: 'a'.repeat(43),
          expires_at: Math.floor(Date.now() / 1000) + 300,
          methods: ['GET'],
        },
      },
    })
    const client = new QueryClient()
    render(
      <QueryClientProvider client={client}>
        <BlogMarkdown content={content} postId={42} locale='en' />
      </QueryClientProvider>
    )
    const frame = await screen.findByTitle('Interactive example')
    expect(frame).toHaveAttribute('sandbox', 'allow-scripts allow-forms')
    expect(frame.getAttribute('srcdoc')).toContain('/api/blog/proxy?cap=')
    expect(frame.getAttribute('srcdoc')).toContain('<button>Send</button>')
  }
)

it('removed the api-tester blocks and tags instead of rendering them as frames', () => {
  const view = render(
    <BlogMarkdown
      content={`\`\`\`api-tester https://api.example.org/v1/echo
{"ok":true}
\`\`\`

<api-tester endpoint="https://api.example.org/v1/echo">
{"ok":true}
</api-tester>`}
    />
  )
  expect(screen.queryByTitle('API tester')).toBeNull()
  expect(document.querySelector('iframe')).toBeNull()
  expect(view.container.querySelector('input, textarea')).toBeNull()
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
      content={`~~~interactive-html ${url}\n<button>Example</button>\n~~~`}
    />
  )
  expect(document.querySelector('iframe')).toBeNull()
})

it('fails closed for online modes without credentialless support', () => {
  Reflect.deleteProperty(HTMLIFrameElement.prototype, 'credentialless')
  render(
    <BlogMarkdown
      content={
        '```interactive-html https://api.example.org server\n<button>Server</button>\n```\n```interactive-html https://docs.example.org\n<p>Example</p>\n```'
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

it('gives copyable client and server examples in the Blog API guide', () => {
  const view = render(<BlogInteractiveGuide />)
  const text = view.container.textContent ?? ''
  expect(text).toContain('<interactive-html>')
  expect(text).toContain('<interactive-html url="https://docs.example.org">')
  expect(text).toContain(
    '<interactive-html url="https://api.example.org" mode="server">'
  )
  expect(text).toContain('<<<EOF')
  expect(text).toContain('EOF;')
  expect(text).toContain('client')
  expect(text).toContain('server')
  expect(text).not.toContain('api-tester')
  expect(text).not.toContain('```')
})

it('does not activate a sample nested in a longer documentation fence', () => {
  render(
    <BlogMarkdown
      content={
        '````markdown\n```html\n```\n```interactive-html\n<button>Nested</button>\n```\n````'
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
      content={`\`\`\`interactive-html\n${'x'.repeat(256 * 1024 + 1)}\n\`\`\``}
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
