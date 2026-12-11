import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import type { MediaModelRuntime } from '@/features/playground/types'

import type { StudioItem } from '../../types'
import { StudioReuseActions } from '../studio-reuse-actions'

const item: StudioItem = {
  id: 'saved-video',
  mode: 'video',
  prompt: 'A quiet lake',
  createdAt: 1000,
  status: 'ready',
  urls: ['/uploads/videos/42/result.mp4'],
  settings: { model: 'old-model', duration: 5 },
  details: {
    startFrame: '/uploads/videos/42/studio-ref-start.png',
    endFrame: '/uploads/videos/42/studio-ref-end.png',
    referenceImages: ['/uploads/videos/42/studio-ref-image.png'],
    referenceAudios: ['/uploads/videos/42/studio-ref-audio.wav'],
    negativePrompt: 'no blur',
    seed: 0,
  },
}
const models: MediaModelRuntime[] = [
  { model: 'text-only', durations: [5] },
  {
    model: 'new-model',
    display_name: 'Lake editor',
    edit_mode: 'supported',
    reference_image: true,
    audio_reference: true,
    durations: [5],
  },
  {
    model: 'fallback-id',
    edit_mode: 'supported',
    reference_image: true,
    audio_reference: true,
    durations: [5],
  },
]
afterEach(cleanup)

it('requires confirmation and a compatible model before loading persisted inputs', async () => {
  const user = userEvent.setup()
  const onConfirm = vi.fn().mockResolvedValue(undefined)
  const view = render(
    <StudioReuseActions
      item={item}
      models={models}
      resultUrl={item.urls[0]}
      onConfirm={onConfirm}
    />
  )
  view.unmount()
  render(
    <StudioReuseActions
      item={JSON.parse(JSON.stringify(item))}
      models={models}
      resultUrl={item.urls[0]}
      onConfirm={onConfirm}
    />
  )
  screen.getByRole('button', { name: 'Recreate' }).focus()
  await user.keyboard('{Enter}')
  const dialog = screen.getByRole('dialog')
  expect(onConfirm).not.toHaveBeenCalled()
  expect(
    within(dialog).queryByRole('option', { name: 'text-only' })
  ).not.toBeInTheDocument()
  expect(
    within(dialog).getByRole('option', { name: 'Lake editor' })
  ).toBeInTheDocument()
  await user.selectOptions(
    within(dialog).getByRole('combobox', { name: 'Model' }),
    'fallback-id'
  )
  await user.click(
    within(dialog).getByRole('button', { name: 'Load into composer' })
  )
  await waitFor(() =>
    expect(onConfirm).toHaveBeenCalledWith(
      { prompt: item.prompt, settings: item.settings, details: item.details },
      models[2]
    )
  )
})

it('canceling edit preserves the original and never calls the restore callback', async () => {
  const user = userEvent.setup()
  const onConfirm = vi.fn()
  render(
    <StudioReuseActions
      item={item}
      models={models}
      resultUrl={item.urls[0]}
      onConfirm={onConfirm}
    />
  )
  await user.click(screen.getByRole('button', { name: 'Edit' }))
  await user.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(onConfirm).not.toHaveBeenCalled()
  expect(item.details?.sourceMedia).toBeUndefined()
})

it('editing uses the saved result as source and reports restore failure without closing', async () => {
  const user = userEvent.setup()
  const onConfirm = vi.fn().mockRejectedValue(new Error('upload failed'))
  render(
    <StudioReuseActions
      item={item}
      models={models}
      resultUrl={item.urls[0]}
      onConfirm={onConfirm}
    />
  )
  await user.click(screen.getByRole('button', { name: 'Edit' }))
  await user.click(screen.getByRole('button', { name: 'Load into composer' }))
  expect(await screen.findByRole('alert')).toBeInTheDocument()
  expect(onConfirm.mock.calls[0][0].details.sourceMedia).toEqual({
    url: item.urls[0],
    type: 'video',
    name: item.id,
  })
  expect(screen.getByRole('dialog')).toBeInTheDocument()
  expect(
    screen.getByRole('button', { name: 'Load into composer' })
  ).toBeEnabled()
})

it('when no model supports saved inputs confirmation is disabled with an explanation', async () => {
  const user = userEvent.setup()
  render(
    <StudioReuseActions
      item={item}
      models={[models[0]]}
      resultUrl={item.urls[0]}
      onConfirm={vi.fn()}
    />
  )
  await user.click(screen.getByRole('button', { name: 'Recreate' }))
  expect(screen.getByRole('status')).toHaveTextContent(
    'No available model supports all saved settings and inputs.'
  )
  expect(screen.getByRole('combobox', { name: 'Model' })).toBeDisabled()
  expect(
    screen.getByRole('button', { name: 'Load into composer' })
  ).toBeDisabled()
})

it('pending work and unavailable local results disable actions rather than replaying requests', () => {
  const view = render(
    <StudioReuseActions
      item={{ ...item, status: 'pending' }}
      models={models}
      onConfirm={vi.fn()}
    />
  )
  expect(screen.getByRole('button', { name: 'Recreate' })).toBeDisabled()
  expect(screen.getByRole('button', { name: 'Edit' })).toBeDisabled()
  view.rerender(
    <StudioReuseActions
      item={{ ...item, localOnly: true }}
      models={models}
      onConfirm={vi.fn()}
    />
  )
  expect(screen.getByRole('button', { name: 'Recreate' })).toBeEnabled()
  expect(screen.getByRole('button', { name: 'Edit' })).toBeDisabled()
})
