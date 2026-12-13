import { fireEvent, render } from '@testing-library/react'
import { beforeEach, expect, it } from 'vitest'

import { mockMediaTracks } from '@/features/studio/components/__tests__/media-tracks'

import { PlaygroundMessageAttachments } from '../playground-message-attachments'

beforeEach(mockMediaTracks)

it('bounds tall video attachments on short screens and drops a failed recording', () => {
  const { container } = render(
    <PlaygroundMessageAttachments
      attachments={[{ url: 'blob:recording', mediaType: 'video/webm' }]}
      showStudioHint={false}
    />
  )
  const video = container.querySelector('video')
  if (!video) throw new Error('Missing video attachment')
  expect(video).toHaveClass('object-contain')
  expect(container.querySelector('.studio-video-frame')).toHaveClass(
    'max-h-[min(380px,60dvh)]'
  )
  fireEvent.error(video)
  expect(video).not.toBeInTheDocument()
})
