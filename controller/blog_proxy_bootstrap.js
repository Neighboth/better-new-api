(function () {
  const config = __BLOG_PROXY_CONFIG__;
  const base = new URL(config.target);
  const proxy = config.proxy;
  function remote(value) {
    try {
      const url = new URL(String(value), document.baseURI || base.href);
      if (url.origin === base.origin && !url.username && !url.password) return url;
    } catch {}
    return null;
  }
  function target(value, render) {
    const url = remote(value);
    return url ? proxy + encodeURIComponent(url.href) + (render ? '&render=1' : '') : null;
  }
  const locationFacade = {
    assign(value) { const url = target(value, true); if (url) window.location.assign(url); },
    replace(value) { const url = target(value, true); if (url) window.location.replace(url); },
    reload() { window.location.reload(); },
    toString() { return base.href; }
  };
  for (const property of ['href', 'hash', 'pathname', 'search', 'protocol', 'host', 'hostname', 'port']) {
    Object.defineProperty(locationFacade, property, {
      get() { return base[property]; },
      set(value) {
        if (property === 'href') { locationFacade.assign(value); return; }
        const next = new URL(base.href);
        next[property] = value;
        locationFacade.assign(next.href);
      }
    });
  }
  Object.defineProperty(window, '__blogProxyLocation', { value: locationFacade });
  const nativeFetch = window.fetch.bind(window);
  window.fetch = function (input, init) {
    const href = typeof input === 'string' ? input : input && (input.url || input.href);
    const url = target(href, false);
    if (!url) return Promise.reject(new TypeError('Target is outside this blog block'));
    const options = Object.assign({}, init, { credentials: 'omit', referrerPolicy: 'no-referrer' });
    if (input instanceof Request) {
      if (!init || !init.method) options.method = input.method;
      if (!init || !init.headers) options.headers = input.headers;
      if (!init || !init.signal) options.signal = input.signal;
      if (input.body && (!init || init.body === undefined)) {
        return input.clone().arrayBuffer().then(body => nativeFetch(url, Object.assign({}, options, { body })));
      }
    }
    return nativeFetch(url, options);
  };
  const open = XMLHttpRequest.prototype.open;
  XMLHttpRequest.prototype.open = function (method, href) {
    const url = target(href, false);
    if (!url) throw new TypeError('Target is outside this blog block');
    const args = Array.from(arguments);
    args[1] = url;
    return open.apply(this, args);
  };
  const send = XMLHttpRequest.prototype.send;
  XMLHttpRequest.prototype.send = function () {
    this.withCredentials = false;
    return send.apply(this, arguments);
  };
  document.addEventListener('click', function (event) {
    const link = event.target instanceof Element && event.target.closest('a[href],area[href]');
    if (!link || link.hasAttribute('download') || event.defaultPrevented) return;
    const href = link.getAttribute('href');
    if (!href || href.startsWith('#')) return;
    const url = target(href, true);
    if (!url) return;
    event.preventDefault();
    window.location.assign(url);
  });
  window.open = function (href) {
    const url = target(href, true);
    if (url) window.location.assign(url);
    return null;
  };
  if (window.navigation) {
    const gateway = new URL(proxy);
    window.navigation.addEventListener('navigate', function (event) {
      if (!event.cancelable || event.hashChange) return;
      const destination = new URL(event.destination.url);
      if (destination.origin === gateway.origin && destination.pathname === gateway.pathname) return;
      let href = remote(destination.href);
      // Location paths resolve against the proxied document's real URL.
      if (!href && destination.origin === gateway.origin) href = remote(destination.pathname + destination.search + destination.hash);
      const url = href && target(href.href, true);
      event.preventDefault();
      if (url) window.location.assign(url);
    });
  }
  function submit(form, submitter) {
    const action = remote(submitter && submitter.hasAttribute('formaction') ? submitter.getAttribute('formaction') : form.getAttribute('action') || base.href);
    if (!action) return false;
    const method = (submitter && submitter.getAttribute('formmethod') || form.method || 'GET').toUpperCase();
    if (method === 'GET') {
      const data = new FormData(form, submitter || undefined);
      action.search = new URLSearchParams(data).toString();
      window.location.assign(target(action.href, true));
    } else {
      form.action = target(action.href, true);
      form.target = '_self';
      form.method = method;
      if (submitter && submitter.hasAttribute('formenctype')) form.enctype = submitter.getAttribute('formenctype');
      let buttonValue;
      if (submitter && submitter.name) {
        buttonValue = document.createElement('input');
        buttonValue.type = 'hidden'; buttonValue.name = submitter.name; buttonValue.value = submitter.value;
        form.appendChild(buttonValue);
      }
      nativeSubmit.call(form);
      if (buttonValue) buttonValue.remove();
    }
    return true;
  }
  const nativeSubmit = HTMLFormElement.prototype.submit;
  // Keep the native method for POST after rewriting; GET must build its query
  // inside the remote URL, rather than replacing the proxy capability query.
  HTMLFormElement.prototype.submit = function () {
    if (!submit(this)) nativeSubmit.call(this);
  };
  document.addEventListener('submit', function (event) {
    if (!(event.target instanceof HTMLFormElement) || event.defaultPrevented) return;
    event.preventDefault();
    submit(event.target, event.submitter);
  });
  function rewrite() {
    for (const frame of document.querySelectorAll('iframe[src]')) {
      const href = frame.getAttribute('src');
      if (href && href.startsWith(proxy)) continue;
      const url = target(href, true);
      if (url) frame.src = url;
    }
  }
  let queued = false;
  function fit() {
    queued = false;
    if (!document.body) return;
    const body = document.body;
    body.style.zoom = '';
    const available = document.documentElement.clientWidth;
    const width = Math.max(body.scrollWidth, body.getBoundingClientRect().width);
    if (available > 0 && width > available + 1) body.style.zoom = String(available / width);
    const height = Math.ceil(Math.max(body.getBoundingClientRect().bottom, body.scrollHeight * (Number(body.style.zoom) || 1)));
    window.parent.postMessage({ type: 'blog-frame-size', height }, '*');
  }
  function scheduleFit() {
    if (!queued) { queued = true; requestAnimationFrame(fit); }
  }
  function ready() {
    const viewport = document.querySelector('meta[name="viewport"]');
    if (!viewport) {
      const meta = document.createElement('meta');
      meta.name = 'viewport'; meta.content = 'width=device-width,initial-scale=1';
      document.head.appendChild(meta);
    }
    const style = document.createElement('style');
    style.textContent = 'html{overflow-x:hidden}body{margin:0}img,video,canvas,iframe{max-width:100%;box-sizing:border-box}';
    document.head.appendChild(style);
    rewrite();
    new MutationObserver(() => { rewrite(); scheduleFit(); }).observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ['src', 'class', 'hidden'] });
    new ResizeObserver(scheduleFit).observe(document.body);
    scheduleFit();
  }
  window.addEventListener('resize', scheduleFit);
  window.addEventListener('load', scheduleFit);
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', ready);
  else ready();
})();
