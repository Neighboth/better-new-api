import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, cleanup, renderHook, waitFor } from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { useNotificationStore } from '@/stores/notification-store'

import { useNotifications } from '../use-notifications'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  localStorage.clear()
  useNotificationStore.setState({
    lastReadNotice: '',
    readAnnouncementKeys: [],
  })
})

test('notice language switching uses cached translations and does not mark read content unread', async () => {
  const i18n = createInstance()
  await i18n.init({ lng: 'en', fallbackLng: false, resources: {} })
  const get = vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: 'Original notice',
      translations: {
        en: { content: 'English notice' },
        tr: { content: 'Türkçe bildirim' },
      },
    },
  })
  const client = new QueryClient({
    defaultOptions: { queries: { staleTime: Infinity, retry: false } },
  })
  client.setQueryData(['status'], {
    announcements_enabled: true,
    announcements: [
      {
        id: 1,
        content: 'Original announcement',
        translations: { tr: { content: 'Türkçe duyuru' } },
      },
    ],
  })
  try {
    const { result } = renderHook(() => useNotifications(), {
      wrapper: (props) => (
        <QueryClientProvider client={client}>
          <I18nextProvider i18n={i18n}>{props.children}</I18nextProvider>
        </QueryClientProvider>
      ),
    })
    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(result.current.notice).toBe('English notice')
    act(() => {
      result.current.openPopover('announcements')
    })
    expect(result.current.unreadCount).toBe(0)
    await act(async () => {
      await i18n.changeLanguage('tr')
    })
    expect(result.current.notice).toBe('Türkçe bildirim')
    expect(result.current.unreadCount).toBe(0)
    expect(get).toHaveBeenCalledTimes(1)
  } finally {
    client.clear()
  }
})

test('opening an announcement-only notification center clears its unread count', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({ data: { success: true, data: '' } })
  const client = new QueryClient({
    defaultOptions: { queries: { staleTime: Infinity, retry: false } },
  })
  client.setQueryData(['status'], {
    announcements_enabled: true,
    announcements: [{ id: 1, content: 'Platform update' }],
  })
  try {
    const { result } = renderHook(() => useNotifications(), {
      wrapper: (props) => (
        <QueryClientProvider client={client}>
          {props.children}
        </QueryClientProvider>
      ),
    })
    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(result.current.unreadCount).toBe(1)
    act(() => {
      result.current.openPopover('announcements')
    })
    expect(result.current.unreadCount).toBe(0)
  } finally {
    client.clear()
  }
})
