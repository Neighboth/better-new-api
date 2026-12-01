import type { ArtifactRenderResponse } from '../../api'

function escapeHtml(text: string): string {
  return text
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
}

function safeJsonForScript(value: unknown): string {
  return JSON.stringify(value ?? {}).replaceAll('</', '<\\/')
}

const SERVER_EXTS = ['.php', '.py', '.go', '.rb', '.lua', '.sql']

/**
 * Returns true when an artifact project should be rendered via the isolated
 * server-side sandbox endpoint (e.g. PHP apps or standalone Python/Go/Ruby/Lua/SQL).
 */
export function isServerRenderedArtifact(files: Record<string, string>): boolean {
  const keys = Object.keys(files).map((k) => k.toLowerCase())
  if (keys.length === 0) return false
  if (keys.some((k) => k.endsWith('.php'))) return true
  const hasClientEntry = keys.some(
    (k) =>
      k.endsWith('.html') ||
      k.endsWith('.htm') ||
      k.endsWith('.jsx') ||
      k.endsWith('.tsx') ||
      k.endsWith('.vue') ||
      k.endsWith('.mmd') ||
      k.endsWith('.mermaid') ||
      k.endsWith('.svg') ||
      k.endsWith('.md') ||
      k.endsWith('.markdown') ||
      k.endsWith('.csv') ||
      k.endsWith('.tsv') ||
      k.endsWith('.json')
  )
  if (hasClientEntry) return false
  return keys.some((k) => SERVER_EXTS.some((ext) => k.endsWith(ext)))
}

/**
 * A sandboxed srcDoc iframe has no server to answer a PHP form or link. Without
 * this shim, clicking a generated button navigated the frame to the app URL and
 * showed a blank page. Intercept navigations and let the parent replay them
 * through the artifact render endpoint.
 */
const ARTIFACT_REQUEST_SHIM = `<script>
(function () {
  if (window.parent === window) return;
  function post(payload) {
    payload.type = 'artifact-request';
    window.parent.postMessage(payload, '*');
  }
  function parseTarget(href) {
    try {
      var url = new URL(href, 'http://sandbox.invalid/');
      var query = {};
      url.searchParams.forEach(function (value, key) { query[key] = value; });
      return { path: url.pathname || '/', query: query };
    } catch (e) {
      return null;
    }
  }
  document.addEventListener('submit', function (event) {
    var form = event.target;
    if (!form || form.tagName !== 'FORM') return;
    event.preventDefault();
    event.stopPropagation();
    var data = {};
    try {
      new FormData(form).forEach(function (value, key) {
        if (typeof value === 'string') data[key] = value;
      });
    } catch (e) {}
    var method = (form.getAttribute('method') || 'GET').toUpperCase();
    var action = (event.submitter && event.submitter.getAttribute('formaction')) ||
      form.getAttribute('action') || '/';
    var target = parseTarget(action) || { path: '/', query: {} };
    post({
      method: method,
      path: target.path,
      query: method === 'GET' ? Object.assign({}, target.query, data) : target.query,
      body: method === 'GET' ? {} : data
    });
  }, true);
  document.addEventListener('click', function (event) {
    var element = event.target;
    if (!element || !element.closest) return;
    var anchor = element.closest('a');
    if (anchor) {
      var href = anchor.getAttribute('href');
      if (!href || href.charAt(0) === '#' || /^(mailto:|tel:|javascript:|https?:)/i.test(href)) return;
      var target = parseTarget(href);
      if (!target) return;
      event.preventDefault();
      event.stopPropagation();
      post({ method: 'GET', path: target.path, query: target.query, body: {} });
      return;
    }
    var button = element.closest('button, input[type="button"]');
    if (!button) return;
    var onclick = button.getAttribute('onclick') || '';
    var match = onclick.match(/(?:window\\.)?location(?:\\.href)?\\s*=\\s*['"]([^'"]+)['"]/);
    if (!match) return;
    var target = parseTarget(match[1]);
    if (!target) return;
    event.preventDefault();
    event.stopPropagation();
    post({ method: 'GET', path: target.path, query: target.query, body: {} });
  }, true);
})();
</script>`

/**
 * Wraps the output of a server-side Artifact render (PHP HTML or script stdout/stderr)
 * into a clean sandboxed HTML document, injecting any sibling .css/.js assets.
 */
