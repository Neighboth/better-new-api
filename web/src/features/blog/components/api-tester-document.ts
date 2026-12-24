import type { TFunction } from 'i18next'

// This code executes inside the opaque frame only. The article supplies no
// script here: both its JSON sample and the endpoint are escaped text nodes.
const TESTER_SCRIPT = String.raw`
const button = document.querySelector('button');
const output = document.querySelector('pre');
const key = document.querySelector('input');
const json = document.querySelector('textarea');
const endpoint = document.querySelector('code').textContent;
const transport = document.getElementById('transport').textContent.trim();
const label = (id) => document.getElementById(id).textContent;
const mask = (text, token) => token ? text.replaceAll(token, '***') : text;
const readBounded = async (response, limit) => {
  const reader = response.body?.getReader();
  const decoder = new TextDecoder();
  let text = '';
  let bytes = 0;
  while (reader) {
    const chunk = await reader.read();
    if (chunk.done) break;
    bytes += chunk.value.length;
    if (bytes > limit) {
      await reader.cancel();
      throw new Error();
    }
    text += decoder.decode(chunk.value, { stream: true });
  }
  text += decoder.decode();
  return text;
};
button.onclick = async () => {
  if (button.disabled) return;
  const body = json.value.trim();
  const headers = {};
  if (body) {
    try {
      if (new TextEncoder().encode(body).length > 262144) throw new Error();
      JSON.parse(body);
    } catch {
      output.textContent = label('invalid');
      return;
    }
    headers['Content-Type'] = 'application/json';
  }
  const token = key.value.trim();
  key.value = '';
  if (token) headers.Authorization = 'Bearer ' + token;
  button.disabled = true;
  output.textContent = label('progress');
  let limited = false;
  try {
    if (transport === 'server') {
      const response = await fetch('/api/blog/api-tester', {
        method: 'POST',
        headers: { 'Content-Type': 'text/plain;charset=UTF-8' },
        body: JSON.stringify({
          url: endpoint,
          method: body ? 'POST' : 'GET',
          headers,
          body: body || undefined
        }),
        credentials: 'omit', mode: 'cors', redirect: 'error', cache: 'no-store',
        referrerPolicy: 'no-referrer', signal: AbortSignal.timeout(20000)
      });
      if (response.status === 429) {
        limited = true;
        const after = response.headers.get('Retry-After');
        output.textContent = '429 ' + label('limited') + (after ? '\nRetry-After: ' + after : '');
        await response.body?.cancel();
        return;
      }
      const envelope = JSON.parse(await readBounded(response, 2097152));
      if (!envelope.success || !envelope.data) {
        const status = response.status >= 400 ? response.status : 502;
        output.textContent = status + '\n[Error] ' + (envelope.message || label('serverFailure'));
        return;
      }
      const data = envelope.data;
      if (data.status === 429) {
        limited = true;
        const after = data.headers?.['retry-after'];
        output.textContent = '429 ' + label('limited') + (after ? '\nRetry-After: ' + after : '');
        return;
      }
      output.textContent = data.status + '\n' + mask(data.body || '', token);
      return;
    }
    const response = await fetch(endpoint, {
      method: body ? 'POST' : 'GET', headers, body: body || undefined,
      credentials: 'omit', mode: 'cors', redirect: 'error', cache: 'no-store',
      referrerPolicy: 'no-referrer', signal: AbortSignal.timeout(15000)
    });
    if (response.status === 429) {
      limited = true;
      const after = response.headers.get('Retry-After');
      output.textContent = '429 ' + label('limited') + (after ? '\nRetry-After: ' + after : '');
      await response.body?.cancel();
      return;
    }
    const text = await readBounded(response, 262144);
    output.textContent = response.status + '\n' + mask(text, token);
  } catch {
    output.textContent = label(transport === 'client' ? 'failure' : 'serverFailure');
  } finally {
    button.disabled = limited;
  }
};`

function escapeText(text: string) {
  return text
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
}

export function apiTesterBody(
  endpoint: string,
  sample: string,
  t: TFunction,
  requestMode: 'server' | 'client' = 'server'
) {
  return `<style>
body{font:14px system-ui;color:#111827;margin:12px;overflow-wrap:anywhere;background:transparent}
input,textarea,button{font:inherit;box-sizing:border-box;margin:4px 0 12px;border:1px solid #94a3b8;border-radius:6px;padding:8px}
label,input,textarea{display:block;width:100%} code,pre,textarea{font:13px monospace;white-space:pre-wrap}
button{background:#1e293b;color:white;cursor:pointer}button:disabled{opacity:.6;cursor:default}
</style>
<p><code>${escapeText(endpoint)}</code></p>
<p class="transport">${escapeText(
    requestMode === 'server'
      ? t('Requests are sent by the server (no CORS requirement).')
      : t('Requests are sent from the browser (the endpoint must allow CORS).')
  )}</p>
<label>${escapeText(t('API key'))} (${escapeText(t('Optional'))}, Bearer)
<input type="password" autocomplete="off" maxlength="4096" spellcheck="false"></label>
<label>${escapeText(t('Leave empty for GET or enter JSON for POST (256 KiB max).'))}
<textarea rows="4" maxlength="262144" spellcheck="false">${escapeText(sample)}</textarea></label>
<button type="button">${escapeText(t('Send'))}</button>
<pre role="status"></pre>
<span hidden id="transport">${requestMode}</span>
<span hidden id="invalid">${escapeText(t('Invalid JSON'))}</span>
<span hidden id="progress">${escapeText(t('Loading...'))}</span>
<span hidden id="limited">${escapeText(t('Too many requests'))}</span>
<span hidden id="failure">${escapeText(t('Request failed'))} (CORS / HTTPS / 15 s / 256 KiB)</span>
<span hidden id="serverFailure">${escapeText(t('Request failed'))} (server / 15 s / 256 KiB)</span>
<script>${TESTER_SCRIPT}</script>`
}
