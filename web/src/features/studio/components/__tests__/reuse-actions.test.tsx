import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import type { MediaModelRuntime } from '@/features/playground/types'

import { uploadStudioReference } from '../../api'
import type { StudioItem } from '../../types'
import { StudioReuseActions } from '../studio-reuse-actions'

vi.mock('../../api', () => ({
  uploadStudioReference: vi.fn(),
}))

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
beforeEach(() => {
  vi.mocked(uploadStudioReference).mockReset()
})

it('requires confirmation and a compatible model before starting persisted inputs', async () => {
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
  const modelSelect = within(dialog).getByRole('combobox', { name: 'Model' })
  expect(modelSelect).toHaveAttribute('aria-expanded', 'false')
  await user.click(modelSelect)
  expect(modelSelect).toHaveAttribute('aria-expanded', 'true')
  expect(
    screen.queryByRole('option', { name: 'text-only' })
  ).not.toBeInTheDocument()
  expect(
    await screen.findByRole('option', { name: 'Lake editor' })
  ).toBeVisible()
  await user.click(screen.getByRole('option', { name: 'fallback-id' }))
  expect(modelSelect).toHaveTextContent('fallback-id')
  await user.click(within(dialog).getByRole('button', { name: 'Recreate now' }))
  await waitFor(() =>
    expect(onConfirm).toHaveBeenCalledWith(
      { prompt: item.prompt, settings: item.settings, details: item.details },
      models[2],
      'recreate'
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
  const instructions = screen.getByRole('textbox', {
    name: 'Editing instructions',
  })
  expect(screen.getByRole('button', { name: 'Start editing' })).toBeDisabled()
  await user.type(instructions, 'Make the water blue')
  await user.click(screen.getByRole('button', { name: 'Start editing' }))
  expect(await screen.findByRole('alert')).toBeInTheDocument()
  expect(onConfirm.mock.calls[0][0].details.sourceMedia).toEqual({
    url: item.urls[0],
    type: 'video',
    name: item.id,
  })
  expect(onConfirm.mock.calls[0][0].prompt).toBe('Make the water blue')
  expect(screen.getByRole('dialog')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Start editing' })).toBeEnabled()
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
  expect(screen.getByRole('button', { name: 'Recreate now' })).toBeDisabled()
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

it('editing prefers the original submitted model and uses instruction limits instead of the old prompt', async () => {
  const user = userEvent.setup()
  const original = { ...models[2], max_prompt_length: 8 }
  render(
    <StudioReuseActions
      item={{
        ...item,
        prompt: 'A long optimized prompt',
        inputs: {
          prompt: 'Another long original prompt',
          settings: { ...item.settings, model: original.model },
          details: item.details,
        },
      }}
      models={[models[1], original]}
      resultUrl={item.urls[0]}
      onConfirm={vi.fn()}
    />
  )
  await user.click(screen.getByRole('button', { name: 'Edit' }))
  expect(screen.getByRole('combobox', { name: 'Model' })).toHaveTextContent(
    original.model
  )
  const instructions = screen.getByRole('textbox', {
    name: 'Editing instructions',
  })
  await user.type(instructions, 'Blue sky and more')
  expect(instructions).toHaveValue('Blue sky')
  expect(screen.getByRole('button', { name: 'Start editing' })).toBeEnabled()
})

it('edit dialog uploads references with model limits and applies rule-engine prompt limits', async () => {
  const user = userEvent.setup()
  vi.mocked(uploadStudioReference).mockResolvedValue(
    '/uploads/videos/42/extra.png'
  )
  const constrained: MediaModelRuntime = {
    model: 'constrained-editor',
    display_name: 'Constrained editor',
    edit_mode: 'supported',
    reference_image: true,
    audio_reference: true,
    video_reference: true,
    reference_file_limits: { allowed_formats: ['png'] },
    durations: [5],
    max_reference_images: 3,
    max_prompt_length: 50,
    constraints: [{ durations: [5], max_prompt_length: 10 }],
  }
  const onConfirm = vi.fn().mockResolvedValue(undefined)
  render(
    <StudioReuseActions
      item={item}
      models={[constrained]}
      resultUrl={item.urls[0]}
      onConfirm={onConfirm}
    />
  )
  await user.click(screen.getByRole('button', { name: 'Edit' }))
  const dialog = screen.getByRole('dialog')
  expect(dialog).not.toHaveClass('bg-muted')
  expect(dialog).toHaveClass('bg-popover')
  expect(screen.getByRole('combobox', { name: 'Model' })).toHaveTextContent(
    'Constrained editor'
  )
  const instructions = screen.getByRole('textbox', {
    name: 'Editing instructions',
  })
  expect(instructions).toHaveAttribute('maxlength', '10')
  await user.type(instructions, 'Blue sky and more')
  expect(instructions).toHaveValue('Blue sky a')
  expect(screen.getByText('10 / 10')).toBeVisible()
  const upload = screen.getByLabelText('Reference images Upload')
  expect(upload).toHaveAttribute('accept', '.png')
  await user.upload(
    upload,
    new File(['png'], 'extra.png', { type: 'image/png' })
  )
  expect(uploadStudioReference).toHaveBeenCalledWith(
    expect.objectContaining({ name: 'extra.png' }),
    { model: 'constrained-editor', mode: 'video' }
  )
  expect(await screen.findByText('/uploads/videos/42/extra.png')).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Start editing' }))
  await waitFor(() => expect(onConfirm).toHaveBeenCalledOnce())
  expect(onConfirm.mock.calls[0][0].details.referenceImages).toEqual([
    ...(item.details?.referenceImages ?? []),
    '/uploads/videos/42/extra.png',
  ])
  expect(onConfirm.mock.calls[0][0].prompt).toBe('Blue sky a')
})

it('a pending confirmation cannot be submitted twice or closed with Escape', async () => {
  const user = userEvent.setup()
  let finish: () => void = () => {}
  const onConfirm = vi.fn(
    () =>
      new Promise<void>((resolve) => {
        finish = resolve
      })
  )
  render(
    <StudioReuseActions item={item} models={models} onConfirm={onConfirm} />
  )
  await user.click(screen.getByRole('button', { name: 'Recreate' }))
  await user.dblClick(screen.getByRole('button', { name: 'Recreate now' }))
  await user.keyboard('{Escape}')
  expect(onConfirm).toHaveBeenCalledOnce()
  expect(screen.getByRole('dialog')).toBeInTheDocument()
  finish()
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
})
