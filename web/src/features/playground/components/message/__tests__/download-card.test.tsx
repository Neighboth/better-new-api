import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { toast } from 'sonner'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { createLoadingAssistantMessage } from '../../../lib/message/message-utils'
import { PlaygroundMessageContent } from '../playground-message-content'

afterEach(() => {
  vi.restoreAllMocks()
})

function renderDownload() {
  const message = createLoadingAssistantMessage(1)
  message.status = 'complete'
  message.downloads = [
    {
      file_uuid: 'download-123',
      filename: 'example.txt',
      size_bytes: 14,
      download_url: 'https://example.invalid/old-download',
    },
  ]
  render(
    <PlaygroundMessageContent
      actions={null}
      alignment='left'
      message={message}
      versionContent='[[download:download-123]]'
    />
  )
  return screen.getByRole('button', { name: /example.txt/ })
}

it('downloads the selected card through the authenticated client using its file ID, not a persisted URL', async () => {
  const user = userEvent.setup()
  const data = new Blob(['owned download'])
  const get = vi.spyOn(api, 'get').mockResolvedValue({ data })
  const save = vi
    .spyOn(HTMLAnchorElement.prototype, 'click')
    .mockImplementation(() => {})
  const create = vi
    .spyOn(URL, 'createObjectURL')
    .mockReturnValue('blob:download')
  await user.click(renderDownload())
  await waitFor(() => expect(save).toHaveBeenCalledOnce())
  expect(get).toHaveBeenCalledWith(
    '/api/playground/downloads/download-123',
    expect.objectContaining({ responseType: 'blob' })
  )
  expect(create).toHaveBeenCalledWith(data)
  expect(save.mock.contexts[0]).toHaveProperty('download', 'example.txt')
})

it('reports a missing download without saving an error document and allows another attempt', async () => {
  const user = userEvent.setup()
  vi.spyOn(api, 'get').mockRejectedValue(new Error('expired'))
  const error = vi.spyOn(toast, 'error').mockReturnValue(0)
  const save = vi
    .spyOn(HTMLAnchorElement.prototype, 'click')
    .mockImplementation(() => {})
  const button = renderDownload()
  await user.click(button)
  await waitFor(() => expect(error).toHaveBeenCalledWith('Download failed'))
  expect(button).toBeEnabled()
  expect(save).not.toHaveBeenCalled()
})
