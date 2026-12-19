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
import hljs from 'highlight.js/lib/common'
import { useMemo } from 'react'

import { cn } from '@/lib/utils'

interface HighlightedCodeProps {
  code: string
  language?: string
  className?: string
}

/**
 * Read-only code block with highlight.js token colors. Unknown languages fall
 * back to escaped plain text in the same themed container.
 */
export function HighlightedCode(props: HighlightedCodeProps) {
  const languageName = props.language?.trim().toLowerCase() ?? ''
  const html = useMemo(() => {
    if (languageName && hljs.getLanguage(languageName)) {
      return hljs.highlight(props.code, {
        language: languageName,
        ignoreIllegals: true,
      }).value
    }
    return null
  }, [languageName, props.code])

  return (
    <pre
      className={cn(
        'bg-muted/60 max-w-full overflow-x-auto rounded-lg border p-3 font-mono text-[11px] leading-relaxed whitespace-pre',
        'hljs',
        props.className
      )}
    >
      {html === null ? (
        <code>{props.code}</code>
      ) : (
        <code
          className={`language-${languageName}`}
          // highlight.js escapes the source text and only emits token spans.
          dangerouslySetInnerHTML={{ __html: html }}
        />
      )}
    </pre>
  )
}
