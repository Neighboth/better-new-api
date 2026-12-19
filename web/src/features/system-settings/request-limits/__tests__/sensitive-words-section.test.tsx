import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { SensitiveWordsSection } from '../sensitive-words-section'

vi.mock('@/lib/api', () => ({ api: { get: vi.fn(), put: vi.fn() } }))

const queryClients: QueryClient[] = []

function renderModeration(
  defaults: Partial<
    React.ComponentProps<typeof SensitiveWordsSection>['defaultValues']
  > = {}
) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  queryClients.push(queryClient)
  const actionsContainer = document.createElement('div')
  document.body.append(actionsContainer)
  render(
    <QueryClientProvider client={queryClient}>
      <SettingsPageProvider actionsContainer={actionsContainer}>
        <SensitiveWordsSection
          defaultValues={{
            CheckSensitiveEnabled: false,
            SensitiveWords: '',
            ModerationEnabled: true,
            ModerationModels: '',
            ModerationExemptModels: '[]',
            ModerationExemptGroups: '[]',
            ModerationExemptUsers: '[]',
            ...defaults,
          }}
        />
      </SettingsPageProvider>
    </QueryClientProvider>
  )
  return actionsContainer
}

function mockSiteModels(data: Array<{ id: string; display_name?: unknown }>) {
  vi.mocked(api.get).mockImplementation(async (url) => {
    if (url === '/api/channel/models') {
      return { data: { success: true, data } }
    }
    if (url === '/api/group/') {
      return { data: { success: true, data: ['staff'] } }
    }
    return { data: { success: true, data: { items: [] } } }
  })
  vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
}

afterEach(() => {
  cleanup()
  for (const client of queryClients.splice(0)) client.clear()
  document.body.replaceChildren()
  vi.resetAllMocks()
})

