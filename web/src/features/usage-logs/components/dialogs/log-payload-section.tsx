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
import { useQuery } from '@tanstack/react-query'
import {
  AlertTriangle,
  Bot,
  Brain,
  Check,
  Copy,
  Download,
  FileText,
  Loader2,
  SlidersHorizontal,
  Terminal,
  User,
  Wrench,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { api } from '@/lib/api'

import { LogPayloadMediaList, type LogPayloadMedia } from './log-payload-media'
import { LogPayloadNotices } from './log-payload-notices'

interface LogPayloadResponse {
  available: boolean
  request_id?: string
  model?: string
  parameters?: Record<string, unknown>
  system_prompt?: string
  messages?: Array<{ role: string; content: string }>
  prompt?: string
  reasoning?: string
  response?: string
  preview?: string
  total_chars?: number
  total_lines?: number
  total_messages?: number
  status_code?: number
  inline_allowed?: boolean
  truncated?: boolean
  media?: LogPayloadMedia[]
  notices?: string[]
  capture_version?: number
  raw_request?: unknown
  tools?: unknown
}

const HIDDEN_MARKERS = /\[GİZLENDİ\]|\[hidden\]/g

// Payloads persist a language-neutral [hidden] marker for the gateway's private
// fallback prompt layer; older captures contain the legacy Turkish marker.
// Replace both with a label the reader's language understands.
function localizeHiddenMarkers(text: string, label: string): string {
  return text.replace(HIDDEN_MARKERS, label)
}

function CopyBoxButton({ text }: { text: string }) {
  const { t } = useTranslation()
  const { copyToClipboard } = useCopyToClipboard()
  const [copied, setCopied] = useState(false)

  return (
    <Button
      type='button'
      variant='ghost'
      size='icon'
      className='text-muted-foreground hover:text-foreground h-6 w-6 shrink-0'
      title={t('Copy')}
      onClick={() => {
        copyToClipboard(text)
        setCopied(true)
        setTimeout(() => setCopied(false), 1500)
      }}
    >
      {copied ? (
        <Check className='h-3 w-3 text-emerald-600' />
      ) : (
        <Copy className='h-3 w-3' />
      )}
    </Button>
  )
}

function getRoleMeta(role: string) {
  const r = (role || '').toLowerCase()
  if (r === 'system' || r === 'developer') {
    return {
      icon: Terminal,
      headerBg: 'bg-slate-100/80 dark:bg-slate-800/60',
      badgeClass:
        'border-slate-400/40 bg-slate-500/10 text-slate-700 dark:text-slate-300',
    }
  }
  if (r === 'user') {
    return {
      icon: User,
      headerBg: 'bg-blue-50/70 dark:bg-blue-950/30',
      badgeClass:
        'border-blue-500/30 bg-blue-500/10 text-blue-700 dark:text-blue-300',
    }
  }
  if (r === 'assistant') {
    return {
      icon: Bot,
      headerBg: 'bg-emerald-50/70 dark:bg-emerald-950/30',
      badgeClass:
        'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
    }
  }
  return {
    icon: Wrench,
    headerBg: 'bg-amber-50/70 dark:bg-amber-950/30',
    badgeClass:
      'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300',
  }
}

export function LogPayloadSection(props: {
  logId: number
  requestId?: string
  enabled: boolean
}) {
  const { t } = useTranslation()
  const hiddenLabel = `[${t('Redacted')}]`

  const payloadQuery = useQuery({
    queryKey: ['usage-log-payload', props.logId, props.requestId],
    queryFn: async ({ signal }) => {
      const res = await api.get<{
        success: boolean
        data?: LogPayloadResponse
      }>(`/api/log/${props.logId}/payload`, {
        params: props.requestId ? { request_id: props.requestId } : undefined,
        skipErrorHandler: true,
        signal,
        disableDuplicate: true,
      })
      return res.data?.data ?? { available: false }
    },
    enabled: props.enabled && (props.logId > 0 || Boolean(props.requestId)),
    staleTime: 60_000,
    retry: false,
  })

  const handleDownload = async (format: 'txt' | 'log' | 'json') => {
    try {
      // ClickHouse log rows expose no usable database id, so the request id
      // is the durable handle for locating the stored payload.
      const res = await api.get(`/api/log/${props.logId}/payload/download`, {
        params: {
          format,
          ...(props.requestId ? { request_id: props.requestId } : {}),
        },
        responseType: 'blob',
      })
      const blob = new Blob([res.data])
      const url = window.URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `log-${props.logId}.${format}`
      document.body.appendChild(a)
      a.click()
      document.body.removeChild(a)
      window.URL.revokeObjectURL(url)
    } catch {
      toast.error(t('Failed to download request payload'))
    }
  }

  if (!props.enabled) return null

  if (payloadQuery.isLoading) {
    return (
      <div className='text-muted-foreground flex items-center gap-2 text-xs'>
        <Loader2 className='h-3.5 w-3.5 animate-spin' />
        <span>{t('Loading prompt & response payload...')}</span>
      </div>
    )
  }

  const data = payloadQuery.data
  if (!data?.available) {
    return (
      <div className='text-muted-foreground rounded-md border border-dashed px-3 py-2 text-xs'>
        {t(
          'Prompt & response payload is not available for this log (not captured or expired).'
        )}
      </div>
    )
  }

  const paramEntries = Object.entries(data.parameters ?? {}).filter(
    ([, v]) => v !== undefined && v !== null
  )
  const responseStatusCode = data.status_code ?? 0
  // A failed request's payload often holds the upstream error envelope, not a
  // model answer. Label and paint it as an error so operators never read a
  // provider rejection or relay failure as an assistant response.
  const responseIsError =
    responseStatusCode >= 400 ||
    /^\[Error(?::|\])/.test((data.response ?? '').trimStart())

  return (
    <div className='min-w-0 space-y-3'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <Label className='flex items-center gap-1.5 text-xs font-semibold'>
          <FileText className='h-3.5 w-3.5' />
          {t('Prompt & Response')}
        </Label>
        <div className='flex flex-wrap items-center gap-1'>
          <Button
            size='sm'
            variant='outline'
            className='h-6 px-2 text-[11px]'
            onClick={() => void handleDownload('txt')}
          >
            <Download className='mr-1 h-3 w-3' />
            .txt
          </Button>
          <Button
            size='sm'
            variant='outline'
            className='h-6 px-2 text-[11px]'
            onClick={() => void handleDownload('log')}
          >
            <Download className='mr-1 h-3 w-3' />
            .log
          </Button>
          <Button
            size='sm'
            variant='outline'
            className='h-6 px-2 text-[11px]'
            onClick={() => void handleDownload('json')}
          >
            <Download className='mr-1 h-3 w-3' />
            .json
          </Button>
        </div>
      </div>

      {/* Request Parameters Card */}
      {paramEntries.length > 0 && (
        <div className='bg-card overflow-hidden rounded-lg border shadow-xs'>
          <div className='bg-muted/40 flex items-center justify-between border-b px-3 py-1.5'>
            <span className='text-foreground flex items-center gap-1.5 text-[11px] font-semibold'>
              <SlidersHorizontal className='text-muted-foreground h-3 w-3' />
              {t('Request Parameters')}
            </span>
          </div>
          <div className='flex flex-wrap gap-1.5 p-2.5'>
            {paramEntries.map(([k, v]) => (
              <Badge
                key={k}
                variant='secondary'
                className='font-mono text-[10px]'
              >
                {k}: {typeof v === 'object' ? JSON.stringify(v) : String(v)}
              </Badge>
            ))}
          </div>
        </div>
      )}

      <LogPayloadNotices
        notices={data.notices}
        captureVersion={data.capture_version}
        truncated={data.truncated}
      />

      <div className='space-y-2.5'>
        {/* System Prompt Box */}
        {data.system_prompt && (
          <div className='bg-card overflow-hidden rounded-lg border shadow-xs'>
            <div className='flex items-center justify-between border-b bg-slate-100/80 px-3 py-1.5 dark:bg-slate-800/60'>
              <span className='flex items-center gap-1.5 text-[11px] font-semibold'>
                <Terminal className='h-3 w-3' />
                {t('System Prompt')}
              </span>
              <CopyBoxButton
                text={localizeHiddenMarkers(data.system_prompt, hiddenLabel)}
              />
            </div>
            <pre className='max-h-44 overflow-y-auto p-3 font-mono text-[11px] leading-relaxed break-words whitespace-pre-wrap'>
              {localizeHiddenMarkers(data.system_prompt, hiddenLabel)}
            </pre>
          </div>
        )}

        {/* Structured Message Boxes */}
        {(() => {
          const visibleMessages = data.messages ?? []
          if (visibleMessages.length > 0) {
            return (
              <div className='space-y-2'>
                <div className='text-muted-foreground text-[11px] font-semibold'>
                  {t('Messages')} (
                  {Math.max(
                    visibleMessages.length,
                    (data.total_messages ?? visibleMessages.length) -
                      ((data.messages?.length ?? 0) - visibleMessages.length)
                  )}
                  )
                </div>
                <div className='max-h-72 space-y-2 overflow-y-auto pr-0.5'>
                  {visibleMessages.map((m, index) => {
                    const meta = getRoleMeta(m.role)
                    const RoleIcon = meta.icon
                    return (
                      <div
                        // Retained payload messages are immutable and have no provider ID;
                        // their position in the supplied history is the stable identity.
                        // eslint-disable-next-line react/no-array-index-key
                        key={index}
                        className='bg-card overflow-hidden rounded-lg border shadow-xs'
                      >
                        <div
                          className={`flex items-center justify-between border-b px-3 py-1.5 ${meta.headerBg}`}
                        >
                          <Badge
                            variant='outline'
                            className={`gap-1 font-mono text-[10px] uppercase ${meta.badgeClass}`}
                          >
                            <RoleIcon className='h-3 w-3' />
                            {m.role}
                          </Badge>
                          <CopyBoxButton
                            text={localizeHiddenMarkers(m.content, hiddenLabel)}
                          />
                        </div>
                        <pre className='p-3 font-mono text-[11px] leading-relaxed break-words whitespace-pre-wrap'>
                          {localizeHiddenMarkers(m.content, hiddenLabel)}
                        </pre>
                      </div>
                    )
                  })}
                </div>
              </div>
            )
          }
          if (data.prompt) {
            return (
              <div className='bg-card overflow-hidden rounded-lg border shadow-xs'>
                <div className='flex items-center justify-between border-b bg-blue-50/70 px-3 py-1.5 dark:bg-blue-950/30'>
                  <span className='flex items-center gap-1.5 text-[11px] font-semibold'>
                    <User className='h-3 w-3' />
                    {t('Prompt')}
                  </span>
                  <CopyBoxButton
                    text={localizeHiddenMarkers(data.prompt, hiddenLabel)}
                  />
                </div>
                <pre className='max-h-48 overflow-y-auto p-3 font-mono text-[11px] leading-relaxed break-words whitespace-pre-wrap'>
                  {localizeHiddenMarkers(data.prompt, hiddenLabel)}
                </pre>
              </div>
            )
          }
          return null
        })()}

        <LogPayloadMediaList
          logId={props.logId}
          requestId={props.requestId}
          media={data.media}
          direction='request'
        />

        {data.raw_request != null && (
          <details className='bg-card rounded-lg border p-3 text-xs'>
            <summary className='cursor-pointer font-medium'>
              {t('Full retained request JSON')}
            </summary>
            <pre className='max-h-80 overflow-auto pt-2 font-mono text-[11px] break-words whitespace-pre-wrap'>
              {localizeHiddenMarkers(
                JSON.stringify(data.raw_request, null, 2),
                hiddenLabel
              )}
            </pre>
          </details>
        )}

        {/* Reasoning Box */}
        {data.reasoning && (
          <div className='bg-card overflow-hidden rounded-lg border shadow-xs'>
            <div className='flex items-center justify-between border-b bg-violet-50/70 px-3 py-1.5 dark:bg-violet-950/30'>
              <span className='flex items-center gap-1.5 text-[11px] font-semibold'>
                <Brain className='h-3 w-3' />
                {t('Reasoning')}
              </span>
              <CopyBoxButton
                text={localizeHiddenMarkers(data.reasoning, hiddenLabel)}
              />
            </div>
            <pre className='max-h-48 overflow-y-auto p-3 font-mono text-[11px] leading-relaxed break-words whitespace-pre-wrap'>
              {localizeHiddenMarkers(data.reasoning, hiddenLabel)}
            </pre>
          </div>
        )}

        {/* Response / Error Box */}
        {data.response && (
          <div
            className={`bg-card overflow-hidden rounded-lg border shadow-xs ${
              responseIsError ? 'border-destructive/40' : ''
            }`}
            data-response-kind={responseIsError ? 'error' : 'assistant'}
          >
            <div
              className={`flex items-center justify-between border-b px-3 py-1.5 ${
                responseIsError
                  ? 'bg-red-50/70 dark:bg-red-950/30'
                  : 'bg-emerald-50/70 dark:bg-emerald-950/30'
              }`}
            >
              <span
                className={`flex items-center gap-1.5 text-[11px] font-semibold ${
                  responseIsError ? 'text-red-700 dark:text-red-300' : ''
                }`}
              >
                {responseIsError ? (
                  <AlertTriangle className='h-3 w-3' />
                ) : (
                  <Bot className='h-3 w-3' />
                )}
                {responseIsError ? t('Error Response') : t('Response')}
                {responseIsError && responseStatusCode >= 400 && (
                  <span className='bg-destructive/10 rounded px-1.5 py-0.5 font-mono text-[10px]'>
                    HTTP {responseStatusCode}
                  </span>
                )}
              </span>
              <CopyBoxButton
                text={localizeHiddenMarkers(data.response, hiddenLabel)}
              />
            </div>
            <pre
              className={`max-h-60 overflow-y-auto p-3 font-mono text-[11px] leading-relaxed break-words whitespace-pre-wrap ${
                responseIsError ? 'text-red-700 dark:text-red-300' : ''
              }`}
            >
              {localizeHiddenMarkers(data.response, hiddenLabel)}
            </pre>
          </div>
        )}
        <LogPayloadMediaList
          logId={props.logId}
          requestId={props.requestId}
          media={data.media}
          direction='response'
        />
      </div>
    </div>
  )
}
