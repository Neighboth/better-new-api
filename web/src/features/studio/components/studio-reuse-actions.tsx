import { PencilIcon, PlusIcon, RotateCcwIcon, XIcon } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import type { MediaModelRuntime } from '@/features/playground/types'

import { uploadStudioReference } from '../api'
import {
  getEligibleStudioModels,
  getStudioReuseInputs,
  type StudioReuseAction,
  type StudioReuseInputs,
} from '../lib/generation-reuse'
import { resolveEffectiveModelOptions } from '../lib/model-constraints'
import {
  referenceFileAccept,
  referenceFileAllowed,
  referenceFileLimitMiB,
} from '../lib/reference-files'
import type { StudioItem } from '../types'

type EditMedia = {
  images: string[]
  audio: string[]
  video: string[]
  startFrame: string
  endFrame: string
}

const EMPTY_MEDIA: EditMedia = {
  images: [],
  audio: [],
  video: [],
  startFrame: '',
  endFrame: '',
}

function mediaFromInputs(inputs: StudioReuseInputs): EditMedia {
  return {
    images: inputs.details?.referenceImages ?? [],
    audio: inputs.details?.referenceAudios ?? [],
    video: inputs.details?.referenceVideos ?? [],
    startFrame: inputs.details?.startFrame ?? '',
    endFrame: inputs.details?.endFrame ?? '',
  }
}

