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
import { useMemo, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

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

import { downloadPlaygroundFile } from '../../api'
import { getToolLabelKey, MESSAGE_STATUS } from '../../constants'
import {
  buildMessageRenderItems,
  getMessageAlignmentClass,
  getMessageContentState,
  isErrorMessage,
  parseThinkTags,
  shouldRenderUserMarkdown,
  type MessageAlignment,
  type MessageRenderItem,
} from '../../lib'
import { getMessageContentStyles } from '../../lib/message/message-styles'
import type { Message, ThoughtBlock } from '../../types'
import { MessageError } from './message-error'
import { MessageMetadata } from './message-metadata'
import { PlaygroundMessageAttachments } from './playground-message-attachments'
import {
  PlaygroundToolRunning,
  PlaygroundToolsSummary,
} from './playground-tools-summary'

function getThoughtDuration(thought: ThoughtBlock): number | undefined {
  if (!thought.startedAt || !thought.completedAt) {
    return undefined
  }
  return Math.max(
    0,
    Math.round((thought.completedAt - thought.startedAt) / 1000)
  )
}

function getReasoningGroupDuration(
  items: Extract<MessageRenderItem, { kind: 'reasoning-group' }>['items']
): number | undefined {
  const thoughtTimes = items.flatMap((item) => {
    if (
      item.kind !== 'thought' ||
      item.thought.startedAt === undefined ||
      item.thought.completedAt === undefined
    ) {
      return []
    }
    return [
      {
        startedAt: item.thought.startedAt,
        completedAt: item.thought.completedAt,
      },
    ]
  })
  if (thoughtTimes.length === 0) return undefined

  const startedAt = Math.min(
    ...thoughtTimes.map((thought) => thought.startedAt)
  )
  const completedAt = Math.max(
    ...thoughtTimes.map((thought) => thought.completedAt)
  )
  return Math.max(0, Math.round((completedAt - startedAt) / 1000))
}

function formatFileSize(size: number, largeUnitDecimals: number): string {
  if (size >= 1024 * 1024) {
    return `${(size / (1024 * 1024)).toFixed(largeUnitDecimals)} MB`
  }
  if (size >= 1024) {
    return `${(size / 1024).toFixed(1)} KB`
  }
  return `${size} B`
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
  const [pendingFile, setPendingFile] = useState<string | null>(null)
  const { hasSources, showLoader, showMessageContent, sources } =
    getMessageContentState(message, versionContent)
  const isError = isErrorMessage(message)
  const attachments = message.attachments ?? []
  const documents = message.documents ?? []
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

      {!isError && documents.length > 0 && (
        <div className='mb-2.5 flex flex-wrap gap-2'>
          {documents.map((doc) => {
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
                    {doc.kind.toUpperCase()} · {formatFileSize(doc.size, 1)}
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
          documents.length > 0 ||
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
                  const sizeLabel = formatFileSize(dl.size_bytes, 2)
                  return (
                    <button
                      key={`${keyPrefix}-${dl.file_uuid}`}
                      type='button'
                      disabled={pendingFile !== null}
                      aria-busy={pendingFile === dl.file_uuid}
                      onClick={async () => {
                        setPendingFile(dl.file_uuid)
                        try {
                          await downloadPlaygroundFile(
                            dl.file_uuid,
                            dl.filename
                          )
                        } catch {
                          toast.error(t('Download failed'))
                        } finally {
                          setPendingFile(null)
                        }
                      }}
                      className='bg-card hover:bg-muted/60 group my-1.5 inline-flex max-w-sm min-w-[220px] items-center gap-3 rounded-xl border px-3.5 py-2.5 text-left shadow-xs transition-colors disabled:opacity-60'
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
                    </button>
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
                      const parts = text.split(
                        /(\[\[download:[a-zA-Z0-9_-]+\]\])/g
                      )
                      const partOccurrences = new Map<string, number>()
                      return (
                        <div key={item.key} className='flex flex-col gap-1'>
                          {parts.map((part) => {
                            const occurrence = partOccurrences.get(part) ?? 0
                            partOccurrences.set(part, occurrence + 1)
                            const match = part.match(
                              /^\[\[download:([a-zA-Z0-9_-]+)\]\]$/
                            )
                            if (match) {
                              const dl = downloadsMap.get(match[1])
                              if (dl) {
                                placedDownloadIds.add(dl.file_uuid)
                                return (
                                  <div key={`${item.key}-dl-${dl.file_uuid}`}>
                                    {renderDownloadCard(
                                      dl,
                                      `${item.key}-${dl.file_uuid}`
                                    )}
                                  </div>
                                )
                              }
                            }
                            if (!part.trim()) return null
                            return (
                              <MessageContent
                                className={cn(getMessageContentStyles())}
                                key={`${item.key}-seg-${part}-${occurrence}`}
                                variant='flat'
                              >
                                <Response final={isMessageFinal}>
                                  {part}
                                </Response>
                              </MessageContent>
                            )
                          })}
                        </div>
                      )
                    }
                    if (
                      message.from === 'user' &&
                      !shouldRenderUserMarkdown(text)
                    ) {
                      return (
                        <MessageContent
                          className={cn(getMessageContentStyles())}
                          key={item.key}
                          variant='flat'
                        >
                          <div className='min-w-0 [overflow-wrap:anywhere] break-words whitespace-pre-wrap'>
                            {text}
                          </div>
                        </MessageContent>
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
                        isStreaming={item.isStreaming ?? false}
                        key={item.key}
                      >
                        <ReasoningTrigger />
                        <ReasoningContent>
                          {item.thought.content}
                        </ReasoningContent>
                      </Reasoning>
                    )
                  }

                  if (item.kind === 'reasoning-group') {
                    return (
                      <Reasoning
                        defaultOpen
                        duration={getReasoningGroupDuration(item.items)}
                        isStreaming={item.isStreaming}
                        key={item.key}
                      >
                        <ReasoningTrigger />
                        <ReasoningContent>
                          <div className='flex min-w-0 flex-col gap-1.5'>
                            {item.items.map((entry) => {
                              if (entry.kind === 'thought') {
                                return (
                                  <Response
                                    className='grid max-w-full min-w-0 gap-1.5 [overflow-wrap:anywhere] break-words [&_code]:break-all [&_code]:whitespace-pre-wrap [&_li]:my-0.5 [&_ol]:my-1.5 [&_p]:my-1.5 [&_p]:leading-5 [&_pre]:max-w-full [&_pre]:overflow-x-auto [&_pre]:break-words [&_pre]:whitespace-pre-wrap [&_ul]:my-1.5'
                                    final={!entry.isStreaming}
                                    key={`thought-${entry.thought.id}`}
                                    parserId='new-api-reasoning'
                                  >
                                    {entry.thought.content}
                                  </Response>
                                )
                              }
                              if (entry.kind === 'tool-group') {
                                return (
                                  <div
                                    className='my-1.5'
                                    key={`tools-${entry.events.map((event) => event.id).join('-')}`}
                                  >
                                    <PlaygroundToolsSummary
                                      events={entry.events}
                                    />
                                  </div>
                                )
                              }
                              return (
                                <div
                                  aria-live='polite'
                                  key={`tool-${entry.event.id}`}
                                >
                                  <PlaygroundToolRunning event={entry.event} />
                                </div>
                              )
                            })}
                          </div>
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
                      <div aria-live='polite' key={item.key}>
                        <PlaygroundToolRunning event={item.event} />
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