export function buildServerRenderedArtifactHtml(
  res: ArtifactRenderResponse,
  files: Record<string, string>,
  env: Record<string, string> = {}
): string {
  const envScript = `<script>window.__ENV__ = ${safeJsonForScript(env)}; window.process = window.process || { env: window.__ENV__ };</script>`
  const entries = Object.entries(files).filter(([, c]) => typeof c === 'string')
  const cssBlocks = entries
    .filter(([k]) => k.toLowerCase().endsWith('.css'))
    .map(([, v]) => `<style>\n${v}\n</style>`)
    .join('\n')
  const jsBlocks = entries
    .filter(([k]) => k.toLowerCase().endsWith('.js') || k.toLowerCase().endsWith('.mjs'))
    .map(([, v]) => `<script>\n${v.replaceAll('</script>', '<\\/script>')}\n</script>`)
    .join('\n')

  if (res.content_type === 'text/html' && res.html.trim() !== '') {
    let doc = res.html
    if (!/<html[\s>]/i.test(doc)) {
      doc = `<!doctype html><html><head><meta charset="utf-8"/><meta name="viewport" content="width=device-width,initial-scale=1"/>${envScript}${cssBlocks}<style>body{margin:0;padding:16px;font-family:system-ui,-apple-system,sans-serif;}</style></head><body>${doc}${jsBlocks}${ARTIFACT_REQUEST_SHIM}</body></html>`
    } else {
      if (/<head[^>]*>/i.test(doc)) {
        doc = doc.replace(/<head[^>]*>/i, (m) => `${m}\n${envScript}\n${cssBlocks}`)
      }
      if (/<\/body>/i.test(doc)) {
        doc = doc.replace(/<\/body>/i, `${jsBlocks}\n${ARTIFACT_REQUEST_SHIM}\n</body>`)
      } else {
        doc += ARTIFACT_REQUEST_SHIM
      }
    }
    if (res.stderr && res.exit_code !== 0) {
      doc += `<pre style="margin:12px;padding:10px;border-radius:8px;background:#fef2f2;color:#991b1b;font-size:12px;white-space:pre-wrap;">${escapeHtml(res.stderr)}</pre>`
    }
    return doc
  }

  return `<!doctype html>
<html>
<head>
<meta charset="utf-8" />
${envScript}
<style>
  body { margin: 0; padding: 20px; background: #0f172a; color: #e2e8f0; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 13px; line-height: 1.6; }
  .meta { color: #94a3b8; font-size: 11px; margin-bottom: 12px; border-bottom: 1px solid #1e293b; padding-bottom: 8px; display: flex; justify-content: space-between; }
  .ok { color: #34d399; }
  .err { color: #f87171; }
  pre { margin: 0 0 12px 0; white-space: pre-wrap; word-break: break-word; }
  .stderr { color: #fca5a5; border-top: 1px solid #334155; padding-top: 10px; }
</style>
</head>
<body>
  <div class="meta">
    <span>Sandbox Output</span>
    <span class="${res.exit_code === 0 ? 'ok' : 'err'}">exit ${res.exit_code} · ${res.duration_ms}ms</span>
  </div>
  <pre>${escapeHtml(res.stdout || '(no output)')}</pre>
  ${res.stderr ? `<pre class="stderr">${escapeHtml(res.stderr)}</pre>` : ''}
</body>
</html>`
}

