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
import { DownloadIcon, FileArchiveIcon, FileTextIcon } from 'lucide-react'
import { useMemo, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import {
  CodeBlock,
  CodeBlockCopyButton,
} from '@/components/ai-elements/code-block'
import { Loader } from '@/components/ai-elements/loader'
import { MessageContent } from '@/components/ai-elements/message'
import {
  Reasoning,
  ReasoningContent,
  ReasoningTrigger,
} from '@/components/ai-elements/reasoning'
import { Response } from '@/components/ai-elements/response'
import { Shimmer } from '@/components/ai-elements/shimmer'
import {
  Source,
  Sources,
  SourcesContent,
  SourcesTrigger,
} from '@/components/ai-elements/sources'
import { cn } from '@/lib/utils'

import { getToolLabelKey, MESSAGE_STATUS } from '../../constants'
import {
  buildMessageRenderItems,
  getMessageAlignmentClass,
  getMessageContentState,
  isErrorMessage,
  parseThinkTags,
  type MessageAlignment,
} from '../../lib'
import { getMessageContentStyles } from '../../lib/message/message-styles'
import type { Message, ThoughtBlock } from '../../types'
import { MessageError } from './message-error'
import { MessageMetadata } from './message-metadata'
import { PlaygroundMessageAttachments } from './playground-message-attachments'
import { PlaygroundToolsSummary } from './playground-tools-summary'

function getThoughtDuration(thought: ThoughtBlock): number | undefined {
  if (!thought.startedAt || !thought.completedAt) {
    return undefined
  }
  return Math.max(
    0,
    Math.round((thought.completedAt - thought.startedAt) / 1000)
  )
}

type PlaygroundMessageContentProps = {
  actions: ReactNode
  alignment: MessageAlignment
  errorActions?: ReactNode
  isSourceVisible?: boolean
  message: Message
  versionContent: string
}

export function PlaygroundMessageContent({
  actions,
  alignment,
  errorActions,
  isSourceVisible = false,
  message,
  versionContent,
}: PlaygroundMessageContentProps) {
  const { t } = useTranslation()
  const {
    hasReasoning,
    hasSources,
    reasoningContent,
    showLoader,
    showMessageContent,
    sources,
  } = getMessageContentState(message, versionContent)
  const isError = isErrorMessage(message)
  const attachments = message.attachments ?? []
  const hasAttachments = attachments.length > 0
  const isMessageFinal =
    message.status !== MESSAGE_STATUS.LOADING &&
    message.status !== MESSAGE_STATUS.STREAMING
  const toolEvents = message.toolEvents ?? []
  const activeToolLabel = message.activeTool
    ? t(getToolLabelKey(message.activeTool))
    : null

  const renderItems = useMemo(
    () => (isError ? [] : buildMessageRenderItems(message)),
    [isError, message]
  )
  const hasNonTextItems = renderItems.some((item) => item.kind !== 'text')
  const hasInlineToolItems = renderItems.some(
    (item) => item.kind === 'tool-group' || item.kind === 'tool-running'
  )
  // Safety net: some tool calls arrive without a usable content anchor (or are
  // finalized after the text was rewritten). Always surface the finished tool
  // history so a reply that used tools never looks like plain text.
  const fallbackToolEvents = toolEvents.filter(
    (event) => event.name !== 'think' && event.status !== 'running'
  )

  return (
    <div
      className={cn(
        'flex w-full min-w-0 flex-col',
        getMessageAlignmentClass(alignment)
      )}
    >
      {hasSources && (
        <Sources>
          <SourcesTrigger count={sources.length} />
          <SourcesContent>
            {sources.map((source) => (
              <Source
                href={source.href}
                key={`${source.href}-${source.title}`}
                title={source.title}
              />
            ))}
          </SourcesContent>
        </Sources>
      )}

      {hasReasoning && (
        <Reasoning
          defaultOpen
          duration={message.reasoning?.duration}
          isStreaming={message.isReasoningStreaming}
        >
          <ReasoningTrigger />
          <ReasoningContent>{reasoningContent}</ReasoningContent>
        </Reasoning>
      )}

      {!hasInlineToolItems && fallbackToolEvents.length > 0 && (
        <PlaygroundToolsSummary events={fallbackToolEvents} />
      )}

      {showLoader && (
        <div className='flex items-center gap-2 py-2'>
          <Loader />
          <Shimmer className='text-sm' duration={1}>
            {activeToolLabel
              ? t('Using {{tool}}…', { tool: activeToolLabel })
              : t('Responding...')}
          </Shimmer>
        </div>
      )}

      {isError && (
        <>
          <MessageError message={message} className='mb-2' />
          <MessageMetadata alignment={alignment} message={message} />
          {errorActions}
        </>
      )}

      {!isError && hasAttachments && (
        <PlaygroundMessageAttachments
          attachments={attachments}
          showStudioHint={
            message.from === 'assistant' &&
            toolEvents.some(
              (ev) =>
                (ev.name === 'generate_image' ||
                  ev.name === 'generate_video') &&
                ev.status === 'done'
            )
          }
          hasVideoToolError={toolEvents.some(
            (ev) => ev.name === 'generate_video' && ev.status === 'error'
          )}
        />
      )}

      {!isError && (message.documents?.length ?? 0) > 0 && (
        <div className='mb-2.5 flex flex-wrap gap-2'>
          {message.documents!.map((doc) => {
            const sizeLabel =
              doc.size >= 1024 * 1024
                ? `${(doc.size / (1024 * 1024)).toFixed(1)} MB`
                : doc.size >= 1024
                  ? `${(doc.size / 1024).toFixed(1)} KB`
                  : `${doc.size} B`
            return (
              <div
                key={doc.id}
                className='bg-card border-border/70 flex max-w-xs items-center gap-2.5 rounded-xl border px-3 py-2 text-xs shadow-xs'
              >
                <div className='bg-primary/10 text-primary flex size-8 shrink-0 items-center justify-center rounded-lg'>
                  <FileTextIcon className='size-4' />
                </div>
                <div className='min-w-0 flex-1'>
                  <div className='truncate font-medium'>{doc.filename}</div>
                  <div className='text-muted-foreground text-[11px]'>
                    {doc.kind.toUpperCase()} · {sizeLabel}
                  </div>
                </div>
              </div>
            )
          })}
        </div>
      )}

      {!isError &&
        (showMessageContent ||
          hasAttachments ||
          (message.documents?.length ?? 0) > 0 ||
          (message.downloads?.length ?? 0) > 0 ||
          hasNonTextItems) && (
          <>
            {showMessageContent && isSourceVisible && (
              <CodeBlock
                code={versionContent}
                className='my-0 group-[.is-assistant]:w-full group-[.is-assistant]:max-w-[78ch]'
                collapsedLines={24}
                defaultCollapsed={false}
                language='markdown'
                maxExpandedLines={48}
                showLineNumbers
                showToolbar
                title={t('Raw response')}
              >
                <CodeBlockCopyButton />
              </CodeBlock>
            )}
            {!isSourceVisible &&
              (() => {
                const downloadsMap = new Map(
                  (message.downloads ?? []).map((dl) => [dl.file_uuid, dl])
                )
                const placedDownloadIds = new Set<string>()
                const renderDownloadCard = (
                  dl: NonNullable<Message['downloads']>[number],
                  keyPrefix: string
                ) => {
                  const isZip = dl.filename.toLowerCase().endsWith('.zip')
                  const sizeLabel =
                    dl.size_bytes >= 1024 * 1024
                      ? `${(dl.size_bytes / (1024 * 1024)).toFixed(2)} MB`
                      : dl.size_bytes >= 1024
                        ? `${(dl.size_bytes / 1024).toFixed(1)} KB`
                        : `${dl.size_bytes} B`
                  return (
                    <a
                      key={`${keyPrefix}-${dl.file_uuid}`}
                      href={dl.download_url}
                      download={dl.filename}
                      className='bg-card hover:bg-muted/60 group my-1.5 inline-flex min-w-[220px] max-w-sm items-center gap-3 rounded-xl border px-3.5 py-2.5 shadow-xs transition-colors'
                    >
                      <div className='bg-primary/10 text-primary flex size-9 shrink-0 items-center justify-center rounded-lg'>
                        {isZip ? (
                          <FileArchiveIcon className='size-4' />
                        ) : (
                          <FileTextIcon className='size-4' />
                        )}
                      </div>
                      <div className='min-w-0 flex-1'>
                        <div className='truncate text-xs font-semibold'>
                          {dl.filename}
                        </div>
                        <div className='text-muted-foreground text-[11px]'>
                          {sizeLabel}
                        </div>
                      </div>
                      <span className='bg-muted text-foreground group-hover:bg-primary group-hover:text-primary-foreground inline-flex size-7 shrink-0 items-center justify-center rounded-md transition-colors'>
                        <DownloadIcon className='size-3.5' />
                      </span>
                    </a>
                  )
                }

                const renderedFlow = renderItems.map((item) => {
                  if (item.kind === 'text') {
                    const text =
                      message.from === 'assistant'
                        ? parseThinkTags(item.text).visibleContent
                        : item.text
                    if (!text || !showMessageContent) {
                      return null
                    }
                    // Support inline [[download:<file_uuid>]] placement inside assistant text
                    if (
                      message.from === 'assistant' &&
                      downloadsMap.size > 0 &&
                      text.includes('[[download:')
                    ) {
                      const parts = text.split(/(\[\[download:[a-zA-Z0-9_-]+\]\])/g)
                      return (
                        <div key={item.key} className='flex flex-col gap-1'>
                          {parts.map((part, idx) => {
                            const match = part.match(
                              /^\[\[download:([a-zA-Z0-9_-]+)\]\]$/
                            )
                            if (match) {
                              const dl = downloadsMap.get(match[1])
                              if (dl) {
                                placedDownloadIds.add(dl.file_uuid)
                                return (
                                  <div key={`${item.key}-dl-${idx}`}>
                                    {renderDownloadCard(dl, `${item.key}-${idx}`)}
                                  </div>
                                )
                              }
                            }
                            if (!part.trim()) return null
                            return (
                              <MessageContent
                                className={cn(getMessageContentStyles())}
                                key={`${item.key}-seg-${idx}`}
                                variant='flat'
                              >
                                <Response final={isMessageFinal}>{part}</Response>
                              </MessageContent>
                            )
                          })}
                        </div>
                      )
                    }
                    return (
                      <MessageContent
                        className={cn(getMessageContentStyles())}
                        key={item.key}
                        variant='flat'
                      >
                        <Response final={isMessageFinal}>{text}</Response>
                      </MessageContent>
                    )
                  }

                  if (item.kind === 'thought') {
                    return (
                      <Reasoning
                        defaultOpen
                        duration={getThoughtDuration(item.thought)}
                        isStreaming={false}
                        key={item.key}
                      >
                        <ReasoningTrigger />
                        <ReasoningContent>
                          {item.thought.content}
                        </ReasoningContent>
                      </Reasoning>
                    )
                  }

                  if (item.kind === 'tool-group') {
                    return (
                      <div key={item.key} className='my-1.5'>
                        <PlaygroundToolsSummary events={item.events} />
                      </div>
                    )
                  }

                  if (item.kind === 'tool-running') {
                    return (
                      <div
                        aria-live='polite'
                        className='text-muted-foreground flex items-center gap-2 py-1 text-sm'
                        key={item.key}
                      >
                        <Loader size={14} />
                        <span>
                          {t('Using {{tool}}…', {
                            tool: t(getToolLabelKey(item.event.name)),
                          })}
                        </span>
                      </div>
                    )
                  }
                  return null
                })

                const unplacedDownloads = (message.downloads ?? []).filter(
                  (dl) => !placedDownloadIds.has(dl.file_uuid)
                )

                return (
                  <>
                    {renderedFlow}
                    {unplacedDownloads.length > 0 && (
                      <div className='mt-2 flex flex-wrap gap-2'>
                        {unplacedDownloads.map((dl) =>
                          renderDownloadCard(dl, 'tail')
                        )}
                      </div>
                    )}
                  </>
                )
              })()}
            <MessageMetadata alignment={alignment} message={message} />
            {actions}
          </>
        )}
    </div>
  )
}
