// Only a server-issued, reader-bound grant is placed in the opaque document.
// CSP is the network boundary; these rewrites are compatibility helpers, not auth.
export function blogServerBootstrap(
  site: string,
  origin: string,
  token: string,
  frameOrigins: string[] = [origin]
): string {
  const proxy = JSON.stringify(`${site}/api/blog/proxy?cap=${token}&url=`)
  return `(function () {
    const allowed = ${JSON.stringify(origin)};
    const frames = ${JSON.stringify(frameOrigins)};
    const proxy = ${proxy};
    function target(href, frame) {
      try {
        const url = new URL(String(href), allowed + '/');
        return (url.origin === allowed || (frame && frames.includes(url.origin))) && !url.username && !url.password ? proxy + encodeURIComponent(url.href) : null;
      } catch { return null; }
    }
    if (window.fetch) {
      const nativeFetch = window.fetch.bind(window);
      window.fetch = function(input, init) {
        const href = typeof input === 'string' ? input : input && (input.url || input.href);
        const url = target(href);
        if (!url) return Promise.reject(new TypeError('Target is outside this blog block'));
        const options = Object.assign({}, init, { credentials: 'omit', redirect: 'error', referrerPolicy: 'no-referrer' });
        if (typeof Request !== 'undefined' && input instanceof Request) {
          if (!init || !init.method) options.method = input.method;
          if (!init || !init.headers) options.headers = input.headers;
          if (!init || !init.signal) options.signal = input.signal;
          if (input.body && (!init || init.body === undefined)) {
            return input.clone().arrayBuffer().then(function(body) { return nativeFetch(url, Object.assign({}, options, { body })); });
          }
        }
        return nativeFetch(url, options);
      };
    }
    if (window.XMLHttpRequest) {
      const open = XMLHttpRequest.prototype.open;
      const send = XMLHttpRequest.prototype.send;
      XMLHttpRequest.prototype.open = function(method, href) {
        const url = target(href);
        if (!url) throw new TypeError('Target is outside this blog block');
        const args = Array.from(arguments); args[1] = url;
        return open.apply(this, args);
      };
      XMLHttpRequest.prototype.send = function() { this.withCredentials = false; return send.apply(this, arguments); };
    }
    function rewrite() {
      for (const frame of document.querySelectorAll('iframe[src]')) {
        const href = frame.getAttribute('src');
        if (href && href.startsWith(proxy)) continue;
        const url = target(href, true);
        if (url) frame.setAttribute('src', url + '&render=1');
      }
    }
    window.addEventListener('message', function(event) {
      if (!event.data || event.data.type !== 'blog-frame-size' || !Number.isFinite(event.data.height)) return;
      for (const frame of document.querySelectorAll('iframe[src]')) {
        if (event.source !== frame.contentWindow || !frame.getAttribute('src')?.startsWith(proxy)) continue;
        frame.style.width = '100%';
        frame.style.maxWidth = '100%';
        frame.style.height = Math.min(20000, Math.max(80, event.data.height)) + 'px';
        frame.style.border = '0';
      }
    });
    new MutationObserver(rewrite).observe(document.documentElement, { childList: true, subtree: true, attributes: true, attributeFilter: ['src'] });
    document.addEventListener('DOMContentLoaded', rewrite);
    rewrite();
  })();`
}
