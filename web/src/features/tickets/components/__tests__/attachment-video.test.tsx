import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'

import { TicketAttachmentPreviewBar } from '../ticket-attachments'

it.each([true, false])(
  'keeps the entire pending video visible in the attachment bar (compact: %s)',
  async (compact) => {
    const user = userEvent.setup()
    const onRemove = vi.fn()
    const { container } = render(
      <TicketAttachmentPreviewBar
        compact={compact}
        files={[
          {
            id: 'recording',
            kind: 'video',
            file: new File([], 'portrait.webm', { type: 'video/webm' }),
            previewUrl: 'blob:portrait',
          },
        ]}
        onRemove={onRemove}
      />
    )
    const video = container.querySelector('video')
    expect(video).toHaveAttribute('src', 'blob:portrait')
    expect(video).toHaveClass('object-contain')
    expect(video).not.toHaveClass('object-cover')
    await user.click(screen.getByRole('button', { name: 'Remove' }))
    expect(onRemove).toHaveBeenCalledWith('recording')
  }
)
