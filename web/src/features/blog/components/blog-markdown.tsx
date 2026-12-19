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
import { parseInteractiveMode, type InteractiveMode } from './interactive-fence'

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

function matchInteractiveFence(
  line: string
): { kind: string; target?: string; marker: string } | null {
  const opening = line.match(
    /^ {0,3}(`{3,}|~{3,})(interactive-html|api-tester)(?:[ \t]+(\S+))?\s*$/i
  )
  if (!opening) return null
  return {
    kind: opening[2].toLowerCase(),
    marker: opening[1],
    target: opening[3],
  }
}

function matchInteractiveTag(
  line: string
): { kind: string; target?: string } | null {
  const opening = line.match(
    /^ {0,3}<(interactive-html|api-tester)(?:\s+(?:url|src|endpoint)=["']([^"']+)["'])?\s*>\s*$/i
  )
  if (!opening) return null
  return { kind: opening[1].toLowerCase(), target: opening[2] }
}

function isInteractiveClosingTag(line: string, kind: string): boolean {
  const closing = line.match(/^ {0,3}<\/(interactive-html|api-tester)>\s*$/i)
  return Boolean(closing && closing[1].toLowerCase() === kind)
}

function parseBlogMarkdownBlocks(markdown: string): ContentBlock[] {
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

  const pushInteractive = (
    kind: string,
    target: string | undefined,
    startMarker: string,
    startIndex: number,
    allowFenceClose: boolean
  ): number | null => {
    const mode = parseInteractiveMode(kind, target)
    if (!mode) return null
    let end = startIndex + 1
    while (end < lines.length) {
      const line = lines[end]
      if (allowFenceClose) {
        const closing = line.match(/^ {0,3}(`{3,}|~{3,})\s*$/)
        if (
          closing &&
          startMarker &&
          closing[1][0] === startMarker[0] &&
          closing[1].length >= startMarker.length
        ) {
          break
        }
      } else if (isInteractiveClosingTag(line, kind)) {
        break
      }
      end += 1
    }
    if (end >= lines.length) return null
    const html = lines.slice(startIndex + 1, end).join('\n')
    if (new TextEncoder().encode(html).byteLength > 256 * 1024) return null
    flushMarkdown()
    blocks.push({
      type: 'interactive',
      mode,
      content: html,
      key: `interactive-${blocks.length}:${kind}:${startIndex}`,
    })
    return end
  }

  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index]
    if (!fenceMarker) {
      const fence = matchInteractiveFence(line)
      if (fence) {
        const end = pushInteractive(
          fence.kind,
          fence.target,
          fence.marker,
          index,
          true
        )
        if (end !== null) {
          index = end
          continue
        }
      }
      const tag = matchInteractiveTag(line)
      if (tag) {
        const end = pushInteractive(tag.kind, tag.target, '', index, false)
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
}

/**
 * Renders Blog Markdown with full support for:
 * - Standard Markdown (via RichContent)
 * - Official responsive YouTube embeds (`::youtube[URL_OR_ID]` or bare YouTube URL)
 * - Full Studio Video.js player (`::video[URL]`, `![video](URL)`, or direct `.mp4/.webm/.mov` URL)
 */
export function BlogMarkdown({ content, className }: BlogMarkdownProps) {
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
              key={`${block.key}:${block.content}`}
              mode={block.mode}
              html={block.content}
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
