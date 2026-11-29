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
import { Download, FileText, Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { api } from '@/lib/api'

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
  inline_allowed?: boolean
}

export function LogPayloadSection(props: {
  logId: number
  requestId?: string
  enabled: boolean
}) {
  const { t } = useTranslation()

  const payloadQuery = useQuery({
    queryKey: ['usage-log-payload', props.logId],
    queryFn: async () => {
      const res = await api.get<{
        success: boolean
        data?: LogPayloadResponse
      }>(`/api/log/${props.logId}/payload`, {
        skipErrorHandler: true,
      })
      return res.data?.data ?? { available: false }
    },
    enabled: props.enabled && props.logId > 0 && Boolean(props.requestId),
    staleTime: 60_000,
    retry: false,
  })

  const handleDownload = async (format: 'txt' | 'log' | 'json') => {
    try {
      const res = await api.get(`/api/log/${props.logId}/payload/download`, {
        params: { format },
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

  if (!props.requestId) return null

  if (payloadQuery.isLoading) {
    return (
      <div className='text-muted-foreground flex items-center gap-2 text-xs'>
        <Loader2 className='h-3.5 w-3.5 animate-spin' />
        <span>{t('Loading prompt & response payload...')}</span>
      </div>
    )
  }

  const data = payloadQuery.data
  if (!data?.available) return null

  const paramEntries = Object.entries(data.parameters ?? {}).filter(
    ([, v]) => v !== undefined && v !== null
  )

  return (
    <div className='min-w-0 space-y-2'>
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

      <div className='bg-muted/30 space-y-2.5 rounded-md border p-2.5 text-xs'>
        {paramEntries.length > 0 && (
          <div className='flex flex-wrap gap-1.5'>
            {paramEntries.map(([k, v]) => (
              <Badge key={k} variant='secondary' className='font-mono text-[10px]'>
                {k}: {typeof v === 'object' ? JSON.stringify(v) : String(v)}
              </Badge>
            ))}
          </div>
        )}

        {data.inline_allowed ? (
          <div className='space-y-2.5'>
            {data.system_prompt && (
              <div className='space-y-1'>
                <div className='text-muted-foreground text-[11px] font-semibold'>
                  {t('System Prompt')}
                </div>
                <pre className='bg-background max-h-40 overflow-y-auto rounded border p-2 font-mono text-[11px] leading-relaxed whitespace-pre-wrap break-words'>
                  {data.system_prompt}
                </pre>
              </div>
            )}

            {data.messages && data.messages.length > 0 ? (
              <div className='space-y-1.5'>
                <div className='text-muted-foreground text-[11px] font-semibold'>
                  {t('Messages')} ({data.messages.length})
                </div>
                <div className='max-h-64 space-y-1.5 overflow-y-auto'>
                  {data.messages.map((m, i) => (
                    <div key={i} className='bg-background rounded border p-2'>
                      <div className='text-muted-foreground mb-0.5 font-mono text-[10px] font-semibold uppercase'>
                        {m.role}
                      </div>
                      <pre className='font-mono text-[11px] leading-relaxed whitespace-pre-wrap break-words'>
                        {m.content}
                      </pre>
                    </div>
                  ))}
                </div>
              </div>
            ) : data.prompt ? (
              <div className='space-y-1'>
                <div className='text-muted-foreground text-[11px] font-semibold'>
                  {t('Prompt')}
                </div>
                <pre className='bg-background max-h-48 overflow-y-auto rounded border p-2 font-mono text-[11px] leading-relaxed whitespace-pre-wrap break-words'>
                  {data.prompt}
                </pre>
              </div>
            ) : null}

            {data.reasoning && (
              <div className='space-y-1'>
                <div className='text-muted-foreground text-[11px] font-semibold'>
                  {t('Reasoning')}
                </div>
                <pre className='bg-background max-h-40 overflow-y-auto rounded border p-2 font-mono text-[11px] leading-relaxed whitespace-pre-wrap break-words'>
                  {data.reasoning}
                </pre>
              </div>
            )}

            {data.response && (
              <div className='space-y-1'>
                <div className='text-muted-foreground text-[11px] font-semibold'>
                  {t('Response')}
                </div>
                <pre className='bg-background max-h-64 overflow-y-auto rounded border p-2 font-mono text-[11px] leading-relaxed whitespace-pre-wrap break-words'>
                  {data.response}
                </pre>
              </div>
            )}
          </div>
        ) : (
          <div className='space-y-2'>
            <p className='text-muted-foreground text-xs'>
              {t(
                'This request/response payload is large ({{chars}} characters, {{lines}} lines). Download it as .txt, .log, or .json above to inspect the full transcript.',
                {
                  chars: (data.total_chars ?? 0).toLocaleString(),
                  lines: (data.total_lines ?? 0).toLocaleString(),
                }
              )}
            </p>
            {data.preview && (
              <pre className='bg-background max-h-40 overflow-y-auto rounded border p-2 font-mono text-[11px] leading-relaxed whitespace-pre-wrap break-words'>
                {data.preview}
              </pre>
            )}
          </div>
        )}
      </div>
    </div>
  )
}
