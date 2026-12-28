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
  BookOpenTextIcon,
  BrainIcon,
  DownloadIcon,
  GlobeIcon,
  ImageIcon,
  LayersIcon,
  PlusIcon,
  SlidersHorizontalIcon,
  TerminalIcon,
  Trash2Icon,
  VideoIcon,
  WrenchIcon,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  PromptInputButton,
  PromptInputTools,
} from '@/components/ai-elements/prompt-input'
import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  ReasoningEffortSlider,
  normalizeReasoningSliderLevel,
  type ReasoningSliderLevel,
} from '@/components/reasoning-effort-slider'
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
  AlwaysOnToolId,
  MessageAttachment,
  ParameterEnabled,
  PlaygroundConfig,
  PlaygroundToolsEnabled,
  ThinkingLevel,
  UploadedDocumentAttachment,
} from '../../types'
import { PlaygroundAttachmentMenu } from './playground-attachment-menu'
import { PlaygroundParameterPanel } from './playground-parameter-panel'

type PlaygroundInputToolsProps = {
  config: PlaygroundConfig
  chatUUID?: string
  disabled?: boolean
  hasMessages?: boolean
  onConfigChange: <K extends keyof PlaygroundConfig>(
    key: K,
    value: PlaygroundConfig[K]
  ) => void
  onAddDocuments: (docs: UploadedDocumentAttachment[]) => void
  onAddExtractedImages?: (images: MessageAttachment[]) => void
  onUploadingChange?: (uploading: boolean) => void
  onNewChat?: () => void
  onParameterEnabledChange: (
    key: keyof ParameterEnabled,
    value: boolean
  ) => void
  parameterEnabled: ParameterEnabled
  toolsAvailable: Record<AlwaysOnToolId, boolean>
  toolsEnabled: PlaygroundToolsEnabled
  onToggleTool: (tool: AlwaysOnToolId, enabled: boolean) => void
  thinkingEnabled: boolean
  thinkingLevel: ThinkingLevel
  onThinkingChange: (
    patch: Partial<{ enabled: boolean; level: ThinkingLevel }>
  ) => void
}

const TOOL_ITEMS: Array<{
  id: AlwaysOnToolId
  labelKey: string
  descKey: string
  icon: React.ComponentType<{ className?: string }>
}> = [
  {
    id: 'web_search',
    labelKey: 'Web search',
    descKey: 'Search the live web for fresh facts and links',
    icon: GlobeIcon,
  },
  {
    id: 'fetch_webpage',
    labelKey: 'Web scraper',
    descKey:
      'Read a public page as Markdown with the built-in reader library',
    icon: BookOpenTextIcon,
  },
  {
    id: 'execute_code',
    labelKey: 'Code execution',
    descKey:
      'Run JS, TS, Python, PHP, Go, Ruby, Lua, SQL, shell, or WASM in sandbox (with built-in webread library)',
    icon: TerminalIcon,
  },
  {
    id: 'artifacts',
    labelKey: 'Artifacts workspace',
    descKey: 'Build live interactive previews, apps, and diagrams',
    icon: LayersIcon,
  },
  {
    id: 'create_download_file',
    labelKey: 'Downloadable files',
    descKey: 'Generate downloadable files and ZIP archives in chat',
    icon: DownloadIcon,
  },
  {
    id: 'generate_image',
    labelKey: 'Image generation',
    descKey: 'Generate images inline inside chat',
    icon: ImageIcon,
  },
  {
    id: 'generate_video',
    labelKey: 'Video generation',
    descKey: 'Render short video clips inline inside chat',
    icon: VideoIcon,
  },
]

