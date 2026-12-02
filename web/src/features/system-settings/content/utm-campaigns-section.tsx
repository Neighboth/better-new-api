import { Link } from '@tanstack/react-router'
import { BarChart3, Check, Copy, Link2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'

import { SettingsSection } from '../components/settings-section'

export function UtmCampaignsSection() {
  const { t } = useTranslation()
  const { copyToClipboard } = useCopyToClipboard()

  const [baseUrl, setBaseUrl] = useState(() =>
    typeof window !== 'undefined' ? window.location.origin : ''
  )
  const [utmSource, setUtmSource] = useState('')
  const [utmMedium, setUtmMedium] = useState('')
  const [utmCampaign, setUtmCampaign] = useState('')
  const [utmTerm, setUtmTerm] = useState('')
  const [utmContent, setUtmContent] = useState('')
  const [copiedUrl, setCopiedUrl] = useState(false)

  const generatedUrl = useMemo(() => {
    const trimmedBase = baseUrl.trim()
    if (!trimmedBase) return ''
    if (/^(?:javascript|vbscript|data):/i.test(trimmedBase)) return ''
    const cleanUtm = (val: string) =>
      val
        .trim()
        .replace(/[<>"'`\\{};\x00-\x1f\x7f]/g, '')
        .slice(0, 120)
    try {
      const url = new URL(
        trimmedBase.startsWith('http://') || trimmedBase.startsWith('https://')
          ? trimmedBase
          : `https://${trimmedBase}`
      )
      if (url.protocol !== 'http:' && url.protocol !== 'https:') {
        return ''
      }
      const src = cleanUtm(utmSource)
      const med = cleanUtm(utmMedium)
      const camp = cleanUtm(utmCampaign)
      const term = cleanUtm(utmTerm)
      const content = cleanUtm(utmContent)
      if (src) url.searchParams.set('utm_source', src)
      if (med) url.searchParams.set('utm_medium', med)
      if (camp) url.searchParams.set('utm_campaign', camp)
      if (term) url.searchParams.set('utm_term', term)
      if (content) url.searchParams.set('utm_content', content)
      return url.toString()
    } catch {
      return ''
    }
  }, [baseUrl, utmSource, utmMedium, utmCampaign, utmTerm, utmContent])

  const hasAnyParam = Boolean(
    utmSource.trim() ||
      utmMedium.trim() ||
      utmCampaign.trim() ||
      utmTerm.trim() ||
      utmContent.trim()
  )

  const handleCopyUrl = async () => {
    if (!generatedUrl) return
    const ok = await copyToClipboard(generatedUrl)
    if (ok) {
      toast.success(t('Campaign URL copied'))
      setCopiedUrl(true)
      window.setTimeout(() => setCopiedUrl(false), 1500)
    }
  }

  return (
    <div className='space-y-6'>
      <SettingsSection
        title={t('UTM Campaign Link Builder')}
        description={t(
          'Fill in any 1 to 5 UTM parameters to build a trackable link. Any incoming visit with UTM query parameters is also tracked automatically.'
        )}
        actions={
          <Link to='/statistics'>
            <Button type='button' variant='outline' size='sm'>
              <BarChart3 className='mr-1.5 size-3.5' />
              {t('View UTM Rankings in Statistics')}
            </Button>
          </Link>
        }
      >
        <div className='space-y-3'>
          <div className='space-y-1.5'>
            <Label>{t('Destination URL')}</Label>
            <Input
              value={baseUrl}
              onChange={(e) => setBaseUrl(e.target.value)}
              placeholder='https://example.com/plans'
            />
          </div>

          <div className='grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3'>
            <div className='space-y-1.5'>
              <Label>utm_source</Label>
              <Input
                value={utmSource}
                onChange={(e) => setUtmSource(e.target.value)}
                placeholder='chatgpt.com, google, twitter'
              />
            </div>
            <div className='space-y-1.5'>
              <Label>utm_medium</Label>
              <Input
                value={utmMedium}
                onChange={(e) => setUtmMedium(e.target.value)}
                placeholder='cpc, social, email'
              />
            </div>
            <div className='space-y-1.5'>
              <Label>utm_campaign</Label>
              <Input
                value={utmCampaign}
                onChange={(e) => setUtmCampaign(e.target.value)}
                placeholder='spring_launch'
              />
            </div>
            <div className='space-y-1.5'>
              <Label>utm_term</Label>
              <Input
                value={utmTerm}
                onChange={(e) => setUtmTerm(e.target.value)}
                placeholder='ai_api_gateway'
              />
            </div>
            <div className='space-y-1.5'>
              <Label>utm_content</Label>
              <Input
                value={utmContent}
                onChange={(e) => setUtmContent(e.target.value)}
                placeholder='hero_banner'
              />
            </div>
          </div>

          <div className='bg-muted/35 flex items-center gap-2 rounded-xl border px-3 py-2.5'>
            <Link2 className='text-muted-foreground size-4 shrink-0' />
            <code className='min-w-0 flex-1 truncate font-mono text-xs'>
              {generatedUrl || t('Enter a destination URL above')}
            </code>
            <Button
              type='button'
              size='sm'
              variant='outline'
              disabled={!generatedUrl || !hasAnyParam}
              onClick={handleCopyUrl}
            >
              {copiedUrl ? (
                <Check className='text-success mr-1.5 size-3.5' />
              ) : (
                <Copy className='mr-1.5 size-3.5' />
              )}
              {t('Copy URL')}
            </Button>
          </div>
        </div>
      </SettingsSection>
    </div>
  )
}
