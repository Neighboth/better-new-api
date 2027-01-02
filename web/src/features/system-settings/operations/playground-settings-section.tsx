import {
  AlertTriangle,
  Bot,
  Braces,
  ChevronDown,
  ChevronUp,
  Film,
  HardDrive,
  Image as ImageIcon,
  LayoutList,
  MessageSquare,
  PlusIcon,
  ShieldCheck,
  Sparkles,
  Terminal,
  XIcon,
} from 'lucide-react'
import { nanoid } from 'nanoid'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { JsonCodeEditor } from '@/components/json-code-editor'
import { MultiSelect } from '@/components/multi-select'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ComboboxInput } from '@/components/ui/combobox-input'
import { IconBadge } from '@/components/ui/icon-badge'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { useSiteModelOptions } from '@/features/channels/hooks/use-site-model-options'
import { useStatus } from '@/hooks/use-status'

import {
  SettingsDescription,
  SettingsForm,
  SettingsFormGrid,
  SettingsSwitchContent,
  SettingsSwitchRow,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOptionsBulk } from '../hooks/use-update-option'
import { sandboxUnitBytes, type SandboxBandwidthUnit } from '../types'
import {
  CustomMediaControls,
  type EditableStudioControl,
} from './custom-media-controls'
import { PlaygroundJsonGuide } from './playground-json-guide'
import { SandboxIPPoolDialog } from './sandbox-ip-pool-dialog'

const bandwidthUnits = (
  Object.keys(sandboxUnitBytes) as SandboxBandwidthUnit[]
).map((value) => ({ value, label: value }))

/**
 * One image or video model with the options the studio offers for it.
 *
 * Every model has its own quality levels, aspect ratios, sizes and durations:
 * one video model renders 5 and 10 second clips while the next one offers 4,
 * 8 and 12 seconds. The studio shows exactly the options of the selected
 * model.
 */
export type MediaModelConstraintConfig = {
  min_image_references?: number
  min_audio_references?: number
  min_video_references?: number
  reference_image_weight?: number
  reference_audio_weight?: number
  reference_video_weight?: number
  /** Client-side row identity only; stripped before persisting. */
  _rowId?: string
  /** Match conditions (empty array = any value matches). */
  durations?: number[]
  qualities?: string[]
  ratios?: string[]
  /** Effects (empty array / 0 = no effect). */
  durations_only?: number[]
  qualities_only?: string[]
  ratios_only?: string[]
  /** 0 = no override, -1 = reference images disabled, >=1 = cap override. */
  max_reference_images?: number
  /** 0 = unchanged, -1 = disabled, >=1 = maximum references. */
  max_audio_references?: number
  max_video_references?: number
  max_total_references?: number
  max_prompt_length?: number
}

export type MediaModelConfig = {
  custom_controls?: EditableStudioControl[]
  reference_file_limits?: import('@/features/studio/lib/reference-files').ReferenceFileLimits
  reference_image_weight?: number
  reference_audio_weight?: number
  reference_video_weight?: number
  /** Client-side React row identity only; it is stripped before persisting. */
  _rowId?: string
  model: string
  tag?: string
  sizes?: string[]
  qualities?: string[]
  ratios?: string[]
  durations?: number[]
  reference_image?: boolean
  /** Max reference images for this model (uploads + web search combined). */
  max_reference_images?: number
  max_total_references?: number
  max_prompt_length?: number
  /** Conditional option rules, applied in order, last match wins per field. */
  constraints?: MediaModelConstraintConfig[]
  /** '' = no video edit, 'supported' = may edit an input video, 'only' = edit-only. */
  edit_mode?: 'none' | 'supported' | 'only'
  /** The model generates an audio track with the video. */
  audio?: boolean
  /** The model accepts audio reference clips/tracks. */
  audio_reference?: boolean
  max_audio_references?: number
  /** The model accepts video reference clips. */
  video_reference?: boolean
  max_video_references?: number
  default_size?: string
  default_quality?: string
  default_ratio?: string
  default_duration?: number
}

export type PlaygroundSettingsDefaults = {
  imageEnabled?: boolean
  imageModels?: MediaModelConfig[]
  videoEnabled?: boolean
  videoModels?: MediaModelConfig[]
  studioEnabled?: boolean
  studioDefaultModel?: string
  playgroundDefaultModel?: string
  playgroundHiddenModels?: string[]
  promptOptimizerEnabled?: boolean
  promptOptimizerModel?: string
  promptOptimizerSystemPrompt?: string
  studioDiscordGateModels?: string
  studioDiscordGateRegex?: string
  studioDiscordGateInviteUrl?: string
  studioDiscordGateGuildId?: string
  codeExecutionEnabled?: boolean
  codeExecUseServerIP?: boolean
  codeExecSourceIPPool?: string
  codeExecPerContainerSwapMB?: number
  codeExecPerContainerRAMMB?: number
  codeExecPerContainerStorageMB?: number
  codeExecPerContainerCPUPercent?: number
  codeExecTimeoutValue?: number
  codeExecTimeoutUnit?: 'seconds' | 'minutes' | 'hours'
  codeExecUploadBandwidthValue?: number
  codeExecUploadBandwidthUnit?: SandboxBandwidthUnit
  codeExecDownloadBandwidthValue?: number
  codeExecDownloadBandwidthUnit?: SandboxBandwidthUnit
  codeExecGlobalMaxRAMMB?: number
  codeExecGlobalMaxStorageMB?: number
  codeExecGlobalMaxCPUPercent?: number
  playgroundDownloadsMaxGlobalGB?: number
  playgroundDownloadsRetentionHours?: number
  discordBotEnabled?: boolean
  imageDefaultCount?: number
  imageModel?: string
  imageSizes?: string
  imageQualities?: string
  imageDefaultSize?: string
  imageDefaultQuality?: string
  videoModel?: string
  videoDurations?: string
  videoRatios?: string
  videoQualities?: string
  videoDefaultRatio?: string
  videoDefaultQuality?: string
  videoDefaultDuration?: number
  videoReferenceImage?: boolean
}

function splitLegacyList(raw?: string): string[] {
  if (!raw) return []
  return raw
    .split(',')
    .map((item) => item.trim())
    .filter(Boolean)
}

/** Assigns a stable row identity for React keys when the entry lacks one. */
function ensureRowIds(models: MediaModelConfig[]): MediaModelConfig[] {
  return models.map((model) => ({
    ...model,
    _rowId: model._rowId ?? nanoid(),
    constraints: model.constraints?.map((rule) =>
      rule._rowId ? rule : { ...rule, _rowId: nanoid() }
    ),
  }))
}

/** Strips the client-only row identities right before persisting. */
function stripRowIds(models: MediaModelConfig[]): MediaModelConfig[] {
  return models.map(({ _rowId, constraints, custom_controls, ...rest }) => ({
    ...rest,
    custom_controls: custom_controls?.map(({ _optionsText, ...control }) => {
      const options =
        _optionsText === undefined ? control.options : JSON.parse(_optionsText)
      if (
        !Array.isArray(options) ||
        !options.length ||
        options.some(
          (option: { label?: unknown; value?: unknown }) =>
            !option ||
            typeof option.label !== 'string' ||
            !Object.hasOwn(option, 'value')
        )
      ) {
        throw new Error('Invalid custom options')
      }
      return { ...control, options }
    }),
    constraints: constraints?.map(({ _rowId: _ruleRowId, ...rule }) => rule),
  }))
}

function normalizeImageModels(
  defaults: PlaygroundSettingsDefaults
): MediaModelConfig[] {
  if (defaults.imageModels && defaults.imageModels.length > 0) {
    return defaults.imageModels
  }
  if (!defaults.imageModel?.trim()) return []
  return [
    {
      model: defaults.imageModel.trim(),
      sizes: splitLegacyList(defaults.imageSizes),
      qualities: splitLegacyList(defaults.imageQualities),
      default_size: defaults.imageDefaultSize,
      default_quality: defaults.imageDefaultQuality,
    },
  ]
}

function normalizeVideoModels(
  defaults: PlaygroundSettingsDefaults
): MediaModelConfig[] {
  if (defaults.videoModels && defaults.videoModels.length > 0) {
    return defaults.videoModels
  }
  if (!defaults.videoModel?.trim()) return []
  return [
    {
      model: defaults.videoModel.trim(),
      durations: splitLegacyList(defaults.videoDurations)
        .map((value) => Number(value))
        .filter((value) => Number.isFinite(value) && value > 0),
      ratios: splitLegacyList(defaults.videoRatios),
      qualities: splitLegacyList(defaults.videoQualities),
      default_ratio: defaults.videoDefaultRatio,
      default_duration: defaults.videoDefaultDuration,
      default_quality: defaults.videoDefaultQuality,
      reference_image: defaults.videoReferenceImage ?? true,
    },
  ]
}

type TagFieldProps = {
  /** Optional - omit when the parent already renders a label. */
  label?: string
  description?: string
  values: string[]
  options?: string[]
  placeholder?: string
  allowCreate?: boolean
  onChange: (values: string[]) => void
}

/** Comma separated tag editor: type + "," adds a tag, the × removes it. */
function TagField(props: TagFieldProps) {
  const { t } = useTranslation()
  const options = useMemo(
    () => (props.options ?? []).map((value) => ({ value, label: value })),
    [props.options]
  )
  const allOptions = useMemo(() => {
    const merged = new Map(options.map((option) => [option.value, option]))
    for (const value of props.values) {
      if (!merged.has(value)) merged.set(value, { value, label: value })
    }
    return [...merged.values()]
  }, [options, props.values])

  return (
    <div className='space-y-1.5'>
      {props.label ? (
        <Label className='text-sm font-medium'>{props.label}</Label>
      ) : null}
      <MultiSelect
        aria-label={props.label}
        allowCreate={props.allowCreate ?? true}
        options={allOptions}
        selected={props.values}
        onChange={props.onChange}
        placeholder={props.placeholder ?? t('Type a value and press comma')}
      />
      {props.description && (
        <SettingsDescription>{props.description}</SettingsDescription>
      )}
    </div>
  )
}

/** Clamps a raw <input type=number> value into [min, max]. */
function clampInt(
  raw: string,
  min: number,
  max: number,
  fallback: number
): number {
  const n = Number(raw)
  if (!Number.isFinite(n)) return fallback
  return Math.min(max, Math.max(min, Math.floor(n)))
}

type MediaModelBlockProps = {
  value: MediaModelConfig
  onChange: (patch: Partial<MediaModelConfig>) => void
}

function ReferenceBudgetFields(props: {
  model: MediaModelConfig
  value: MediaModelConstraintConfig
  onChange: (patch: Partial<MediaModelConstraintConfig>) => void
  conditional?: boolean
}) {
  const { t } = useTranslation()
  const fields = [
    {
      cost: 'reference_image_weight',
      minimum: 'min_image_references',
      costLabel: t('Image reference cost'),
      minimumLabel: t('Minimum image references'),
      visible: true,
    },
    {
      cost: 'reference_audio_weight',
      minimum: 'min_audio_references',
      costLabel: t('Audio reference cost'),
      minimumLabel: t('Minimum audio references'),
      visible: props.model.audio_reference,
    },
    {
      cost: 'reference_video_weight',
      minimum: 'min_video_references',
      costLabel: t('Video reference cost'),
      minimumLabel: t('Minimum video references'),
      visible: props.model.video_reference,
    },
  ] as const
  return (
    <fieldset className='space-y-3'>
      <legend className='text-sm font-medium'>
        {t('Shared reference budget')}
      </legend>
      <SettingsDescription>
        {t(
          'Each reference consumes this many shared budget units. Default: 1.'
        )}
      </SettingsDescription>
      <div className='grid grid-cols-1 gap-3 sm:grid-cols-3'>
        {fields
          .filter((field) => field.visible)
          .map((field) => (
            <div className='space-y-1.5' key={field.cost}>
              <Label className='text-sm font-medium'>{field.costLabel}</Label>
              <Input
                aria-label={field.costLabel}
                type='number'
                min={props.conditional ? 0 : 1}
                max={50}
                value={props.value[field.cost] ?? (props.conditional ? 0 : 1)}
                onChange={(event) =>
                  props.onChange({
                    [field.cost]: clampInt(
                      event.target.value,
                      props.conditional ? 0 : 1,
                      50,
                      props.conditional ? 0 : 1
                    ),
                  })
                }
              />
              {props.conditional && (
                <>
                  <SettingsDescription>
                    {t('0 = keep the model cost')}
                  </SettingsDescription>
                  <Label className='text-sm font-medium'>
                    {field.minimumLabel}
                  </Label>
                  <Input
                    aria-label={field.minimumLabel}
                    type='number'
                    min={0}
                    max={50}
                    value={props.value[field.minimum] ?? 0}
                    onChange={(event) =>
                      props.onChange({
                        [field.minimum]: clampInt(event.target.value, 0, 50, 0),
                      })
                    }
                  />
                  <SettingsDescription>
                    {t('0 = any reference count')}
                  </SettingsDescription>
                </>
              )}
            </div>
          ))}
      </div>
    </fieldset>
  )
}

