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

/**
 * Compiles a multi-file Playground Artifact bundle into a standalone sandboxed
 * HTML document suitable for `<iframe sandbox="allow-scripts" srcDoc={...}>`.
 * Supports multi-file HTML/CSS/JS, SVG, Mermaid diagrams, Markdown, and JSX/React.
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

  // 1. Standalone Mermaid diagram (.mmd / .mermaid)
  const mermaidEntry = findByName(
    (k) => k.endsWith('.mmd') || k.endsWith('.mermaid')
  )
  const htmlEntry =
    findByName((k) => k === 'index.html' || k.endsWith('/index.html')) ??
    findByName((k) => k.endsWith('.html') || k.endsWith('.htm'))

  if (mermaidEntry && !htmlEntry) {
    const diagramCode = escapeHtml(mermaidEntry[1])
    return `<!doctype html>
<html>
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
${envScript}
<style>
  body { margin: 0; padding: 24px; background: #ffffff; font-family: system-ui, -apple-system, sans-serif; display: flex; justify-content: center; align-items: flex-start; min-height: 100vh; box-sizing: border-box; }
  .mermaid { max-width: 100%; overflow: auto; }
</style>
<script type="module">
  import mermaid from 'https://cdn.jsdelivr.net/npm/mermaid@11/dist/mermaid.esm.min.mjs';
  mermaid.initialize({ startOnLoad: true, theme: 'default', securityLevel: 'strict' });
</script>
</head>
<body>
  <pre class="mermaid">${diagramCode}</pre>
</body>
</html>`
  }

  // 2. Standalone SVG
  const svgEntry = findByName((k) => k.endsWith('.svg'))
  if (svgEntry && !htmlEntry && entries.length === 1) {
    return `<!doctype html><html><head><meta charset="utf-8"/>${envScript}<style>html,body{margin:0;height:100%;display:flex;align-items:center;justify-content:center;background:#ffffff;overflow:auto;}svg{max-width:100%;max-height:100%;}</style></head><body>${svgEntry[1]}</body></html>`
  }

  // 3. React / JSX / TSX single or multi-file app
  const jsxEntry = findByName(
    (k) => k.endsWith('.jsx') || k.endsWith('.tsx')
  )
  const cssBlocks = entries
    .filter(([k]) => k.toLowerCase().endsWith('.css'))
    .map(([, v]) => `<style>\n${v}\n</style>`)
    .join('\n')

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

  // 4. Multi-file HTML + CSS + JS bundle
  if (htmlEntry) {
    let htmlDoc = htmlEntry[1]
    const jsBlocks = entries
      .filter(
        ([k]) =>
          k.toLowerCase().endsWith('.js') || k.toLowerCase().endsWith('.mjs')
      )
      .map(([name, v]) => {
        // Remove matching external script tags so inline bundle executes cleanly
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

  // 5. Fallback: Markdown or code preview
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
