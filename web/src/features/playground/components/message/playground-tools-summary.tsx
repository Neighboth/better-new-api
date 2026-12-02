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
import {
  AiImageIcon,
  ArrowDown01Icon,
  BrainIcon,
  Search01Icon,
  ToolsIcon,
  Video01Icon,
} from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { cn } from '@/lib/utils'

import { getToolLabelKey } from '../../constants'
import type { ToolEvent } from '../../types'

const TOOL_ICONS = {
  generate_image: AiImageIcon,
  generate_video: Video01Icon,
  web_search: Search01Icon,
  think: BrainIcon,
} as const

const MAX_DISPLAY_CHARS = 6000

function ToolEventIcon({ name }: { name: string }) {
  const icon =
    TOOL_ICONS[name as keyof typeof TOOL_ICONS] ?? (ToolsIcon as never)
  return <HugeiconsIcon aria-hidden='true' icon={icon} size={14} />
}

function formatDuration(event: ToolEvent): string | null {
  if (!event.startedAt || !event.completedAt) {
    return null
  }
  const seconds = (event.completedAt - event.startedAt) / 1000
  return `${seconds.toFixed(1)}s`
}

function truncate(value: string): string {
  if (value.length <= MAX_DISPLAY_CHARS) return value
  return `${value.slice(0, MAX_DISPLAY_CHARS)}\n… (${value.length - MAX_DISPLAY_CHARS} more characters)`
}

function parseArguments(event: ToolEvent): Record<string, unknown> | null {
  if (!event.arguments) return null
  try {
    const parsed = JSON.parse(event.arguments)
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed)
      ? (parsed as Record<string, unknown>)
      : null
  } catch {
    return null
  }
}

function stringArg(
  args: Record<string, unknown> | null,
  key: string
): string | null {
  const value = args?.[key]
  return typeof value === 'string' && value.trim() ? value : null
}

/** The exact command/source the model asked the tool to run. */
function getToolCommand(event: ToolEvent): string | null {
  const args = parseArguments(event)
  if (event.name === 'execute_code') {
    return stringArg(args, 'code') ?? stringArg(args, 'command')
  }
  return (
    stringArg(args, 'command') ??
    stringArg(args, 'query') ??
    stringArg(args, 'url') ??
    stringArg(args, 'path') ??
    stringArg(args, 'prompt') ??
    stringArg(args, 'title') ??
    event.summary ??
    null
  )
}

type ParsedToolResult = {
  stdout?: string
  stderr?: string
  exitCode?: number
  text?: string
}

function parseToolResult(event: ToolEvent): ParsedToolResult {
  if (!event.result) return {}
  try {
    const parsed = JSON.parse(event.result) as unknown
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      const record = parsed as Record<string, unknown>
      const stdout =
        typeof record.stdout === 'string' ? record.stdout : undefined
      const stderr =
        typeof record.stderr === 'string' ? record.stderr : undefined
      if (stdout !== undefined || stderr !== undefined) {
        return {
          stdout,
          stderr,
          exitCode:
            typeof record.exit_code === 'number'
              ? record.exit_code
              : undefined,
        }
      }
      return { text: JSON.stringify(record, null, 2) }
    }
    return { text: String(parsed) }
  } catch {
    return { text: event.result }
  }
}

function OutputBlock({
  label,
  value,
  tone = 'default',
}: {
  label?: string
  value: string
  tone?: 'default' | 'error'
}) {
  if (!value.trim()) return null
  return (
    <div className='space-y-1'>
      {label && (
        <p className='text-muted-foreground text-[10px] font-medium tracking-wide uppercase'>
          {label}
        </p>
      )}
      <pre
        className={cn(
          'bg-muted/40 max-h-56 overflow-auto rounded-md px-2.5 py-2 font-mono text-[11px] leading-5 whitespace-pre-wrap break-words',
          tone === 'error' ? 'text-destructive' : 'text-foreground/90'
        )}
      >
        {truncate(value)}
      </pre>
    </div>
  )
}

type PlaygroundToolsSummaryProps = {
  events: ToolEvent[]
}

/**
 * Compact "Used N tools" disclosure. Expanding an entry shows the exact
 * command/source the model ran and the output it received, instead of only a
 * generic "tool used" row.
 */
export function PlaygroundToolsSummary(props: PlaygroundToolsSummaryProps) {
  const { t } = useTranslation()
  const finished = props.events.filter((event) => event.status !== 'running')

  if (finished.length === 0) {
    return null
  }

  return (
    <Collapsible className='not-prose text-primary mb-2 text-xs'>
      <CollapsibleTrigger className='text-muted-foreground hover:text-foreground flex items-center gap-2'>
        <p className='font-medium'>
          {t('Used {{count}} tools', { count: finished.length })}
        </p>
        <HugeiconsIcon aria-hidden='true' icon={ArrowDown01Icon} size={14} />
      </CollapsibleTrigger>
      <CollapsibleContent className='mt-2 flex flex-col gap-2'>
        {finished.map((event) => {
          const duration = formatDuration(event)
          const command = getToolCommand(event)
          const output = parseToolResult(event)
          return (
            <div
              className='border-border/60 flex flex-col gap-1.5 rounded-md border px-2.5 py-2'
              key={event.id}
            >
              <div className='flex items-center gap-2'>
                <ToolEventIcon name={event.name} />
                <span className='font-medium'>
                  {t(getToolLabelKey(event.name))}
                </span>
                <span
                  className={cn(
                    'text-[11px]',
                    event.status === 'error'
                      ? 'text-destructive'
                      : 'text-muted-foreground'
                  )}
                >
                  {event.status === 'error' ? t('Error') : t('Completed')}
                </span>
                {duration && (
                  <span className='text-muted-foreground ml-auto text-[11px]'>
                    {duration}
                  </span>
                )}
              </div>
              {command && event.name !== 'think' && (
                <OutputBlock
                  label={
                    event.name === 'execute_code' ? t('Command') : undefined
                  }
                  value={command}
                />
              )}
              {output.stdout !== undefined && (
                <OutputBlock label={t('Output')} value={output.stdout} />
              )}
              {output.stderr !== undefined && (
                <OutputBlock
                  label={t('Errors')}
                  tone='error'
                  value={output.stderr}
                />
              )}
              {output.text && !output.stdout && !output.stderr && (
                <OutputBlock value={output.text} />
              )}
              {event.error && (
                <p className='text-destructive wrap-break-word'>
                  {t(event.error)}
                </p>
              )}
            </div>
          )
        })}
      </CollapsibleContent>
    </Collapsible>
  )
}

/**
 * Inline indicator shown while a tool is executing. It keeps the command
 * visible so the user can see what is running instead of a bare spinner.
 */
export function PlaygroundToolRunning({ event }: { event: ToolEvent }) {
  const { t } = useTranslation()
  const command = getToolCommand(event)
  return (
    <div className='border-border/60 bg-muted/20 my-1.5 flex flex-col gap-1.5 rounded-xl border px-3 py-2 text-xs'>
      <div className='text-muted-foreground flex items-center gap-2'>
        <Loader2 className='h-3.5 w-3.5 shrink-0 animate-spin' />
        <span>
          {t('Using {{tool}}…', {
            tool: t(getToolLabelKey(event.name)),
          })}
        </span>
      </div>
      {command && (
        <pre className='bg-muted/40 max-h-32 overflow-auto rounded-md px-2.5 py-1.5 font-mono text-[11px] leading-5 whitespace-pre-wrap break-words'>
          {truncate(command)}
        </pre>
      )}
    </div>
  )
}
