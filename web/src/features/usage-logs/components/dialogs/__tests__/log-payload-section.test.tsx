/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { describe, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { LogPayloadSection } from '../log-payload-section'

vi.mock('@/lib/api', () => ({
  api: {
    get: vi.fn(),
  },
}))

function renderPayload() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <LogPayloadSection logId={42} requestId='req-42' enabled />
    </QueryClientProvider>
  )
}

describe('LogPayloadSection response presentation', () => {
  test('labels an upstream error payload as an error with its status instead of an assistant response', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: {
        success: true,
        data: {
          available: true,
          status_code: 429,
          response: '[Error: rate_limit_error] provider rate limited',
        },
      },
    })

    const view = renderPayload()

    expect(await screen.findByText('Error Response')).toBeVisible()
    expect(screen.getByText('HTTP 429')).toBeVisible()
    expect(
      screen.getByText('[Error: rate_limit_error] provider rate limited')
    ).toBeVisible()
    expect(screen.queryByText('Response')).not.toBeInTheDocument()
    expect(
      view.container.querySelector('[data-response-kind="error"]')
    ).not.toBeNull()
  })

  test('keeps a successful completion labelled as a normal response', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: {
        success: true,
        data: {
          available: true,
          status_code: 200,
          response: 'The answer is 42.',
        },
      },
    })

    const view = renderPayload()

    expect(await screen.findByText('Response')).toBeVisible()
    expect(screen.getByText('The answer is 42.')).toBeVisible()
    expect(screen.queryByText('Error Response')).not.toBeInTheDocument()
    expect(
      view.container.querySelector('[data-response-kind="assistant"]')
    ).not.toBeNull()
  })

  test('replaces the hidden fallback marker with the reader language label', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: {
        success: true,
        data: {
          available: true,
          status_code: 200,
          system_prompt:
            '--- CLIENT ---\nkeep\n--- FALLBACK PROMPT ---\n[hidden]',
          messages: [
            {
              role: 'user',
              content: 'Older capture [GİZLENDİ] marker stays readable',
            },
          ],
          response: 'Answer',
        },
      },
    })

    renderPayload()

    expect(await screen.findByText('System Prompt')).toBeVisible()
    expect(screen.getAllByText(/\[Redacted\]/).length).toBeGreaterThan(0)
    expect(
      screen.getByText('Older capture [Redacted] marker stays readable')
    ).toBeVisible()
    expect(document.body.textContent ?? '').not.toContain('GİZLENDİ')
  })

  test('treats a stored error envelope without a status code as an error response', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: {
        success: true,
        data: {
          available: true,
          response: '[Error] upstream connection failed',
        },
      },
    })

    renderPayload()

    expect(await screen.findByText('Error Response')).toBeVisible()
    expect(screen.getByText('[Error] upstream connection failed')).toBeVisible()
  })
})
