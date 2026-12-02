import { describe, expect, it } from 'vitest'

import {
  buildArtifactPreviewHtml,
  getArtifactDefaultPage,
  resolveArtifactFilePath,
} from './artifact-preview-builder'

describe('artifact-preview-builder multi-file navigation', () => {
  const multiPageFiles: Record<string, string> = {
    'index.html':
      '<!doctype html><html><head><link rel="stylesheet" href="css/base.css" /></head><body><h1>Home</h1><a href="pages/about.html">About</a><script src="js/home.js"></script></body></html>',
    'pages/about.html':
      '<!doctype html><html><head><link rel="stylesheet" href="../css/base.css" /></head><body><h1>About Us</h1><a href="../index.html">Back</a><script src="../js/about.js"></script></body></html>',
    'css/base.css': 'body { color: #111; }',
    'js/home.js': 'window.__HOME_LOADED__ = true;',
    'js/about.js': 'window.__ABOUT_LOADED__ = true;',
  }

  it('resolves relative, nested, parent, and extensionless links cleanly', () => {
    expect(
      resolveArtifactFilePath(multiPageFiles, 'pages/about.html', 'index.html')
    ).toBe('pages/about.html')
    expect(
      resolveArtifactFilePath(multiPageFiles, './pages/about#team', 'index.html')
    ).toBe('pages/about.html')
    expect(
      resolveArtifactFilePath(multiPageFiles, '../index.html', 'pages/about.html')
    ).toBe('index.html')
    expect(
      resolveArtifactFilePath(multiPageFiles, '/', 'pages/about.html')
    ).toBe('index.html')
    expect(
      resolveArtifactFilePath(multiPageFiles, 'https://example.com', 'index.html')
    ).toBeNull()
  })

  it('renders requested activePage with page-scoped scripts and virtual navigation runtime', () => {
    expect(getArtifactDefaultPage(multiPageFiles)).toBe('index.html')

    const aboutHtml = buildArtifactPreviewHtml(
      multiPageFiles,
      {},
      'pages/about.html',
      '#team'
    )
    expect(aboutHtml).toContain('<h1>About Us</h1>')
    expect(aboutHtml).toContain('body { color: #111; }')
    expect(aboutHtml).toContain('<script data-artifact-file="js/about.js">')
    expect(aboutHtml).not.toContain('data-artifact-file="js/home.js"')
    expect(aboutHtml).toContain("type: 'artifact:navigate'")
    expect(aboutHtml).toContain('"pages/about.html"')
  })
})
