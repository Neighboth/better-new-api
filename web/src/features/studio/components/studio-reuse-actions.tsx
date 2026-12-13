import { PencilIcon, RotateCcwIcon } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Textarea } from '@/components/ui/textarea'
import type { MediaModelRuntime } from '@/features/playground/types'

import {
  getEligibleStudioModels,
  getStudioReuseInputs,
  type StudioReuseAction,
  type StudioReuseInputs,
} from '../lib/generation-reuse'
import { resolveEffectiveModelOptions } from '../lib/model-constraints'
import type { StudioItem } from '../types'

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
  const [error, setError] = useState(false)
  const [instructions, setInstructions] = useState('')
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
  const promptLimit = resolveEffectiveModelOptions(
    selected ?? {},
    Number(inputs.settings.duration),
    String(inputs.settings.quality ?? ''),
    String(inputs.settings.ratio ?? ''),
    {
      images: inputs.details?.referenceImages?.length ?? 0,
      audio: inputs.details?.referenceAudios?.length ?? 0,
      video: inputs.details?.referenceVideos?.length ?? 0,
    }
  ).maxPromptLength
  const invalidInstructions =
    action === 'edit' &&
    (!instructions.trim() || instructions.length > promptLimit)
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
    setAction(next)
  }
  const confirm = async () => {
    if (!selected || !action || invalidInstructions || busy || props.disabled) {
      return
    }
    setBusy(true)
    setError(false)
    try {
      await props.onConfirm(
        action === 'edit' ? { ...inputs, prompt: instructions.trim() } : inputs,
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
  return (
    <>
      <Button
        variant='ghost'
        size='icon-sm'
        title={t('Recreate')}
        aria-label={t('Recreate')}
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
          <label className='flex min-w-0 flex-col gap-2 text-sm'>
            {t('Model')}
            <select
              aria-label={t('Model')}
              className='bg-background h-9 w-full min-w-0 rounded-md border px-2'
              value={selected?.model ?? ''}
              disabled={busy || models.length === 0}
              onChange={(event) => setModelId(event.target.value)}
            >
              {models.map((model) => (
                <option key={model.model} value={model.model}>
                  {model.display_name?.trim() || model.model}
                </option>
              ))}
            </select>
          </label>
          {action === 'edit' && (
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
            </label>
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
                !selected || invalidInstructions || busy || props.disabled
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
