/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useMemo } from 'react'

import { RichContent } from '@/components/rich-content'
import { VideoJsPlayer } from '@/features/studio/components/video-js-player'
import { cn } from '@/lib/utils'

import { BlogInteractiveExample } from './blog-interactive-example'
import {
  parseInteractiveMode,
  parseInteractiveRequestMode,
  type InteractiveMode,
  type InteractiveRequestMode,
} from './interactive-fence'

type ParsedContentBlock =
  | { type: 'markdown'; content: string }
  | { type: 'youtube'; videoId: string }
  | { type: 'video'; src: string }
  | { type: 'interactive'; content: string; mode: InteractiveMode }

type ContentBlock = ParsedContentBlock & { key: string }

const VIDEO_EXT_RE = /\.(mp4|webm|mov|m4v|mkv|ogv)(?:[?#][^\s)]*)?$/i

/**
 * Extracts a YouTube 11-character video ID from any standard YouTube URL
 * (watch?v=, youtu.be/, /embed/, /shorts/, /live/) or a bare 11-char ID.
 */
// eslint-disable-next-line react-refresh/only-export-components -- shared parser utility stays beside its parser
export function extractYouTubeVideoId(input: string): string | null {
  const raw = input.trim()
  if (!raw) return null
  if (/^[a-zA-Z0-9_-]{11}$/.test(raw)) {
    return raw
  }
  try {
    const parsed = new URL(raw)
    const host = parsed.hostname.replace(/^www\./, '').toLowerCase()
    if (host === 'youtu.be') {
      const seg = parsed.pathname.split('/').filter(Boolean)[0] ?? ''
      return /^[a-zA-Z0-9_-]{11}$/.test(seg) ? seg : null
    }
    if (
      host === 'youtube.com' ||
      host === 'm.youtube.com' ||
      host === 'youtube-nocookie.com'
    ) {
      const vParam = parsed.searchParams.get('v')
      if (vParam && /^[a-zA-Z0-9_-]{11}$/.test(vParam)) {
        return vParam
      }
      const parts = parsed.pathname.split('/').filter(Boolean)
      if (
        parts.length >= 2 &&
        (parts[0] === 'embed' ||
          parts[0] === 'shorts' ||
          parts[0] === 'live' ||
          parts[0] === 'v') &&
        /^[a-zA-Z0-9_-]{11}$/.test(parts[1])
      ) {
        return parts[1]
      }
    }
  } catch {
    return null
  }
  return null
}

function isSafeMediaSrc(raw: string): boolean {
  const s = raw.trim()
  if (!s) return false
  return (
    s.startsWith('https://') || s.startsWith('http://') || s.startsWith('/')
  )
}

function matchLineEmbed(line: string): ParsedContentBlock | null {
  const trimmed = line.trim()
  if (!trimmed) return null

  // 1. Explicit directive: ::youtube[URL_OR_ID]
  const ytDirective = trimmed.match(/^::youtube\[([^\]]+)\]\s*$/i)
  if (ytDirective) {
    const id = extractYouTubeVideoId(ytDirective[1])
    if (id) return { type: 'youtube', videoId: id }
  }

  // 2. Explicit directive: ::video[URL]
  const videoDirective = trimmed.match(/^::video\[([^\]]+)\]\s*$/i)
  if (videoDirective) {
    const src = videoDirective[1].trim()
    if (isSafeMediaSrc(src)) return { type: 'video', src }
  }

  // 3. Markdown image/embed syntax: ![youtube](URL) or ![video](URL) or ![...](*.mp4)
  const mdEmbed = trimmed.match(
    /^!\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)\s*$/
  )
  if (mdEmbed) {
    const alt = mdEmbed[1].trim().toLowerCase()
    const target = mdEmbed[2].trim()
    if (alt === 'youtube' || alt === 'yt') {
      const id = extractYouTubeVideoId(target)
      if (id) return { type: 'youtube', videoId: id }
    }
    if (alt === 'video' || VIDEO_EXT_RE.test(target)) {
      if (isSafeMediaSrc(target)) return { type: 'video', src: target }
    }
  }

  // 4. Raw HTML <video ... src="..."> tag on its own line
  const htmlVideo = trimmed.match(
    /^<video\b[^>]*\bsrc=["']([^"']+)["'][^>]*>(?:<\/video>)?\s*$/i
  )
  if (htmlVideo) {
    const src = htmlVideo[1].trim()
    if (isSafeMediaSrc(src)) return { type: 'video', src }
  }

  // 5. Standalone YouTube URL on its own line
  if (
    /^https?:\/\/(?:www\.|m\.)?(?:youtube\.com|youtu\.be|youtube-nocookie\.com)\/\S+$/i.test(
      trimmed
    )
  ) {
    const id = extractYouTubeVideoId(trimmed)
    if (id) return { type: 'youtube', videoId: id }
  }

  // 6. Standalone direct video URL (.mp4/.webm/.mov/.m4v) on its own line
  if (/^(?:https?:\/\/|\/)\S+$/.test(trimmed) && VIDEO_EXT_RE.test(trimmed)) {
    return { type: 'video', src: trimmed }
  }

  return null
}