/** Shared "Reference images" block: master switch + per-model cap. */
function ReferenceImageBlock(props: MediaModelBlockProps) {
  const { t } = useTranslation()
  const { value, onChange } = props
  return (
    <div className='space-y-3 pt-3'>
      <SettingsSwitchRow>
        <SettingsSwitchContent>
          <Label className='text-sm font-medium'>
            {t('Accepts reference images')}
          </Label>
          <SettingsDescription>
            {t(
              'Shows the reference image picker for this model. Applies to uploads and to web-search-discovered references combined.'
            )}
          </SettingsDescription>
        </SettingsSwitchContent>
        <Switch
          checked={Boolean(value.reference_image)}
          onCheckedChange={(checked) => onChange({ reference_image: checked })}
        />
      </SettingsSwitchRow>
      {value.reference_image && (
        <div className='flex flex-wrap items-center gap-3'>
          <Label className='shrink-0 text-sm font-medium'>
            {t('Max reference images')}
          </Label>
          <Input
            className='w-24'
            max={20}
            min={1}
            onChange={(event) =>
              onChange({
                max_reference_images: clampInt(event.target.value, 1, 20, 5),
              })
            }
            type='number'
            value={value.max_reference_images ?? 5}
          />
          <SettingsDescription>
            {t(
              'Caps uploads and web-search-discovered references combined for this model.'
            )}
          </SettingsDescription>
        </div>
      )}
      <div className='grid grid-cols-1 gap-3 sm:grid-cols-2'>
        <div className='flex items-center gap-3'>
          <Label className='shrink-0 text-sm font-medium'>
            {t('Max combined references')}
          </Label>
          <Input
            aria-label={t('Max combined references')}
            className='w-24'
            max={50}
            min={0}
            onChange={(event) =>
              onChange({
                max_total_references: clampInt(event.target.value, 0, 50, 0),
              })
            }
            type='number'
            value={value.max_total_references ?? 0}
          />
          <SettingsDescription>{t('0 = no combined cap')}</SettingsDescription>
          <SettingsDescription>
            {t('The combined limit is measured in reference cost units.')}
          </SettingsDescription>
        </div>
        <div className='flex items-center gap-3'>
          <Label className='shrink-0 text-sm font-medium'>
            {t('Prompt character limit')}
          </Label>
          <Input
            aria-label={t('Prompt character limit')}
            className='w-28'
            max={50000}
            min={1}
            onChange={(event) =>
              onChange({
                max_prompt_length: clampInt(
                  event.target.value,
                  1,
                  50000,
                  15000
                ),
              })
            }
            type='number'
            value={value.max_prompt_length ?? 15000}
          />
        </div>
      </div>
      <ReferenceBudgetFields model={value} value={value} onChange={onChange} />
      <ReferenceFileLimitFields value={value} onChange={onChange} />
    </div>
  )
}

function ReferenceFileLimitFields(props: MediaModelBlockProps) {
  const { t } = useTranslation()
  const limits = props.value.reference_file_limits ?? {}
  const kinds = [
    {
      key: 'image_max_mib',
      label: t('Image file limit (MiB)'),
      formats: ['png', 'jpg', 'jpeg', 'webp', 'gif'],
    },
    {
      key: 'audio_max_mib',
      label: t('Audio file limit (MiB)'),
      formats: ['mp3', 'wav', 'ogg', 'm4a'],
    },
    {
      key: 'video_max_mib',
      label: t('Video file limit (MiB)'),
      formats: ['mp4', 'webm', 'mov'],
    },
  ] as const
  return (
    <fieldset className='space-y-3'>
      <legend className='text-sm font-medium'>
        {t('Reference file limits')}
      </legend>
      <SettingsDescription>
        {t(
          'Applies to uploads, source media, frames and fetched URLs. Default: 8 MiB; maximum: 256 MiB. Format values override the media limit.'
        )}
      </SettingsDescription>
      <div className='space-y-1.5'>
        <Label className='text-sm font-medium'>
          {t('Allowed reference formats')}
        </Label>
        <MultiSelect
          allowCreate={false}
          aria-label={t('Allowed reference formats')}
          onChange={(values) =>
            props.onChange({
              reference_file_limits: {
                ...limits,
                allowed_formats: values,
              },
            })
          }
          options={kinds.flatMap((kind) =>
            kind.formats.map((format) => ({
              value: format,
              label: `${format} (${kind.key.split('_')[0]})`,
            }))
          )}
          placeholder={t('All supported formats (default)')}
          selected={limits.allowed_formats ?? []}
        />
        <SettingsDescription>
          {t(
            'Leave empty to allow every supported format. When selected, uploads, frames, and fetched URLs are limited to these formats for this model.'
          )}
        </SettingsDescription>
      </div>
      {kinds.map((kind) => (
        <div className='space-y-2' key={kind.key}>
          <Label className='text-sm font-medium'>{kind.label}</Label>
          <Input
            aria-label={kind.label}
            className='w-28'
            type='number'
            min={1}
            max={256}
            value={limits[kind.key] || 8}
            onChange={(event) =>
              props.onChange({
                reference_file_limits: {
                  ...limits,
                  [kind.key]: clampInt(event.target.value, 1, 256, 8),
                },
              })
            }
          />
          <div className='grid grid-cols-2 gap-2 sm:grid-cols-5'>
            {kind.formats.map((format) => (
              <label className='space-y-1 text-xs' key={format}>
                <span>{format} (MiB)</span>
                <Input
                  aria-label={`${format} (MiB)`}
                  type='number'
                  min={1}
                  max={256}
                  placeholder={String(limits[kind.key] || 8)}
                  value={limits.format_max_mib?.[format] ?? ''}
                  onChange={(event) => {
                    const formats = { ...limits.format_max_mib }
                    if (event.target.value === '') {
                      delete formats[format]
                    } else {
                      formats[format] = clampInt(event.target.value, 1, 256, 8)
                    }
                    props.onChange({
                      reference_file_limits: {
                        ...limits,
                        format_max_mib: formats,
                      },
                    })
                  }}
                />
              </label>
            ))}
          </div>
        </div>
      ))}
    </fieldset>
  )
}

type RuleRowProps = {
  mode: 'image' | 'video'
  rule: MediaModelConstraintConfig
  index: number
  model: MediaModelConfig
  onChange: (patch: Partial<MediaModelConstraintConfig>) => void
  onRemove: () => void
}

function RuleEditorRow(props: RuleRowProps) {
  const { t } = useTranslation()
  const { rule, index, model, onChange, onRemove } = props
  const modelDurations = (model.durations ?? []).map(String)
  const modelQualities = model.qualities ?? []
  const modelRatios = model.ratios ?? []
  const toNumbers = (raw: string[]) =>
    raw
      .map((item) => Number(item))
      .filter((item) => Number.isFinite(item) && item > 0)

  return (
    <div className='bg-muted/30 space-y-3 rounded-lg p-3'>
      <div className='flex items-center justify-between'>
        <span className='text-muted-foreground text-sm font-medium'>
          {t('Rule {{index}}', { index: index + 1 })}
        </span>
        <Button
          aria-label={t('Remove rule')}
          className='size-7'
          onClick={onRemove}
          size='icon'
          type='button'
          variant='ghost'
        >
          <XIcon className='size-4' />
        </Button>
      </div>
      <div className='grid grid-cols-1 gap-3 sm:grid-cols-3'>
        {props.mode === 'video' && (
          <TagField
            description={t('Empty = any')}
            label={t('When duration is')}
            onChange={(raw) => onChange({ durations: toNumbers(raw) })}
            options={modelDurations}
            placeholder='15, 30'
            values={(rule.durations ?? []).map(String)}
          />
        )}
        <TagField
          description={t('Empty = any')}
          label={t('When quality is')}
          onChange={(qualities) => onChange({ qualities })}
          options={modelQualities}
          placeholder='1080p'
          values={rule.qualities ?? []}
        />
        <TagField
          description={t('Empty = any')}
          label={t('When ratio is')}
          onChange={(ratios) => onChange({ ratios })}
          options={modelRatios}
          placeholder='16:9'
          values={rule.ratios ?? []}
        />
      </div>
      <ReferenceBudgetFields
        model={model}
        value={rule}
        onChange={onChange}
        conditional
      />
      <div className='grid grid-cols-1 gap-3 sm:grid-cols-4'>
        {props.mode === 'video' && (
          <TagField
            allowCreate={false}
            description={t('Empty = keep all')}
            label={t('Offer only durations')}
            onChange={(raw) => onChange({ durations_only: toNumbers(raw) })}
            options={modelDurations}
            placeholder='10'
            values={(rule.durations_only ?? []).map(String)}
          />
        )}
        <TagField
          allowCreate={false}
          description={t('Empty = keep all')}
          label={t('Offer only qualities')}
          onChange={(qualities_only) => onChange({ qualities_only })}
          options={modelQualities}
          placeholder='720p'
          values={rule.qualities_only ?? []}
        />
        <TagField
          allowCreate={false}
          description={t('Empty = keep all')}
          label={t('Offer only ratios')}
          onChange={(ratios_only) => onChange({ ratios_only })}
          options={modelRatios}
          placeholder='16:9'
          values={rule.ratios_only ?? []}
        />
        <div className='space-y-1.5'>
          <Label className='text-sm font-medium'>{t('Reference images')}</Label>
          <Select
            onValueChange={(next) =>
              onChange({ max_reference_images: Number(next) })
            }
            value={String(rule.max_reference_images ?? 0)}
          >
            <SelectTrigger>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value='0'>{t('Unchanged')}</SelectItem>
              <SelectItem value='-1'>{t('Disabled')}</SelectItem>
              {Array.from({ length: 20 }, (_, position) => position + 1).map(
                (n) => (
                  <SelectItem key={n} value={String(n)}>
                    {n}
                  </SelectItem>
                )
              )}
            </SelectContent>
          </Select>
        </div>
        {model.audio_reference && (
          <div className='space-y-1.5'>
            <Label className='text-sm font-medium'>
              {t('Audio references')}
            </Label>
            <Select
              onValueChange={(next) =>
                onChange({ max_audio_references: Number(next) })
              }
              value={String(rule.max_audio_references ?? 0)}
            >
              <SelectTrigger aria-label={t('Audio references')}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value='0'>{t('Unchanged')}</SelectItem>
                <SelectItem value='-1'>{t('Disabled')}</SelectItem>
                {Array.from({ length: 10 }, (_, position) => position + 1).map(
                  (n) => (
                    <SelectItem key={n} value={String(n)}>
                      {n}
                    </SelectItem>
                  )
                )}
              </SelectContent>
            </Select>
          </div>
        )}
        {model.video_reference && (
          <div className='space-y-1.5'>
            <Label className='text-sm font-medium'>
              {t('Video references')}
            </Label>
            <Select
              onValueChange={(next) =>
                onChange({ max_video_references: Number(next) })
              }
              value={String(rule.max_video_references ?? 0)}
            >
              <SelectTrigger aria-label={t('Video references')}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value='0'>{t('Unchanged')}</SelectItem>
                <SelectItem value='-1'>{t('Disabled')}</SelectItem>
                {Array.from({ length: 10 }, (_, position) => position + 1).map(
                  (n) => (
                    <SelectItem key={n} value={String(n)}>
                      {n}
                    </SelectItem>
                  )
                )}
              </SelectContent>
            </Select>
          </div>
        )}
        <div className='space-y-1.5'>
          <Label className='text-sm font-medium'>
            {t('Max combined references')}
          </Label>
          <Input
            aria-label={t('Max combined references')}
            max={50}
            min={0}
            onChange={(event) =>
              onChange({
                max_total_references: clampInt(event.target.value, 0, 50, 0),
              })
            }
            type='number'
            value={rule.max_total_references ?? 0}
          />
        </div>
        <div className='space-y-1.5'>
          <Label className='text-sm font-medium'>
            {t('Prompt character limit')}
          </Label>
          <Input
            aria-label={t('Prompt character limit')}
            max={50000}
            min={0}
            onChange={(event) =>
              onChange({
                max_prompt_length: clampInt(event.target.value, 0, 50000, 0),
              })
            }
            type='number'
            value={rule.max_prompt_length ?? 0}
          />
        </div>
      </div>
    </div>
  )
}