function buildZoomPanWrapper(innerHtml: string, envScript: string, extraHead = ''): string {
  return `<!doctype html>
<html>
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
${envScript}
${extraHead}
<style>
  * { box-sizing: border-box; }
  html, body { margin: 0; padding: 0; width: 100%; height: 100%; overflow: hidden; background: #ffffff; font-family: system-ui, -apple-system, sans-serif; }
  #viewport { position: relative; width: 100%; height: 100%; overflow: hidden; cursor: grab; display: flex; align-items: center; justify-content: center; }
  #viewport.dragging { cursor: grabbing; }
  #stage { transform-origin: center center; transition: transform 80ms ease-out; padding: 32px; display: inline-flex; align-items: center; justify-content: center; }
  #viewport.dragging #stage { transition: none; }
  #stage svg { max-width: none !important; height: auto; display: block; }
  .toolbar { position: fixed; top: 12px; right: 12px; z-index: 20; display: flex; align-items: center; gap: 4px; background: rgba(255,255,255,0.94); border: 1px solid #e2e8f0; border-radius: 10px; padding: 4px; box-shadow: 0 4px 14px rgba(15,23,42,0.08); backdrop-filter: blur(8px); }
  .toolbar button { border: 0; background: transparent; color: #334155; width: 28px; height: 28px; border-radius: 6px; font-size: 14px; font-weight: 600; cursor: pointer; display: inline-flex; align-items: center; justify-content: center; }
  .toolbar button:hover { background: #f1f5f9; color: #0f172a; }
  .toolbar .zoom-pct { min-width: 44px; text-align: center; font-size: 11px; font-weight: 600; color: #475569; font-variant-numeric: tabular-nums; user-select: none; }
  .toolbar .reset-btn { width: auto; padding: 0 8px; font-size: 11px; font-weight: 500; }
</style>
</head>
<body>
  <div class="toolbar">
    <button id="zoom-out" title="Zoom out" aria-label="Zoom out">-</button>
    <span class="zoom-pct" id="zoom-pct">100%</span>
    <button id="zoom-in" title="Zoom in" aria-label="Zoom in">+</button>
    <button id="zoom-fit" class="reset-btn" title="Fit to view">Fit</button>
  </div>
  <div id="viewport">
    <div id="stage">${innerHtml}</div>
  </div>
  <script>
    (function() {
      const vp = document.getElementById('viewport');
      const stage = document.getElementById('stage');
      const pctEl = document.getElementById('zoom-pct');
      let scale = 1, tx = 0, ty = 0;
      let dragging = false, startX = 0, startY = 0;

      function apply() {
        stage.style.transform = 'translate(' + tx + 'px,' + ty + 'px) scale(' + scale + ')';
        pctEl.textContent = Math.round(scale * 100) + '%';
      }
      function fit() {
        const svg = stage.querySelector('svg');
        if (!svg) { scale = 1; tx = 0; ty = 0; apply(); return; }
        const rect = svg.getBoundingClientRect();
        const curW = rect.width / (scale || 1);
        const curH = rect.height / (scale || 1);
        const vw = vp.clientWidth - 48;
        const vh = vp.clientHeight - 64;
        if (curW > 0 && curH > 0 && vw > 0 && vh > 0) {
          scale = Math.max(0.25, Math.min(2.0, Math.min(vw / curW, vh / curH)));
        } else {
          scale = 1;
        }
        tx = 0; ty = 0;
        apply();
      }
      window.__artifactFitView = fit;
      document.getElementById('zoom-in').addEventListener('click', () => { scale = Math.min(5, scale * 1.2); apply(); });
      document.getElementById('zoom-out').addEventListener('click', () => { scale = Math.max(0.15, scale / 1.2); apply(); });
      document.getElementById('zoom-fit').addEventListener('click', fit);

      vp.addEventListener('wheel', (e) => {
        e.preventDefault();
        const factor = e.deltaY < 0 ? 1.12 : 1 / 1.12;
        scale = Math.max(0.15, Math.min(5, scale * factor));
        apply();
      }, { passive: false });

      vp.addEventListener('pointerdown', (e) => {
        if (e.target.closest('.toolbar')) return;
        dragging = true;
        startX = e.clientX - tx;
        startY = e.clientY - ty;
        vp.classList.add('dragging');
        vp.setPointerCapture(e.pointerId);
      });
      vp.addEventListener('pointermove', (e) => {
        if (!dragging) return;
        tx = e.clientX - startX;
        ty = e.clientY - startY;
        apply();
      });
      const stopDrag = () => { dragging = false; vp.classList.remove('dragging'); };
      vp.addEventListener('pointerup', stopDrag);
      vp.addEventListener('pointercancel', stopDrag);
      window.addEventListener('resize', () => setTimeout(fit, 100));
      setTimeout(fit, 180);
    })();
  </script>
</body>
</html>`
}

/**
 * Compiles a multi-file Playground Artifact bundle into a standalone sandboxed
 * HTML document suitable for `<iframe sandbox="allow-scripts" srcDoc={...}>`.
 * Supports HTML/CSS/JS, React JSX/TSX, Vue SFC, SVG (zoom/pan), Mermaid diagrams
 * (zoom/pan), Markdown (with KaTeX + highlight), CSV/TSV/JSON interactive tables,
 * and server-rendered fallback.
 */
