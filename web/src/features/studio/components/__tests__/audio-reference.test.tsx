import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { StudioAudioReference } from '../studio-audio-reference'

afterEach(cleanup)

it('pauses inline playback and keeps the preview dismissible on media failure', async () => {
  const user = userEvent.setup()
  const remove = vi.fn()
  render(<StudioAudioReference url='/track.wav' index={1} onRemove={remove} />)
  const inline = screen.getByLabelText('Audio 2') as HTMLAudioElement
  Object.defineProperty(inline, 'paused', { value: false })
  inline.pause = vi.fn()
  const trigger = screen.getByRole('button', { name: 'Preview: Audio 2' })
  await user.click(trigger)
  expect(inline.pause).toHaveBeenCalledOnce()
  const modal = await screen.findByRole('dialog', { name: 'Preview: Audio 2' })
  fireEvent.error(within(modal).getByLabelText('Audio 2'))
  expect(within(modal).getByRole('alert')).toHaveTextContent('Failed to load')
  await user.keyboard('{Escape}')
  await waitFor(() => expect(trigger).toHaveFocus())
  expect(remove).not.toHaveBeenCalled()
})

it('provides native audio playback controls and keyboard removal for a saved audio URL', async () => {
  const onRemove = vi.fn()
  render(
    <StudioAudioReference
      url='/uploads/videos/42/studio-ref-track.wav'
      index={0}
      onRemove={onRemove}
    />
  )
  const audio = screen.getByLabelText('Audio 1')
  expect(audio).toHaveAttribute('controls')
  expect(audio).toHaveAttribute(
    'src',
    '/uploads/videos/42/studio-ref-track.wav'
  )
  expect(audio).not.toHaveAttribute('autoplay')
  screen.getByRole('button', { name: 'Remove audio reference 1' }).focus()
  await userEvent.setup().keyboard('{Enter}')
  expect(onRemove).toHaveBeenCalledOnce()
})
