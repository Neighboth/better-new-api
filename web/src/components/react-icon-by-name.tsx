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
import { useEffect, useState } from 'react'
import type { IconBaseProps, IconType } from 'react-icons'

type IconPackModule = Record<string, unknown>
type IconPackLoader = () => Promise<IconPackModule>

const ICON_PACK_LOADERS = {
  ai: () => import('react-icons/ai').then((module) => module as IconPackModule),
  bi: () => import('react-icons/bi').then((module) => module as IconPackModule),
  bs: () => import('react-icons/bs').then((module) => module as IconPackModule),
  cg: () => import('react-icons/cg').then((module) => module as IconPackModule),
  ci: () => import('react-icons/ci').then((module) => module as IconPackModule),
  di: () => import('react-icons/di').then((module) => module as IconPackModule),
  fa: () => import('react-icons/fa').then((module) => module as IconPackModule),
  fa6: () =>
    import('react-icons/fa6').then((module) => module as IconPackModule),
  fc: () => import('react-icons/fc').then((module) => module as IconPackModule),
  fi: () => import('react-icons/fi').then((module) => module as IconPackModule),
  gi: () => import('react-icons/gi').then((module) => module as IconPackModule),
  go: () => import('react-icons/go').then((module) => module as IconPackModule),
  gr: () => import('react-icons/gr').then((module) => module as IconPackModule),
  hi: () => import('react-icons/hi').then((module) => module as IconPackModule),
  hi2: () =>
    import('react-icons/hi2').then((module) => module as IconPackModule),
  im: () => import('react-icons/im').then((module) => module as IconPackModule),
  io: () => import('react-icons/io').then((module) => module as IconPackModule),
  io5: () =>
    import('react-icons/io5').then((module) => module as IconPackModule),
  lia: () =>
    import('react-icons/lia').then((module) => module as IconPackModule),
  lu: () => import('react-icons/lu').then((module) => module as IconPackModule),
  md: () => import('react-icons/md').then((module) => module as IconPackModule),
  pi: () => import('react-icons/pi').then((module) => module as IconPackModule),
  ri: () => import('react-icons/ri').then((module) => module as IconPackModule),
  rx: () => import('react-icons/rx').then((module) => module as IconPackModule),
  si: () => import('react-icons/si').then((module) => module as IconPackModule),
  sl: () => import('react-icons/sl').then((module) => module as IconPackModule),
  tb: () => import('react-icons/tb').then((module) => module as IconPackModule),
  tfi: () =>
    import('react-icons/tfi').then((module) => module as IconPackModule),
  ti: () => import('react-icons/ti').then((module) => module as IconPackModule),
  vsc: () =>
    import('react-icons/vsc').then((module) => module as IconPackModule),
  wi: () => import('react-icons/wi').then((module) => module as IconPackModule),
} satisfies Record<string, IconPackLoader>

type IconPackId = keyof typeof ICON_PACK_LOADERS

const ICON_PACK_CACHE = new Map<IconPackId, Promise<IconPackModule>>()
// Resolved icon components stay available synchronously so remounts and
// sidebar updates never flash the fallback again after a pack has loaded.
const RESOLVED_ICON_CACHE = new Map<string, IconType | null>()

const ICON_PACK_CANDIDATES: Array<[RegExp, IconPackId[]]> = [
  [/^Ai[A-Z0-9]/, ['ai']],
  [/^Bi[A-Z0-9]/, ['bi']],
  [/^Bs[A-Z0-9]/, ['bs']],
  [/^Cg[A-Z0-9]/, ['cg']],
  [/^Ci[A-Z0-9]/, ['ci']],
  [/^Di[A-Z0-9]/, ['di']],
  [/^Fa[A-Z0-9]/, ['fa6', 'fa']],
  [/^Fc[A-Z0-9]/, ['fc']],
  [/^Fi[A-Z0-9]/, ['fi']],
  [/^Gi[A-Z0-9]/, ['gi']],
  [/^Go[A-Z0-9]/, ['go']],
  [/^Gr[A-Z0-9]/, ['gr']],
  [/^Hi[A-Z0-9]/, ['hi2', 'hi']],
  [/^Im[A-Z0-9]/, ['im']],
  [/^Io[A-Z0-9]/, ['io5', 'io']],
  [/^Lia[A-Z0-9]/, ['lia']],
  [/^Lu[A-Z0-9]/, ['lu']],
  [/^Md[A-Z0-9]/, ['md']],
  [/^Pi[A-Z0-9]/, ['pi']],
  [/^Ri[A-Z0-9]/, ['ri']],
  [/^Rx[A-Z0-9]/, ['rx']],
  [/^Si[A-Z0-9]/, ['si']],
  [/^Sl[A-Z0-9]/, ['sl']],
  [/^Tb[A-Z0-9]/, ['tb']],
  [/^Tfi[A-Z0-9]/, ['tfi']],
  [/^Ti[A-Z0-9]/, ['ti']],
  [/^Vsc[A-Z0-9]/, ['vsc']],
  [/^Wi[A-Z0-9]/, ['wi']],
]

