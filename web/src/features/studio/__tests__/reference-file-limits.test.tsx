import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { toast } from 'sonner'
import { afterEach, expect, it, vi } from 'vitest'

import { EMPTY_PLAYGROUND_RUNTIME_CONFIG } from '@/features/playground/types'
import { api } from '@/lib/api'

import { Studio } from '..'

const clients: QueryClient[] = []
afterEach(() => {
  cleanup()
  for (const client of clients.splice(0)) client.clear()
  localStorage.clear()
  sessionStorage.clear()
  vi.restoreAllMocks()
})

function renderStudio(allowedFormats?: string[]) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  clients.push(client)
  client.setQueryData(['playground-runtime-config'], {
    ...EMPTY_PLAYGROUND_RUNTIME_CONFIG,
    video: {
      ...EMPTY_PLAYGROUND_RUNTIME_CONFIG.video,
      enabled: true,
      models: [
        {
          model: 'file-limits',
          reference_image: true,
          max_reference_images: 5,
          video_reference: true,
          max_video_references: 5,
          reference_file_limits: {
            image_max_mib: 1,
            video_max_mib: 10,
            format_max_mib: { png: 2 },
            ...(allowedFormats ? { allowed_formats: allowedFormats } : {}),
          },
        },
      ],
    },
    studio: {
      ...EMPTY_PLAYGROUND_RUNTIME_CONFIG.studio,
      default_model: 'file-limits',
    },
  })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { items: [], models: [], used_bytes: 0 } },
  })
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
  const post = vi.spyOn(api, 'post').mockImplementation(async (_url, body) => ({
    data: {
      success: true,
      data: {
        url: `/uploads/videos/42/${((body as FormData).get('file') as File).name}`,
      },
    },
  }))
  render(
    <QueryClientProvider client={client}>
      <Studio />
    </QueryClientProvider>
  )
  return post
}

it('source uploads larger than eight MiB use the selected video model limit', async () => {
  const post = renderStudio()
  fireEvent.change(screen.getByLabelText('Add media file'), {
    target: {
      files: [
        new File([new Uint8Array(9 << 20)], 'source.mp4', {
          type: 'video/mp4',
        }),
      ],
    },
  })
  await screen.findByText('source.mp4')
  expect(post).toHaveBeenCalledWith(
    '/api/studio/references?model=file-limits&mode=video',
    expect.any(FormData),
    expect.anything()
  )
})

it('a format override accepts a reference at its MiB boundary while the kind limit rejects a larger JPEG', async () => {
  const post = renderStudio()
  const error = vi.spyOn(toast, 'error')
  fireEvent.change(screen.getByLabelText('Add media file'), {
    target: { files: [new File(['v'], 'source.mp4', { type: 'video/mp4' })] },
  })
  await screen.findByText('source.mp4')
  fireEvent.change(screen.getByLabelText('Add media file'), {
    target: {
      files: [
        new File([new Uint8Array(2 << 20)], 'accepted.png', {
          type: 'image/png',
        }),
        new File([new Uint8Array((1 << 20) + 1)], 'rejected.jpg', {
          type: 'image/jpeg',
        }),
      ],
    },
  })
  await screen.findByRole('button', { name: 'Remove reference image 1' })
  await waitFor(() =>
    expect(error).toHaveBeenCalledWith(
      'Reference files exceed the model format limits (1 skipped).'
    )
  )
  expect(post).toHaveBeenCalledTimes(2)
  expect(((post.mock.calls[1][1] as FormData).get('file') as File).name).toBe(
    'accepted.png'
  )
})

it('frame uploads reject files above the selected kind limit before posting', async () => {
  const post = renderStudio()
  const error = vi.spyOn(toast, 'error')
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'file-limits' }))
  await user.click(
    screen.getByRole('button', { name: /Advanced Frame & Negative Options/ })
  )
  fireEvent.change(screen.getAllByLabelText('Upload Image')[0], {
    target: {
      files: [
        new File([new Uint8Array((1 << 20) + 1)], 'frame.jpg', {
          type: 'image/jpeg',
        }),
      ],
    },
  })
  await waitFor(() =>
    expect(error).toHaveBeenCalledWith(
      'Reference file exceeds the model limit (1 MiB).'
    )
  )
  expect(post).not.toHaveBeenCalled()
})

it('reference uploads honor the model format allowlist before posting', async () => {
  const post = renderStudio(['png'])
  const error = vi.spyOn(toast, 'error')
  fireEvent.change(screen.getByLabelText('Add media file'), {
    target: {
      files: [
        new File([new Uint8Array(1024)], 'rejected.jpg', {
          type: 'image/jpeg',
        }),
        new File([new Uint8Array(1024)], 'accepted.png', {
          type: 'image/png',
        }),
      ],
    },
  })
  await screen.findByRole('button', { name: 'Remove reference image 1' })
  await waitFor(() =>
    expect(error).toHaveBeenCalledWith(
      '1 reference file(s) use a format that is not allowed for the selected model.'
    )
  )
  expect(post).toHaveBeenCalledTimes(1)
  expect(((post.mock.calls[0][1] as FormData).get('file') as File).name).toBe(
    'accepted.png'
  )
})

it('frame uploads reject a disallowed format before posting', async () => {
  const post = renderStudio(['png'])
  const error = vi.spyOn(toast, 'error')
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'file-limits' }))
  await user.click(
    screen.getByRole('button', { name: /Advanced Frame & Negative Options/ })
  )
  fireEvent.change(screen.getAllByLabelText('Upload Image')[0], {
    target: {
      files: [new File(['jpeg'], 'frame.jpg', { type: 'image/jpeg' })],
    },
  })
  await waitFor(() =>
    expect(error).toHaveBeenCalledWith(
      'This reference format is not allowed for the selected model.'
    )
  )
  expect(post).not.toHaveBeenCalled()
})
