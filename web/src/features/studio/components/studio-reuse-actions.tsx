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
import type { MediaModelRuntime } from '@/features/playground/types'

import {
  getEligibleStudioModels,
  getStudioReuseInputs,
  type StudioReuseAction,
  type StudioReuseInputs,
} from '../lib/generation-reuse'
import type { StudioItem } from '../types'

/** Available on both the stage and persisted history, including after remount. */
export function StudioReuseActions(props: {
  item: StudioItem
  models: MediaModelRuntime[]
  resultUrl?: string
  disabled?: boolean
  onConfirm: (
    inputs: StudioReuseInputs,
    model: MediaModelRuntime
  ) => Promise<void>
}) {
  const { t } = useTranslation()
  const [action, setAction] = useState<StudioReuseAction | null>(null)
  const [modelId, setModelId] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState(false)
  const inputs = getStudioReuseInputs(
    props.item,
    action ?? 'recreate',
    props.resultUrl
  )
  const models = getEligibleStudioModels(inputs, props.item.mode, props.models)
  const selected = models.find((model) => model.model === modelId)
  const openAction = (next: StudioReuseAction) => {
    const nextInputs = getStudioReuseInputs(props.item, next, props.resultUrl)
    const eligible = getEligibleStudioModels(
      nextInputs,
      props.item.mode,
      props.models
    )
    setModelId(
      eligible.find((model) => model.model === props.item.settings.model)
        ?.model ??
        eligible[0]?.model ??
        ''
    )
    setError(false)
    setAction(next)
  }
  const confirm = async () => {
    if (!selected || busy || props.disabled) return
    setBusy(true)
    setError(false)
    try {
      await props.onConfirm(inputs, selected)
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
              {t(
                'Replace the composer with the saved inputs. Review them and press Generate to create a new result. The original is kept.'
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
                  {model.display_name || model.model}
                </option>
              ))}
            </select>
          </label>
          {models.length === 0 && (
            <p role='status' className='text-muted-foreground text-sm'>
              {t('No available model supports all saved settings and inputs.')}
            </p>
          )}
          {error && (
            <p role='alert' className='text-destructive text-sm'>
              {t(
                'Could not restore the inputs. Local media may exceed the upload limit or no longer be available. Try again.'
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
              disabled={!selected || busy || props.disabled}
              onClick={() => void confirm()}
            >
              {t('Load into composer')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
