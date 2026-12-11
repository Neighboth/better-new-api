import { createInterface } from 'node:readline'
import { chromium } from 'playwright'

const pending = new Map()
let sequence = 0
let started = false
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
lines.on('close', () => process.exit(0))

async function render(url) {
  let browser
  // The host enforces a separate deadline and container cgroup limits as well.
  const deadline = setTimeout(() => process.exit(1), 24000)
  try {
    browser = await chromium.launch({
      headless: true,
      chromiumSandbox: true,
      args: ['--disable-dev-shm-usage', '--disable-background-networking', '--disable-extensions'],
    })
    const context = await browser.newContext({
      serviceWorkers: 'block', acceptDownloads: false,
      viewport: { width: 1280, height: 720 },
    })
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
    const response = await page.goto(url, { waitUntil: 'networkidle', timeout: 18000 })
    if (!response || !response.ok()) throw new Error('page navigation failed')
    const content = await page.evaluate(() => ({
      title: document.title.slice(0, 1024),
      markdown: (document.body?.innerText || '').slice(0, 24000),
    }))
    send({ type: 'done', ...content })
  } catch {
    send({ type: 'error', error: 'page could not be rendered within isolation limits' })
  } finally {
    await browser?.close()
    clearTimeout(deadline)
    lines.close()
  }
}
