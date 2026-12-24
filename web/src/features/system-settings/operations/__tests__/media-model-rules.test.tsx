import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { PlaygroundSettingsSection } from '../playground-settings-section'

const clients: QueryClient[] = []

afterEach(() => {
  cleanup()
  for (const client of clients.splice(0)) client.clear()
  vi.restoreAllMocks()
})

function renderSettings() {
  vi.spyOn(api, 'get').mockImplementation(async (_, config) => ({
    data: {
      success: true,
      data:
        config?.params?.scope === 'site'
          ? [{ id: 'site-img', display_name: 'Site Image' }]
          : [],
    },
  }))
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  clients.push(client)
  const actions = document.createElement('div')
  const view = render(
    <QueryClientProvider client={client}>
      <SettingsPageProvider actionsContainer={actions}>
        <PlaygroundSettingsSection
          defaultValues={{
            promptOptimizerModel: 'optimizer',
            videoEnabled: true,
            imageModels: [
              {
                model: 'image-rule',
                max_prompt_length: 300,
                ratios: ['1:1', '9:16'],
                default_ratio: '1:1',
                constraints: [{}],
              },
            ],
            videoModels: [
              {
                model: 'video-rule',
                reference_image: true,
                audio_reference: true,
                video_reference: true,
                max_prompt_length: 600,
                durations: [5],
                constraints: [{}],
              },
            ],
          }}
        />
      </SettingsPageProvider>
    </QueryClientProvider>
  )
  view.container.append(actions)
}

it('offers configured models by display name for the assistant and media rules', async () => {
  renderSettings()
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: 'Studio & Assistant' }))
  await user.click(screen.getByRole('combobox', { name: 'Assistant Model' }))
  await user.click(await screen.findByRole('option', { name: 'Site Image' }))
  await user.keyboard('{Escape}')
  await user.click(screen.getByRole('tab', { name: /Image Models/ }))
  await user.click(screen.getByRole('button', { name: /image-rule/ }))
  const input = screen.getByRole('combobox', { name: 'Model' })
  expect(input).toHaveTextContent('image-rule')
  await user.click(input)
  await user.click(await screen.findByRole('option', { name: 'Site Image' }))
  expect(input).toHaveTextContent('Site Image')
  await user.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() => expect(api.put).toHaveBeenCalled())
  const payload = vi.mocked(api.put).mock.calls[0][1] as {
    options: Record<string, string>
  }
  expect(payload.options['playground_setting.prompt_optimizer_model']).toBe(
    'optimizer, site-img'
  )
  expect(
    JSON.parse(payload.options['playground_setting.image_models'])
  ).toEqual([expect.objectContaining({ model: 'site-img' })])
})

it('image model rules offer aspect ratios without video duration fields and save prompt and ratio settings', async () => {
  renderSettings()
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: /Image Models/ }))
  await user.click(screen.getByRole('button', { name: /image-rule/ }))
  expect(screen.queryByText('When duration is')).not.toBeInTheDocument()
  expect(screen.queryByText('Offer only durations')).not.toBeInTheDocument()
  expect(
    screen.getByRole('combobox', { name: 'Aspect ratios' })
  ).toBeInTheDocument()
  expect(
    screen.getByRole('combobox', { name: 'When ratio is' })
  ).toBeInTheDocument()
  fireEvent.change(
    screen.getAllByRole('spinbutton', { name: 'Prompt character limit' })[0],
    { target: { value: '350' } }
  )
  fireEvent.change(
    screen.getAllByRole('spinbutton', { name: 'Prompt character limit' })[1],
    { target: { value: '120' } }
  )
  await user.click(screen.getByRole('combobox', { name: 'Default ratio' }))
  await user.click(await screen.findByRole('option', { name: '9:16' }))
  await user.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() => expect(api.put).toHaveBeenCalled())
  const payload = vi.mocked(api.put).mock.calls[0][1] as {
    options: Record<string, string>
  }
  expect(
    JSON.parse(payload.options['playground_setting.image_models'])
  ).toEqual([
    expect.objectContaining({
      model: 'image-rule',
      max_prompt_length: 350,
      ratios: ['1:1', '9:16'],
      default_ratio: '9:16',
      constraints: [expect.objectContaining({ max_prompt_length: 120 })],
    }),
  ])
})

it('video model rules retain duration fields and save their independent prompt limit', async () => {
  renderSettings()
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: /Video Models/ }))
  await user.click(screen.getByRole('button', { name: /video-rule/ }))
  expect(screen.getByText('When duration is')).toBeInTheDocument()
  expect(screen.getByText('Offer only durations')).toBeInTheDocument()
  fireEvent.change(
    screen.getAllByRole('spinbutton', { name: 'Prompt character limit' })[0],
    { target: { value: '450' } }
  )
  await user.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() => expect(api.put).toHaveBeenCalled())
  const payload = vi.mocked(api.put).mock.calls[0][1] as {
    options: Record<string, string>
  }
  expect(
    JSON.parse(payload.options['playground_setting.video_models'])
  ).toEqual([expect.objectContaining({ max_prompt_length: 450 })])
  expect(
    JSON.parse(payload.options['playground_setting.image_models'])
  ).toEqual([expect.objectContaining({ max_prompt_length: 300 })])
})

it('video reference budgets save per-kind weights and reference-presence conditions with their effects', async () => {
  renderSettings()
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: /Video Models/ }))
  await user.click(screen.getByRole('button', { name: /video-rule/ }))
  fireEvent.change(
    screen.getAllByRole('spinbutton', { name: 'Video reference cost' })[0],
    { target: { value: '3' } }
  )
  fireEvent.change(
    screen.getByRole('spinbutton', { name: 'Minimum audio references' }),
    { target: { value: '1' } }
  )
  fireEvent.change(
    screen.getAllByRole('spinbutton', { name: 'Video reference cost' })[1],
    { target: { value: '4' } }
  )
  fireEvent.change(
    screen.getAllByRole('spinbutton', { name: 'Max combined references' })[1],
    { target: { value: '15' } }
  )
  await user.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() => expect(api.put).toHaveBeenCalled())
  const payload = vi.mocked(api.put).mock.calls[0][1] as {
    options: Record<string, string>
  }
  expect(
    JSON.parse(payload.options['playground_setting.video_models'])
  ).toEqual([
    expect.objectContaining({
      reference_video_weight: 3,
      constraints: [
        expect.objectContaining({
          min_audio_references: 1,
          reference_video_weight: 4,
          max_total_references: 15,
        }),
      ],
    }),
  ])
})

it('video model file limits save per-kind MiB values and per-format overrides', async () => {
  renderSettings()
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: /Video Models/ }))
  await user.click(screen.getByRole('button', { name: /video-rule/ }))
  fireEvent.change(
    screen.getByRole('spinbutton', { name: 'Video file limit (MiB)' }),
    { target: { value: '24' } }
  )
  fireEvent.change(screen.getByRole('spinbutton', { name: 'mp4 (MiB)' }), {
    target: { value: '16' },
  })
  await user.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() => expect(api.put).toHaveBeenCalled())
  const payload = vi.mocked(api.put).mock.calls[0][1] as {
    options: Record<string, string>
  }
  expect(
    JSON.parse(payload.options['playground_setting.video_models'])
  ).toEqual([
    expect.objectContaining({
      reference_file_limits: expect.objectContaining({
        video_max_mib: 24,
        format_max_mib: { mp4: 16 },
      }),
    }),
  ])
})