export function PlaygroundInputTools(props: PlaygroundInputToolsProps) {
  const { t } = useTranslation()
  const [confirmClearOpen, setConfirmClearOpen] = useState(false)
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false)
  const [mobileSubPanel, setMobileSubPanel] = useState<
    null | 'tools' | 'reasoning'
  >(null)

  const sliderValue: ReasoningSliderLevel = normalizeReasoningSliderLevel(
    props.thinkingEnabled,
    props.thinkingLevel
  )

  const handleReasoningSliderChange = (next: ReasoningSliderLevel) => {
    if (next === 'off') {
      props.onThinkingChange({ enabled: false })
    } else {
      props.onThinkingChange({ enabled: true, level: next })
    }
  }

  const availableTools = TOOL_ITEMS.filter(
    (item) => props.toolsAvailable[item.id]
  )
  const activeToolCount = availableTools.filter(
    (item) => props.toolsEnabled[item.id]
  ).length
  const activeParamCount = Object.values(props.parameterEnabled).filter(
    Boolean
  ).length
  const mobileBadgeCount =
    activeToolCount + (sliderValue !== 'off' ? 1 : 0) + (activeParamCount > 0 ? 1 : 0)

  const renderToolsSwitchList = () => (
    <div className='space-y-1.5'>
      {availableTools.map((item) => {
        const Icon = item.icon
        const checked = Boolean(props.toolsEnabled[item.id])
        return (
          <div
            key={item.id}
            className='hover:bg-muted/50 flex items-center justify-between gap-2.5 rounded-lg px-2 py-1.5 transition-colors'
          >
            <div className='flex min-w-0 items-start gap-2.5'>
              <Icon className='text-muted-foreground mt-0.5 size-4 shrink-0' />
              <div className='min-w-0'>
                <div className='truncate text-xs font-medium'>
                  {t(item.labelKey)}
                </div>
                <div className='text-muted-foreground line-clamp-1 text-[11px]'>
                  {t(item.descKey)}
                </div>
              </div>
            </div>
            <Switch
              checked={checked}
              disabled={props.disabled}
              onCheckedChange={(val) => props.onToggleTool(item.id, val)}
              size='sm'
            />
          </div>
        )
      })}
    </div>
  )

  return (
    <>
      {/* Mobile (< sm): single '+' button revealing all composer tools in a clean menu */}
      <div className='sm:hidden'>
        <Popover
          open={mobileMenuOpen}
          onOpenChange={(next) => {
            setMobileMenuOpen(next)
            if (!next) setMobileSubPanel(null)
          }}
        >
          <PopoverTrigger
            render={
              <PromptInputButton
                aria-label={t('More tools')}
                className='bg-muted/40 border-border/60 text-foreground hover:bg-muted/70 relative size-9 shrink-0 rounded-xl border p-0'
                disabled={props.disabled}
                variant='ghost'
              >
                <PlusIcon size={17} />
                {mobileBadgeCount > 0 && (
                  <span className='bg-primary text-primary-foreground -top-1 -right-1 absolute flex size-4 items-center justify-center rounded-full text-[9px] font-bold'>
                    {mobileBadgeCount}
                  </span>
                )}
              </PromptInputButton>
            }
          />
          <PopoverContent
            align='start'
            className='w-[min(20rem,calc(100vw-1.5rem))] space-y-2.5 p-2.5'
            side='top'
            sideOffset={8}
          >
            <div className='bg-muted/40 border-border/60 flex items-center justify-between gap-1 rounded-xl border p-1'>
              <PlaygroundAttachmentMenu
                chatUUID={props.chatUUID}
                disabled={props.disabled}
                onAddDocuments={props.onAddDocuments}
                onAddExtractedImages={props.onAddExtractedImages}
                onUploadingChange={props.onUploadingChange}
              />

              {availableTools.length > 0 && (
                <PromptInputButton
                  aria-label={t('Tools')}
                  className={cn(
                    'relative shrink-0 font-medium transition-colors',
                    mobileSubPanel === 'tools'
                      ? 'bg-background text-foreground shadow-xs'
                      : 'text-muted-foreground hover:text-foreground hover:bg-muted/70'
                  )}
                  disabled={props.disabled}
                  onClick={() =>
                    setMobileSubPanel((prev) =>
                      prev === 'tools' ? null : 'tools'
                    )
                  }
                  variant='ghost'
                >
                  <WrenchIcon size={16} />
                  {activeToolCount > 0 && (
                    <span className='bg-primary text-primary-foreground -top-0.5 -right-0.5 absolute flex size-4 items-center justify-center rounded-full text-[10px] font-bold'>
                      {activeToolCount}
                    </span>
                  )}
                </PromptInputButton>
              )}

              <PlaygroundParameterPanel
                config={props.config}
                disabled={props.disabled}
                onConfigChange={props.onConfigChange}
                onParameterEnabledChange={props.onParameterEnabledChange}
                parameterEnabled={props.parameterEnabled}
              />

              <PromptInputButton
                aria-label={t('Reasoning Effort')}
                aria-pressed={sliderValue !== 'off'}
                className={cn(
                  'shrink-0 font-medium transition-colors',
                  mobileSubPanel === 'reasoning'
                    ? 'bg-background text-foreground shadow-xs'
                    : sliderValue !== 'off'
                      ? 'text-foreground hover:bg-muted/70'
                      : 'text-muted-foreground hover:text-foreground hover:bg-muted/70'
                )}
                disabled={props.disabled}
                onClick={() =>
                  setMobileSubPanel((prev) =>
                    prev === 'reasoning' ? null : 'reasoning'
                  )
                }
                variant='ghost'
              >
                <BrainIcon size={16} />
              </PromptInputButton>

              <PromptInputButton
                aria-label={t('Clear conversation')}
                className='text-muted-foreground hover:text-destructive hover:bg-destructive/10 shrink-0 font-medium'
                disabled={
                  props.disabled || !props.onNewChat || !props.hasMessages
                }
                onClick={() => {
                  setMobileMenuOpen(false)
                  setConfirmClearOpen(true)
                }}
                variant='ghost'
              >
                <Trash2Icon size={16} />
              </PromptInputButton>
            </div>

            {mobileSubPanel === 'tools' && availableTools.length > 0 && (
              <div className='space-y-2 border-t pt-2'>
                <div className='flex items-center justify-between px-1'>
                  <span className='text-xs font-semibold'>
                    {t('Playground Tools')}
                  </span>
                  <span className='text-muted-foreground text-[11px]'>
                    {activeToolCount}/{availableTools.length}
                  </span>
                </div>
                {renderToolsSwitchList()}
              </div>
            )}

            {mobileSubPanel === 'reasoning' && (
              <div className='border-t pt-2.5 px-1'>
                <ReasoningEffortSlider
                  value={sliderValue}
                  onChange={handleReasoningSliderChange}
                  disabled={props.disabled}
                />
              </div>
            )}

            {!mobileSubPanel && (
              <div className='text-muted-foreground flex items-center justify-between px-1 text-[11px]'>
                <span className='flex items-center gap-1'>
                  <SlidersHorizontalIcon className='size-3' />
                  {t('Tap an icon above to attach files, toggle tools, or adjust settings.')}
                </span>
              </div>
            )}
          </PopoverContent>
        </Popover>
      </div>

      {/* Desktop (>= sm): full inline horizontal toolbar */}
      <PromptInputTools className='bg-muted/40 border-border/60 hidden shrink-0 flex-nowrap items-center gap-0.5 rounded-xl border p-1 sm:flex'>
        <PlaygroundAttachmentMenu
          chatUUID={props.chatUUID}
          disabled={props.disabled}
          onAddDocuments={props.onAddDocuments}
          onAddExtractedImages={props.onAddExtractedImages}
          onUploadingChange={props.onUploadingChange}
        />

        {/* Single Unified Tools Popover */}
        {availableTools.length > 0 && (
          <Popover>
            <Tooltip>
              <TooltipTrigger
                render={
                  <PopoverTrigger
                    render={
                      <PromptInputButton
                        aria-label={t('Tools')}
                        className='text-muted-foreground hover:text-foreground hover:bg-muted/70 relative shrink-0 font-medium transition-colors'
                        disabled={props.disabled}
                        variant='ghost'
                      >
                        <WrenchIcon size={16} />
                        {activeToolCount > 0 && (
                          <span className='bg-primary text-primary-foreground -top-0.5 -right-0.5 absolute flex size-4 items-center justify-center rounded-full text-[10px] font-bold'>
                            {activeToolCount}
                          </span>
                        )}
                      </PromptInputButton>
                    }
                  />
                }
              />
              <TooltipContent>
                <p>
                  {t('Tools')} ({activeToolCount}/{availableTools.length})
                </p>
              </TooltipContent>
            </Tooltip>
            <PopoverContent
              align='start'
              className='w-76 space-y-2 p-3'
              side='top'
              sideOffset={8}
            >
              <div className='border-b pb-2'>
                <div className='text-sm font-semibold'>
                  {t('Playground Tools')}
                </div>
                <p className='text-muted-foreground text-xs'>
                  {t('Enable or disable tools sent to the model for this chat.')}
                </p>
              </div>
              <div className='space-y-1.5'>
                {availableTools.map((item) => {
                  const Icon = item.icon
                  const checked = Boolean(props.toolsEnabled[item.id])
                  return (
                    <div
                      key={item.id}
                      className='hover:bg-muted/50 flex items-center justify-between gap-2.5 rounded-lg px-2 py-1.5 transition-colors'
                    >
                      <div className='flex min-w-0 items-start gap-2.5'>
                        <Icon className='text-muted-foreground mt-0.5 size-4 shrink-0' />
                        <div className='min-w-0'>
                          <div className='truncate text-xs font-medium'>
                            {t(item.labelKey)}
                          </div>
                          <div className='text-muted-foreground line-clamp-1 text-[11px]'>
                            {t(item.descKey)}
                          </div>
                        </div>
                      </div>
                      <Switch
                        checked={checked}
                        disabled={props.disabled}
                        onCheckedChange={(val) =>
                          props.onToggleTool(item.id, val)
                        }
                        size='sm'
                      />
                    </div>
                  )
                })}
              </div>
            </PopoverContent>
          </Popover>
        )}

        <PlaygroundParameterPanel
          config={props.config}
          disabled={props.disabled}
          onConfigChange={props.onConfigChange}
          onParameterEnabledChange={props.onParameterEnabledChange}
          parameterEnabled={props.parameterEnabled}
        />

        {/* Linear Reasoning Effort Slider Popover */}
        <Popover>
          <Tooltip>
            <TooltipTrigger
              render={
                <PopoverTrigger
                  render={
                    <PromptInputButton
                      aria-label={t('Reasoning Effort')}
                      aria-pressed={sliderValue !== 'off'}
                      className={cn(
                        'shrink-0 font-medium transition-colors hover:bg-muted/70',
                        sliderValue !== 'off'
                          ? 'text-foreground'
                          : 'text-muted-foreground hover:text-foreground'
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
                {sliderValue === 'off'
                  ? t('Reasoning: Off')
                  : `${t('Reasoning')}: ${t(
                      sliderValue === 'low'
                        ? 'Low'
                        : sliderValue === 'high'
                          ? 'High'
                          : 'Medium'
                    )}`}
              </p>
            </TooltipContent>
          </Tooltip>
          <PopoverContent
            align='start'
            className='w-68 p-3.5'
            side='top'
            sideOffset={8}
          >
            <ReasoningEffortSlider
              value={sliderValue}
              onChange={handleReasoningSliderChange}
              disabled={props.disabled}
            />
          </PopoverContent>
        </Popover>

        {/* Clear / Permanently Delete Chat */}
        <Tooltip>
          <TooltipTrigger
            render={
              <PromptInputButton
                aria-label={t('Clear conversation')}
                className='text-muted-foreground hover:text-destructive hover:bg-destructive/10 shrink-0 font-medium'
                disabled={
                  props.disabled || !props.onNewChat || !props.hasMessages
                }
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
        title={t('Delete conversation?')}
        desc={t(
          'This will permanently delete this conversation, its artifacts, and its workspace files from your account. This action cannot be undone.'
        )}
        confirmText={t('Delete')}
        destructive
        handleConfirm={() => {
          setConfirmClearOpen(false)
          props.onNewChat?.()
        }}
      />
    </>
  )
}