type InteractiveSnippet = {
  kind: string
  target?: string
  requestMode?: InteractiveRequestMode
  invalid?: boolean
}

type InteractiveClosing = 'fence' | 'tag' | 'heredoc'

function isRequestModeToken(token: string): boolean {
  const lower = token.toLowerCase()
  return (
    lower === 'client' ||
    lower === 'server' ||
    lower.startsWith('client=') ||
    lower.startsWith('mode=') ||
    lower.startsWith('request=') ||
    lower.startsWith('fetch=')
  )
}

// parseInteractiveTokens reads whitespace-separated snippet options: an
// optional target plus a per-block delivery origin. Client mode renders the
// block straight from the reader's browser; server mode fetches the target
// page through this site's server.
function parseInteractiveTokens(
  kind: string,
  raw?: string
): InteractiveSnippet {
  const tokens = (raw ?? '').trim().split(/\s+/).filter(Boolean)
  const targets = tokens.filter(
    (token) =>
      !isRequestModeToken(token) && !token.toLowerCase().startsWith('methods=')
  )
  return {
    kind: kind.toLowerCase(),
    target: targets[0],
    requestMode: parseInteractiveRequestMode(tokens),
    invalid: targets.length > 1,
  }
}

function parseInteractiveTagAttributes(
  kind: string,
  rawAttributes: string
): InteractiveSnippet {
  const attributes = new Map<string, string>()
  const attributePattern =
    /([a-zA-Z][a-zA-Z0-9_-]*)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+)))?/g
  for (const match of rawAttributes.matchAll(attributePattern)) {
    attributes.set(
      match[1].toLowerCase(),
      match[2] ?? match[3] ?? match[4] ?? 'true'
    )
  }
  const target =
    attributes.get('url') ?? attributes.get('src') ?? attributes.get('endpoint')
  let requestMode: InteractiveRequestMode | undefined
  for (const key of ['client', 'mode', 'request', 'fetch', 'server']) {
    const value = attributes.get(key)
    if (value === undefined) continue
    if (key === 'client' || key === 'server') {
      const enabled = value.toLowerCase() !== 'false' && value !== '0'
      if (!enabled) {
        if (key === 'client') requestMode = 'server'
        continue
      }
      requestMode = key === 'server' ? 'server' : 'client'
      continue
    }
    const normalized = value.trim().toLowerCase()
    if (normalized === 'client' || normalized === 'server') {
      requestMode = normalized
    }
  }
  return { kind: kind.toLowerCase(), target, requestMode }
}