describe('SensitiveWordsSection', () => {
  it('scans prompts without a separate timing switch and hides inactive settings', async () => {
    mockSiteModels([
      { id: 'moderation-model-id', display_name: 'Moderation Model' },
    ])

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const user = userEvent.setup()
    const view = render(
      <QueryClientProvider client={queryClient}>
        <SettingsPageProvider actionsContainer={null}>
          <SensitiveWordsSection
            defaultValues={{
              CheckSensitiveEnabled: false,
              SensitiveWords: '',
              ModerationEnabled: false,
              ModerationModels: '',
              ModerationExemptModels: '[]',
              ModerationExemptGroups: '[]',
              ModerationExemptUsers: '[]',
            }}
          />
        </SettingsPageProvider>
      </QueryClientProvider>
    )

    expect(
      screen.queryByRole('switch', { name: 'Inspect user prompts' })
    ).not.toBeInTheDocument()
    expect(screen.queryByLabelText('Blocked keywords')).not.toBeInTheDocument()
    expect(
      screen.queryByPlaceholderText(
        'Select moderation models in priority order...'
      )
    ).not.toBeInTheDocument()

    await user.click(
      screen.getByRole('switch', { name: 'Sensitive keyword filter' })
    )
    expect(screen.getByLabelText('Blocked keywords')).toBeVisible()

    await user.click(
      screen.getByRole('switch', { name: 'Model-based moderation' })
    )
    const modelSelector = await screen.findByPlaceholderText(
      'Select moderation models in priority order...'
    )
    await user.click(modelSelector)
    expect(
      await screen.findByRole('option', { name: 'Moderation Model' })
    ).toBeVisible()

    await user.keyboard('{Escape}')
    await user.click(
      screen.getByRole('switch', { name: 'Sensitive keyword filter' })
    )
    await user.click(
      screen.getByRole('switch', { name: 'Model-based moderation' })
    )
    expect(screen.queryByLabelText('Blocked keywords')).not.toBeInTheDocument()
    expect(
      screen.queryByPlaceholderText(
        'Select moderation models in priority order...'
      )
    ).not.toBeInTheDocument()

    view.unmount()
    queryClient.clear()
  })

  it('requests site models rather than the built-in provider catalogue', async () => {
    mockSiteModels([{ id: 'site-safety', display_name: 'Site Safety' }])
    renderModeration()

    await waitFor(() => {
      expect(api.get).toHaveBeenCalledWith('/api/channel/models', {
        params: { scope: 'site' },
      })
    })
  })

  it('saves the moderation provider outage pass-through switch', async () => {
    mockSiteModels([])
    renderModeration({ ModerationPassThroughEnabled: true })
    const user = userEvent.setup()

    const passThrough = screen.getByRole('switch', {
      name: 'Allow requests when the moderation provider is unavailable',
    })
    expect(passThrough).toBeChecked()
    await user.click(passThrough)
    expect(passThrough).not.toBeChecked()
    await user.click(screen.getByRole('button', { name: 'Save moderation' }))

    await waitFor(() => {
      expect(api.put).toHaveBeenCalledWith('/api/option/', {
        key: 'ModerationPassThroughEnabled',
        value: false,
      })
    })
  })

  it('shows keyword-only exemption selectors when classifier moderation is disabled', async () => {
    mockSiteModels([{ id: 'site-safety', display_name: 'Site Safety' }])
    renderModeration({ CheckSensitiveEnabled: true, ModerationEnabled: false })

    expect(
      screen.getByRole('combobox', { name: 'Keyword filter exempt models' })
    ).toBeVisible()
    expect(
      screen.getByRole('combobox', { name: 'Keyword filter exempt groups' })
    ).toBeVisible()
    expect(
      screen.queryByRole('combobox', { name: 'Exempt models' })
    ).not.toBeInTheDocument()
  })

  it('shows display names in both selectors but saves IDs in priority order', async () => {
    mockSiteModels([
      { id: 'site-safety', display_name: ' Site Safety ' },
      { id: 'site-backup', display_name: 'Backup Safety' },
    ])
    renderModeration({ ModerationModels: 'site-backup' })
    const user = userEvent.setup()

    await user.click(
      screen.getByRole('combobox', {
        name: 'Moderation models',
      })
    )
    await user.click(await screen.findByRole('option', { name: 'Site Safety' }))
    await user.keyboard('{Escape}')
    await user.click(screen.getByRole('combobox', { name: 'Exempt models' }))
    await user.click(await screen.findByRole('option', { name: 'Site Safety' }))
    await user.keyboard('{Escape}')
    await user.click(screen.getByRole('button', { name: 'Save moderation' }))

    await waitFor(() => {
      expect(api.put).toHaveBeenCalledWith('/api/option/', {
        key: 'ModerationModels',
        value: 'site-backup\nsite-safety',
      })
      expect(api.put).toHaveBeenCalledWith('/api/option/', {
        key: 'ModerationExemptModels',
        value: '["site-safety"]',
      })
    })
    expect(screen.getAllByText('Site Safety')).toHaveLength(2)
  })

  it('falls back to IDs for missing, blank and invalid display names and retained selections', async () => {
    mockSiteModels([
      { id: 'missing-name' },
      { id: 'blank-name', display_name: '   ' },
      { id: 'invalid-name', display_name: 42 },
    ])
    renderModeration({ ModerationModels: 'retired-model' })
    const user = userEvent.setup()

    expect(screen.getByText('retired-model')).toBeVisible()
    await user.click(
      screen.getByRole('combobox', {
        name: 'Moderation models',
      })
    )
    for (const id of [
      'missing-name',
      'blank-name',
      'invalid-name',
      'retired-model',
    ]) {
      expect(await screen.findByRole('option', { name: id })).toBeVisible()
    }
  })

  it('keeps moderation selectors compact with long selections and exposes their descriptions', async () => {
    const longName =
      'Safety model with a deliberately long display name for narrow settings panels'
    mockSiteModels([{ id: 'site-safety', display_name: longName }])
    renderModeration({ ModerationModels: 'site-safety' })

    await screen.findByText(longName)
    for (const label of [
      'Moderation models',
      'Exempt models',
      'Exempt user groups',
      'Exempt users',
    ]) {
      const input = screen.getByRole('combobox', { name: label })
      expect(input).toHaveAttribute('aria-invalid', 'false')
      expect(input).toHaveAccessibleDescription()
      const chips = input.closest('[data-slot="combobox-chips"]')
      expect(chips).toHaveClass('min-h-8', 'flex-wrap', 'w-full')
      expect(chips).not.toHaveClass('min-h-10')
      expect(chips).not.toHaveClass('min-h-14')
    }
    expect(screen.getByText(longName)).toHaveClass('truncate')
  })

  it('lets keyboard users choose a model and exposes the selected state', async () => {
    mockSiteModels([{ id: 'site-safety', display_name: 'Site Safety' }])
    renderModeration()
    const user = userEvent.setup()
    const selector = screen.getByRole('combobox', { name: 'Moderation models' })

    await user.click(
      screen.getByText('Moderation models', { selector: 'label' })
    )
    expect(selector).toHaveFocus()
    await user.keyboard('{ArrowDown}')
    const option = await screen.findByRole('option', { name: 'Site Safety' })
    expect(selector).toHaveAttribute('aria-expanded', 'true')
    await user.keyboard('{Enter}')
    expect(option).toHaveAttribute('aria-selected', 'true')
    await user.keyboard('{Escape}')
    expect(selector).toHaveAttribute('aria-expanded', 'false')
    expect(screen.getByText('Site Safety')).toBeVisible()
  })

  it('explains the streaming exposure tradeoff without claiming all output is withheld', async () => {
    mockSiteModels([])
    renderModeration()

    expect(
      screen.getByRole('switch', { name: 'Model-based moderation' })
    ).toHaveAccessibleDescription(
      'Checks prompts alongside generation. Flagged requests are stopped. Streaming output may arrive before the verdict and cannot be recalled; non-streaming output waits for the verdict.'
    )
  })

  it('shows a loading state until an empty model catalogue resolves', async () => {
    let resolveModels!: (value: unknown) => void
    vi.mocked(api.get).mockImplementation((url) => {
      if (url === '/api/channel/models') {
        return new Promise((resolve) => {
          resolveModels = resolve
        })
      }
      return Promise.resolve({ data: { success: true, data: [] } })
    })
    renderModeration()
    const user = userEvent.setup()
    await user.click(
      screen.getByRole('combobox', { name: 'Moderation models' })
    )
    expect(await screen.findByText('Loading...')).toBeVisible()

    resolveModels({ data: { success: true, data: [] } })
    expect(await screen.findByText('No matching items')).toBeVisible()
  })

  it('preserves saved IDs when the site model catalogue fails to load', async () => {
    vi.mocked(api.get).mockImplementation(async (url) => {
      if (url === '/api/channel/models') throw new Error('offline')
      return { data: { success: true, data: [] } }
    })
    renderModeration({ ModerationModels: 'retired-model' })
    const user = userEvent.setup()
    const selector = screen.getByRole('combobox', { name: 'Moderation models' })
    await user.click(selector)
    expect(
      await screen.findByRole('option', { name: 'retired-model' })
    ).toHaveAttribute('aria-selected', 'true')
    await user.type(selector, 'not-in-catalogue')
    expect(await screen.findByText('Failed to load models')).toBeVisible()
    expect(
      within(
        selector.closest('[data-slot="combobox-chips"]') as HTMLElement
      ).getByText('retired-model')
    ).toBeVisible()
  })
})