/** Available on both the stage and persisted history, including after remount. */
export function StudioReuseActions(props: {
  item: StudioItem
  models: MediaModelRuntime[]
  resultUrl?: string
  disabled?: boolean
  onConfirm: (
    inputs: StudioReuseInputs,
    model: MediaModelRuntime,
    action: StudioReuseAction
  ) => Promise<void>
}) {
  const { t } = useTranslation()
  const [action, setAction] = useState<StudioReuseAction | null>(null)
  const [modelId, setModelId] = useState('')
  const [busy, setBusy] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [error, setError] = useState(false)
  const [instructions, setInstructions] = useState('')
  const [media, setMedia] = useState<EditMedia>(EMPTY_MEDIA)
  const inputs = getStudioReuseInputs(
    props.item,
    action ?? 'recreate',
    props.resultUrl
  )
  const models = getEligibleStudioModels(
    inputs,
    props.item.mode,
    props.models,
    action !== 'edit'
  )
  const selected = models.find((model) => model.model === modelId)
  const counts = {
    images: media.images.length,
    audio: media.audio.length,
    video: media.video.length,
  }
  const effective = resolveEffectiveModelOptions(
    selected ?? {},
    Number(inputs.settings.duration),
    String(inputs.settings.quality ?? ''),
    String(inputs.settings.ratio ?? ''),
    counts
  )
  const promptLimit = effective.maxPromptLength
  const invalidInstructions =
    action === 'edit' &&
    (!instructions.trim() || instructions.length > promptLimit)
  const weightedReferences =
    counts.images * effective.referenceImageWeight +
    counts.audio * effective.referenceAudioWeight +
    counts.video * effective.referenceVideoWeight
  const mediaInvalid =
    action === 'edit' &&
    selected !== undefined &&
    (counts.images > effective.maxReferenceImages ||
      counts.audio > effective.maxAudioReferences ||
      counts.video > effective.maxVideoReferences ||
      (effective.maxTotalReferences > 0 &&
        weightedReferences > effective.maxTotalReferences) ||
      (Boolean(media.startFrame || media.endFrame) &&
        !selected.reference_image))
  const openAction = (next: StudioReuseAction) => {
    const nextInputs = getStudioReuseInputs(props.item, next, props.resultUrl)
    const eligible = getEligibleStudioModels(
      nextInputs,
      props.item.mode,
      props.models,
      next !== 'edit'
    )
    setModelId(
      eligible.find((model) => model.model === nextInputs.settings.model)
        ?.model ??
        eligible[0]?.model ??
        ''
    )
    setError(false)
    setInstructions('')
    setMedia(next === 'edit' ? mediaFromInputs(nextInputs) : EMPTY_MEDIA)
    setAction(next)
  }
  const uploadMedia = async (
    files: FileList | null,
    kind: 'image' | 'audio' | 'video'
  ) => {
    if (!selected || !files || files.length === 0) return
    const mediaSpecs = {
      image: {
        key: 'images',
        cap: effective.maxReferenceImages,
        weight: effective.referenceImageWeight,
        emptyMessage: t(
          'This model does not accept reference images at these settings.'
        ),
      },
      audio: {
        key: 'audio',
        cap: effective.maxAudioReferences,
        weight: effective.referenceAudioWeight,
        emptyMessage: t('This model does not accept audio references.'),
      },
      video: {
        key: 'video',
        cap: effective.maxVideoReferences,
        weight: effective.referenceVideoWeight,
        emptyMessage: t('This model does not accept video references.'),
      },
    } as const
    const spec = mediaSpecs[kind]
    if (spec.cap <= 0) {
      toast.error(spec.emptyMessage)
      return
    }
    const combinedRoom =
      effective.maxTotalReferences > 0
        ? Math.floor(
            (effective.maxTotalReferences - weightedReferences) /
              Math.max(1, spec.weight)
          )
        : Number.POSITIVE_INFINITY
    const room = Math.max(
      0,
      Math.min(spec.cap - counts[spec.key], combinedRoom)
    )
    const all = [...files]
    const location = { model: selected.model, mode: props.item.mode }
    const formatOk = (file: File) =>
      referenceFileAllowed(selected.reference_file_limits, file.name)
    const sizeOk = (file: File) =>
      file.size <=
      referenceFileLimitMiB(selected.reference_file_limits, file.name, kind) *
        2 ** 20
    const badFormat = all.filter((file) => !formatOk(file)).length
    if (badFormat > 0) {
      toast.error(
        t(
          '{{count}} reference file(s) use a format that is not allowed for the selected model.',
          { count: badFormat }
        )
      )
    }
    const allowed = all.filter(formatOk)
    const badSize = allowed.filter((file) => !sizeOk(file)).length
    if (badSize > 0) {
      toast.error(
        t(
          'Reference files exceed the model format limits ({{count}} skipped).',
          { count: badSize }
        )
      )
    }
    const accepted = allowed.filter(sizeOk).slice(0, room)
    if (accepted.length === 0) {
      toast.info(
        t(
          'The model accepts at most {{max}} reference file(s) at these settings.',
          { max: spec.cap }
        )
      )
      return
    }
    setUploading(true)
    try {
      const urls = await Promise.all(
        accepted.map((file) => uploadStudioReference(file, location))
      )
      setMedia((prev) => ({
        ...prev,
        [spec.key]: [...new Set([...prev[spec.key], ...urls])].slice(
          0,
          spec.cap
        ),
      }))
    } catch {
      toast.error(t('Failed to read one of the files.'))
    } finally {
      setUploading(false)
    }
  }
  const uploadFrame = async (
    file: File | undefined,
    frame: 'startFrame' | 'endFrame'
  ) => {
    if (!selected || !file || uploading) return
    if (!referenceFileAllowed(selected.reference_file_limits, file.name)) {
      toast.error(
        t('This reference format is not allowed for the selected model.')
      )
      return
    }
    const limit = referenceFileLimitMiB(
      selected.reference_file_limits,
      file.name,
      'image'
    )
    if (file.size > limit * 2 ** 20) {
      toast.error(
        t('Reference file exceeds the model limit ({{limit}} MiB).', { limit })
      )
      return
    }
    setUploading(true)
    try {
      const url = await uploadStudioReference(file, {
        model: selected.model,
        mode: props.item.mode,
      })
      setMedia((prev) => ({ ...prev, [frame]: url }))
    } catch {
      toast.error(t('Failed to read one of the files.'))
    } finally {
      setUploading(false)
    }
  }
  const removeReference = (key: 'images' | 'audio' | 'video', url: string) => {
    setMedia((prev) => ({
      ...prev,
      [key]: prev[key].filter((value) => value !== url),
    }))
  }
  const confirm = async () => {
    if (
      !selected ||
      !action ||
      invalidInstructions ||
      mediaInvalid ||
      busy ||
      uploading ||
      props.disabled
    ) {
      return
    }
    setBusy(true)
    setError(false)
    const details =
      action === 'edit'
        ? {
            ...inputs.details,
            referenceImages: media.images,
            referenceAudios: media.audio,
            referenceVideos: media.video,
            startFrame: media.startFrame || undefined,
            endFrame: media.endFrame || undefined,
          }
        : inputs.details
    try {
      await props.onConfirm(
        action === 'edit'
          ? { ...inputs, details, prompt: instructions.trim() }
          : inputs,
        selected,
        action
      )
      setAction(null)
    } catch {
      setError(true)
    } finally {
      setBusy(false)
    }
  }
  const renderReferences = (
    key: 'images' | 'audio' | 'video',
    kind: 'image' | 'audio' | 'video',
    label: string
  ) => (
    <div className='min-w-0 space-y-1.5'>
      <div className='flex items-center justify-between gap-2'>
        <span className='text-muted-foreground text-xs font-medium'>
          {label}: {media[key].length}
        </span>
        <label
          className={`inline-flex cursor-pointer items-center gap-1 rounded-md border border-dashed px-2 py-1 text-[11px] transition ${
            uploading ? 'pointer-events-none opacity-50' : ''
          }`}
        >
          <PlusIcon className='size-3' aria-hidden='true' />
          {t('Upload')}
          <input
            type='file'
            multiple
            aria-label={`${label} ${t('Upload')}`}
            accept={referenceFileAccept(selected?.reference_file_limits, kind)}
            className='hidden'
            disabled={uploading}
            onChange={(event) => {
              const files = event.target.files
              event.target.value = ''
              void uploadMedia(files, kind)
            }}
          />
        </label>
      </div>
      {media[key].length > 0 && (
        <ul className='flex flex-wrap gap-1'>
          {media[key].map((url) => (
            <li
              key={url}
              className='bg-background flex max-w-full items-center gap-1 rounded border px-1.5 py-0.5 text-[10px]'
            >
              <span className='max-w-40 truncate font-mono'>{url}</span>
              <button
                type='button'
                aria-label={`${t('Remove')} ${url}`}
                className='text-muted-foreground hover:text-destructive'
                onClick={() => removeReference(key, url)}
              >
                <XIcon className='size-3' aria-hidden='true' />
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
  return (
    <>
      <Button
        variant='ghost'
        size='icon-sm'
        title={t('Recreate')}
        aria-label={t('Recreate')}
        className='text-muted-foreground hover:text-foreground'
        disabled={props.disabled || props.item.status === 'pending'}
        onClick={() => openAction('recreate')}
      >
        <RotateCcwIcon aria-hidden='true' className='size-3.5' />
      </Button>
      <Button
        variant='ghost'
        size='icon-sm'
        title={t('Edit')}
        aria-label={t('Edit')}
        className='text-muted-foreground hover:text-foreground'
        disabled={
          props.disabled || props.item.status !== 'ready' || !props.resultUrl
        }
        onClick={() => openAction('edit')}
      >
        <PencilIcon aria-hidden='true' className='size-3.5' />
      </Button>
      <Dialog
        open={action !== null}
        onOpenChange={(open) => {
          if (!open && !busy) setAction(null)
        }}
      >
        <DialogContent className='max-h-[85vh] overflow-y-auto sm:max-w-md'>
          <DialogHeader>
            <DialogTitle>
              {action === 'edit'
                ? t('Edit generation')
                : t('Recreate generation')}
            </DialogTitle>
            <DialogDescription>
              {action === 'edit'
                ? t(
                    'Start a new edit using this result and your instructions. The original is kept.'
                  )
                : t(
                    'Start a new generation with the saved inputs. The old result is removed only after the new result succeeds.'
                  )}
            </DialogDescription>
          </DialogHeader>
          <div className='flex min-w-0 flex-col gap-2 text-sm'>
            <span id='studio-reuse-model-label'>{t('Model')}</span>
            <Select
              value={selected?.model ?? ''}
              disabled={busy || models.length === 0}
              onValueChange={(value) => setModelId(String(value ?? ''))}
            >
              <SelectTrigger
                aria-labelledby='studio-reuse-model-label'
                className='border-border/60 bg-background h-8 w-full rounded-lg border px-3 text-sm font-medium'
              >
                <SelectValue placeholder={t('Select Model')}>
                  {selected
                    ? selected.display_name?.trim() || selected.model
                    : t('Select Model')}
                </SelectValue>
              </SelectTrigger>
              <SelectContent>
                {models.map((model) => (
                  <SelectItem key={model.model} value={model.model}>
                    {model.display_name?.trim() || model.model}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          {action === 'edit' && (
            <>
              <div className='border-border/60 bg-muted/30 space-y-2 rounded-lg border p-3 text-xs'>
                <p className='text-foreground font-medium'>
                  {t(
                    'Saved reference inputs are preserved for this generation.'
                  )}
                </p>
                <div className='space-y-2'>
                  {renderReferences('images', 'image', t('Reference images'))}
                  {selected?.audio_reference &&
                    renderReferences('audio', 'audio', t('Audio references'))}
                  {selected?.video_reference &&
                    renderReferences('video', 'video', t('Video references'))}
                  {selected?.reference_image && (
                    <div className='grid grid-cols-2 gap-2'>
                      {(
                        [
                          ['startFrame', t('Start frame')],
                          ['endFrame', t('End frame')],
                        ] as const
                      ).map(([key, label]) => (
                        <div key={key} className='min-w-0 space-y-1'>
                          <div className='text-muted-foreground text-[11px] font-medium'>
                            {label}
                          </div>
                          {media[key] ? (
                            <div className='bg-background flex items-center gap-1 rounded border px-1.5 py-1'>
                              <span className='min-w-0 flex-1 truncate font-mono text-[10px]'>
                                {media[key]}
                              </span>
                              <button
                                type='button'
                                aria-label={`${t('Clear')} ${label}`}
                                className='text-muted-foreground hover:text-destructive'
                                onClick={() =>
                                  setMedia((prev) => ({ ...prev, [key]: '' }))
                                }
                              >
                                <XIcon className='size-3' aria-hidden='true' />
                              </button>
                            </div>
                          ) : (
                            <label className='hover:bg-background flex cursor-pointer items-center justify-center gap-1 rounded border border-dashed px-2 py-1 text-[11px]'>
                              <PlusIcon className='size-3' aria-hidden='true' />
                              {t('Upload')}
                              <input
                                type='file'
                                aria-label={`${label} ${t('Upload')}`}
                                accept={referenceFileAccept(
                                  selected?.reference_file_limits,
                                  'image'
                                )}
                                className='hidden'
                                disabled={uploading}
                                onChange={(event) => {
                                  const file = event.target.files?.[0]
                                  event.target.value = ''
                                  void uploadFrame(file, key)
                                }}
                              />
                            </label>
                          )}
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              </div>
              {mediaInvalid && (
                <p role='alert' className='text-destructive text-xs'>
                  {t(
                    'The selected model does not accept the current references and frames.'
                  )}
                </p>
              )}
              <label className='flex flex-col gap-2 text-sm'>
                {t('Editing instructions')}
                <Textarea
                  aria-label={t('Editing instructions')}
                  value={instructions}
                  maxLength={promptLimit}
                  disabled={busy}
                  aria-invalid={instructions.length > promptLimit}
                  onChange={(event) => setInstructions(event.target.value)}
                />
                <span
                  className={`text-xs ${instructions.length > promptLimit ? 'text-destructive' : 'text-muted-foreground'}`}
                >
                  {instructions.length} / {promptLimit}
                </span>
              </label>
            </>
          )}
          {models.length === 0 && (
            <p role='status' className='text-muted-foreground text-sm'>
              {t('No available model supports all saved settings and inputs.')}
            </p>
          )}
          {error && (
            <p role='alert' className='text-destructive text-sm'>
              {t(
                'Could not start the generation. Check model access and saved media, then try again. The original is kept.'
              )}
            </p>
          )}
          <DialogFooter>
            <Button
              variant='outline'
              disabled={busy}
              onClick={() => setAction(null)}
            >
              {t('Cancel')}
            </Button>
            <Button
              disabled={
                !selected ||
                invalidInstructions ||
                mediaInvalid ||
                busy ||
                uploading ||
                props.disabled
              }
              onClick={() => void confirm()}
            >
              {action === 'edit' ? t('Start editing') : t('Recreate now')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
