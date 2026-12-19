import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { getSiteModels } from '@/features/channels/api'
import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { RateLimitSection } from '../rate-limit-section'

vi.mock('@/features/channels/api', () => ({ getSiteModels: vi.fn() }))
vi.mock('@/lib/api', () => ({ api: { get: vi.fn(), put: vi.fn() } }))

afterEach(() => {
  cleanup()
  document.body.replaceChildren()
  vi.resetAllMocks()
})

test('saves a group quota with a site model ID and regex, rejecting empty rules', async () => {
  vi.mocked(getSiteModels).mockResolvedValue({
    success: true,
    data: [{ id: 'site-a', display_name: 'Alpha' }],
  })
  vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
  const actions = document.createElement('div')
  document.body.append(actions)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <SettingsPageProvider actionsContainer={actions}>
        <RateLimitSection
          defaultValues={{
            ModelRequestRateLimitEnabled: true,
            ModelRequestRateLimitDurationMinutes: 1,
            ModelRequestRateLimitCount: 0,
            ModelRequestRateLimitSuccessCount: 10,
            ModelRequestRateLimitGroup: '{}',
            ModelWindowRules: '[]',
          }}
        />
      </SettingsPageProvider>
    </QueryClientProvider>
  )
  const user = userEvent.setup()
  expect(
    screen.getByText(
      'No model quota rules yet. Add a rule to limit requests or tokens for specific models per account.'
    )
  ).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Add rule' }))
  expect(screen.getByRole('group', { name: 'Rule 1' })).toBeVisible()
  expect(
    screen.queryByText(
      'No model quota rules yet. Add a rule to limit requests or tokens for specific models per account.'
    )
  ).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Save rate limits' }))
  expect(
    await screen.findByText(
      'Invalid JSON format or values out of allowed range'
    )
  ).toBeVisible()
  expect(api.put).not.toHaveBeenCalled()
  await user.type(screen.getByRole('textbox', { name: 'Group' }), 'free')
  await user.click(screen.getByRole('combobox', { name: 'Models' }))
  await user.click(await screen.findByRole('option', { name: 'Alpha' }))
  await user.keyboard('{Escape}')
  await user.type(screen.getByRole('textbox', { name: 'Regex' }), '^other-')
  for (const [name, value] of [
    ['Requests', '4'],
    ['Input tokens', '20'],
    ['Output tokens', '12'],
    ['Total tokens', '25'],
  ]) {
    fireEvent.change(screen.getByRole('spinbutton', { name }), {
      target: { value },
    })
  }
  await user.click(screen.getByRole('button', { name: 'Save rate limits' }))
  await waitFor(() => expect(api.put).toHaveBeenCalledTimes(1))
  const payload = vi.mocked(api.put).mock.calls[0][1] as {
    key: string
    value: string
  }
  expect(payload.key).toBe('ModelWindowRules')
  expect(JSON.parse(payload.value)).toEqual([
    {
      group: 'free',
      models: ['site-a'],
      regex: '^other-',
      seconds: 60,
      requests: 4,
      input: 20,
      output: 12,
      total: 25,
    },
  ])
})