export function buildArtifactPreviewHtml(
  files: Record<string, string>,
  env: Record<string, string> = {}
): string {
  const entries = Object.entries(files).filter(([, content]) => typeof content === 'string')
  if (entries.length === 0) {
    return `<!doctype html><html><body style="font-family:system-ui,sans-serif;display:flex;align-items:center;justify-content:center;height:100vh;margin:0;color:#64748b;background:#f8fafc;">No artifact files yet</body></html>`
  }

  const envScript = `<script>window.__ENV__ = ${safeJsonForScript(env)}; window.process = window.process || { env: window.__ENV__ }; window.__ARTIFACT_FILES__ = ${safeJsonForScript(files)};</script>`

  const findByName = (pred: (name: string) => boolean) =>
    entries.find(([k]) => pred(k.toLowerCase()))

  const htmlEntry =
    findByName((k) => k === 'index.html' || k.endsWith('/index.html')) ??
    findByName((k) => k.endsWith('.html') || k.endsWith('.htm'))

  // 1. Standalone Mermaid diagram (.mmd / .mermaid) with interactive Zoom / Pan / Fit
  const mermaidEntry = findByName(
    (k) => k.endsWith('.mmd') || k.endsWith('.mermaid')
  )
  if (mermaidEntry && !htmlEntry) {
    const diagramCode = escapeHtml(mermaidEntry[1])
    const mermaidHead = `<script type="module">
  import mermaid from 'https://cdn.jsdelivr.net/npm/mermaid@11/dist/mermaid.esm.min.mjs';
  mermaid.initialize({ startOnLoad: false, theme: 'default', securityLevel: 'strict' });
  window.addEventListener('DOMContentLoaded', async () => {
    try {
      await mermaid.run({ querySelector: '.mermaid' });
      setTimeout(() => window.__artifactFitView && window.__artifactFitView(), 60);
    } catch (e) {
      const el = document.querySelector('.mermaid');
      if (el) el.innerHTML = '<pre style="color:#b91c1c;padding:16px;">' + String(e) + '</pre>';
    }
  });
</script>`
    return buildZoomPanWrapper(`<div class="mermaid">${diagramCode}</div>`, envScript, mermaidHead)
  }

  // 2. Standalone SVG with interactive Zoom / Pan / Fit
  const svgEntry = findByName((k) => k.endsWith('.svg'))
  if (svgEntry && !htmlEntry && entries.length === 1) {
    return buildZoomPanWrapper(svgEntry[1], envScript)
  }

  const cssBlocks = entries
    .filter(([k]) => k.toLowerCase().endsWith('.css'))
    .map(([, v]) => `<style>\n${v}\n</style>`)
    .join('\n')

  // 3. Vue 3 SFC (.vue)
  const vueEntry = findByName((k) => k.endsWith('.vue'))
  if (vueEntry && !htmlEntry) {
    const src = vueEntry[1]
    const tplMatch = src.match(/<template[^>]*>([\s\S]*?)<\/template>/i)
    const scriptMatch = src.match(/<script[^>]*>([\s\S]*?)<\/script>/i)
    const styleMatches = [...src.matchAll(/<style[^>]*>([\s\S]*?)<\/style>/gi)]
    const tpl = tplMatch ? tplMatch[1] : src
    const scriptBody = (scriptMatch ? scriptMatch[1] : 'export default {}')
      .replace(/^\s*import\s+[\s\S]*?from\s+['"][^'"]+['"];?\s*$/gm, '')
      .replace(/export\s+default\s+/, 'const __VueComp = ')
      .replaceAll('</script>', '<\\/script>')
    const vueStyles = styleMatches.map((m) => `<style>${m[1]}</style>`).join('\n')
    return `<!doctype html>
<html>
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
${envScript}
<script src="https://cdn.tailwindcss.com"></script>
<script src="https://unpkg.com/vue@3/dist/vue.global.prod.js"></script>
${cssBlocks}
${vueStyles}
</head>
<body>
<div id="app"></div>
<script>
const { createApp, ref, reactive, computed, watch, onMounted } = Vue;
${scriptBody}
const comp = typeof __VueComp !== 'undefined' ? __VueComp : {};
comp.template = ${safeJsonForScript(tpl)};
createApp(comp).mount('#app');
</script>
</body>
</html>`
  }

  // 4. React / JSX / TSX single or multi-file app
  const jsxEntry = findByName(
    (k) => k.endsWith('.jsx') || k.endsWith('.tsx')
  )
  if (jsxEntry && !htmlEntry) {
    const jsxCode = jsxEntry[1].replaceAll('</script>', '<\\/script>')
    return `<!doctype html>
<html>
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
${envScript}
<script src="https://cdn.tailwindcss.com"></script>
<script crossorigin src="https://unpkg.com/react@18/umd/react.production.min.js"></script>
<script crossorigin src="https://unpkg.com/react-dom@18/umd/react-dom.production.min.js"></script>
<script src="https://unpkg.com/@babel/standalone/babel.min.js"></script>
${cssBlocks}
<style>body{margin:0;font-family:system-ui,-apple-system,sans-serif;}</style>
</head>
<body>
<div id="root"></div>
<script type="text/babel" data-presets="env,react,typescript">
const { useState, useEffect, useMemo, useRef, useCallback, Fragment } = React;
${jsxCode
  .replace(/^\s*import\s+[\s\S]*?from\s+['"][^'"]+['"];?\s*$/gm, '')
  .replace(/export\s+default\s+/g, 'const __DefaultExport = ')}
const __RootComp = typeof __DefaultExport !== 'undefined' ? __DefaultExport : (typeof App !== 'undefined' ? App : null);
if (__RootComp) {
  ReactDOM.createRoot(document.getElementById('root')).render(React.createElement(__RootComp));
}
</script>
</body>
</html>`
  }

  // 5. Multi-file HTML + CSS + JS bundle
  if (htmlEntry) {
    let htmlDoc = htmlEntry[1]
    const jsBlocks = entries
      .filter(
        ([k]) =>
          k.toLowerCase().endsWith('.js') || k.toLowerCase().endsWith('.mjs')
      )
      .map(([name, v]) => {
        const escaped = name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
        htmlDoc = htmlDoc.replace(
          new RegExp(`<script[^>]+src=["']\\.?/?${escaped}["'][^>]*>\\s*</script>`, 'gi'),
          ''
        )
        return `<script>\n${v.replaceAll('</script>', '<\\/script>')}\n</script>`
      })
      .join('\n')

    for (const [name] of entries.filter(([k]) => k.toLowerCase().endsWith('.css'))) {
      const escaped = name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
      htmlDoc = htmlDoc.replace(
        new RegExp(`<link[^>]+href=["']\\.?/?${escaped}["'][^>]*>`, 'gi'),
        ''
      )
    }

    if (/<head[^>]*>/i.test(htmlDoc)) {
      htmlDoc = htmlDoc.replace(/<head[^>]*>/i, (m) => `${m}\n${envScript}\n${cssBlocks}`)
    } else {
      htmlDoc = `${envScript}\n${cssBlocks}\n${htmlDoc}`
    }
    if (/<\/body>/i.test(htmlDoc)) {
      htmlDoc = htmlDoc.replace(/<\/body>/i, `${jsBlocks}\n</body>`)
    } else {
      htmlDoc = `${htmlDoc}\n${jsBlocks}`
    }
    return htmlDoc
  }

  // 6. Rich Markdown document (.md / .markdown)
  const mdEntry = findByName((k) => k.endsWith('.md') || k.endsWith('.markdown'))
  if (mdEntry) {
    return `<!doctype html>
<html>
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
${envScript}
<script src="https://cdn.jsdelivr.net/npm/marked/marked.min.js"></script>
<style>
  body { margin: 0; padding: 28px 32px; background: #ffffff; color: #0f172a; font-family: system-ui, -apple-system, sans-serif; line-height: 1.7; max-width: 820px; }
  h1, h2, h3 { color: #0f172a; margin-top: 1.5em; }
  pre { background: #0f172a; color: #e2e8f0; padding: 14px; border-radius: 8px; overflow-x: auto; font-size: 13px; }
  code { background: #f1f5f9; padding: 2px 5px; border-radius: 4px; font-size: 0.9em; }
  pre code { background: transparent; padding: 0; }
  table { border-collapse: collapse; width: 100%; margin: 16px 0; }
  th, td { border: 1px solid #e2e8f0; padding: 8px 10px; text-align: left; }
  th { background: #f8fafc; font-weight: 600; }
  blockquote { border-left: 3px solid #cbd5e1; margin: 12px 0; padding: 4px 14px; color: #475569; }
</style>
</head>
<body>
<article id="md"></article>
<script>
  document.getElementById('md').innerHTML = marked.parse(${safeJsonForScript(mdEntry[1])});
</script>
</body>
</html>`
  }

  // 7. Interactive CSV / TSV / JSON data viewer
  const dataEntry = findByName(
    (k) => k.endsWith('.csv') || k.endsWith('.tsv') || k.endsWith('.json')
  )
  if (dataEntry) {
    const [name, content] = dataEntry
    const isJson = name.toLowerCase().endsWith('.json')
    const sep = name.toLowerCase().endsWith('.tsv') ? '\t' : ','
    return `<!doctype html>
<html>
<head>
<meta charset="utf-8" />
${envScript}
<style>
  body { margin: 0; padding: 16px; background: #ffffff; color: #0f172a; font-family: system-ui, -apple-system, sans-serif; font-size: 13px; }
  .hdr { font-weight: 600; margin-bottom: 10px; color: #334155; }
  table { border-collapse: collapse; width: 100%; font-size: 12px; }
  th, td { border: 1px solid #e2e8f0; padding: 6px 10px; text-align: left; }
  th { background: #f8fafc; position: sticky; top: 0; }
  pre { background: #0f172a; color: #e2e8f0; padding: 16px; border-radius: 8px; overflow: auto; }
</style>
</head>
<body>
  <div class="hdr">${escapeHtml(name)}</div>
  <div id="out"></div>
  <script>
    const raw = ${safeJsonForScript(content)};
    const out = document.getElementById('out');
    const isJson = ${isJson ? 'true' : 'false'};
    if (isJson) {
      try {
        const parsed = JSON.parse(raw);
        if (Array.isArray(parsed) && parsed.length > 0 && typeof parsed[0] === 'object' && parsed[0] !== null) {
          const cols = Array.from(new Set(parsed.flatMap(r => Object.keys(r || {}))));
          let h = '<table><thead><tr>' + cols.map(c => '<th>' + String(c).replace(/</g,'&lt;') + '</th>').join('') + '</tr></thead><tbody>';
          for (const row of parsed.slice(0, 500)) {
            h += '<tr>' + cols.map(c => '<td>' + String(row[c] ?? '').replace(/</g,'&lt;') + '</td>').join('') + '</tr>';
          }
          out.innerHTML = h + '</tbody></table>';
        } else {
          out.innerHTML = '<pre>' + JSON.stringify(parsed, null, 2).replace(/</g,'&lt;') + '</pre>';
        }
      } catch {
        out.innerHTML = '<pre>' + raw.replace(/</g,'&lt;') + '</pre>';
      }
    } else {
      const lines = raw.trim().split(/\\r?\\n/).filter(Boolean);
      const rows = lines.map(l => l.split(${safeJsonForScript(sep)}));
      const head = rows[0] || [];
      let h = '<table><thead><tr>' + head.map(c => '<th>' + c.replace(/</g,'&lt;') + '</th>').join('') + '</tr></thead><tbody>';
      for (const r of rows.slice(1, 501)) {
        h += '<tr>' + head.map((_, i) => '<td>' + String(r[i] ?? '').replace(/</g,'&lt;') + '</td>').join('') + '</tr>';
      }
      out.innerHTML = h + '</tbody></table>';
    }
  </script>
</body>
</html>`
  }

  // 8. Fallback: syntax code preview
  const [firstName, firstContent] = entries[0]
  return `<!doctype html>
<html>
<head>
<meta charset="utf-8" />
${envScript}
<style>
  body { margin: 0; padding: 20px; background: #0f172a; color: #e2e8f0; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 13px; line-height: 1.6; }
  .hdr { color: #94a3b8; font-size: 12px; margin-bottom: 12px; border-bottom: 1px solid #1e293b; padding-bottom: 8px; }
  pre { margin: 0; white-space: pre-wrap; word-break: break-word; }
</style>
</head>
<body>
  <div class="hdr">${escapeHtml(firstName)}</div>
  <pre>${escapeHtml(firstContent)}</pre>
</body>
</html>`
}
