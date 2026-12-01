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
import { useQuery } from '@tanstack/react-query'
import { useLocation } from '@tanstack/react-router'
import { Ban, Headphones } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { resolveSidebarView } from '@/components/layout/lib/sidebar-view-registry'
import type { NavGroup, ResolvedSidebarView } from '@/components/layout/types'
import { getTicketConfig } from '@/features/tickets/api'
import { USER_STATUS } from '@/features/users/constants'
import { hasPermission } from '@/lib/admin-permissions'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import {
  applySidebarLabels,
  useSidebarConfig,
  useSidebarLabels,
} from './use-sidebar-config'
import { useSidebarData } from './use-sidebar-data'

/** Sentinel key used for the root navigation in animation `key=` props */
const ROOT_VIEW_KEY = '__root'

/**
 * Resolve the active sidebar view for the current location.
 *
 * - Returns the matching nested {@link SidebarView} (with its nav
 *   groups) when the URL belongs to a registered drill-in workspace.
 * - Otherwise returns the root navigation, narrowed by:
 *     · admin-only group visibility (role-based);
 *     · `useSidebarConfig` (admin `sidebar_modules` configuration).
 *
 * Nested views are intentionally NOT passed through `useSidebarConfig`
 * - those filters target known dashboard URLs only, and gating is
 * already enforced at the route level (`beforeLoad` redirects).
 */
export function useSidebarView(): ResolvedSidebarView {
  const { t, i18n } = useTranslation()
  const pathname = useLocation({ select: (l) => l.pathname })
  const user = useAuthStore((s) => s.auth.user)
  const rootSidebarData = useSidebarData()
  const configFilteredRoot = useSidebarConfig(rootSidebarData.navGroups)
  const customLabels = useSidebarLabels()
  const view = resolveSidebarView(pathname)
  const nestedNavGroups = useMemo(
    () =>
      view
        ? applySidebarLabels(
            view.getNavGroups(t),
            customLabels,
            i18n.language
          )
        : [],
    [customLabels, i18n.language, t, view]
  )
  const isRestricted =
    user?.status === USER_STATUS.BANNED ||
    user?.status === USER_STATUS.SUSPENDED

  const { data: ticketConfig } = useQuery({
    queryKey: ['ticket-config'],
    queryFn: getTicketConfig,
    enabled: isRestricted,
    staleTime: 60_000,
  })

  const rootNavGroups = useMemo<NavGroup[]>(() => {
    if (isRestricted) {
      const items: NavGroup['items'] = [
        {
          title:
            user?.status === USER_STATUS.BANNED
              ? t('Account Banned')
              : t('Account Suspended'),
          url: '/banned',
          icon: Ban,
        },
      ]
      if (ticketConfig?.data?.enabled) {
        items.push({
          title: t('Support Tickets'),
          url: '/tickets',
          icon: Headphones,
        })
      }
      return [
        {
          id: 'restricted',
          title: t('Account Status'),
          items,
        },
      ]
    }
    const role = user?.role ?? ROLE.GUEST
    const isReseller = role === ROLE.RESELLER
    const isAdmin = role >= ROLE.ADMIN || isReseller
    return configFilteredRoot
      .filter((group) => (group.id === 'admin' ? isAdmin : true))
      .map((group) => {
        if (group.id === 'admin') {
          if (isReseller) {
            return {
              ...group,
              items: group.items.filter((item) => item.url === '/reseller'),
            }
          }
          const items = group.items.filter((item) => {
            if (item.url === '/reseller') {
              return false
            }
            if (item.requiredRole !== undefined && role < item.requiredRole) {
              return false
            }
            if (
              item.requiredPermission &&
              !hasPermission(
                user,
                item.requiredPermission.resource,
                item.requiredPermission.action ?? 'read'
              )
            ) {
              return false
            }
            return true
          })
          return { ...group, items }
        }
        const items = group.items.filter(
          (item) => item.requiredRole === undefined || role >= item.requiredRole
        )
        return items.length === group.items.length ? group : { ...group, items }
      })
      .filter((group) => group.items.length > 0)
  }, [configFilteredRoot, isRestricted, t, ticketConfig?.data?.enabled, user])

  if (isRestricted) {
    return {
      key: '__restricted',
      view: null,
      navGroups: rootNavGroups,
    }
  }

  if (view) {
    return {
      key: view.id,
      view,
      navGroups: nestedNavGroups,
    }
  }

  return {
    key: ROOT_VIEW_KEY,
    view: null,
    navGroups: rootNavGroups,
  }
}
