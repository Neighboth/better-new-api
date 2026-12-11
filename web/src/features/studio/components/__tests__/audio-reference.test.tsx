import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { StudioAudioReference } from '../studio-audio-reference'

afterEach(cleanup)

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
