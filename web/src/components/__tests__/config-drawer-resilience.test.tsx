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
import { render, renderHook } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

import { ConfigDrawer } from '@/components/config-drawer'
import { SidebarProvider, useSidebar } from '@/components/ui/sidebar'
import { DirectionProvider } from '@/context/direction-provider'
import { LayoutProvider } from '@/context/layout-provider'
import { ThemeCustomizationProvider } from '@/context/theme-customization-provider'
import { ThemeProvider } from '@/context/theme-provider'

function TestProviders({ children }: { children: React.ReactNode }) {
  return (
    <ThemeProvider>
      <ThemeCustomizationProvider>
        <LayoutProvider>
          <DirectionProvider>{children}</DirectionProvider>
        </LayoutProvider>
      </ThemeCustomizationProvider>
    </ThemeProvider>
  )
}

describe('useSidebar resilience', () => {
  it('returns default fallback context without throwing when used outside SidebarProvider', () => {
    expect(() => {
      const { result } = renderHook(() => useSidebar())
      expect(result.current).toBeDefined()
      expect(result.current.state).toBe('expanded')
      expect(result.current.open).toBe(true)
      expect(typeof result.current.setOpen).toBe('function')
      expect(typeof result.current.toggleSidebar).toBe('function')
    }).not.toThrow()
  })

  it('provides real context when used inside SidebarProvider', () => {
    const { result } = renderHook(() => useSidebar(), {
      wrapper: ({ children }) => (
        <SidebarProvider defaultOpen={false}>{children}</SidebarProvider>
      ),
    })

    expect(result.current.open).toBe(false)
    expect(result.current.state).toBe('collapsed')
  })
})

describe('ConfigDrawer in Public Pages', () => {
  it('renders successfully without SidebarProvider and does not trigger error 500', () => {
    expect(() => {
      const { container } = render(
        <TestProviders>
          <ConfigDrawer />
        </TestProviders>
      )
      expect(container).toBeDefined()
    }).not.toThrow()
  })

  it('renders without throwing even when LayoutProvider is completely absent', () => {
    expect(() => {
      const { container } = render(
        <ThemeProvider>
          <ThemeCustomizationProvider>
            <DirectionProvider>
              <ConfigDrawer />
            </DirectionProvider>
          </ThemeCustomizationProvider>
        </ThemeProvider>
      )
      expect(container).toBeDefined()
    }).not.toThrow()
  })
})
