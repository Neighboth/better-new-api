# Blog proxy browser acceptance

This opt-in test uses the production `BlogMarkdown → BlogInteractiveExample →
requestBlogReaderGrant` React/API path, the real Go grant/proxy handlers, two local
HTTPS servers and real Chromium. Only DNS/connection routing for the logical
`https://upstream.example` origin is replaced with a certificate-verified local TLS
fixture. No private-IP exception is introduced into the production proxy.

Prerequisites: Bun dependencies installed in `web/`, Python Playwright + Chromium.
PowerShell, from `source/web`:

```powershell
bun build ./src/features/blog/components/__tests__/browser/entry.tsx --outdir "$env:TEMP\opencode\round6-blog" --entry-naming '[name].[ext]' --target browser --minify
```

From `source/`:

```powershell
$env:BLOG_PROXY_BROWSER_INTEGRATION='1'
$env:BLOG_BROWSER_BUNDLE="$env:TEMP\opencode\round6-blog\entry.js"
$env:BLOG_BROWSER_SCREENSHOT="$env:TEMP\opencode\round6-blog.png"
go test ./controller -run '^TestBlogProxyBrowserIntegration$' -count=1 -timeout=100s -v
```

This is local handler/component acceptance, not the main router middleware chain,
production DNS, a deployment test, a multi-instance grant test, or OS isolation.
The central router must pass OPTIONS through to `BlogProxyOptions`; see
`docs/round6-sandbox-integration.md` for the exact integration requirement.
