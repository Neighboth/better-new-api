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

function normalizeVirtualPath(raw: string): string {
  const parts = raw.replaceAll('\\', '/').split('/')
  const stack: string[] = []
  for (const part of parts) {
    if (!part || part === '.') continue
    if (part === '..') {
      stack.pop()
      continue
    }
    stack.push(part)
  }
  return stack.join('/')
}

/**
 * Resolves a relative or absolute link href (e.g. "about.html", "./pages/pricing",
 * "../index.html#hero", "/contact.php?tab=1") against the artifact file map.
 */
export function resolveArtifactFilePath(
  files: Record<string, string>,
  targetHref: string,
  currentPath?: string
): string | null {
  const trimmed = targetHref.trim()
  if (!trimmed) return null
  const lower = trimmed.toLowerCase()
  if (
    lower.startsWith('http://') ||
    lower.startsWith('https://') ||
    lower.startsWith('//') ||
    lower.startsWith('mailto:') ||
    lower.startsWith('tel:') ||
    lower.startsWith('javascript:') ||
    lower.startsWith('data:') ||
    lower.startsWith('blob:')
  ) {
    return null
  }

  const withoutHash = trimmed.split('#')[0] ?? ''
  const withoutQuery = withoutHash.split('?')[0] ?? ''
  if (!withoutQuery) return null

  const fileKeys = Object.keys(files)
  const lowerMap = new Map<string, string>()
  for (const key of fileKeys) {
    lowerMap.set(normalizeVirtualPath(key).toLowerCase(), key)
  }

  let baseDir = ''
  if (!withoutQuery.startsWith('/') && currentPath) {
    const normCur = normalizeVirtualPath(currentPath)
    const slashIdx = normCur.lastIndexOf('/')
    if (slashIdx >= 0) {
      baseDir = normCur.slice(0, slashIdx + 1)
    }
  }

  let decoded = withoutQuery
  try {
    decoded = decodeURIComponent(withoutQuery)
  } catch {
    // keep raw path if malformed escape
  }

  const candidateBase = normalizeVirtualPath(
    withoutQuery.startsWith('/') ? decoded.slice(1) : baseDir + decoded
  )

  if (!candidateBase) {
    return getArtifactDefaultPage(files) ?? null
  }

  const probes = [
    candidateBase,
    `${candidateBase}.html`,
    `${candidateBase}.htm`,
    `${candidateBase}/index.html`,
    `${candidateBase}/index.htm`,
    `${candidateBase}.php`,
    `${candidateBase}/index.php`,
  ]
  for (const probe of probes) {
    const found = lowerMap.get(probe.toLowerCase())
    if (found) return found
  }

  // Fallback: match by basename when model linked "about.html" from a subfolder
  const baseName = candidateBase.split('/').pop()?.toLowerCase()
  if (baseName) {
    for (const key of fileKeys) {
      const kBase = normalizeVirtualPath(key).split('/').pop()?.toLowerCase()
      if (kBase === baseName || kBase === `${baseName}.html`) {
        return key
      }
    }
  }

  return null
}

/**
 * Picks the primary entry page for an artifact project (index.html, index.php, etc.).
 */
export function getArtifactDefaultPage(
  files: Record<string, string>
): string | undefined {
  const keys = Object.keys(files)
  if (keys.length === 0) return undefined
  const find = (pred: (lower: string) => boolean) =>
    keys.find((k) => pred(k.toLowerCase()))

  if (isServerRenderedArtifact(files)) {
    return (
      find((k) => k === 'index.php' || k.endsWith('/index.php')) ??
      find((k) => k.endsWith('.php')) ??
      keys[0]
    )
  }

  return (
    find((k) => k === 'index.html' || k.endsWith('/index.html')) ??
    find((k) => k.endsWith('.html') || k.endsWith('.htm'))
  )
}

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
 * Builds the in-iframe virtual navigation runtime so clicking links, submitting
 * local forms, or calling history.pushState inside sandboxed srcDoc iframes
 * switches bundled pages cleanly via postMessage instead of white-screening.
 */