function normalizeIconName(name: string | null | undefined): string | null {
  const trimmed = name?.trim()
  if (!trimmed || !/^[A-Z][A-Za-z0-9]*$/.test(trimmed)) return null
  return trimmed
}

function getCandidatePacks(iconName: string): IconPackId[] {
  return (
    ICON_PACK_CANDIDATES.find(([pattern]) => pattern.test(iconName))?.[1] ?? []
  )
}

function loadIconPack(packId: IconPackId): Promise<IconPackModule> {
  const cached = ICON_PACK_CACHE.get(packId)
  if (cached) return cached

  const promise = ICON_PACK_LOADERS[packId]()
  ICON_PACK_CACHE.set(packId, promise)
  return promise
}

function isIconComponent(value: unknown): value is IconType {
  return typeof value === 'function'
}

async function resolveReactIcon(iconName: string): Promise<IconType | null> {
  if (RESOLVED_ICON_CACHE.has(iconName)) {
    return RESOLVED_ICON_CACHE.get(iconName) ?? null
  }
  let resolved: IconType | null = null
  for (const packId of getCandidatePacks(iconName)) {
    try {
      const icon = (await loadIconPack(packId))[iconName]
      if (isIconComponent(icon)) {
        resolved = icon
        break
      }
    } catch {
      // Missing chunks or unknown packs should behave the same as unknown names.
    }
  }
  RESOLVED_ICON_CACHE.set(iconName, resolved)
  return resolved
}

/** Starts loading the icon pack as soon as a custom navigation item is known. */
// oxlint-disable-next-line react/only-export-components
export function preloadReactIcon(name: string | null | undefined): void {
  const iconName = normalizeIconName(name)
  if (!iconName || RESOLVED_ICON_CACHE.has(iconName)) return
  void resolveReactIcon(iconName)
}

type ReactIconByNameProps = IconBaseProps & {
  name?: string | null
  fallbackIcon?: IconType
}

type ResolvedIconState = {
  iconName: string
  Icon: IconType | null
}

export function ReactIconByName({
  name,
  fallbackIcon: FallbackIcon,
  ...props
}: ReactIconByNameProps) {
  const iconName = normalizeIconName(name)
  const [resolvedIcon, setResolvedIcon] = useState<ResolvedIconState | null>(
    () =>
      iconName && RESOLVED_ICON_CACHE.has(iconName)
        ? { iconName, Icon: RESOLVED_ICON_CACHE.get(iconName) ?? null }
        : null
  )

  useEffect(() => {
    let cancelled = false

    if (!iconName) return
    if (RESOLVED_ICON_CACHE.has(iconName)) {
      setResolvedIcon({
        iconName,
        Icon: RESOLVED_ICON_CACHE.get(iconName) ?? null,
      })
      return
    }

    void resolveReactIcon(iconName).then((Icon) => {
      if (!cancelled) setResolvedIcon({ iconName, Icon })
    })

    return () => {
      cancelled = true
    }
  }, [iconName])

  if (!iconName || resolvedIcon?.iconName !== iconName || !resolvedIcon.Icon) {
    if (FallbackIcon) {
      return <FallbackIcon {...props} data-icon-fallback='true' />
    }
    return null
  }

  const Icon = resolvedIcon.Icon

  return <Icon {...props} />
}
