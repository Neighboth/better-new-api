import { render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'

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
vi.mock('@/components/ui/button', () => ({
  Button: (props: { children: React.ReactNode; className?: string }) => (
    <button className={props.className} type='button'>
      {props.children}
    </button>
  ),
}))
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

it('keeps the home header at console height on mobile and expands on desktop', () => {
  render(<PublicHeader />)

  const headerNav = screen.getByRole('banner').querySelector('nav')
  expect(headerNav).toHaveClass('h-[var(--app-header-height,3rem)]', 'sm:h-16')
})
