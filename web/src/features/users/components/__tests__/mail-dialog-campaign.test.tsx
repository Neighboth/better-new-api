import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import * as usersApi from '../../api'
import { MailDialog } from '../mail-dialog'

vi.mock('../../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../api')>()
  return {
    ...actual,
    getMailAudience: vi.fn(),
    getMailStatus: vi.fn(),
    listMailCampaigns: vi.fn(),
    searchMailRecipients: vi.fn(),
    getMailRecipientsByIds: vi.fn(),
    getMailCampaign: vi.fn(),
    stopMailCampaign: vi.fn(),
    sendMail: vi.fn(),
    uploadMailImage: vi.fn(),
  }
})

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

test('opening the mail dialog resumes the running campaign of another session and can stop it', async () => {
  const running = {
    id: 55,
    subject: 'Release notes',
    is_html: false,
    is_promotional: false,
    audience: 'all',
    status: 'running' as const,
    total: 100,
    sent: 40,
    failed: 2,
    skipped: 3,
    created_at: 1700000000,
    started_at: 1700000001,
    ended_at: 0,
    last_error: '',
    failures: '',
  }
  vi.mocked(usersApi.listMailCampaigns).mockResolvedValue({
    success: true,
    data: [running],
  } as Awaited<ReturnType<typeof usersApi.listMailCampaigns>>)
  vi.mocked(usersApi.getMailStatus).mockResolvedValue({
    success: true,
    data: {
      configured: true,
      server: 'smtp.example.test',
      from: 'sender@example.test',
      encrypted: true,
      sending: true,
      throttle_ms: 100,
    },
  } as Awaited<ReturnType<typeof usersApi.getMailStatus>>)
  vi.mocked(usersApi.searchMailRecipients).mockResolvedValue({
    success: true,
    data: { items: [], count: 0 },
  } as Awaited<ReturnType<typeof usersApi.searchMailRecipients>>)
  vi.mocked(usersApi.getMailAudience).mockResolvedValue({
    success: true,
    data: {
      total: 100,
      addresses: 100,
      marketing: 100,
      opted_out: 0,
      no_email: 0,
      disabled: 0,
      selected: 0,
      selected_marketing: 0,
    },
  } as Awaited<ReturnType<typeof usersApi.getMailAudience>>)
  vi.mocked(usersApi.stopMailCampaign).mockResolvedValue({
    success: true,
    data: { ...running, status: 'stopping' },
  } as Awaited<ReturnType<typeof usersApi.stopMailCampaign>>)

  render(
    <QueryClientProvider client={new QueryClient()}>
      <MailDialog open onOpenChange={vi.fn()} />
    </QueryClientProvider>
  )

  expect(await screen.findByText('The message is being sent.')).toBeVisible()
  expect(screen.getByText(/Message 46 of 100/)).toBeVisible()
  expect(screen.getByText(/Pause between messages: 100 ms/)).toBeVisible()

  await userEvent.click(screen.getByRole('button', { name: 'Stop sending' }))
  await waitFor(() =>
    expect(usersApi.stopMailCampaign).toHaveBeenCalledWith(55)
  )
  expect(
    await screen.findByText('Stopping after the current message…')
  ).toBeVisible()
})
