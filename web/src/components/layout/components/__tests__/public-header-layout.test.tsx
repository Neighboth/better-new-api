import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { SidebarProvider } from '@/components/ui/sidebar'

import { AppHeader } from '../app-header'
import { PublicHeader } from '../public-header'

vi.mock('@tanstack/react-router', () => ({
  Link: (props: {
    children: React.ReactNode
    className?: string
    to?: string
  }) => (
    <a className={props.className} href={props.to}>
      {props.children}
    </a>
  ),
  useNavigate: () => vi.fn(),
  useRouterState: () => ({ location: { pathname: '/' } }),
}))

vi.mock('@/components/dialog', () => ({ Dialog: () => null }))
vi.mock('@/components/search', () => ({ Search: () => null }))
vi.mock('@/components/config-drawer', () => ({ ConfigDrawer: () => null }))
vi.mock('@/components/language-switcher', () => ({
  LanguageSwitcher: () => null,
}))
vi.mock('@/components/currency-switcher', () => ({
  CurrencySwitcher: () => null,
}))
vi.mock('@/components/notification-popover', () => ({
  NotificationPopover: () => <button type='button'>Notifications</button>,
}))
vi.mock('@/components/profile-dropdown', () => ({
  ProfileDropdown: () => null,
}))
vi.mock('@/components/theme-switch', () => ({ ThemeSwitch: () => null }))
vi.mock('@/components/ui/skeleton', () => ({
  Skeleton: (props: { className?: string }) => (
    <div className={props.className} />
  ),
}))
vi.mock('@/hooks/use-notifications', () => ({
  useNotifications: () => ({
    popoverOpen: false,
    setPopoverOpen: vi.fn(),
    unreadCount: 0,
    activeTab: 'notice',
    setActiveTab: vi.fn(),
    notice: '',
    announcements: [],
    loading: false,
  }),
}))
vi.mock('@/hooks/use-system-config', () => ({
  useSystemConfig: () => ({
    systemName: 'Example',
    logo: '/logo.png',
    hideHeaderSiteName: false,
    headerLogoHeight: 24,
    loading: false,
    logoLoaded: true,
  }),
}))
vi.mock('@/hooks/use-top-nav-links', () => ({ useTopNavLinks: () => [] }))
vi.mock('@/stores/auth-store', () => ({
  useAuthStore: () => ({ auth: { user: null } }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
  Object.defineProperty(window, 'scrollY', { configurable: true, value: 0 })
})

it('releases the scroll lock when an open mobile menu disappears on desktop', async () => {
  const breakpoint = new EventTarget()
  vi.stubGlobal('matchMedia', () => breakpoint)
  document.body.style.overflow = 'auto'
  try {
    render(<PublicHeader />)
    const menu = screen.getByRole('button', { name: 'Toggle navigation menu' })
    await userEvent.click(menu)
    expect(document.body.style.overflow).toBe('hidden')
    act(() => {
      breakpoint.dispatchEvent(
        Object.assign(new Event('change'), { matches: true })
      )
    })
    expect(menu).toHaveAttribute('aria-expanded', 'false')
    expect(document.body.style.overflow).toBe('auto')
  } finally {
    document.body.style.overflow = ''
  }
})

it('keeps real home and console headers at the same mobile height with the menu before the brand', () => {
  const client = new QueryClient({
    defaultOptions: { queries: { enabled: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <PublicHeader />
      <SidebarProvider>
        <AppHeader showSearch={false} />
      </SidebarProvider>
    </QueryClientProvider>
  )

  const [home, consoleHeader] = screen.getAllByRole('banner')
  const menu = within(home).getByRole('button', {
    name: 'Toggle navigation menu',
  })
  const sidebar = within(consoleHeader).getByRole('button', {
    name: 'Toggle Sidebar',
  })
  expect(menu).toHaveClass('size-8', 'md:hidden')
  expect(sidebar).toHaveClass('size-8')
  const logo = within(home).getAllByRole('link')[0]
  expect(
    menu.compareDocumentPosition(logo) & Node.DOCUMENT_POSITION_FOLLOWING
  ).toBeTruthy()
  expect(menu.parentElement).toHaveClass('h-[var(--app-header-height,3rem)]')
  expect(consoleHeader).toHaveClass('h-[var(--app-header-height,3rem)]')
  expect(menu.parentElement).not.toHaveClass('sm:h-16')
})

it('keeps the mobile row at the top when scrolling and exposes the navigation expanded state', async () => {
  render(<PublicHeader />)
  const menu = screen.getByRole('button', { name: 'Toggle navigation menu' })
  expect(menu).toHaveAttribute('aria-expanded', 'false')
  await userEvent.click(menu)
  expect(menu).toHaveAttribute('aria-expanded', 'true')
  expect(
    document.querySelector(`[id="${menu.getAttribute('aria-controls')}"]`)
  ).not.toHaveAttribute('inert')
  await userEvent.keyboard('{Escape}')
  expect(menu).toHaveFocus()
  expect(menu).toHaveAttribute('aria-expanded', 'false')
  await userEvent.click(menu)
  await userEvent.click(menu)
  expect(menu).toHaveAttribute('aria-expanded', 'false')
  expect(
    document.querySelector(`[id="${menu.getAttribute('aria-controls')}"]`)
  ).toHaveAttribute('inert')
  act(() => {
    Object.defineProperty(window, 'scrollY', { configurable: true, value: 100 })
    window.dispatchEvent(new Event('scroll'))
  })
  expect(menu.parentElement?.parentElement).not.toHaveClass('pt-3')
})