/** Conditional option rules editor ("15s: no 1080p", "at 1080p: max 2 references"). */
function OptionRulesBlock(
  props: MediaModelBlockProps & { mode: 'image' | 'video' }
) {
  const { t } = useTranslation()
  const { value, onChange } = props
  const rules = value.constraints ?? []
  const setRules = (next: MediaModelConstraintConfig[]) =>
    onChange({ constraints: next })

  return (
    <div className='space-y-3 pt-3'>
      <div className='flex items-start justify-between gap-3'>
        <div className='space-y-1'>
          <Label className='text-sm font-medium'>{t('Option rules')}</Label>
          <SettingsDescription>
            {t(
              'Narrow this model’s options for specific selections - e.g. “at 15s there is no 1080p”, “at 10s references are disabled”, “at 1080p at most 2 references”. Rules apply in order; the last matching rule wins per field.'
            )}
          </SettingsDescription>
        </div>
        <Button
          className='shrink-0'
          onClick={() => setRules([...rules, { _rowId: nanoid() }])}
          size='sm'
          type='button'
          variant='outline'
        >
          <PlusIcon className='size-3.5' />
          {t('Add rule')}
        </Button>
      </div>
      {rules.length > 0 && (
        <div className='space-y-2.5'>
          {rules.map((rule, index) => (
            <RuleEditorRow
              index={index}
              key={rule._rowId ?? JSON.stringify(rule)}
              model={value}
              mode={props.mode}
              onChange={(patch) =>
                setRules(
                  rules.map((item, i) =>
                    i === index ? { ...item, ...patch } : item
                  )
                )
              }
              onRemove={() => setRules(rules.filter((_, i) => i !== index))}
              rule={rule}
            />
          ))}
        </div>
      )}
    </div>
  )
}

/** Video-model capabilities: edit mode, audio generation, media references. */
function VideoCapabilitiesBlock(props: MediaModelBlockProps) {
  const { t } = useTranslation()
  const { value, onChange } = props
  return (
    <div className='space-y-3 pt-3'>
      <Label className='text-sm font-medium'>{t('Model capabilities')}</Label>
      <div className='grid grid-cols-1 gap-4 sm:grid-cols-2'>
        <div className='space-y-1.5'>
          <Label className='text-sm font-medium'>{t('Video edit')}</Label>
          <Select
            onValueChange={(next) =>
              onChange({ edit_mode: next as MediaModelConfig['edit_mode'] })
            }
            value={value.edit_mode ?? 'none'}
          >
            <SelectTrigger>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value='none'>{t('No')}</SelectItem>
              <SelectItem value='supported'>{t('Supported')}</SelectItem>
              <SelectItem value='only'>{t('Edit-only')}</SelectItem>
            </SelectContent>
          </Select>
          <SettingsDescription>
            {t(
              '“Supported”: the model may edit an input video. “Edit-only”: the model requires an input video and does not generate from text alone.'
            )}
          </SettingsDescription>
        </div>
        <SettingsSwitchRow className='items-center'>
          <SettingsSwitchContent>
            <Label className='text-sm font-medium'>
              {t('Generates audio')}
            </Label>
            <SettingsDescription>
              {t('The model renders an audio track with the video.')}
            </SettingsDescription>
          </SettingsSwitchContent>
          <Switch
            checked={Boolean(value.audio)}
            onCheckedChange={(checked) => onChange({ audio: checked })}
          />
        </SettingsSwitchRow>
      </div>
      <div className='grid grid-cols-1 gap-x-6 gap-y-3 sm:grid-cols-2'>
        <SettingsSwitchRow>
          <SettingsSwitchContent>
            <Label className='text-sm font-medium'>
              {t('Accepts audio references')}
            </Label>
            <SettingsDescription>
              {t('Audio clips the model conditions the video on.')}
            </SettingsDescription>
          </SettingsSwitchContent>
          <Switch
            checked={Boolean(value.audio_reference)}
            onCheckedChange={(checked) =>
              onChange({ audio_reference: checked })
            }
          />
        </SettingsSwitchRow>
        <SettingsSwitchRow>
          <SettingsSwitchContent>
            <Label className='text-sm font-medium'>
              {t('Accepts video references')}
            </Label>
            <SettingsDescription>
              {t('Video clips the model conditions the video on.')}
            </SettingsDescription>
          </SettingsSwitchContent>
          <Switch
            checked={Boolean(value.video_reference)}
            onCheckedChange={(checked) =>
              onChange({ video_reference: checked })
            }
          />
        </SettingsSwitchRow>
      </div>
      {(value.audio_reference || value.video_reference) && (
        <div className='flex flex-wrap items-center gap-4'>
          {value.audio_reference && (
            <div className='flex items-center gap-2'>
              <Label className='shrink-0 text-sm font-medium'>
                {t('Max audio references')}
              </Label>
              <Input
                className='w-20'
                max={10}
                min={1}
                onChange={(event) =>
                  onChange({
                    max_audio_references: clampInt(
                      event.target.value,
                      1,
                      10,
                      3
                    ),
                  })
                }
                type='number'
                value={value.max_audio_references ?? 3}
              />
            </div>
          )}
          {value.video_reference && (
            <div className='flex items-center gap-2'>
              <Label className='shrink-0 text-sm font-medium'>
                {t('Max video references')}
              </Label>
              <Input
                className='w-20'
                max={10}
                min={1}
                onChange={(event) =>
                  onChange({
                    max_video_references: clampInt(
                      event.target.value,
                      1,
                      10,
                      2
                    ),
                  })
                }
                type='number'
                value={value.max_video_references ?? 2}
              />
            </div>
          )}
        </div>
      )}
    </div>
  )
}

type ModelCardProps = {
  index: number
  mode: 'image' | 'video'
  value: MediaModelConfig
  modelOptions: { value: string; label: string }[]
  onChange: (value: MediaModelConfig) => void
  onRemove: () => void
}

