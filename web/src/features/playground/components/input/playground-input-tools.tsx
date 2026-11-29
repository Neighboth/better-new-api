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
import { BrainIcon, GlobeIcon, Trash2Icon } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  PromptInputButton,
  PromptInputTools,
} from '@/components/ai-elements/prompt-input'
import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { Switch } from '@/components/ui/switch'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'

import type {
  ParameterEnabled,
  PlaygroundConfig,
  ThinkingLevel,
} from '../../types'
import { PlaygroundAttachmentMenu } from './playground-attachment-menu'
import { PlaygroundParameterPanel } from './playground-parameter-panel'

const REASONING_EFFORT_OPTIONS: Array<{
  id: ThinkingLevel
  labelKey: string
}> = [
  { id: 'lite', labelKey: 'Minimal' },
  { id: 'low', labelKey: 'Low' },
  { id: 'medium', labelKey: 'Medium' },
  { id: 'high', labelKey: 'High' },
  { id: 'ultra', labelKey: 'Ultra' },
]

type PlaygroundInputToolsProps = {
  config: PlaygroundConfig
  disabled?: boolean
  hasMessages?: boolean
  onConfigChange: <K extends keyof PlaygroundConfig>(
    key: K,
    value: PlaygroundConfig[K]
  ) => void
  onAppendText: (snippet: string) => void
  onNewChat?: () => void
  onParameterEnabledChange: (
    key: keyof ParameterEnabled,
    value: boolean
  ) => void
  parameterEnabled: ParameterEnabled
  webSearchAvailable?: boolean
  webSearchEnabled?: boolean
  onWebSearchToggle?: (enabled: boolean) => void
  thinkingEnabled: boolean
  thinkingLevel: ThinkingLevel
  onThinkingChange: (
    patch: Partial<{ enabled: boolean; level: ThinkingLevel }>
  ) => void
}

export function PlaygroundInputTools(props: PlaygroundInputToolsProps) {
  const { t } = useTranslation()
  const [confirmClearOpen, setConfirmClearOpen] = useState(false)

  return (
    <>
      <PromptInputTools className='bg-background/70 border-border/60 rounded-lg border p-1 shadow-xs'>
        <PlaygroundAttachmentMenu
          disabled={props.disabled}
          onAppendText={props.onAppendText}
        />

        {props.webSearchAvailable && (
          <Tooltip>
            <TooltipTrigger
              render={
                <PromptInputButton
                  aria-label={t('Web search')}
                  aria-pressed={Boolean(props.webSearchEnabled)}
                  className={cn(
                    'font-medium transition-colors',
                    props.webSearchEnabled
                      ? 'bg-primary/15 text-primary hover:bg-primary/20'
                      : 'text-muted-foreground hover:text-foreground hover:bg-muted/70'
                  )}
                  disabled={props.disabled}
                  onClick={() =>
                    props.onWebSearchToggle?.(!props.webSearchEnabled)
                  }
                  variant='ghost'
                >
                  <GlobeIcon size={16} />
                </PromptInputButton>
              }
            />
            <TooltipContent>
              <p>
                {props.webSearchEnabled
                  ? t('Web search: On')
                  : t('Web search: Off')}
              </p>
            </TooltipContent>
          </Tooltip>
        )}

        <PlaygroundParameterPanel
          config={props.config}
          disabled={props.disabled}
          onConfigChange={props.onConfigChange}
          onParameterEnabledChange={props.onParameterEnabledChange}
          parameterEnabled={props.parameterEnabled}
        />

        {/* Reasoning / Thinking Effort Popover (to the left of Trash) */}
        <Popover>
          <Tooltip>
            <TooltipTrigger
              render={
                <PopoverTrigger
                  render={
                    <PromptInputButton
                      aria-label={t('Reasoning Effort')}
                      aria-pressed={props.thinkingEnabled}
                      className={cn(
                        'font-medium transition-colors',
                        props.thinkingEnabled
                          ? 'bg-primary/15 text-primary hover:bg-primary/20'
                          : 'text-muted-foreground hover:text-foreground hover:bg-muted/70'
                      )}
                      disabled={props.disabled}
                      variant='ghost'
                    >
                      <BrainIcon size={16} />
                    </PromptInputButton>
                  }
                />
              }
            />
            <TooltipContent>
              <p>
                {props.thinkingEnabled
                  ? `${t('Reasoning')}: ${t(
                      REASONING_EFFORT_OPTIONS.find(
                        (o) => o.id === props.thinkingLevel
                      )?.labelKey ?? 'Medium'
                    )}`
                  : t('Reasoning: Off')}
              </p>
            </TooltipContent>
          </Tooltip>
          <PopoverContent
            align='start'
            className='w-64 space-y-3 p-3'
            side='top'
            sideOffset={8}
          >
            <div className='flex items-center justify-between gap-2'>
              <div className='space-y-0.5'>
                <div className='text-sm font-semibold'>{t('Reasoning')}</div>
                <p className='text-muted-foreground text-xs'>
                  {t('Enable step-by-step thinking and set effort level.')}
                </p>
              </div>
              <Switch
                checked={props.thinkingEnabled}
                disabled={props.disabled}
                onCheckedChange={(checked) =>
                  props.onThinkingChange({ enabled: checked })
                }
                size='sm'
              />
            </div>

            <div className='space-y-1.5'>
              <div className='text-muted-foreground text-[11px] font-medium'>
                {t('Reasoning Effort')}
              </div>
              <div className='grid grid-cols-3 gap-1.5'>
                {REASONING_EFFORT_OPTIONS.map((opt) => {
                  const active =
                    props.thinkingEnabled && props.thinkingLevel === opt.id
                  return (
                    <button
                      key={opt.id}
                      type='button'
                      disabled={props.disabled}
                      onClick={() =>
                        props.onThinkingChange({
                          enabled: true,
                          level: opt.id,
                        })
                      }
                      className={cn(
                        'rounded-md border px-2 py-1.5 text-xs font-medium transition-colors',
                        active
                          ? 'border-primary bg-primary/10 text-primary'
                          : 'border-border/70 text-muted-foreground hover:bg-muted/60 hover:text-foreground'
                      )}
                    >
                      {t(opt.labelKey)}
                    </button>
                  )
                })}
              </div>
            </div>
          </PopoverContent>
        </Popover>

        {/* Clear Chat (Trash icon with confirmation popup) */}
        <Tooltip>
          <TooltipTrigger
            render={
              <PromptInputButton
                aria-label={t('Clear conversation')}
                className='text-muted-foreground hover:text-destructive hover:bg-destructive/10 font-medium'
                disabled={props.disabled || !props.onNewChat || !props.hasMessages}
                onClick={() => setConfirmClearOpen(true)}
                variant='ghost'
              >
                <Trash2Icon size={16} />
              </PromptInputButton>
            }
          />
          <TooltipContent>
            <p>{t('Clear conversation')}</p>
          </TooltipContent>
        </Tooltip>
      </PromptInputTools>

      <ConfirmDialog
        open={confirmClearOpen}
        onOpenChange={setConfirmClearOpen}
        title={t('Clear conversation?')}
        desc={t(
          'Are you sure you want to delete all messages in this conversation? This action cannot be undone.'
        )}
        confirmText={t('Clear')}
        destructive
        handleConfirm={() => {
          setConfirmClearOpen(false)
          props.onNewChat?.()
        }}
      />
    </>
  )
}
