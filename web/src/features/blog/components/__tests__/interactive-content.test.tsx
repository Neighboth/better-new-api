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
  expect(doc).not.toContain('/api/blog/proxy')
  expect(view.container.querySelector('form, script')).toBeNull()
  view.rerender(<BlogMarkdown content={content('https://other.example.org')} />)
  expect(
    screen.getByTitle('Interactive example').getAttribute('srcdoc')
  ).toContain('connect-src https://other.example.org;')
})

it('routes fetch and iframe requests through the site server in server mode', () => {
  const content =
    '<interactive-html url="https://api.example.org" mode="server">\n<button onclick="fetch(\'/v1/echo\')">Send</button>\n</interactive-html>'
  render(<BlogMarkdown content={content} />)
  const frame = screen.getByTitle('Interactive example')
  expect(frame).toHaveAttribute('sandbox', 'allow-scripts allow-forms')
  const source = frame.getAttribute('srcdoc') ?? ''
  expect(source).toContain(`connect-src ${window.location.origin};`)
  expect(source).toContain(`frame-src ${window.location.origin};`)
  expect(source).toContain('/api/blog/proxy?url=')
  expect(source).toContain('&render=1')
  expect(source).toContain("fetch('/v1/echo')")
  expect(source).not.toContain('connect-src https://api.example.org')
})

it('proxies every HTTPS iframe, such as a Google Maps embed, through the site server in server mode', () => {
  const content =
    '<interactive-html url="https://api.example.org" mode="server">\n<iframe src="https://www.google.com/maps/embed?pb=test" title="Map"></iframe>\n</interactive-html>'
  render(<BlogMarkdown content={content} />)
  const source =
    screen.getByTitle('Interactive example').getAttribute('srcdoc') ?? ''
  expect(source).toContain('resolved.protocol!==\'https:\'')
  expect(source).toContain("PROXY+encodeURIComponent(resolved.href)+'&render=1'")
  expect(source).toContain('https://www.google.com/maps/embed?pb=test')
})

it('accepts the server token on an interactive-html fence', () => {
  render(
    <BlogMarkdown
      content={
        '```interactive-html https://api.example.org server\n<button>Send</button>\n```'
      }
    />
  )
  const source =
    screen.getByTitle('Interactive example').getAttribute('srcdoc') ?? ''
  expect(source).toContain(`connect-src ${window.location.origin};`)
  expect(source).toContain('/api/blog/proxy?url=')
  expect(source).toContain('<button>Send</button>')
})

it('accepts a bare server attribute on an interactive-html tag', () => {
  render(
    <BlogMarkdown
      content={
        '<interactive-html url="https://api.example.org" server>\n<button>Send</button>\n</interactive-html>'
      }
    />
  )
  const source =
    screen.getByTitle('Interactive example').getAttribute('srcdoc') ?? ''
  expect(source).toContain(`connect-src ${window.location.origin};`)
  expect(source).toContain('/api/blog/proxy?url=')
})

it('accepts a quoted mode attribute token on an interactive-html fence', () => {
  render(
    <BlogMarkdown
      content={
        '```interactive-html https://api.example.org mode="server"\n<button>Send</button>\n```'
      }
    />
  )
  const source =
    screen.getByTitle('Interactive example').getAttribute('srcdoc') ?? ''
  expect(source).toContain(`connect-src ${window.location.origin};`)
  expect(source).toContain('/api/blog/proxy?url=')
})

it('proxies URL objects and omits credentials from rewritten server-mode fetches', async () => {
  render(
    <BlogMarkdown
      content={
        '<interactive-html url="https://api.example.org" mode="server">\n<button>Send</button>\n</interactive-html>'
      }
    />
  )
  const source =
    screen.getByTitle('Interactive example').getAttribute('srcdoc') ?? ''
  const script = source.match(/<script>([\s\S]*?)<\/script>/)?.[1]
  expect(script).toBeTruthy()
  const calls: Array<{ url: string; init: RequestInit | undefined }> = []
  const originalFetch = window.fetch
  window.fetch = ((input: RequestInfo | URL, init?: RequestInit) => {
    calls.push({ url: String(input), init })
    return Promise.resolve({} as Response)
  }) as typeof window.fetch
  try {
    new Function(script ?? '')()
    await window.fetch(new URL('https://api.example.org/v1/echo'), {
      credentials: 'include',
    })
    await window.fetch('/relative')
  } finally {
    window.fetch = originalFetch
  }
  const prefix = `${window.location.origin}/api/blog/proxy?url=`
  expect(calls).toHaveLength(2)
  expect(calls[0].url).toBe(
    prefix + encodeURIComponent('https://api.example.org/v1/echo')
  )
  expect(calls[0].init?.credentials).toBe('omit')
  expect(calls[1].url).toBe(
    prefix + encodeURIComponent('https://api.example.org/relative')
  )
  expect(calls[1].init?.credentials).toBe('omit')
})

it('accepts the server token on a direct interactive-html heredoc', () => {
  render(
    <BlogMarkdown
      content={`<<<interactive-html https://api.example.org server
<button>Send</button>
EOF;`}
    />
  )
  const source =
    screen.getByTitle('Interactive example').getAttribute('srcdoc') ?? ''
  expect(source).toContain('/api/blog/proxy?url=')
  expect(source).toContain('<button>Send</button>')
})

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