function ModelCard(props: ModelCardProps) {
  const { t } = useTranslation()
  const { value, mode } = props
  const [expanded, setExpanded] = useState(() => !value.model.trim())

  const update = (patch: Partial<MediaModelConfig>) =>
    props.onChange({ ...value, ...patch })

  const modelOptions = useMemo(() => {
    const options = props.modelOptions.filter(
      (option) => option.value.trim() !== ''
    )
    const current = value.model.trim()
    if (current && !options.some((option) => option.value === current)) {
      return [...options, { value: current, label: current }]
    }
    return options
  }, [props.modelOptions, value.model])

  const sizeOptions = useMemo(() => value.sizes ?? [], [value.sizes])
  const qualityOptions = useMemo(() => value.qualities ?? [], [value.qualities])
  const ratioOptions = useMemo(() => value.ratios ?? [], [value.ratios])
  const durationOptions = useMemo(
    () => value.durations ?? [],
    [value.durations]
  )

  return (
    <div className='bg-card overflow-hidden rounded-xl border shadow-2xs'>
      <div className='bg-muted/30 flex items-center justify-between gap-3 border-b px-4 py-2.5'>
        <button
          type='button'
          onClick={() => setExpanded((prev) => !prev)}
          className='flex min-w-0 flex-1 items-center gap-2.5 text-left'
        >
          <span className='bg-background text-muted-foreground inline-flex size-6 shrink-0 items-center justify-center rounded-md border text-xs font-semibold tabular-nums'>
            {props.index + 1}
          </span>
          <span className='truncate font-mono text-sm font-semibold'>
            {props.modelOptions.find((model) => model.value === value.model)
              ?.label ||
              value.model.trim() ||
              t('Untitled model')}
          </span>
          {value.tag?.trim() && (
            <Badge
              variant='secondary'
              className='border-primary/25 bg-primary/10 text-primary shrink-0 border text-[10px]'
            >
              {value.tag.trim()}
            </Badge>
          )}
          <div className='text-muted-foreground hidden flex-wrap items-center gap-1.5 text-[11px] sm:flex'>
            {mode === 'image' ? (
              <>
                {sizeOptions.length > 0 && (
                  <Badge variant='outline' className='text-[10px] font-normal'>
                    {sizeOptions.length} {t('Sizes')}
                  </Badge>
                )}
                {qualityOptions.length > 0 && (
                  <Badge variant='outline' className='text-[10px] font-normal'>
                    {qualityOptions.length} {t('Quality levels')}
                  </Badge>
                )}
              </>
            ) : (
              <>
                {durationOptions.length > 0 && (
                  <Badge variant='outline' className='text-[10px] font-normal'>
                    {durationOptions.map((d) => `${d}s`).join('/')}
                  </Badge>
                )}
                {ratioOptions.length > 0 && (
                  <Badge variant='outline' className='text-[10px] font-normal'>
                    {ratioOptions.length} {t('Aspect ratios')}
                  </Badge>
                )}
                {value.audio && (
                  <Badge variant='outline' className='text-[10px] font-normal'>
                    {t('Audio')}
                  </Badge>
                )}
              </>
            )}
            {value.reference_image && (
              <Badge variant='outline' className='text-[10px] font-normal'>
                {t('Reference images')}
              </Badge>
            )}
            {(value.constraints?.length ?? 0) > 0 && (
              <Badge variant='outline' className='text-[10px] font-normal'>
                {value.constraints?.length} {t('Option rules')}
              </Badge>
            )}
          </div>
        </button>
        <div className='flex shrink-0 items-center gap-1'>
          <Button
            type='button'
            size='icon-sm'
            variant='ghost'
            aria-label={expanded ? t('Collapse') : t('Expand')}
            onClick={() => setExpanded((prev) => !prev)}
          >
            {expanded ? (
              <ChevronUp className='size-4' />
            ) : (
              <ChevronDown className='size-4' />
            )}
          </Button>
          <Button
            aria-label={t('Remove model')}
            className='text-muted-foreground hover:text-destructive'
            onClick={props.onRemove}
            size='icon-sm'
            type='button'
            variant='ghost'
          >
            <XIcon className='size-4' />
          </Button>
        </div>
      </div>

      {expanded && (
        <div className='space-y-4 p-4'>
          <CustomMediaControls
            value={value.custom_controls ?? []}
            onChange={(custom_controls) => update({ custom_controls })}
          />
          <div className='flex flex-col gap-3 sm:flex-row sm:items-start'>
            <div className='flex-1 space-y-1.5'>
              <Label
                className='text-sm font-medium'
                htmlFor={`playground-media-model-${value._rowId}`}
              >
                {t('Model')}
              </Label>
              <ComboboxInput
                id={`playground-media-model-${value._rowId}`}
                aria-label={t('Model')}
                value={value.model}
                onValueChange={(model) => update({ model })}
                options={modelOptions}
                placeholder={t('Select a model')}
                className='w-full'
              />
            </div>
            <div className='w-full space-y-1.5 sm:w-44'>
              <Label className='text-sm font-medium'>
                {t('Tag (optional)')}
              </Label>
              <Input
                placeholder='Fast, Pro, HQ...'
                value={value.tag ?? ''}
                onChange={(event) => update({ tag: event.target.value })}
              />
            </div>
          </div>

          {mode === 'image' ? (
            <>
              <SettingsFormGrid>
                <TagField
                  label={t('Sizes')}
                  onChange={(sizes) => update({ sizes })}
                  placeholder='1024x1024'
                  values={value.sizes ?? []}
                />
                <TagField
                  label={t('Quality levels')}
                  onChange={(qualities) => update({ qualities })}
                  placeholder='standard, hd'
                  values={value.qualities ?? []}
                />
                <TagField
                  label={t('Aspect ratios')}
                  onChange={(ratios) => update({ ratios })}
                  placeholder='1:1, 16:9, 9:16'
                  values={value.ratios ?? []}
                />
              </SettingsFormGrid>
              <div className='space-y-1.5'>
                <Label className='text-sm font-medium'>
                  {t('Default ratio')}
                </Label>
                <Select
                  onValueChange={(next) =>
                    update({ default_ratio: String(next) })
                  }
                  value={value.default_ratio || ratioOptions[0] || ''}
                >
                  <SelectTrigger aria-label={t('Default ratio')}>
                    <SelectValue placeholder={t('First ratio')} />
                  </SelectTrigger>
                  <SelectContent>
                    {ratioOptions.map((ratio) => (
                      <SelectItem key={ratio} value={ratio}>
                        {ratio}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <SettingsFormGrid>
                <div className='space-y-1.5'>
                  <Label className='text-sm font-medium'>
                    {t('Default size')}
                  </Label>
                  <Select
                    onValueChange={(next) =>
                      update({ default_size: String(next) })
                    }
                    value={value.default_size || sizeOptions[0] || ''}
                  >
                    <SelectTrigger>
                      <SelectValue placeholder={t('First size')} />
                    </SelectTrigger>
                    <SelectContent>
                      {sizeOptions.map((size) => (
                        <SelectItem key={size} value={size}>
                          {size}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div className='space-y-1.5'>
                  <Label className='text-sm font-medium'>
                    {t('Default quality')}
                  </Label>
                  <Select
                    onValueChange={(next) =>
                      update({ default_quality: String(next) })
                    }
                    value={value.default_quality || qualityOptions[0] || ''}
                  >
                    <SelectTrigger>
                      <SelectValue placeholder={t('First quality')} />
                    </SelectTrigger>
                    <SelectContent>
                      {qualityOptions.map((quality) => (
                        <SelectItem key={quality} value={quality}>
                          {quality}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              </SettingsFormGrid>
            </>
          ) : (
            <>
              <SettingsFormGrid>
                <TagField
                  label={t('Durations (seconds)')}
                  description={t(
                    'The studio offers exactly these durations and derives the shortest and the longest clip from them.'
                  )}
                  onChange={(raw) =>
                    update({
                      durations: raw
                        .map((item) => Number(item))
                        .filter((item) => Number.isFinite(item) && item > 0)
                        .sort((a, b) => a - b),
                    })
                  }
                  placeholder='5, 10'
                  values={(value.durations ?? []).map(String)}
                />
                <TagField
                  label={t('Aspect ratios')}
                  onChange={(ratios) => update({ ratios })}
                  placeholder='16:9, 9:16'
                  values={value.ratios ?? []}
                />
              </SettingsFormGrid>
              <SettingsFormGrid>
                <TagField
                  label={t('Quality levels')}
                  onChange={(qualities) => update({ qualities })}
                  placeholder='standard, high'
                  values={value.qualities ?? []}
                />
                <div className='grid grid-cols-1 gap-3 sm:grid-cols-3'>
                  <div className='space-y-1.5'>
                    <Label className='text-sm font-medium'>
                      {t('Default ratio')}
                    </Label>
                    <Select
                      onValueChange={(next) =>
                        update({ default_ratio: String(next) })
                      }
                      value={value.default_ratio || ratioOptions[0] || ''}
                    >
                      <SelectTrigger>
                        <SelectValue placeholder={t('First ratio')} />
                      </SelectTrigger>
                      <SelectContent>
                        {ratioOptions.map((ratio) => (
                          <SelectItem key={ratio} value={ratio}>
                            {ratio}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                  <div className='space-y-1.5'>
                    <Label className='text-sm font-medium'>
                      {t('Default duration')}
                    </Label>
                    <Select
                      onValueChange={(next) =>
                        update({ default_duration: Number(next) || undefined })
                      }
                      value={(() => {
                        if (value.default_duration) {
                          return String(value.default_duration)
                        }
                        if (durationOptions[0] != null) {
                          return String(durationOptions[0])
                        }
                        return ''
                      })()}
                    >
                      <SelectTrigger>
                        <SelectValue placeholder={t('First duration')} />
                      </SelectTrigger>
                      <SelectContent>
                        {durationOptions.map((duration) => (
                          <SelectItem key={duration} value={String(duration)}>
                            {duration}s
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                  <div className='space-y-1.5'>
                    <Label className='text-sm font-medium'>
                      {t('Default quality')}
                    </Label>
                    <Select
                      onValueChange={(next) =>
                        update({ default_quality: String(next) })
                      }
                      value={value.default_quality || qualityOptions[0] || ''}
                    >
                      <SelectTrigger>
                        <SelectValue placeholder={t('First quality')} />
                      </SelectTrigger>
                      <SelectContent>
                        {qualityOptions.map((quality) => (
                          <SelectItem key={quality} value={quality}>
                            {quality}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                </div>
              </SettingsFormGrid>
            </>
          )}
          <Separator />
          <ReferenceImageBlock onChange={update} value={value} />
          <Separator />
          <OptionRulesBlock mode={mode} onChange={update} value={value} />
          {mode === 'video' && (
            <>
              <Separator />
              <VideoCapabilitiesBlock onChange={update} value={value} />
            </>
          )}
        </div>
      )}
    </div>
  )
}

export function PlaygroundSettingsSection({
  defaultValues,
}: {
  defaultValues: PlaygroundSettingsDefaults
}) {
  const { t } = useTranslation()
  const { status } = useStatus()
  const updateOptions = useUpdateOptionsBulk()

  const discordBotReady = Boolean(defaultValues.discordBotEnabled)
  const discordOAuthReady = Boolean(
    status?.discord_oauth && status?.discord_client_id
  )
  const discordGatePrereqsMet = discordBotReady && discordOAuthReady
  let discordGatePrerequisiteMessage = ''
  if (!discordBotReady && !discordOAuthReady) {
    discordGatePrerequisiteMessage = t(
      'Enable Discord Bot and Discord Login to verify membership. Restricted models stay blocked until verification is available.'
    )
  } else if (!discordBotReady) {
    discordGatePrerequisiteMessage = t(
      'Discord Bot is currently disabled or missing a Bot Token. Enable Discord Bot in Operations → Discord Bot to unlock this feature.'
    )
  } else {
    discordGatePrerequisiteMessage = t(
      'Discord OAuth Login is currently disabled. Enable Discord Login in Auth → OAuth to unlock this feature.'
    )
  }

  const [imageEnabled, setImageEnabled] = useState<boolean>(
    defaultValues.imageEnabled ?? true
  )
  const [videoEnabled, setVideoEnabled] = useState<boolean>(
    defaultValues.videoEnabled ?? false
  )
  const [studioEnabled, setStudioEnabled] = useState<boolean>(
    defaultValues.studioEnabled ?? true
  )
  const [studioDefaultModel, setStudioDefaultModel] = useState<string>(
    defaultValues.studioDefaultModel ?? ''
  )
  const [studioDiscordGateModels, setStudioDiscordGateModels] =
    useState<string>(defaultValues.studioDiscordGateModels ?? '')
  const [gateRegex, setGateRegex] = useState(
    defaultValues.studioDiscordGateRegex ?? ''
  )
  const [studioDiscordGateInviteUrl, setStudioDiscordGateInviteUrl] =
    useState<string>(defaultValues.studioDiscordGateInviteUrl ?? '')
  const [studioDiscordGateGuildId, setStudioDiscordGateGuildId] =
    useState<string>(defaultValues.studioDiscordGateGuildId ?? '')
  const [playgroundDefaultModel, setPlaygroundDefaultModel] = useState<string>(
    defaultValues.playgroundDefaultModel ?? ''
  )
  const [playgroundHiddenModelsText, setPlaygroundHiddenModelsText] =
    useState<string>((defaultValues.playgroundHiddenModels ?? []).join(', '))
  const [codeExecutionEnabled, setCodeExecutionEnabled] = useState<boolean>(
    defaultValues.codeExecutionEnabled ?? true
  )
  const [codeExecUseServerIP, setCodeExecUseServerIP] = useState(
    defaultValues.codeExecUseServerIP ?? true
  )
  const [codeExecSourceIPPool, setCodeExecSourceIPPool] = useState(
    defaultValues.codeExecSourceIPPool ?? ''
  )
  const [codeExecPerSwapText, setCodeExecPerSwapText] = useState(
    String(defaultValues.codeExecPerContainerSwapMB ?? 0)
  )
  const [codeExecPerRAMText, setCodeExecPerRAMText] = useState<string>(
    String(defaultValues.codeExecPerContainerRAMMB ?? 256)
  )
  const [codeExecPerStorageText, setCodeExecPerStorageText] = useState<string>(
    String(defaultValues.codeExecPerContainerStorageMB ?? 4096)
  )
  const [codeExecPerCPUText, setCodeExecPerCPUText] = useState<string>(
    String(defaultValues.codeExecPerContainerCPUPercent ?? 50)
  )
  const [codeExecTimeoutValText, setCodeExecTimeoutValText] = useState<string>(
    String(defaultValues.codeExecTimeoutValue ?? 30)
  )
  const [codeExecTimeoutUnit, setCodeExecTimeoutUnit] = useState<
    'seconds' | 'minutes' | 'hours'
  >(defaultValues.codeExecTimeoutUnit ?? 'seconds')
  const [uploadBandwidth, setUploadBandwidth] = useState({
    value: String(defaultValues.codeExecUploadBandwidthValue ?? 1024),
    unit: defaultValues.codeExecUploadBandwidthUnit ?? 'KiB/s',
  })
  const [downloadBandwidth, setDownloadBandwidth] = useState({
    value: String(defaultValues.codeExecDownloadBandwidthValue ?? 1024),
    unit: defaultValues.codeExecDownloadBandwidthUnit ?? 'KiB/s',
  })
  const bandwidthFields = [
    {
      id: 'sandbox-upload-bandwidth',
      label: t('Sandbox upload bandwidth'),
      unitLabel: t('Upload bandwidth unit'),
      draft: uploadBandwidth,
      onChange: setUploadBandwidth,
    },
    {
      id: 'sandbox-download-bandwidth',
      label: t('Sandbox download bandwidth'),
      unitLabel: t('Download bandwidth unit'),
      draft: downloadBandwidth,
      onChange: setDownloadBandwidth,
    },
  ].map((field) => {
    const value = Number(field.draft.value)
    const bytes = sandboxUnitBytes[field.draft.unit]
    const min = Math.ceil(1024 / bytes)
    const max = Math.floor(1024 ** 3 / bytes)
    return {
      ...field,
      min,
      max,
      invalid: !Number.isInteger(value) || !(value >= min && value <= max),
    }
  })
  const [codeExecGlobalRAMText, setCodeExecGlobalRAMText] = useState<string>(
    String(defaultValues.codeExecGlobalMaxRAMMB ?? 2048)
  )
  const [codeExecGlobalStorageText, setCodeExecGlobalStorageText] =
    useState<string>(String(defaultValues.codeExecGlobalMaxStorageMB ?? 16384))
  const [codeExecGlobalCPUText, setCodeExecGlobalCPUText] = useState<string>(
    String(defaultValues.codeExecGlobalMaxCPUPercent ?? 80)
  )
  const [downloadsMaxGlobalGBText, setDownloadsMaxGlobalGBText] =
    useState<string>(String(defaultValues.playgroundDownloadsMaxGlobalGB ?? 20))
  const [downloadsRetentionHoursText, setDownloadsRetentionHoursText] =
    useState<string>(
      String(defaultValues.playgroundDownloadsRetentionHours ?? 72)
    )

  const parseDraftInt = (raw: string, fallback: number): number => {
    const trimmed = raw.trim()
    if (!trimmed) return fallback
    const n = Number(trimmed)
    return Number.isFinite(n) ? Math.round(n) : fallback
  }

  const codeExecPerSwap = parseDraftInt(codeExecPerSwapText, 0)
  const codeExecPerRAM = parseDraftInt(codeExecPerRAMText, 256)
  const codeExecPerStorage = parseDraftInt(codeExecPerStorageText, 128)
  const codeExecPerCPU = parseDraftInt(codeExecPerCPUText, 50)
  const codeExecTimeoutVal = parseDraftInt(codeExecTimeoutValText, 30)
  const codeExecGlobalRAM = parseDraftInt(codeExecGlobalRAMText, 2048)
  const codeExecGlobalStorage = parseDraftInt(codeExecGlobalStorageText, 2048)
  const codeExecGlobalCPU = parseDraftInt(codeExecGlobalCPUText, 80)
  const downloadsMaxGlobalGB = parseDraftInt(downloadsMaxGlobalGBText, 20)
  const downloadsRetentionHours = parseDraftInt(downloadsRetentionHoursText, 72)

  const sandboxLimitErrors = {
    ram:
      codeExecPerRAM < 32 ||
      codeExecGlobalRAM < 128 ||
      codeExecPerRAM > codeExecGlobalRAM,
    storage:
      codeExecPerStorage < 16 ||
      codeExecGlobalStorage < 128 ||
      codeExecPerStorage > codeExecGlobalStorage,
    cpu:
      codeExecPerCPU < 5 ||
      codeExecGlobalCPU < 10 ||
      codeExecGlobalCPU > 6400 ||
      codeExecPerCPU > codeExecGlobalCPU,
  }
  const [imageModels, setImageModels] = useState<MediaModelConfig[]>(() =>
    ensureRowIds(normalizeImageModels(defaultValues))
  )
  const [videoModels, setVideoModels] = useState<MediaModelConfig[]>(() =>
    ensureRowIds(normalizeVideoModels(defaultValues))
  )
  const [promptOptimizerModel, setPromptOptimizerModel] = useState<string>(
    defaultValues.promptOptimizerModel ?? ''
  )
  const [promptOptimizerSystemPrompt, setPromptOptimizerSystemPrompt] =
    useState<string>(
      defaultValues.promptOptimizerSystemPrompt ??
        'You are a professional video generation prompt optimizer and safety enhancer. Rewrite the given prompt into safe, detailed, cinematic English that generative video AI models accept without content violations. Describe camera movement, lighting, visual details, and style cleanly and vividly. CRITICAL REQUIREMENT: If the prompt contains any dialogue, spoken quotes, or speech lines, DO NOT translate the spoken dialogue - keep all spoken words/quotes in Turkish exactly as written. Output ONLY the optimized prompt text without any introductory text, explanation, or quotes around the prompt.'
    )

  // Whole-page JSON mode: the same options, edited as one document.
  const [jsonMode, setJsonMode] = useState(false)
  const [jsonDraft, setJsonDraft] = useState('')
  const [jsonError, setJsonError] = useState('')

  const hasConditionalModels = Boolean(
    studioDiscordGateModels.trim() || gateRegex.trim()
  )

  const currentSettingsObject = () => ({
    image_enabled: imageEnabled,
    image_models: stripRowIds(
      imageModels.filter((model) => model.model.trim() !== '')
    ),
    video_enabled: videoEnabled,
    video_models: stripRowIds(
      videoModels.filter((model) => model.model.trim() !== '')
    ),
    studio_enabled: studioEnabled,
    studio_default_model: studioDefaultModel,
    studio_discord_gate_models: studioDiscordGateModels.trim(),
    studio_discord_gate_regex: gateRegex.trim(),
    studio_discord_gate_invite_url: studioDiscordGateInviteUrl.trim(),
    studio_discord_gate_guild_id: studioDiscordGateGuildId.trim(),
    playground_default_model: playgroundDefaultModel,
    playground_hidden_models: playgroundHiddenModelsText
      .split(/[\n,]+/)
      .map((s) => s.trim())
      .filter(Boolean),
    prompt_optimizer_enabled: true,
    prompt_optimizer_model: promptOptimizerModel,
    prompt_optimizer_system_prompt: promptOptimizerSystemPrompt,
    image_model: imageModels[0]?.model ?? '',
    video_model: videoModels[0]?.model ?? '',
    code_execution_enabled: codeExecutionEnabled,
    code_exec_use_server_ip: codeExecUseServerIP,
    code_exec_source_ip_pool: codeExecSourceIPPool,
    code_exec_per_container_swap_mb: codeExecPerSwap,
    code_exec_per_container_ram_mb: codeExecPerRAM,
    code_exec_per_container_storage_mb: codeExecPerStorage,
    code_exec_per_container_cpu_percent: codeExecPerCPU,
    code_exec_timeout_value: codeExecTimeoutVal,
    code_exec_timeout_unit: codeExecTimeoutUnit,
    code_exec_upload_bandwidth_value: Number(uploadBandwidth.value),
    code_exec_upload_bandwidth_unit: uploadBandwidth.unit,
    code_exec_download_bandwidth_value: Number(downloadBandwidth.value),
    code_exec_download_bandwidth_unit: downloadBandwidth.unit,
    code_exec_global_max_ram_mb: codeExecGlobalRAM,
    code_exec_global_max_storage_mb: codeExecGlobalStorage,
    code_exec_global_max_cpu_percent: codeExecGlobalCPU,
    playground_downloads_max_global_gb: downloadsMaxGlobalGB,
    playground_downloads_retention_hours: downloadsRetentionHours,
  })

  const openJsonMode = () => {
    try {
      setJsonDraft(JSON.stringify(currentSettingsObject(), null, 2))
      setJsonError('')
      setJsonMode(true)
    } catch {
      toast.error(t('Enter an array of options with label and value fields.'))
    }
  }

  const saveJson = async () => {
    let parsed: Record<string, unknown>
    try {
      const value: unknown = JSON.parse(jsonDraft)
      if (!value || typeof value !== 'object' || Array.isArray(value)) {
        setJsonError(t('The JSON must be an object'))
        return
      }
      parsed = value as Record<string, unknown>
    } catch (error) {
      setJsonError(
        error instanceof Error ? error.message : t('Invalid JSON document')
      )
      return
    }

    const optimizerModel = String(parsed.prompt_optimizer_model ?? '').trim()
    if (!optimizerModel) {
      setJsonError(
        t('A prompt optimizer model is required for Studio generations')
      )
      return
    }

    const payload: Record<string, string> = {}
    let knownSettings: Record<string, unknown>
    try {
      knownSettings = currentSettingsObject()
    } catch {
      setJsonError(t('Enter an array of options with label and value fields.'))
      return
    }
    for (const [key, value] of Object.entries(parsed)) {
      if (!(key in knownSettings)) continue
      payload[`playground_setting.${key}`] =
        typeof value === 'object' && value !== null
          ? JSON.stringify(value)
          : String(value)
    }
    payload['playground_setting.prompt_optimizer_enabled'] = 'true'
    if (Object.keys(payload).length === 0) {
      setJsonError(t('No playground setting found in the document'))
      return
    }

    try {
      await updateOptions.mutateAsync(payload)
      setJsonError('')
      toast.success(t('Playground settings saved successfully'))
    } catch {
      toast.error(t('Failed to save settings'))
    }
  }

  const { modelOptions, modelEmptyText } = useSiteModelOptions()
  const playgroundDefaultModelOptions = useMemo(() => {
    const current = playgroundDefaultModel.trim()
    if (current && !modelOptions.some((option) => option.value === current)) {
      return [...modelOptions, { value: current, label: current }]
    }
    return modelOptions
  }, [modelOptions, playgroundDefaultModel])
  const studioDefaultModelOptions = useMemo(() => {
    const options: { value: string; label: string }[] = []
    const seen = new Set<string>()
    for (const model of [...videoModels, ...imageModels]) {
      const id = model.model.trim()
      if (!id || seen.has(id)) continue
      seen.add(id)
      options.push({
        value: id,
        label: modelOptions.find((option) => option.value === id)?.label || id,
      })
    }
    const current = studioDefaultModel.trim()
    if (current && !seen.has(current)) {
      options.push({
        value: current,
        label:
          modelOptions.find((option) => option.value === current)?.label ||
          current,
      })
    }
    return options
  }, [videoModels, imageModels, modelOptions, studioDefaultModel])
  const playgroundHiddenModelValues = useMemo(
    () =>
      playgroundHiddenModelsText
        .split(/[\n,]+/)
        .map((value) => value.trim())
        .filter(Boolean),
    [playgroundHiddenModelsText]
  )

  const save = async () => {
    if (bandwidthFields.some((field) => field.invalid)) {
      toast.error(
        t('Bandwidth must be a whole number between 1 KiB/s and 1 GiB/s.')
      )
      return
    }
    if (!promptOptimizerModel.trim()) {
      toast.error(
        t('A prompt optimizer model is required for Studio generations')
      )
      return
    }
    if (codeExecutionEnabled) {
      if (codeExecPerSwap < 0 || codeExecPerSwap > 65536) {
        toast.error(t('Swap must be between 0 and 65536 MB'))
        return
      }
      if (codeExecPerRAM < 32 || codeExecGlobalRAM < 128) {
        toast.error(
          t(
            'RAM limits must be at least 32 MB per container and 128 MB globally'
          )
        )
        return
      }
      if (codeExecPerRAM > codeExecGlobalRAM) {
        toast.error(t('RAM Limit per Container cannot exceed Global Max RAM'))
        return
      }
      if (codeExecPerStorage < 16 || codeExecGlobalStorage < 128) {
        toast.error(
          t(
            'Storage limits must be at least 16 MB per container and 128 MB globally'
          )
        )
        return
      }
      if (codeExecPerStorage > codeExecGlobalStorage) {
        toast.error(
          t('Storage Limit per Container cannot exceed Global Max Storage')
        )
        return
      }
      if (
        codeExecPerCPU < 5 ||
        codeExecGlobalCPU < 10 ||
        codeExecGlobalCPU > 6400
      ) {
        toast.error(t('CPU limits must be between 5% and 6400%'))
        return
      }
      if (codeExecPerCPU > codeExecGlobalCPU) {
        toast.error(t('CPU Limit per Container cannot exceed Global Max CPU'))
        return
      }
    }
    try {
      await updateOptions.mutateAsync({
        'playground_setting.image_enabled': String(imageEnabled),
        'playground_setting.image_models': JSON.stringify(
          stripRowIds(imageModels.filter((model) => model.model.trim() !== ''))
        ),
        'playground_setting.video_enabled': String(videoEnabled),
        'playground_setting.video_models': JSON.stringify(
          stripRowIds(videoModels.filter((model) => model.model.trim() !== ''))
        ),
        'playground_setting.studio_enabled': String(studioEnabled),
        'playground_setting.studio_default_model': studioDefaultModel,
        'playground_setting.studio_discord_gate_models':
          studioDiscordGateModels.trim(),
        'playground_setting.studio_discord_gate_regex': gateRegex.trim(),
        'playground_setting.studio_discord_gate_invite_url':
          studioDiscordGateInviteUrl.trim(),
        'playground_setting.studio_discord_gate_guild_id':
          studioDiscordGateGuildId.trim(),
        'playground_setting.playground_default_model':
          playgroundDefaultModel.trim(),
        'playground_setting.playground_hidden_models': JSON.stringify(
          playgroundHiddenModelsText
            .split(/[\n,]+/)
            .map((s) => s.trim())
            .filter(Boolean)
        ),
        'playground_setting.prompt_optimizer_enabled': 'true',
        'playground_setting.prompt_optimizer_model':
          promptOptimizerModel.trim(),
        'playground_setting.prompt_optimizer_system_prompt':
          promptOptimizerSystemPrompt,
        'playground_setting.image_model': imageModels[0]?.model ?? '',
        'playground_setting.video_model': videoModels[0]?.model ?? '',
        'playground_setting.code_execution_enabled':
          String(codeExecutionEnabled),
        'playground_setting.code_exec_use_server_ip':
          String(codeExecUseServerIP),
        'playground_setting.code_exec_source_ip_pool': codeExecSourceIPPool,
        'playground_setting.code_exec_per_container_swap_mb':
          String(codeExecPerSwap),
        'playground_setting.code_exec_per_container_ram_mb':
          String(codeExecPerRAM),
        'playground_setting.code_exec_per_container_storage_mb':
          String(codeExecPerStorage),
        'playground_setting.code_exec_per_container_cpu_percent':
          String(codeExecPerCPU),
        'playground_setting.code_exec_timeout_value':
          String(codeExecTimeoutVal),
        'playground_setting.code_exec_timeout_unit': codeExecTimeoutUnit,
        'playground_setting.code_exec_upload_bandwidth_value':
          uploadBandwidth.value,
        'playground_setting.code_exec_upload_bandwidth_unit':
          uploadBandwidth.unit,
        'playground_setting.code_exec_download_bandwidth_value':
          downloadBandwidth.value,
        'playground_setting.code_exec_download_bandwidth_unit':
          downloadBandwidth.unit,
        'playground_setting.code_exec_global_max_ram_mb':
          String(codeExecGlobalRAM),
        'playground_setting.code_exec_global_max_storage_mb': String(
          codeExecGlobalStorage
        ),
        'playground_setting.code_exec_global_max_cpu_percent':
          String(codeExecGlobalCPU),
        'playground_setting.playground_downloads_max_global_gb':
          String(downloadsMaxGlobalGB),
        'playground_setting.playground_downloads_retention_hours': String(
          downloadsRetentionHours
        ),
      })
      toast.success(t('Playground settings saved successfully'))
    } catch {
      toast.error(t('Failed to save settings'))
    }
  }

  const addModel = (mode: 'image' | 'video') => {
    const rowId = nanoid()
    const entry: MediaModelConfig =
      mode === 'image'
        ? {
            _rowId: rowId,
            model: '',
            sizes: ['1024x1024', '1024x1792', '1792x1024'],
            qualities: ['standard', 'hd'],
            reference_image: false,
            max_reference_images: 5,
            default_size: '1024x1024',
            default_quality: 'standard',
          }
        : {
            _rowId: rowId,
            model: '',
            durations: [5, 10],
            ratios: ['16:9', '9:16', '1:1'],
            qualities: ['standard', 'high'],
            max_reference_images: 5,
            edit_mode: 'none',
            audio: false,
            audio_reference: false,
            max_audio_references: 3,
            video_reference: false,
            max_video_references: 2,
            default_ratio: '16:9',
            default_duration: 5,
            default_quality: 'standard',
            reference_image: true,
          }
    if (mode === 'image') {
      setImageModels((prev) => [...prev, entry])
    } else {
      setVideoModels((prev) => [...prev, entry])
    }
  }

  return (
    <SettingsSection title={t('Playground & Studio')}>
      <SettingsForm
        onSubmit={(event) => {
          event.preventDefault()
          void save()
        }}
      >
        {!jsonMode && (
          <SettingsPageFormActions
            isSaving={updateOptions.isPending}
            onSave={() => void save()}
          />
        )}
        <div
          data-settings-form-span='full'
          className='flex items-start justify-between gap-3'
        >
          <SettingsDescription className='max-w-xl'>
            {jsonMode
              ? t(
                  'Editing every playground and studio option as one JSON document.'
                )
              : t(
                  'Pick the models the playground tools and the studio offer, with their own options.'
                )}
          </SettingsDescription>
          <Button
            onClick={() => (jsonMode ? setJsonMode(false) : openJsonMode())}
            size='sm'
            type='button'
            variant='outline'
          >
            {jsonMode ? (
              <>
                <LayoutList className='mr-1 size-3.5' />
                {t('Visual Mode')}
              </>
            ) : (
              <>
                <Braces className='mr-1 size-3.5' />
                {t('JSON Mode')}
              </>
            )}
          </Button>
        </div>

        {jsonMode ? (
          <div data-settings-form-span='full' className='space-y-3'>
            <PlaygroundJsonGuide />
            <JsonCodeEditor
              ariaLabel={t('Playground settings JSON')}
              onChange={setJsonDraft}
              value={jsonDraft}
            />
            {jsonError && (
              <p className='text-destructive text-sm'>{jsonError}</p>
            )}
            <div className='flex justify-end gap-2'>
              <Button
                onClick={openJsonMode}
                size='sm'
                type='button'
                variant='ghost'
              >
                {t('Reset')}
              </Button>
              <Button
                disabled={updateOptions.isPending}
                onClick={() => void saveJson()}
                size='sm'
                type='button'
              >
                {t('Save JSON')}
              </Button>
            </div>
          </div>
        ) : (
          <div data-settings-form-span='full'>
            <Tabs defaultValue='playground' className='space-y-4'>
              <div className='overflow-x-auto pb-1'>
                <TabsList className='bg-muted/70 h-10 w-max min-w-full justify-start gap-1 rounded-xl p-1 sm:w-auto sm:min-w-0'>
                  <TabsTrigger value='playground' className='gap-1.5 px-3'>
                    {t('Playground Chat')}
                  </TabsTrigger>
                  <TabsTrigger value='studio' className='gap-1.5 px-3'>
                    {t('Studio & Assistant')}
                  </TabsTrigger>
                  <TabsTrigger value='access' className='gap-1.5 px-3'>
                    {t('Model Access')}
                  </TabsTrigger>
                  <TabsTrigger value='image' className='gap-1.5 px-3'>
                    {t('Image Models')}
                    <Badge
                      variant={imageEnabled ? 'secondary' : 'outline'}
                      className='px-1.5 py-0 text-[10px]'
                    >
                      {imageEnabled ? imageModels.length : t('Off')}
                    </Badge>
                  </TabsTrigger>
                  <TabsTrigger value='video' className='gap-1.5 px-3'>
                    {t('Video Models')}
                    <Badge
                      variant={videoEnabled ? 'secondary' : 'outline'}
                      className='px-1.5 py-0 text-[10px]'
                    >
                      {videoEnabled ? videoModels.length : t('Off')}
                    </Badge>
                  </TabsTrigger>
                  <TabsTrigger value='sandbox' className='gap-1.5 px-3'>
                    {t('Code Sandbox')}
                    <Badge
                      variant={codeExecutionEnabled ? 'secondary' : 'outline'}
                      className='px-1.5 py-0 text-[10px]'
                    >
                      {codeExecutionEnabled ? t('On') : t('Off')}
                    </Badge>
                  </TabsTrigger>
                </TabsList>
              </div>

              {/* Tab 1: Playground Chat & Downloads */}
              <TabsContent value='playground' className='space-y-4'>
                <div className='bg-card space-y-4 rounded-xl border p-5 shadow-2xs'>
                  <div className='flex items-center gap-3 border-b pb-3'>
                    <IconBadge tone='info' size='sm'>
                      <MessageSquare />
                    </IconBadge>
                    <div>
                      <h3 className='text-sm font-semibold'>
                        {t('Playground Chat Defaults')}
                      </h3>
                      <SettingsDescription>
                        {t(
                          'Configure the default model and hide specific model IDs in Playground.'
                        )}
                      </SettingsDescription>
                    </div>
                  </div>
                  <SettingsFormGrid>
                    <div className='space-y-1.5'>
                      <Label
                        className='text-sm font-medium'
                        htmlFor='playground-default-model'
                      >
                        {t('Playground Default Model')}
                      </Label>
                      <Select
                        value={playgroundDefaultModel || '__system_default__'}
                        onValueChange={(next) =>
                          setPlaygroundDefaultModel(
                            String(next) === '__system_default__'
                              ? ''
                              : String(next)
                          )
                        }
                      >
                        <SelectTrigger
                          id='playground-default-model'
                          aria-label={t('Playground Default Model')}
                          className='w-full'
                        >
                          <SelectValue>
                            {playgroundDefaultModel
                              ? playgroundDefaultModelOptions.find(
                                  (option) =>
                                    option.value === playgroundDefaultModel
                                )?.label || playgroundDefaultModel
                              : t('System default')}
                          </SelectValue>
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value='__system_default__'>
                            {t('System default')}
                          </SelectItem>
                          {playgroundDefaultModelOptions.map((option) => (
                            <SelectItem key={option.value} value={option.value}>
                              {option.label}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <SettingsDescription>
                        {t(
                          'Default model preselected when opening the Playground chat.'
                        )}
                      </SettingsDescription>
                    </div>
                    <div className='space-y-1.5'>
                      <Label
                        className='text-sm font-medium'
                        htmlFor='playground-hidden-models'
                      >
                        {t('Hidden Models in Playground')}
                      </Label>
                      <MultiSelect
                        id='playground-hidden-models'
                        aria-label={t('Hidden Models in Playground')}
                        emptyText={modelEmptyText}
                        options={modelOptions}
                        selected={playgroundHiddenModelValues}
                        onChange={(values) =>
                          setPlaygroundHiddenModelsText(values.join(', '))
                        }
                        placeholder={t('Search models...')}
                      />
                      <SettingsDescription>
                        {t(
                          'Models selected here are hidden from the Playground model selector.'
                        )}
                      </SettingsDescription>
                    </div>
                  </SettingsFormGrid>
                </div>

                <div className='bg-card space-y-4 rounded-xl border p-5 shadow-2xs'>
                  <div className='flex items-center gap-3 border-b pb-3'>
                    <IconBadge tone='primary' size='sm'>
                      <HardDrive />
                    </IconBadge>
                    <div>
                      <h3 className='text-sm font-semibold'>
                        {t('Downloads Storage & Retention')}
                      </h3>
                      <SettingsDescription>
                        {t(
                          'Control disk limits and expiration for generated Playground files and archives.'
                        )}
                      </SettingsDescription>
                    </div>
                  </div>
                  <SettingsFormGrid>
                    <div className='space-y-1.5'>
                      <Label className='text-sm font-medium'>
                        {t('Max Playground Downloads Storage (GB)')}
                      </Label>
                      <Input
                        type='text'
                        inputMode='numeric'
                        value={downloadsMaxGlobalGBText}
                        onChange={(e) =>
                          setDownloadsMaxGlobalGBText(
                            e.target.value.replaceAll(/[^0-9]/g, '')
                          )
                        }
                      />
                      <SettingsDescription>
                        {t(
                          'Global disk quota for downloadable files and ZIP archives generated in Playground chats.'
                        )}
                      </SettingsDescription>
                    </div>
                    <div className='space-y-1.5'>
                      <Label className='text-sm font-medium'>
                        {t('Download Retention Period (Hours)')}
                      </Label>
                      <Input
                        type='text'
                        inputMode='numeric'
                        value={downloadsRetentionHoursText}
                        onChange={(e) =>
                          setDownloadsRetentionHoursText(
                            e.target.value.replaceAll(/[^0-9]/g, '')
                          )
                        }
                      />
                      <SettingsDescription>
                        {t(
                          'Generated download files expire and are automatically removed after this duration without notification.'
                        )}
                      </SettingsDescription>
                    </div>
                  </SettingsFormGrid>
                </div>
              </TabsContent>

              {/* Tab 2: Studio & Prompt Assistant */}
              <TabsContent value='studio' className='space-y-4'>
                <div className='bg-card space-y-4 rounded-xl border p-5 shadow-2xs'>
                  <div className='flex items-center gap-3 border-b pb-3'>
                    <IconBadge tone='chart-4' size='sm'>
                      <Sparkles />
                    </IconBadge>
                    <div className='min-w-0 flex-1'>
                      <h3 className='text-sm font-semibold'>
                        {t('Studio page')}
                      </h3>
                      <SettingsDescription>
                        {t('Shows the studio page in the dashboard menu.')}
                      </SettingsDescription>
                    </div>
                    <Switch
                      checked={studioEnabled}
                      onCheckedChange={setStudioEnabled}
                    />
                  </div>

                  {studioEnabled && (
                    <div className='space-y-1.5'>
                      <Label
                        className='text-sm font-medium'
                        htmlFor='studio-default-model'
                      >
                        {t('Studio Default Model')}
                      </Label>
                      <Select
                        value={studioDefaultModel || '__none__'}
                        onValueChange={(next) =>
                          setStudioDefaultModel(
                            String(next) === '__none__' ? '' : String(next)
                          )
                        }
                      >
                        <SelectTrigger
                          id='studio-default-model'
                          aria-label={t('Studio Default Model')}
                          className='w-full'
                        >
                          <SelectValue>
                            {studioDefaultModel
                              ? studioDefaultModelOptions.find(
                                  (option) =>
                                    option.value === studioDefaultModel
                                )?.label || studioDefaultModel
                              : t('None')}
                          </SelectValue>
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value='__none__'>{t('None')}</SelectItem>
                          {studioDefaultModelOptions.map((option) => (
                            <SelectItem key={option.value} value={option.value}>
                              {option.label}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <SettingsDescription>
                        {t(
                          'When configured, opening Studio automatically preselects this model and its corresponding mode (video or image).'
                        )}
                      </SettingsDescription>
                    </div>
                  )}
                </div>

                {/* Generation Assistant Model */}
                <div className='bg-card space-y-4 rounded-xl border p-5 shadow-2xs'>
                  <div className='flex items-start gap-3 border-b pb-3'>
                    <IconBadge tone='success' size='sm'>
                      <Bot />
                    </IconBadge>
                    <div className='min-w-0 flex-1'>
                      <div className='flex items-center gap-2'>
                        <h3 className='text-sm font-semibold'>
                          {t('Generation Assistant Model')}
                          <span className='text-destructive' aria-hidden='true'>
                            {' '}
                            *
                          </span>
                        </h3>
                        <Badge
                          variant='secondary'
                          className='border-emerald-500/30 bg-emerald-500/10 text-[11px] font-medium text-emerald-700 dark:text-emerald-400'
                        >
                          {t('Always on')}
                        </Badge>
                      </div>
                      <SettingsDescription className='mt-0.5'>
                        {t(
                          'Required - always on. Assists every generation in the Studio - it rewrites each prompt into an exhaustive, physics-consistent scene description before the job is submitted. Dialogue and quotes are preserved verbatim, in their original language. The model must support image (vision) input.'
                        )}
                      </SettingsDescription>
                    </div>
                  </div>

                  <div className='space-y-2'>
                    <Label className='text-sm font-medium'>
                      {t('Assistant Model')}
                      <span className='text-destructive' aria-hidden='true'>
                        {' '}
                        *
                      </span>
                    </Label>
                    <MultiSelect
                      aria-label={t('Assistant Model')}
                      emptyText={modelEmptyText}
                      onChange={(values) => {
                        setPromptOptimizerModel(
                          [
                            ...new Set(
                              values.map((v) => v.trim()).filter(Boolean)
                            ),
                          ].join(', ')
                        )
                      }}
                      options={modelOptions}
                      placeholder={t('Search models...')}
                      selected={promptOptimizerModel
                        .split(',')
                        .map((v) => v.trim())
                        .filter(Boolean)}
                    />
                    <SettingsDescription>
                      {t(
                        'Required. One or more vision-capable chat models. With several configured, the Studio shows a selector in the composer - the first model is the default.'
                      )}
                    </SettingsDescription>
                    <div className='rounded-lg bg-amber-500/10 px-3 py-2 text-xs leading-relaxed text-amber-800 dark:text-amber-300'>
                      {t(
                        'Note: Requests to this prompt enhancement model (and its internal search steps) are exempt from user rate limits and do not deduct from user balance.'
                      )}
                    </div>
                  </div>

                  <div className='space-y-2'>
                    <Label className='text-sm font-medium'>
                      {t('Assistant System Prompt')}
                    </Label>
                    <Textarea
                      rows={4}
                      value={promptOptimizerSystemPrompt}
                      onChange={(e) =>
                        setPromptOptimizerSystemPrompt(e.target.value)
                      }
                      placeholder={t(
                        'System instructions for prompt rewriting...'
                      )}
                    />
                    <SettingsDescription>
                      {t(
                        'Instructs the assistant. Dialogue and quotes are preserved verbatim, in their original language.'
                      )}
                    </SettingsDescription>
                  </div>
                </div>
              </TabsContent>
              <TabsContent value='access' className='space-y-4'>
                <div className='bg-card space-y-4 rounded-xl border p-5 shadow-2xs'>
                  <div className='flex items-start gap-3 border-b pb-3'>
                    <IconBadge tone='warning' size='sm'>
                      <ShieldCheck />
                    </IconBadge>
                    <div className='min-w-0 flex-1'>
                      <h3 className='text-sm font-semibold'>
                        {t('Discord Server Required')}
                      </h3>
                      <SettingsDescription className='mt-0.5'>
                        {t(
                          'Require Discord membership for selected models or IDs matching the regex (RE2) in the API, Playground and Studio. Clear both fields to remove the requirement.'
                        )}
                      </SettingsDescription>
                    </div>
                  </div>

                  {!discordGatePrereqsMet && (
                    <div className='flex items-start gap-2.5 rounded-lg bg-amber-500/10 px-3.5 py-3 text-sm text-amber-800 dark:text-amber-300'>
                      <AlertTriangle className='mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400' />
                      <div className='space-y-1'>
                        <div className='font-medium'>
                          {t('Discord Bot and Discord Login Required')}
                        </div>
                        <p className='text-xs leading-relaxed opacity-90'>
                          {discordGatePrerequisiteMessage}
                        </p>
                      </div>
                    </div>
                  )}

                  <div className='space-y-1.5'>
                    <Label className='text-sm font-medium'>{t('Models')}</Label>
                    <MultiSelect
                      aria-label={t('Models')}
                      emptyText={modelEmptyText}
                      options={modelOptions}
                      disabled={!discordGatePrereqsMet}
                      placeholder={t('Search models...')}
                      selected={studioDiscordGateModels
                        .split(',')
                        .map((id) => id.trim())
                        .filter(Boolean)}
                      onChange={(ids) =>
                        setStudioDiscordGateModels(ids.join(', '))
                      }
                    />
                  </div>

                  <div className='space-y-1.5'>
                    <Label htmlFor='gate-regex'>{t('Regex')}</Label>
                    <Input
                      id='gate-regex'
                      value={gateRegex}
                      maxLength={512}
                      disabled={!discordGatePrereqsMet}
                      placeholder='^premium-'
                      onChange={(event) => setGateRegex(event.target.value)}
                    />
                  </div>
                  {hasConditionalModels && (
                    <Button
                      type='button'
                      variant='outline'
                      size='sm'
                      onClick={() => {
                        setStudioDiscordGateModels('')
                        setGateRegex('')
                      }}
                    >
                      {t('Clear')}
                    </Button>
                  )}

                  {hasConditionalModels && (
                    <SettingsFormGrid>
                      <div className='space-y-1.5'>
                        <Label
                          className='text-sm font-medium'
                          htmlFor='gate-invite'
                        >
                          {t('Discord Invite URL')}
                        </Label>
                        <Input
                          id='gate-invite'
                          disabled={!discordGatePrereqsMet}
                          placeholder='https://discord.gg/your-invite'
                          value={studioDiscordGateInviteUrl}
                          onChange={(e) =>
                            setStudioDiscordGateInviteUrl(e.target.value)
                          }
                        />
                        <SettingsDescription>
                          {t(
                            'Permanent Discord invite link shown in the popup when users select a conditional model.'
                          )}
                        </SettingsDescription>
                      </div>
                      <div className='space-y-1.5'>
                        <Label
                          className='text-sm font-medium'
                          htmlFor='gate-guild'
                        >
                          {t('Discord Server (Guild) ID')}
                        </Label>
                        <Input
                          id='gate-guild'
                          disabled={!discordGatePrereqsMet}
                          placeholder='123456789012345678'
                          value={studioDiscordGateGuildId}
                          onChange={(e) =>
                            setStudioDiscordGateGuildId(e.target.value)
                          }
                        />
                        <SettingsDescription>
                          {t(
                            'The Discord Server ID checked every second by the Discord Bot to verify user membership.'
                          )}
                        </SettingsDescription>
                      </div>
                    </SettingsFormGrid>
                  )}
                </div>
              </TabsContent>

              {/* Tab 3: Image Generation Models */}
              <TabsContent value='image' className='space-y-4'>
                <div className='bg-card space-y-4 rounded-xl border p-5 shadow-2xs'>
                  <div className='flex items-center gap-3 border-b pb-3'>
                    <IconBadge tone='success' size='sm'>
                      <ImageIcon />
                    </IconBadge>
                    <div className='min-w-0 flex-1'>
                      <h3 className='text-sm font-semibold'>
                        {t('Image generation')}
                      </h3>
                      <SettingsDescription>
                        {t(
                          'Offers the image tool in the playground and the image tab of the studio.'
                        )}
                      </SettingsDescription>
                    </div>
                    <Switch
                      checked={imageEnabled}
                      onCheckedChange={setImageEnabled}
                    />
                  </div>

                  {imageEnabled && (
                    <div className='space-y-3'>
                      {imageModels.length === 0 && (
                        <div className='bg-muted/25 rounded-lg border border-dashed px-4 py-6 text-center'>
                          <SettingsDescription>
                            {t('No image model configured yet.')}
                          </SettingsDescription>
                        </div>
                      )}
                      {imageModels.map((model, index) => (
                        <ModelCard
                          index={index}
                          key={model._rowId}
                          mode='image'
                          modelOptions={modelOptions}
                          onChange={(next) =>
                            setImageModels((prev) =>
                              prev.map((item, i) => (i === index ? next : item))
                            )
                          }
                          onRemove={() =>
                            setImageModels((prev) =>
                              prev.filter((_, i) => i !== index)
                            )
                          }
                          value={model}
                        />
                      ))}
                      <Button
                        onClick={() => addModel('image')}
                        size='sm'
                        type='button'
                        variant='outline'
                      >
                        <PlusIcon className='size-4' />
                        {t('Add image model')}
                      </Button>
                    </div>
                  )}
                </div>
              </TabsContent>

              {/* Tab 4: Video Generation Models */}
              <TabsContent value='video' className='space-y-4'>
                <div className='bg-card space-y-4 rounded-xl border p-5 shadow-2xs'>
                  <div className='flex items-center gap-3 border-b pb-3'>
                    <IconBadge tone='warning' size='sm'>
                      <Film />
                    </IconBadge>
                    <div className='min-w-0 flex-1'>
                      <h3 className='text-sm font-semibold'>
                        {t('Video generation')}
                      </h3>
                      <SettingsDescription>
                        {t(
                          'Offers the video tool in the playground and the video tab of the studio.'
                        )}
                      </SettingsDescription>
                    </div>
                    <Switch
                      checked={videoEnabled}
                      onCheckedChange={setVideoEnabled}
                    />
                  </div>

                  {videoEnabled && (
                    <div className='space-y-3'>
                      {videoModels.length === 0 && (
                        <div className='bg-muted/25 rounded-lg border border-dashed px-4 py-6 text-center'>
                          <SettingsDescription>
                            {t('No video model configured yet.')}
                          </SettingsDescription>
                        </div>
                      )}
                      {videoModels.map((model, index) => (
                        <ModelCard
                          index={index}
                          key={model._rowId}
                          mode='video'
                          modelOptions={modelOptions}
                          onChange={(next) =>
                            setVideoModels((prev) =>
                              prev.map((item, i) => (i === index ? next : item))
                            )
                          }
                          onRemove={() =>
                            setVideoModels((prev) =>
                              prev.filter((_, i) => i !== index)
                            )
                          }
                          value={model}
                        />
                      ))}
                      <Button
                        onClick={() => addModel('video')}
                        size='sm'
                        type='button'
                        variant='outline'
                      >
                        <PlusIcon className='size-4' />
                        {t('Add video model')}
                      </Button>
                    </div>
                  )}
                </div>
              </TabsContent>

              {/* Tab 5: Code Execution Sandbox */}
              <TabsContent value='sandbox' className='space-y-4'>
                <div className='bg-card space-y-4 rounded-xl border p-5 shadow-2xs'>
                  <div className='flex items-center gap-3 border-b pb-3'>
                    <IconBadge tone='info' size='sm'>
                      <Terminal />
                    </IconBadge>
                    <div className='min-w-0 flex-1'>
                      <h3 className='text-sm font-semibold'>
                        {t('Code Execution Sandbox')}
                      </h3>
                      <SettingsDescription>
                        {t(
                          'Run code in an isolated Linux environment with server-enforced resource and network limits. KVM mode provides guest root in a separate virtual machine.'
                        )}
                      </SettingsDescription>
                    </div>
                    <Switch
                      checked={codeExecutionEnabled}
                      onCheckedChange={setCodeExecutionEnabled}
                    />
                  </div>

                  {codeExecutionEnabled && (
                    <div className='space-y-3'>
                      <SettingsSwitchRow>
                        <SettingsSwitchContent>
                          <Label htmlFor='sandbox-server-ip'>
                            {t('Use the server IP for sandbox addresses')}
                          </Label>
                          <SettingsDescription>
                            {t(
                              'Disable to bind sandbox traffic to your assigned public addresses or routed IPv4/IPv6 prefixes. Exhausted pools share addresses; large prefixes are allocated on demand.'
                            )}
                          </SettingsDescription>
                        </SettingsSwitchContent>
                        <Switch
                          id='sandbox-server-ip'
                          checked={codeExecUseServerIP}
                          onCheckedChange={setCodeExecUseServerIP}
                        />
                      </SettingsSwitchRow>
                      {!codeExecUseServerIP && (
                        <div className='space-y-2'>
                          <Label htmlFor='sandbox-ip-pool'>
                            {t('Sandbox source IP pool')}
                          </Label>
                          <SandboxIPPoolDialog
                            value={codeExecSourceIPPool}
                            onChange={setCodeExecSourceIPPool}
                          />
                          <Textarea
                            id='sandbox-ip-pool'
                            value={codeExecSourceIPPool}
                            onChange={(e) =>
                              setCodeExecSourceIPPool(e.target.value)
                            }
                            rows={4}
                          />
                          <SettingsDescription>
                            {t(
                              'One assigned public IP or routed prefix per line. Configure routing on the server first; this setting does not obtain or announce addresses.'
                            )}
                          </SettingsDescription>
                        </div>
                      )}
                    </div>
                  )}
                  {codeExecutionEnabled && (
                    <div className='grid gap-4 lg:grid-cols-2'>
                      <div className='bg-muted/20 space-y-3 rounded-xl border p-4'>
                        <Label className='text-muted-foreground text-xs font-semibold tracking-wide uppercase'>
                          {t('Per-container resource limits')}
                        </Label>
                        <div className='grid gap-3 sm:grid-cols-2'>
                          <div className='space-y-1.5'>
                            <Label htmlFor='sandbox-swap'>
                              {t('Swap Limit per Container (MB)')}
                            </Label>
                            <Input
                              id='sandbox-swap'
                              type='number'
                              min={0}
                              max={65536}
                              value={codeExecPerSwapText}
                              onChange={(e) =>
                                setCodeExecPerSwapText(e.target.value)
                              }
                              aria-invalid={
                                codeExecPerSwap < 0 || codeExecPerSwap > 65536
                              }
                            />
                            <p className='text-muted-foreground text-xs'>
                              {t(
                                'Maximum swap space per sandbox. Zero disables swap. KVM uses a private swap disk; other runtimes require host swap.'
                              )}
                            </p>
                          </div>
                          <div className='space-y-1.5'>
                            <Label className='text-sm font-medium'>
                              {t('RAM Limit per Container (MB)')}
                            </Label>
                            <Input
                              type='text'
                              inputMode='numeric'
                              value={codeExecPerRAMText}
                              onChange={(e) =>
                                setCodeExecPerRAMText(
                                  e.target.value.replaceAll(/[^0-9]/g, '')
                                )
                              }
                              aria-invalid={sandboxLimitErrors.ram}
                            />
                            {codeExecPerRAM > codeExecGlobalRAM && (
                              <p className='text-destructive text-xs'>
                                {t('Cannot exceed Global Max RAM')}
                              </p>
                            )}
                          </div>
                          <div className='space-y-1.5'>
                            <Label className='text-sm font-medium'>
                              {t('Storage Limit per Container (MB)')}
                            </Label>
                            <Input
                              type='text'
                              inputMode='numeric'
                              value={codeExecPerStorageText}
                              onChange={(e) =>
                                setCodeExecPerStorageText(
                                  e.target.value.replaceAll(/[^0-9]/g, '')
                                )
                              }
                              aria-invalid={sandboxLimitErrors.storage}
                            />
                            {codeExecPerStorage > codeExecGlobalStorage && (
                              <p className='text-destructive text-xs'>
                                {t('Cannot exceed Global Max Storage')}
                              </p>
                            )}
                            <SettingsDescription>
                              {t(
                                'In KVM mode this is the entire virtual disk, including the operating system. The disk must fit the installed guest image; 4096 MB is recommended.'
                              )}
                            </SettingsDescription>
                          </div>
                          <div className='space-y-1.5'>
                            <Label className='text-sm font-medium'>
                              {t('CPU Limit per Container (%)')}
                            </Label>
                            <Input
                              type='text'
                              inputMode='numeric'
                              value={codeExecPerCPUText}
                              onChange={(e) =>
                                setCodeExecPerCPUText(
                                  e.target.value.replaceAll(/[^0-9]/g, '')
                                )
                              }
                              aria-invalid={sandboxLimitErrors.cpu}
                            />
                            <p className='text-muted-foreground text-xs'>
                              {t(
                                '100% equals one CPU core; 50% is half a core, 400% is four cores. The guest shows at least one vCPU; cpu.max and /etc/sandbox-resources.json show the time quota.'
                              )}
                            </p>
                            {codeExecPerCPU > codeExecGlobalCPU && (
                              <p className='text-destructive text-xs'>
                                {t('Cannot exceed Global Max CPU')}
                              </p>
                            )}
                          </div>
                          <div className='space-y-1.5'>
                            <Label className='text-sm font-medium'>
                              {t('Execution Timeout')}
                            </Label>
                            <div className='flex items-center gap-2'>
                              <Input
                                type='text'
                                inputMode='numeric'
                                value={codeExecTimeoutValText}
                                onChange={(e) =>
                                  setCodeExecTimeoutValText(
                                    e.target.value.replaceAll(/[^0-9]/g, '')
                                  )
                                }
                                className='flex-1'
                              />
                              <Select
                                value={codeExecTimeoutUnit}
                                onValueChange={(v) => {
                                  if (
                                    v === 'seconds' ||
                                    v === 'minutes' ||
                                    v === 'hours'
                                  ) {
                                    setCodeExecTimeoutUnit(v)
                                  }
                                }}
                              >
                                <SelectTrigger className='w-28'>
                                  <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                  <SelectItem value='seconds'>
                                    {t('Seconds')}
                                  </SelectItem>
                                  <SelectItem value='minutes'>
                                    {t('Minutes')}
                                  </SelectItem>
                                  <SelectItem value='hours'>
                                    {t('Hours')}
                                  </SelectItem>
                                </SelectContent>
                              </Select>
                            </div>
                          </div>
                          {bandwidthFields.map((field) => (
                            <div key={field.id} className='min-w-0 space-y-1.5'>
                              <Label htmlFor={field.id}>{field.label}</Label>
                              <div className='flex items-center gap-2'>
                                <Input
                                  id={field.id}
                                  type='number'
                                  min={field.min}
                                  max={field.max}
                                  step={1}
                                  value={field.draft.value}
                                  aria-invalid={field.invalid}
                                  aria-describedby={`${field.id}-help`}
                                  onChange={(e) =>
                                    field.onChange({
                                      ...field.draft,
                                      value: e.target.value,
                                    })
                                  }
                                />
                                <Select
                                  value={field.draft.unit}
                                  items={bandwidthUnits}
                                  onValueChange={(unit) => {
                                    if (unit !== null) {
                                      field.onChange({ ...field.draft, unit })
                                    }
                                  }}
                                >
                                  <SelectTrigger
                                    aria-label={field.unitLabel}
                                    className='w-28 shrink-0'
                                  >
                                    <SelectValue />
                                  </SelectTrigger>
                                  <SelectContent>
                                    {bandwidthUnits.map((item) => (
                                      <SelectItem
                                        key={item.value}
                                        value={item.value}
                                      >
                                        {item.label}
                                      </SelectItem>
                                    ))}
                                  </SelectContent>
                                </Select>
                              </div>
                              <p
                                id={`${field.id}-help`}
                                className={
                                  field.invalid
                                    ? 'text-destructive text-xs'
                                    : 'text-muted-foreground text-xs'
                                }
                              >
                                {field.invalid
                                  ? t(
                                      'Bandwidth must be a whole number between 1 KiB/s and 1 GiB/s.'
                                    )
                                  : t(
                                      'Per execution, shared by all sandbox connections. Upload sends data; download receives data. Maximum burst: 32 KiB.'
                                    )}
                              </p>
                            </div>
                          ))}
                        </div>
                      </div>

                      <div className='bg-muted/20 space-y-3 rounded-xl border p-4'>
                        <Label className='text-muted-foreground text-xs font-semibold tracking-wide uppercase'>
                          {t('Global server resource caps')}
                        </Label>
                        <div className='grid gap-3 sm:grid-cols-2'>
                          <div className='space-y-1.5'>
                            <Label className='text-sm font-medium'>
                              {t('Global Max RAM (MB)')}
                            </Label>
                            <Input
                              type='text'
                              inputMode='numeric'
                              value={codeExecGlobalRAMText}
                              onChange={(e) =>
                                setCodeExecGlobalRAMText(
                                  e.target.value.replaceAll(/[^0-9]/g, '')
                                )
                              }
                              aria-invalid={sandboxLimitErrors.ram}
                            />
                          </div>
                          <div className='space-y-1.5'>
                            <Label className='text-sm font-medium'>
                              {t('Global Max Storage (MB)')}
                            </Label>
                            <Input
                              type='text'
                              inputMode='numeric'
                              value={codeExecGlobalStorageText}
                              onChange={(e) =>
                                setCodeExecGlobalStorageText(
                                  e.target.value.replaceAll(/[^0-9]/g, '')
                                )
                              }
                              aria-invalid={sandboxLimitErrors.storage}
                            />
                          </div>
                          <div className='space-y-1.5 sm:col-span-2'>
                            <Label className='text-sm font-medium'>
                              {t('Global Max CPU (%)')}
                            </Label>
                            <Input
                              type='text'
                              inputMode='numeric'
                              value={codeExecGlobalCPUText}
                              onChange={(e) =>
                                setCodeExecGlobalCPUText(
                                  e.target.value.replaceAll(/[^0-9]/g, '')
                                )
                              }
                              aria-invalid={sandboxLimitErrors.cpu}
                            />
                            <SettingsDescription>
                              {t(
                                'Multi-core total percentage (e.g. 400% = 4 CPU cores, max 6400%).'
                              )}
                            </SettingsDescription>
                          </div>
                        </div>
                      </div>
                    </div>
                  )}
                </div>
              </TabsContent>
            </Tabs>
          </div>
        )}
      </SettingsForm>
    </SettingsSection>
  )
}
