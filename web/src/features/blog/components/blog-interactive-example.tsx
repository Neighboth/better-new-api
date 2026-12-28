import { useTranslation } from 'react-i18next'

import type { InteractiveMode } from './interactive-fence'

function siteOrigin(): string {
  const origin = typeof window !== 'undefined' ? window.location.origin : ''
  return /^https?:\/\/[a-z0-9.:-]+$/i.test(origin) ? origin : ''
}

// framePolicy builds the Content-Security-Policy embedded at the top of the
// example document. Offline blocks can only run their own inline code.
// Online client blocks may talk directly to their single HTTPS origin, so
// third-party CORS and framing rules apply. Online server blocks route every
// request to that origin through this site's /api/blog/proxy endpoint, which
// removes target CORS and frame restrictions and keeps the reader's browser
// on this origin.
function framePolicy(mode: InteractiveMode, site: string): string {
  const base = "script-src 'unsafe-inline'; style-src 'unsafe-inline'"
  if (mode.kind === 'offline') {
    return `default-src 'none'; ${base}; img-src data: blob:; media-src data: blob:; connect-src 'none'; frame-src 'none'; worker-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none';`
  }
  if (mode.requestMode === 'server') {
    return `default-src 'none'; ${base}; img-src data: blob: https:; media-src data: blob: https:; connect-src ${site}; frame-src ${site}; worker-src 'none'; object-src 'none'; base-uri 'none'; form-action ${site} ${mode.url.origin};`
  }
  return `default-src 'none'; ${base}; img-src data: blob:; media-src data: blob:; connect-src ${mode.url.origin}; frame-src ${mode.url.origin}; worker-src 'none'; object-src 'none'; base-uri 'none'; form-action ${mode.url.origin};`
}

// serverBootstrapScript runs before the author's inline scripts. It rewrites
// fetch() calls and <iframe src> targeting the declared HTTPS origin to the
// site's server proxy so those requests do not depend on the target's CORS or
// frame policy. Requests to any other origin stay untouched and are blocked
// by the frame policy.
function serverBootstrapScript(site: string, origin: string): string {
  const proxy = JSON.stringify(`${site}/api/blog/proxy?url=`)
  const allowed = JSON.stringify(origin)
  return `(function(){var ALLOWED=${allowed};var PROXY=${proxy};var resolve=function(href){try{return new URL(href,ALLOWED+'/');}catch(e){return null;}};var nativeFetch=window.fetch?window.fetch.bind(window):null;if(nativeFetch){window.fetch=function(input,init){var href=typeof input==='string'?input:(input&&typeof input.url==='string'?input.url:'');if(!href)return nativeFetch(input,init);var resolved=resolve(href);return resolved&&resolved.origin===ALLOWED?nativeFetch(PROXY+encodeURIComponent(resolved.href),init):nativeFetch(input,init);};}var nativeOpen=window.XMLHttpRequest&&XMLHttpRequest.prototype.open;if(nativeOpen){XMLHttpRequest.prototype.open=function(method,url){var args=Array.prototype.slice.call(arguments);var resolved=resolve(String(url));if(resolved&&resolved.origin===ALLOWED)args[1]=PROXY+encodeURIComponent(resolved.href);return nativeOpen.apply(this,args);};}function rewrite(){var frames=document.querySelectorAll('iframe[src]');for(var i=0;i<frames.length;i++){var frame=frames[i];if(frame.getAttribute('data-proxied'))continue;var src=frame.getAttribute('src');if(!src)continue;var resolved=resolve(src);if(!resolved||resolved.protocol!=='https:')continue;frame.setAttribute('data-proxied','1');frame.src=PROXY+encodeURIComponent(resolved.href)+'&render=1';}}if(document.readyState==='loading'){document.addEventListener('DOMContentLoaded',rewrite);}else{rewrite();}if(window.MutationObserver){new MutationObserver(rewrite).observe(document.documentElement,{childList:true,subtree:true,attributes:true,attributeFilter:['src']});}})();`
}

function exampleDocument(mode: InteractiveMode, body: string): string {
  const site = siteOrigin()
  const policy = framePolicy(mode, site)
  const bootstrap =
    mode.kind === 'online' && mode.requestMode === 'server'
      ? `<script>${serverBootstrapScript(site, mode.url.origin)}</script>`
      : ''
  return `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${policy}"><meta name="referrer" content="no-referrer"><meta name="viewport" content="width=device-width,initial-scale=1">${bootstrap}</head><body>${body}</body></html>`
}

export function BlogInteractiveExample(props: {
  html: string
  mode: InteractiveMode
}) {
  const { t } = useTranslation()
  const supported =
    typeof HTMLIFrameElement !== 'undefined' &&
    'credentialless' in HTMLIFrameElement.prototype

  if (!supported) {
    return (
      <section
        className='text-muted-foreground my-4 rounded-lg border p-3 text-xs'
        aria-label={t('Interactive example')}
      >
        {t(
          'Interactive examples require a browser with credentialless frame support.'
        )}
      </section>
    )
  }

  return (
    <section className='my-4' aria-label={t('Interactive example')}>
      <iframe
        title={t('Interactive example')}
        sandbox={
          props.mode.kind === 'online'
            ? 'allow-scripts allow-forms'
            : 'allow-scripts'
        }
        referrerPolicy='no-referrer'
        {...{ credentialless: '' }}
        allow="camera 'none'; microphone 'none'; geolocation 'none'; clipboard-read 'none'; clipboard-write 'none'; payment 'none'; usb 'none'; fullscreen 'none'"
        srcDoc={exampleDocument(props.mode, props.html)}
        className='h-96 w-full rounded-md border bg-transparent'
      />
    </section>
  )
}