function matchInteractiveFence(
  line: string
): (InteractiveSnippet & { marker: string }) | null {
  const opening = line.match(
    /^ {0,3}(`{3,}|~{3,})(interactive-html)(?:[ \t]+(.*?))?\s*$/i
  )
  if (!opening) return null
  return {
    ...parseInteractiveTokens(opening[2], opening[3]),
    marker: opening[1],
  }
}

function matchInteractiveTag(line: string): InteractiveSnippet | null {
  const opening = line.match(
    /^ {0,3}<(interactive-html)((?:\s+[^>]*)?)\s*>\s*$/i
  )
  if (!opening) return null
  return parseInteractiveTagAttributes(opening[1], opening[2] ?? '')
}

function matchInteractiveHeredoc(
  line: string
): (InteractiveSnippet & { rawWrapper: boolean }) | null {
  const direct = line.match(/^ {0,3}<<<(interactive-html)(?:[ \t]+(.*?))?\s*$/i)
  if (direct) {
    return {
      ...parseInteractiveTokens(direct[1], direct[2]),
      rawWrapper: false,
    }
  }
  const wrapper = line.match(/^ {0,3}<<<EOF(?:[ \t]+(.*?))?\s*$/i)
  if (!wrapper) return null
  const rest = (wrapper[1] ?? '').trim()
  if (!rest) return { kind: '', rawWrapper: true }
  const tokens = rest.split(/\s+/).filter(Boolean)
  const kind = tokens[0]?.toLowerCase()
  if (kind === 'interactive-html') {
    return {
      ...parseInteractiveTokens(kind, tokens.slice(1).join(' ')),
      rawWrapper: true,
    }
  }
  return null
}

function isHeredocClosing(line: string): boolean {
  return /^ {0,3}EOF;?\s*$/.test(line)
}

function isInteractiveClosingTag(line: string, kind: string): boolean {
  const closing = line.match(/^ {0,3}<\/(interactive-html)>\s*$/i)
  return Boolean(closing && closing[1].toLowerCase() === kind)
}

function parseBlogMarkdownBlocks(
  markdown: string,
  allowHeredoc = true
): ContentBlock[] {
  const lines = markdown.split(/\r?\n/)
  const blocks: ContentBlock[] = []
  let mdBuffer: string[] = []
  let fenceMarker = ''

  const flushMarkdown = () => {
    const joined = mdBuffer.join('\n')
    if (joined.trim().length > 0) {
      blocks.push({
        key: `markdown-${blocks.length}`,
        type: 'markdown',
        content: joined,
      })
    }
    mdBuffer = []
  }

  const findSnippetEnd = (
    kind: string,
    startMarker: string,
    startIndex: number,
    closing: InteractiveClosing
  ): number | null => {
    let end = startIndex + 1
    while (end < lines.length) {
      const line = lines[end]
      if (closing === 'fence') {
        const fenceClose = line.match(/^ {0,3}(`{3,}|~{3,})\s*$/)
        if (
          fenceClose &&
          startMarker &&
          fenceClose[1][0] === startMarker[0] &&
          fenceClose[1].length >= startMarker.length
        ) {
          return end
        }
      } else if (closing === 'tag') {
        if (isInteractiveClosingTag(line, kind)) return end
      } else if (isHeredocClosing(line)) {
        return end
      }
      end += 1
    }
    return null
  }

  const pushInteractive = (
    snippet: InteractiveSnippet,
    startMarker: string,
    startIndex: number,
    closing: InteractiveClosing
  ): number | null => {
    if (snippet.invalid) return null
    const mode = parseInteractiveMode(
      snippet.kind,
      snippet.target,
      snippet.requestMode
    )
    if (!mode) return null
    const end = findSnippetEnd(snippet.kind, startMarker, startIndex, closing)
    if (end === null) return null
    const content = lines.slice(startIndex + 1, end).join('\n')
    if (new TextEncoder().encode(content).byteLength > 256 * 1024) return null
    flushMarkdown()
    blocks.push({
      type: 'interactive',
      mode,
      content,
      key: `interactive-${blocks.length}:${snippet.kind}:${startIndex}`,
    })
    return end
  }

  // <<<EOF ... EOF; wraps Markdown that contains delimiters such as code
  // fences without those delimiters ending the outer block. It is parsed with
  // heredoc detection disabled so nested heredocs cannot recurse.
  const pushHeredocWrapper = (startIndex: number): number | null => {
    let end = startIndex + 1
    while (end < lines.length && !isHeredocClosing(lines[end])) {
      end += 1
    }
    if (end >= lines.length) return null
    const body = lines.slice(startIndex + 1, end).join('\n')
    const innerBlocks = parseBlogMarkdownBlocks(body, false)
    flushMarkdown()
    for (const block of innerBlocks) {
      blocks.push({
        ...block,
        key: `heredoc-${startIndex}-${blocks.length}-${block.key}`,
      })
    }
    return end
  }

  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index]
    if (!fenceMarker) {
      if (allowHeredoc) {
        const heredoc = matchInteractiveHeredoc(line)
        if (heredoc !== null) {
          if (!heredoc.kind) {
            const end = pushHeredocWrapper(index)
            if (end !== null) {
              index = end
              continue
            }
          } else {
            const end = pushInteractive(heredoc, '', index, 'heredoc')
            if (end !== null) {
              index = end
              continue
            }
          }
        }
      }
      const fence = matchInteractiveFence(line)
      if (fence) {
        const end = pushInteractive(fence, fence.marker, index, 'fence')
        if (end !== null) {
          index = end
          continue
        }
      }
      const tag = matchInteractiveTag(line)
      if (tag) {
        const end = pushInteractive(tag, '', index, 'tag')
        if (end !== null) {
          index = end
          continue
        }
      }
    }
    const fenceMatch = line.match(/^\s*(```+|~~~+)/)
    if (fenceMatch) {
      const marker = fenceMatch[1]
      if (!fenceMarker) {
        fenceMarker = marker
      } else if (marker.startsWith(fenceMarker) && line.trim() === marker) {
        fenceMarker = ''
      }
      mdBuffer.push(line)
      continue
    }

    if (!fenceMarker) {
      const embed = matchLineEmbed(line)
      if (embed) {
        flushMarkdown()
        blocks.push({ ...embed, key: `${embed.type}-${blocks.length}` })
        continue
      }
    }

    mdBuffer.push(line)
  }

  flushMarkdown()
  return blocks
}

export interface BlogMarkdownProps {
  content: string
  className?: string
  postId?: number
  locale?: string
  preview?: boolean
}

/**
 * Renders Blog Markdown with full support for:
 * - Standard Markdown (via RichContent)
 * - Official responsive YouTube embeds (`::youtube[URL_OR_ID]` or bare YouTube URL)
 * - Full Studio Video.js player (`::video[URL]`, `![video](URL)`, or direct `.mp4/.webm/.mov` URL)
 */
export function BlogMarkdown({
  content,
  className,
  postId,
  locale,
  preview,
}: BlogMarkdownProps) {
  const blocks = useMemo(
    () => parseBlogMarkdownBlocks(content || ''),
    [content]
  )

  if (blocks.length === 0) {
    return null
  }

  return (
    <div className={cn('space-y-4', className)}>
      {blocks.map((block) => {
        if (block.type === 'interactive') {
          return (
            <BlogInteractiveExample
              key={`${postId}:${locale}:${block.key}:${block.content}`}
              mode={block.mode}
              html={block.content}
              postId={postId}
              locale={locale}
              previewSource={preview ? content : undefined}
            />
          )
        }
        if (block.type === 'youtube') {
          return (
            <div
              key={block.key}
              className='my-4 aspect-video w-full overflow-hidden rounded-lg border bg-black shadow-sm'
            >
              <iframe
                src={`https://www.youtube.com/embed/${block.videoId}?rel=0`}
                title={`YouTube video ${block.videoId}`}
                className='h-full w-full border-0'
                sandbox='allow-scripts allow-presentation'
                allow='accelerometer; autoplay; clipboard-write; encrypted-media; gyroscope; picture-in-picture; web-share'
                referrerPolicy='strict-origin-when-cross-origin'
                loading='lazy'
                allowFullScreen
              />
            </div>
          )
        }

        if (block.type === 'video') {
          return (
            <div
              key={block.key}
              className='my-4 w-full overflow-hidden rounded-lg border bg-black shadow-sm'
            >
              <VideoJsPlayer
                src={block.src}
                controls
                playsInline
                preload='metadata'
              />
            </div>
          )
        }

        return (
          <RichContent
            key={block.key}
            content={block.content}
            mode='markdown'
            className='max-w-none'
          />
        )
      })}
    </div>
  )
}
