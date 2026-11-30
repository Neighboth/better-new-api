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
import { useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'

import { useAuthStore } from '@/stores/auth-store'

import { fetchBlogAds, trackAdImpression, type BlogAdsConfig } from '../api'
import { pickBlogAdSlots, type AdSlot } from '../lib/blog-ads'

declare global {
  interface Window {
    adsbygoogle?: unknown[]
  }
}

// Ad slots render as compact, responsive banners side by side.
const BLOG_AD_BANNER_CLASS =
  'flex h-[60px] sm:h-[75px] md:h-[90px] w-full items-center justify-center overflow-hidden rounded-md border'

/** Render blog ad slots: position can be 'top' (first 2) or 'bottom' (last 2). */
export function BlogAds({ position = 'top' }: { position?: 'top' | 'bottom' }) {
  const userId = useAuthStore((s) => s.auth.user?.id ?? 0)
  const userGroup = useAuthStore((s) => s.auth.user?.group ?? '')
  const { data } = useQuery({
    queryKey: ['blog-ads', userId, userGroup],
    queryFn: fetchBlogAds,
    staleTime: 60_000,
  })

  if (!data || !data.enabled) return null

  const adsenseAvailable = Boolean(data.adsense_client_id && data.adsense_slot_id)
  const slots = pickBlogAdSlots(data.custom_ads ?? [], adsenseAvailable, data.mode)
  if (slots.length === 0) return null

  const activeSlots = position === 'top' ? slots.slice(0, 2) : slots.slice(2, 4)
  if (activeSlots.length === 0) return null

  return <BlogAdRow slots={activeSlots} config={data} isBottom={position === 'bottom'} />
}

function BlogAdRow(props: {
  slots: AdSlot[]
  config: BlogAdsConfig
  isBottom?: boolean
}) {
  if (props.slots.length === 0) return null

  return (
    <div className={`grid grid-cols-2 gap-2 ${props.isBottom ? 'mt-6' : ''}`}>
      {props.slots.map((slot, slotIndex) => {
        // Slots are fixed (2 per row) and positions are stable, so index keys
        // are safe here - but use a data-derived key anyway to satisfy lint.
        const rowPrefix = props.isBottom ? 'bottom' : 'top'
        const key =
          slot.kind === 'adsense'
            ? `adsense-${rowPrefix}-${slotIndex}`
            : `${slot.ad.id}-${rowPrefix}-${slotIndex}`
        return slot.kind === 'adsense' ? (
          <AdSenseBanner
            key={key}
            clientId={props.config.adsense_client_id}
            slotId={props.config.adsense_slot_id}
            onImpression={() => void trackAdImpression('adsense')}
          />
        ) : (
          <CustomAdBanner key={key} ad={slot.ad} />
        )
      })}
    </div>
  )
}

function CustomAdBanner(props: { ad: { id: string; image: string; images?: Record<string, string>; url: string } }) {
  const { i18n } = useTranslation()
  const reported = useRef(false)
  useEffect(() => {
    if (reported.current) return
    reported.current = true
    void trackAdImpression(props.ad.id)
  }, [props.ad.id])

  const currentLang = (i18n.language || 'en').toLowerCase()
  const langKey = currentLang.startsWith('tr')
    ? 'tr'
    : currentLang.startsWith('zh-tw') || currentLang.startsWith('zhtw')
    ? 'zh_TW'
    : currentLang.startsWith('zh')
    ? 'zh_CN'
    : currentLang.slice(0, 2)
  const anyImage = props.ad.images ? Object.values(props.ad.images).find((val) => val && val.trim() !== '') : ''
  const displayImage =
    props.ad.images?.[langKey] ||
    props.ad.images?.[currentLang] ||
    props.ad.images?.['en'] ||
    props.ad.image ||
    anyImage ||
    ''

  return (
    <a
      href={props.ad.url}
      target='_blank'
      rel='noopener noreferrer sponsored'
      className={BLOG_AD_BANNER_CLASS}
    >
      <img
        src={displayImage}
        alt={props.ad.id}
        className='h-full w-full object-cover'
        loading='lazy'
      />
    </a>
  )
}

function AdSenseBanner(props: {
  clientId: string
  slotId: string
  onImpression: () => void
}) {
  const pushed = useRef(false)

  useEffect(() => {
    if (pushed.current) return
    pushed.current = true

    const scriptId = 'adsense-script'
    if (!document.querySelector(`#${CSS.escape(scriptId)}`)) {
      const script = document.createElement('script')
      script.id = scriptId
      script.async = true
      script.crossOrigin = 'anonymous'
      script.src = `https://pagead2.googlesyndication.com/pagead/js/adsbygoogle.js?client=${encodeURIComponent(props.clientId)}`
      document.head.appendChild(script)
    }

    try {
      window.adsbygoogle = window.adsbygoogle || []
      window.adsbygoogle.push({})
      props.onImpression()
    } catch {
      /* adsense not ready yet */
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [props.clientId])

  return (
    <ins
      className={`adsbygoogle ${BLOG_AD_BANNER_CLASS} block`}
      data-ad-client={props.clientId}
      data-ad-slot={props.slotId}
      data-ad-format='auto'
      data-full-width-responsive='true'
    />
  )
}
