import { createInterface } from 'node:readline'
import { chromium } from 'playwright'

const pending = new Map()
let sequence = 0
let started = false
let browser
let cancelled = false
const lines = createInterface({ input: process.stdin, crlfDelay: Infinity })
const send = (message) => process.stdout.write(`${JSON.stringify(message)}\n`)

lines.on('line', (line) => {
  if (line.length > 3 * 1024 * 1024) process.exit(1)
  let message
  try { message = JSON.parse(line) } catch { process.exit(1) }
  if (message.type === 'response') {
    const complete = pending.get(message.id)
    if (complete) { pending.delete(message.id); complete(message) }
    return
  }
  if (message.type === 'start' && !started) {
    started = true
    void render(message.url)
  }
})
lines.on('close', () => {
  cancelled = true
  for (const complete of pending.values()) complete({ error: 'cancelled' })
  pending.clear()
  void browser?.close().catch(() => {})
})

async function render(url) {
  // The host enforces a separate deadline and container cgroup limits as well.
  const deadline = setTimeout(() => {
    send({ type: 'error', error: 'navigation_timeout' })
    void browser?.close().finally(() => process.exit(1))
  }, 24000)
  try {
    browser = await chromium.launch({
      headless: true,
      chromiumSandbox: true,
      args: ['--disable-dev-shm-usage', '--disable-background-networking', '--disable-extensions'],
    })
    if (cancelled) return
    const context = await browser.newContext({
      serviceWorkers: 'block', acceptDownloads: false,
      viewport: { width: 1280, height: 720 },
    })
    // HTTP routing is not a websocket policy. Never connect a page socket to
    // its destination, even when testing outside the networkless container.
    await context.routeWebSocket('**/*', socket => socket.close())
    await context.route('**/*', async (route) => {
      const request = route.request()
      // No nested documents, POST side effects, binary media or websocket egress.
      if (request.method() !== 'GET' || !/^https?:\/\//.test(request.url()) ||
          !['document', 'script', 'stylesheet', 'xhr', 'fetch'].includes(request.resourceType()) ||
          (request.resourceType() === 'document' && request.frame().parentFrame()) || ++sequence > 64) {
        await route.abort()
        return
      }
      const id = sequence
      const result = new Promise((resolve) => pending.set(id, resolve))
      send({ type: 'request', id, url: request.url() })
      const response = await result
      if (response.error) { await route.abort(); return }
      await route.fulfill({ status: response.status, headers: response.headers, body: Buffer.from(response.body || '', 'base64') })
    })
    const page = await context.newPage()
    context.on('page', (popup) => { if (popup !== page) void popup.close() })
    page.on('dialog', (dialog) => void dialog.dismiss())
    // Long polling and analytics can keep a useful page permanently non-idle.
    // Wait for DOM content, not for the absence of network traffic.
    const response = await page.goto(url, { waitUntil: 'domcontentloaded', timeout: 12000 })
    if (!response) throw new Error('navigation_failed')
    if (!response.ok()) {
      send({ type: 'error', error: 'upstream_http', status: response.status() })
      return
    }
    try {
      await page.waitForFunction(() => {
        const text = (document.body?.innerText || '').trim()
        if (!text || /^(loading[.\s…]*|please wait[.\s…]*|enable javascript[.\s…]*)$/i.test(text)) return false
        const app = document.querySelector('#root, #app, #__next, #__nuxt, [data-reactroot]')
        return !app || text.length >= 40
      }, null, { timeout: 8000 })
    } catch (error) {
      if (error.name !== 'TimeoutError') throw error
      send({ type: 'error', error: 'empty_dom' })
      return
    }
    const content = await page.evaluate(() => ({
      title: document.title.slice(0, 1024),
      markdown: (document.body?.innerText || '').slice(0, 24000),
    }))
    if (/^(just a moment|attention required|security verification)/i.test(content.title) ||
        /verify (that )?you are (a )?human|checking your browser|enable javascript and cookies to continue/i.test(content.markdown)) {
      send({ type: 'error', error: 'access_challenge' })
      return
    }
    if (!content.markdown.trim()) {
      send({ type: 'error', error: 'empty_dom' })
      return
    }
    send({ type: 'done', ...content })
  } catch (error) {
    if (!cancelled) send({ type: 'error', error: error.name === 'TimeoutError' ? 'navigation_timeout' : 'render_failed' })
  } finally {
    await browser?.close()
    clearTimeout(deadline)
    lines.close()
  }
}
