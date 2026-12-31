import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { createInterface } from 'node:readline'
import { createServer } from 'node:http'
import { fileURLToPath } from 'node:url'
import test from 'node:test'

const worker = process.env.RENDERER_SCRIPT || fileURLToPath(new URL('./render.mjs', import.meta.url))

// This exercises the actual worker/Chromium DOM and stdio protocol, not a
// replacement renderer. The trusted fixture is served by the test broker.
function renderFixture(html, resource, options = {}) {
  const url = options.url || 'https://fixture.example/'
  const child = spawn(process.execPath, [worker], { stdio: ['pipe', 'pipe', 'pipe'] })
  const requests = []
  let stderr = ''
  child.stderr.on('data', chunk => { stderr += chunk })
  const lines = createInterface({ input: child.stdout })
  const completed = new Promise((resolve, reject) => {
    let result
    lines.on('line', line => {
      const message = JSON.parse(line)
      if (message.type === 'request') {
        requests.push(message.url)
        if (options.onRequest?.(message, child) === false) return
        const body = message.url === url ? html : resource?.(message.url)
        const response = body === undefined
          ? { type: 'response', id: message.id, error: 'resource denied by broker' }
          : { type: 'response', id: message.id, status: options.status || 200, headers: { 'content-type': message.url.endsWith('.js') ? 'text/javascript' : 'text/html' }, body: Buffer.from(body).toString('base64') }
        child.stdin.write(`${JSON.stringify(response)}\n`)
      } else {
        result = message
      }
    })
    child.on('error', reject)
    child.on('close', () => {
      if (!result && !options.cancel) reject(new Error(`Worker ended without result: ${stderr}`))
      else resolve({ result, requests })
    })
  })
  child.stdin.write(`${JSON.stringify({ type: 'start', url })}\n`)
  return { child, completed }
}

test('reads hydrated DOM instead of metadata and blocks side-effect and nested requests', { timeout: 30000 }, async () => {
  const html = `<title>DOM fixture</title><meta name="description" content="metadata is not the article"><div id="root"></div><script src="/app.js"></script>`
  const run = renderFixture(html, url => {
    assert.equal(url, 'https://fixture.example/app.js')
    return `fetch('/write', {method:'POST', body:'must not leave browser'}).catch(()=>{}); new WebSocket('wss://socket.example/'); const f=document.createElement('iframe'); f.src='https://nested.example/'; document.body.append(f); Promise.resolve().then(()=>{document.querySelector('#root').textContent='Hydrated article text is obtained only by executing the real page JavaScript.'});`
  })
  const { result, requests } = await run.completed
  assert.equal(result.type, 'done')
  assert.match(result.markdown, /Hydrated article text/)
  assert.doesNotMatch(result.markdown, /metadata is not the article/)
  assert.deepEqual(requests, ['https://fixture.example/', 'https://fixture.example/app.js'])
})

test('reports an anti-bot challenge instead of successful readable content', { timeout: 30000 }, async () => {
  const { completed } = renderFixture('<title>Just a moment</title><p>Verify that you are a human</p>')
  const { result } = await completed
  assert.deepEqual(result, { type: 'error', error: 'access_challenge' })
})

test('reports empty hydrated DOM rather than its title', { timeout: 30000 }, async () => {
  const { completed } = renderFixture('<title>Only metadata</title><div id="root"></div><script>void 0</script>')
  const { result } = await completed
  assert.deepEqual(result, { type: 'error', error: 'empty_dom' })
})

test('blocks websocket handshakes outside the HTTP broker', { timeout: 30000 }, async () => {
  let upgrades = 0
  const server = createServer()
  server.on('upgrade', (_request, socket) => { upgrades++; socket.destroy() })
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
  try {
    const port = server.address().port
    const html = `<div id="root"></div><script>
      const socket = new WebSocket('ws://127.0.0.1:${port}/');
      socket.onerror = socket.onclose = () => { document.querySelector('#root').textContent = 'Websocket blocked: the real browser did not connect outside its broker.' };
    </script>`
    const { result } = await renderFixture(html, undefined, { url: `http://127.0.0.1:${port}/` }).completed
    assert.equal(result.type, 'done')
    assert.match(result.markdown, /Websocket blocked/)
    assert.equal(upgrades, 0)
  } finally {
    await new Promise(resolve => server.close(resolve))
  }
})

test('returns an upstream HTTP error rather than rendering its error body', { timeout: 30000 }, async () => {
  const { result } = await renderFixture('<p>Upstream access refused</p>', undefined, { status: 403 }).completed
  assert.deepEqual(result, { type: 'error', error: 'upstream_http', status: 403 })
})

test('times out a navigation whose broker response never arrives', { timeout: 30000 }, async () => {
  const run = renderFixture('', undefined, { onRequest: () => false })
  const { result } = await run.completed
  assert.deepEqual(result, { type: 'error', error: 'navigation_timeout' })
})

test('closes the browser when its controlling stdin is cancelled', { timeout: 30000 }, async () => {
  const run = renderFixture('', undefined, {
    cancel: true,
    onRequest: (_message, child) => { child.stdin.end(); return false },
  })
  const { result } = await run.completed
  assert.notEqual(result?.type, 'done')
})
