import type { TFunction } from 'i18next'

// This code executes inside the opaque frame only. The article supplies no
// script here: both its JSON sample and the endpoint are escaped text nodes.
const TESTER_SCRIPT = String.raw`
const button = document.querySelector('button');
const output = document.querySelector('pre');
const key = document.querySelector('input');
const json = document.querySelector('textarea');
const endpoint = document.querySelector('code').textContent;
button.onclick = async () => {
  if (button.disabled) return;
  const body = json.value.trim();
  const headers = {};
  if (body) {
    try {
      if (new TextEncoder().encode(body).length > 262144) throw new Error();
      JSON.parse(body);
    } catch {
      output.textContent = document.getElementById('invalid').textContent;
      return;
    }
    headers['Content-Type'] = 'application/json';
  }
  const token = key.value.trim();
  key.value = '';
  if (token) headers.Authorization = 'Bearer ' + token;
  button.disabled = true;
  output.textContent = document.getElementById('progress').textContent;
  let limited = false;
  try {
    const response = await fetch(endpoint, {
      method: body ? 'POST' : 'GET', headers, body: body || undefined,
      credentials: 'omit', mode: 'cors', redirect: 'error', cache: 'no-store',
      referrerPolicy: 'no-referrer', signal: AbortSignal.timeout(15000)
    });
    if (response.status === 429) {
      limited = true;
      const after = response.headers.get('Retry-After');
      output.textContent = '429 ' + document.getElementById('limited').textContent +
        (after ? '\nRetry-After: ' + after : '');
      await response.body?.cancel();
      return;
    }
    const reader = response.body?.getReader();
    const decoder = new TextDecoder();
    let text = '';
    let bytes = 0;
    while (reader) {
      const chunk = await reader.read();
      if (chunk.done) break;
      bytes += chunk.value.length;
      if (bytes > 262144) {
        await reader.cancel();
        throw new Error();
      }
      text += decoder.decode(chunk.value, { stream: true });
    }
    text += decoder.decode();
    output.textContent = response.status + '\n' + (token ? text.replaceAll(token, '***') : text);
  } catch {
    output.textContent = document.getElementById('failure').textContent;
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

export function apiTesterBody(endpoint: string, sample: string, t: TFunction) {
  return `<style>
body{font:14px system-ui;color:#111827;margin:12px;overflow-wrap:anywhere}
input,textarea,button{font:inherit;box-sizing:border-box;margin:4px 0 12px;border:1px solid #94a3b8;border-radius:6px;padding:8px}
label,input,textarea{display:block;width:100%} code,pre,textarea{font:13px monospace;white-space:pre-wrap}
button{background:#1e293b;color:white;cursor:pointer}button:disabled{opacity:.6;cursor:default}
</style>
<p><code>${escapeText(endpoint)}</code></p>
<label>${escapeText(t('API key'))} (${escapeText(t('Optional'))}, Bearer)
<input type="password" autocomplete="off" maxlength="4096" spellcheck="false"></label>
<label>${escapeText(t('Leave empty for GET or enter JSON for POST (256 KiB max).'))}
<textarea rows="4" maxlength="262144" spellcheck="false">${escapeText(sample)}</textarea></label>
<button type="button">${escapeText(t('Send'))}</button>
<pre role="status"></pre>
<span hidden id="invalid">${escapeText(t('Invalid JSON'))}</span>
<span hidden id="progress">${escapeText(t('Loading...'))}</span>
<span hidden id="limited">${escapeText(t('Too many requests'))}</span>
<span hidden id="failure">${escapeText(t('Request failed'))} (CORS / HTTPS / 15 s / 256 KiB)</span>
<script>${TESTER_SCRIPT}</script>`
}