function buildVirtualNavigationScript(
  files: Record<string, string>,
  currentPath: string,
  initialHash = ''
): string {
  const fileNames = Object.keys(files)
  return `<script>
(function() {
  var __FILES__ = ${safeJsonForScript(fileNames)};
  var __CURRENT__ = ${safeJsonForScript(currentPath)};
  var __INITIAL_HASH__ = ${safeJsonForScript(initialHash)};

  // Safe History API guard: about:srcdoc throws SecurityError on pushState/replaceState.
  try {
    var origPush = history.pushState.bind(history);
    var origReplace = history.replaceState.bind(history);
    history.pushState = function(state, title, url) {
      try { return origPush(state, title, url); } catch (_) {
        if (typeof url === 'string' && url) {
          var target = resolvePath(url);
          if (target && target !== __CURRENT__) {
            window.parent.postMessage({ type: 'artifact:navigate', path: target, hash: extractHash(url) }, '*');
          }
        }
      }
    };
    history.replaceState = function(state, title, url) {
      try { return origReplace(state, title, url); } catch (_) {}
    };
  } catch (_) {}

  function norm(p) {
    var parts = String(p || '').replace(/\\\\/g, '/').split('/');
    var out = [];
    for (var i = 0; i < parts.length; i++) {
      var seg = parts[i];
      if (!seg || seg === '.') continue;
      if (seg === '..') { out.pop(); continue; }
      out.push(seg);
    }
    return out.join('/');
  }

  function extractHash(href) {
    var idx = String(href || '').indexOf('#');
    return idx >= 0 ? String(href).slice(idx) : '';
  }

  function resolvePath(href) {
    var raw = String(href || '').trim();
    if (!raw) return null;
    var low = raw.toLowerCase();
    if (
      low.indexOf('http://') === 0 ||
      low.indexOf('https://') === 0 ||
      low.indexOf('//') === 0 ||
      low.indexOf('mailto:') === 0 ||
      low.indexOf('tel:') === 0 ||
      low.indexOf('javascript:') === 0 ||
      low.indexOf('data:') === 0 ||
      low.indexOf('blob:') === 0
    ) {
      return null;
    }
    var noHash = raw.split('#')[0] || '';
    var noQuery = noHash.split('?')[0] || '';
    if (!noQuery) return null;

    var lowerMap = {};
    for (var i = 0; i < __FILES__.length; i++) {
      lowerMap[norm(__FILES__[i]).toLowerCase()] = __FILES__[i];
    }

    var baseDir = '';
    if (noQuery.charAt(0) !== '/' && __CURRENT__) {
      var cur = norm(__CURRENT__);
      var slash = cur.lastIndexOf('/');
      if (slash >= 0) baseDir = cur.slice(0, slash + 1);
    }

    var decoded = noQuery;
    try { decoded = decodeURIComponent(noQuery); } catch (_) {}
    var cand = norm(noQuery.charAt(0) === '/' ? decoded.slice(1) : baseDir + decoded);

    if (!cand) {
      return lowerMap['index.html'] || lowerMap['index.php'] || __FILES__[0] || null;
    }
    var probes = [
      cand,
      cand + '.html',
      cand + '.htm',
      cand + '/index.html',
      cand + '/index.htm',
      cand + '.php',
      cand + '/index.php'
    ];
    for (var j = 0; j < probes.length; j++) {
      var hit = lowerMap[probes[j].toLowerCase()];
      if (hit) return hit;
    }
    var baseName = cand.split('/').pop().toLowerCase();
    for (var k = 0; k < __FILES__.length; k++) {
      var fBase = norm(__FILES__[k]).split('/').pop().toLowerCase();
      if (fBase === baseName || fBase === baseName + '.html') return __FILES__[k];
    }
    return null;
  }

  function scrollToHash(hash) {
    if (!hash || hash === '#') return;
    var id = hash.charAt(0) === '#' ? hash.slice(1) : hash;
    try { id = decodeURIComponent(id); } catch (_) {}
    var target = document.getElementById(id) || document.querySelector('[name="' + id.replace(/"/g, '\\\\"') + '"]');
    if (target && typeof target.scrollIntoView === 'function') {
      target.scrollIntoView({ behavior: 'smooth', block: 'start' });
    }
  }

  window.__artifactNavigate = function(href) {
    var target = resolvePath(href);
    if (target) {
      window.parent.postMessage({ type: 'artifact:navigate', path: target, hash: extractHash(href) }, '*');
      return true;
    }
    return false;
  };

  document.addEventListener('click', function(e) {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    var node = e.target;
    var anchor = node && node.closest ? node.closest('a[href], area[href]') : null;
    if (!anchor || anchor.hasAttribute('download')) return;
    var href = (anchor.getAttribute('href') || '').trim();
    if (!href || href === '#') {
      e.preventDefault();
      return;
    }
    if (href.charAt(0) === '#') {
      e.preventDefault();
      scrollToHash(href);
      return;
    }
    var low = href.toLowerCase();
    if (low.indexOf('javascript:') === 0 || low.indexOf('mailto:') === 0 || low.indexOf('tel:') === 0) {
      return;
    }
    if (low.indexOf('http://') === 0 || low.indexOf('https://') === 0 || low.indexOf('//') === 0) {
      e.preventDefault();
      try { window.open(href, '_blank', 'noopener,noreferrer'); } catch (_) {}
      return;
    }
    e.preventDefault();
    var target = resolvePath(href);
    var hash = extractHash(href);
    if (target) {
      if (target === __CURRENT__ && hash) {
        scrollToHash(hash);
      } else {
        window.parent.postMessage({ type: 'artifact:navigate', path: target, hash: hash }, '*');
      }
    } else if (hash) {
      scrollToHash(hash);
    }
  }, true);

  document.addEventListener('submit', function(e) {
    if (e.defaultPrevented) return;
    var form = e.target;
    if (!form || form.tagName !== 'FORM') return;
    var action = (form.getAttribute('action') || '').trim();
    var low = action.toLowerCase();
    if (low.indexOf('http://') === 0 || low.indexOf('https://') === 0) return;
    e.preventDefault();
    var target = action ? resolvePath(action) : null;
    if (target) {
      window.parent.postMessage({ type: 'artifact:navigate', path: target, hash: extractHash(action) }, '*');
    }
  }, true);

  if (__INITIAL_HASH__) {
    window.addEventListener('DOMContentLoaded', function() {
      setTimeout(function() { scrollToHash(__INITIAL_HASH__); }, 40);
    });
  }
})();
</script>`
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
 * into a clean sandboxed HTML document, injecting any sibling .css/.js assets and
 * the virtual multi-page navigation interceptor.
 */
export function buildServerRenderedArtifactHtml(
  res: ArtifactRenderResponse,
  files: Record<string, string>,
  env: Record<string, string> = {},
  activePage?: string,
  initialHash = ''
): string {
  const currentPath = activePage || getArtifactDefaultPage(files) || ''
  const envScript = `<script>window.__ENV__ = ${safeJsonForScript(env)}; window.process = window.process || { env: window.__ENV__ }; window.__ARTIFACT_FILES__ = ${safeJsonForScript(files)};</script>`
  const navScript = buildVirtualNavigationScript(files, currentPath, initialHash)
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
      doc = `<!doctype html><html><head><meta charset="utf-8"/><meta name="viewport" content="width=device-width,initial-scale=1"/>${envScript}${navScript}${cssBlocks}<style>body{margin:0;padding:16px;font-family:system-ui,-apple-system,sans-serif;}</style></head><body>${doc}${jsBlocks}${ARTIFACT_REQUEST_SHIM}</body></html>`
    } else {
      if (/<head[^>]*>/i.test(doc)) {
        doc = doc.replace(/<head[^>]*>/i, (m) => `${m}\n${envScript}\n${navScript}\n${cssBlocks}`)
      } else {
        doc = `${envScript}\n${navScript}\n${cssBlocks}\n${doc}`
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
 * HTML document suitable for `<iframe sandbox="allow-scripts allow-forms allow-modals allow-popups" srcDoc={...}>`.
 * Supports multi-page HTML/CSS/JS with virtual navigation, React JSX/TSX, Vue SFC,
 * SVG (zoom/pan), Mermaid diagrams (zoom/pan), Markdown, CSV/TSV/JSON interactive tables,
 * and syntax-code fallback.
 */
export function buildArtifactPreviewHtml(
  files: Record<string, string>,
  env: Record<string, string> = {},
  activePage?: string,
  initialHash = ''
): string {
  const entries = Object.entries(files).filter(([, content]) => typeof content === 'string')
  if (entries.length === 0) {
    return `<!doctype html><html><body style="font-family:system-ui,sans-serif;display:flex;align-items:center;justify-content:center;height:100vh;margin:0;color:#64748b;background:#f8fafc;">No artifact files yet</body></html>`
  }

  const envScript = `<script>window.__ENV__ = ${safeJsonForScript(env)}; window.process = window.process || { env: window.__ENV__ }; window.__ARTIFACT_FILES__ = ${safeJsonForScript(files)};</script>`

  const findByName = (pred: (name: string) => boolean) =>
    entries.find(([k]) => pred(k.toLowerCase()))

  // Prefer the requested activePage if it exists and is an HTML page.
  const activeHtmlEntry =
    activePage &&
    typeof files[activePage] === 'string' &&
    (activePage.toLowerCase().endsWith('.html') ||
      activePage.toLowerCase().endsWith('.htm'))
      ? ([activePage, files[activePage]] as [string, string])
      : undefined

  const htmlEntry =
    activeHtmlEntry ??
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
    const navScript = buildVirtualNavigationScript(files, vueEntry[0], initialHash)
    return `<!doctype html>
<html>
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
${envScript}
${navScript}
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
    const navScript = buildVirtualNavigationScript(files, jsxEntry[0], initialHash)
    return `<!doctype html>
<html>
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
${envScript}
${navScript}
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

  // 5. Multi-file HTML + CSS + JS bundle (page-aware inlining + virtual navigation)
  if (htmlEntry) {
    const [currentHtmlPath, rawHtml] = htmlEntry
    let htmlDoc = rawHtml
    const inlinedCss = new Set<string>()
    const inlinedJs = new Set<string>()

    // Inline local <link rel="stylesheet" href="..."> in-place (supports ./, ../, /, ?query)
    htmlDoc = htmlDoc.replace(
      /<link\b[^>]*href=["']([^"']+)["'][^>]*>/gi,
      (tag, href: string) => {
        if (!/rel=["'][^"']*stylesheet/i.test(tag) && !href.toLowerCase().includes('.css')) {
          return tag
        }
        const resolved = resolveArtifactFilePath(files, href, currentHtmlPath)
        if (resolved && resolved.toLowerCase().endsWith('.css') && typeof files[resolved] === 'string') {
          inlinedCss.add(resolved)
          return `<style data-artifact-file="${escapeHtml(resolved)}">\n${files[resolved]}\n</style>`
        }
        return tag
      }
    )

    // Inline local <script src="..."> in-place (preserves execution order across pages)
    htmlDoc = htmlDoc.replace(
      /<script\b([^>]*)src=["']([^"']+)["']([^>]*)>\s*<\/script>/gi,
      (tag, beforeAttrs: string, src: string, afterAttrs: string) => {
        const resolved = resolveArtifactFilePath(files, src, currentHtmlPath)
        if (
          resolved &&
          (resolved.toLowerCase().endsWith('.js') || resolved.toLowerCase().endsWith('.mjs')) &&
          typeof files[resolved] === 'string'
        ) {
          inlinedJs.add(resolved)
          const isModule = /type=["']module["']/i.test(`${beforeAttrs} ${afterAttrs}`)
          const safeCode = files[resolved].replaceAll('</script>', '<\\/script>')
          return `<script${isModule ? ' type="module"' : ''} data-artifact-file="${escapeHtml(resolved)}">\n${safeCode}\n</script>`
        }
        return tag
      }
    )

    // Inline local SVG assets referenced in <img src="...">
    htmlDoc = htmlDoc.replace(
      /(<img\b[^>]*\bsrc=["'])([^"']+)(["'][^>]*>)/gi,
      (full, prefix: string, src: string, suffix: string) => {
        const resolved = resolveArtifactFilePath(files, src, currentHtmlPath)
        if (resolved && resolved.toLowerCase().endsWith('.svg') && typeof files[resolved] === 'string') {
          return `${prefix}data:image/svg+xml;charset=utf-8,${encodeURIComponent(files[resolved])}${suffix}`
        }
        return full
      }
    )

    const htmlPageCount = entries.filter(
      ([k]) => k.toLowerCase().endsWith('.html') || k.toLowerCase().endsWith('.htm')
    ).length

    // Append unreferenced CSS files when this page had no explicit local CSS links (or single-page bundle)
    const remainingCss =
      inlinedCss.size === 0 || htmlPageCount === 1
        ? entries
            .filter(([k]) => k.toLowerCase().endsWith('.css') && !inlinedCss.has(k))
            .map(([, v]) => `<style>\n${v}\n</style>`)
            .join('\n')
        : ''

    // Append unreferenced JS files only when single-page OR this page had no explicit local script tags
    const remainingJs =
      inlinedJs.size === 0 && htmlPageCount === 1
        ? entries
            .filter(
              ([k]) =>
                (k.toLowerCase().endsWith('.js') || k.toLowerCase().endsWith('.mjs')) &&
                !inlinedJs.has(k)
            )
            .map(([, v]) => `<script>\n${v.replaceAll('</script>', '<\\/script>')}\n</script>`)
            .join('\n')
        : ''

    const navScript = buildVirtualNavigationScript(files, currentHtmlPath, initialHash)
    const headInject = [envScript, navScript, remainingCss].filter(Boolean).join('\n')

    if (/<head[^>]*>/i.test(htmlDoc)) {
      htmlDoc = htmlDoc.replace(/<head[^>]*>/i, (m) => `${m}\n${headInject}`)
    } else if (/<html[^>]*>/i.test(htmlDoc)) {
      htmlDoc = htmlDoc.replace(/<html[^>]*>/i, (m) => `${m}\n<head>${headInject}</head>`)
    } else {
      htmlDoc = `${headInject}\n${htmlDoc}`
    }

    if (remainingJs) {
      if (/<\/body>/i.test(htmlDoc)) {
        htmlDoc = htmlDoc.replace(/<\/body>/i, `${remainingJs}\n</body>`)
      } else {
        htmlDoc = `${htmlDoc}\n${remainingJs}`
      }
    }
    return htmlDoc
  }

  // 6. Rich Markdown document (.md / .markdown)
  const mdEntry = findByName((k) => k.endsWith('.md') || k.endsWith('.markdown'))
  if (mdEntry) {
    const navScript = buildVirtualNavigationScript(files, mdEntry[0], initialHash)
    return `<!doctype html>
<html>
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
${envScript}
${navScript}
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

  // 8. Fallback: syntax code preview (non-executable languages shown read-only)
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
