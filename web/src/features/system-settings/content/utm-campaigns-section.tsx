import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Check,
  ChevronLeft,
  ChevronRight,
  Copy,
  HelpCircle,
  Link2,
  Search,
  Trash2,
} from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { api } from '@/lib/api'

import { SettingsSection } from '../components/settings-section'

interface UTMCampaignRow {
  id: number
  utm_source: string
  utm_medium: string
  utm_campaign: string
  utm_term: string
  utm_content: string
  clicks: number
  first_seen_at: number
  last_seen_at: number
}

interface UTMListResponse {
  items: UTMCampaignRow[]
  total: number
  total_clicks: number
  page: number
  page_size: number
}

const PAGE_SIZE = 15

export function UtmCampaignsSection() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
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

  const [search, setSearch] = useState('')
  const [page, setPage] = useState(1)
  const [clearConfirmOpen, setClearConfirmOpen] = useState(false)

  const generatedUrl = useMemo(() => {
    const trimmedBase = baseUrl.trim()
    if (!trimmedBase) return ''
    try {
      const url = new URL(
        trimmedBase.startsWith('http://') || trimmedBase.startsWith('https://')
          ? trimmedBase
          : `https://${trimmedBase}`
      )
      if (utmSource.trim()) url.searchParams.set('utm_source', utmSource.trim())
      if (utmMedium.trim()) url.searchParams.set('utm_medium', utmMedium.trim())
      if (utmCampaign.trim())
        url.searchParams.set('utm_campaign', utmCampaign.trim())
      if (utmTerm.trim()) url.searchParams.set('utm_term', utmTerm.trim())
      if (utmContent.trim())
        url.searchParams.set('utm_content', utmContent.trim())
      return url.toString()
    } catch {
      return trimmedBase
    }
  }, [baseUrl, utmSource, utmMedium, utmCampaign, utmTerm, utmContent])

  const hasAnyParam = Boolean(
    utmSource.trim() ||
      utmMedium.trim() ||
      utmCampaign.trim() ||
      utmTerm.trim() ||
      utmContent.trim()
  )

  const listQuery = useQuery({
    queryKey: ['admin-utm-campaigns', page, search],
    queryFn: async () => {
      const res = await api.get<{ success: boolean; data?: UTMListResponse }>(
        '/api/admin/utm/campaigns',
        {
          params: { p: page, page_size: PAGE_SIZE, search: search.trim() },
        }
      )
      return (
        res.data?.data ?? {
          items: [],
          total: 0,
          total_clicks: 0,
          page: 1,
          page_size: PAGE_SIZE,
        }
      )
    },
  })

  const deleteMutation = useMutation({
    mutationFn: async (id: number) => {
      await api.delete(`/api/admin/utm/campaigns/${id}`)
    },
    onSuccess: () => {
      toast.success(t('Campaign entry deleted'))
      queryClient.invalidateQueries({ queryKey: ['admin-utm-campaigns'] })
    },
    onError: () => {
      toast.error(t('Failed to delete campaign entry'))
    },
  })

  const clearMutation = useMutation({
    mutationFn: async () => {
      await api.delete('/api/admin/utm/campaigns')
    },
    onSuccess: () => {
      toast.success(t('All UTM records cleared'))
      setClearConfirmOpen(false)
      setPage(1)
      queryClient.invalidateQueries({ queryKey: ['admin-utm-campaigns'] })
    },
    onError: () => {
      toast.error(t('Failed to clear UTM records'))
    },
  })

  const handleCopyUrl = async () => {
    if (!generatedUrl) return
    const ok = await copyToClipboard(generatedUrl)
    if (ok) {
      toast.success(t('Campaign URL copied'))
      setCopiedUrl(true)
      window.setTimeout(() => setCopiedUrl(false), 1500)
    }
  }

  const items = listQuery.data?.items ?? []
  const total = listQuery.data?.total ?? 0
  const totalClicks = listQuery.data?.total_clicks ?? 0
  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE))

  return (
    <div className='space-y-6'>
      <SettingsSection
        title={t('UTM Campaign Link Builder')}
        description={t(
          'Fill in any 1 to 5 UTM parameters to build a trackable link. Any incoming visit with UTM query parameters is also tracked automatically.'
        )}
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

      <SettingsSection
        title={t('Tracked UTM Campaigns')}
        description={t(
          '{{campaigns}} campaigns recorded with {{clicks}} total visits.',
          { campaigns: total, clicks: totalClicks }
        )}
        actions={
          <Button
            type='button'
            variant='outline'
            size='sm'
            className='text-destructive hover:text-destructive'
            disabled={total === 0 || clearMutation.isPending}
            onClick={() => setClearConfirmOpen(true)}
          >
            <Trash2 className='mr-1.5 size-3.5' />
            {t('Clear all')}
          </Button>
        }
      >
        <div className='space-y-3'>
          <div className='relative max-w-sm'>
            <Search className='text-muted-foreground pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2' />
            <Input
              value={search}
              onChange={(e) => {
                setSearch(e.target.value)
                setPage(1)
              }}
              placeholder={t('Search source, medium, campaign...')}
              className='pl-9'
            />
          </div>

          <div className='overflow-x-auto rounded-xl border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>utm_source</TableHead>
                  <TableHead>utm_medium</TableHead>
                  <TableHead>utm_campaign</TableHead>
                  <TableHead>utm_term</TableHead>
                  <TableHead>utm_content</TableHead>
                  <TableHead className='text-right'>{t('Clicks')}</TableHead>
                  <TableHead>
                    <div className='inline-flex items-center gap-1'>
                      <span>{t('Last seen')}</span>
                      <Tooltip>
                        <TooltipTrigger
                          render={
                            <button
                              type='button'
                              className='text-muted-foreground hover:text-foreground inline-flex cursor-help items-center'
                              aria-label={t('What is Last seen?')}
                            />
                          }
                        >
                          <HelpCircle className='size-3.5' />
                        </TooltipTrigger>
                        <TooltipContent className='max-w-xs text-xs leading-relaxed'>
                          {t(
                            'Timestamp of the most recent visit recorded with this exact set of UTM parameters. Helps you verify whether a campaign link is still actively driving traffic.'
                          )}
                        </TooltipContent>
                      </Tooltip>
                    </div>
                  </TableHead>
                  <TableHead className='w-12' />
                </TableRow>
              </TableHeader>
              <TableBody>
                {listQuery.isLoading ? (
                  <TableRow>
                    <TableCell
                      colSpan={8}
                      className='text-muted-foreground py-8 text-center text-sm'
                    >
                      {t('Loading...')}
                    </TableCell>
                  </TableRow>
                ) : items.length === 0 ? (
                  <TableRow>
                    <TableCell
                      colSpan={8}
                      className='text-muted-foreground py-8 text-center text-sm'
                    >
                      {t('No UTM traffic recorded yet')}
                    </TableCell>
                  </TableRow>
                ) : (
                  items.map((row) => (
                    <TableRow key={row.id}>
                      <TableCell className='font-mono text-xs'>
                        {row.utm_source || '-'}
                      </TableCell>
                      <TableCell className='font-mono text-xs'>
                        {row.utm_medium || '-'}
                      </TableCell>
                      <TableCell className='font-mono text-xs'>
                        {row.utm_campaign || '-'}
                      </TableCell>
                      <TableCell className='font-mono text-xs'>
                        {row.utm_term || '-'}
                      </TableCell>
                      <TableCell className='font-mono text-xs'>
                        {row.utm_content || '-'}
                      </TableCell>
                      <TableCell className='text-right font-mono text-xs font-semibold tabular-nums'>
                        {row.clicks}
                      </TableCell>
                      <TableCell className='text-muted-foreground text-xs whitespace-nowrap'>
                        {(() => {
                          const ts =
                            (row as { last_click_at?: number; last_seen_at?: number; first_click_at?: number; created_at?: number }).last_click_at ||
                            row.last_seen_at ||
                            (row as { first_click_at?: number }).first_click_at ||
                            (row as { created_at?: number }).created_at ||
                            0
                          return ts > 0 ? new Date(ts * 1000).toLocaleString() : '-'
                        })()}
                      </TableCell>
                      <TableCell>
                        <Button
                          type='button'
                          variant='ghost'
                          size='icon'
                          className='text-destructive hover:text-destructive size-7'
                          onClick={() => deleteMutation.mutate(row.id)}
                          aria-label={t('Delete')}
                        >
                          <Trash2 className='size-3.5' />
                        </Button>
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>

          {total > PAGE_SIZE && (
            <div className='flex items-center justify-between pt-1'>
              <span className='text-muted-foreground text-xs'>
                {t('Page {{page}} of {{total}}', {
                  page,
                  total: totalPages,
                })}
              </span>
              <div className='flex items-center gap-2'>
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  disabled={page <= 1}
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                >
                  <ChevronLeft className='size-4' />
                  {t('Previous')}
                </Button>
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  disabled={page >= totalPages}
                  onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                >
                  {t('Next')}
                  <ChevronRight className='size-4' />
                </Button>
              </div>
            </div>
          )}
        </div>
      </SettingsSection>

      <ConfirmDialog
        open={clearConfirmOpen}
        onOpenChange={setClearConfirmOpen}
        title={t('Clear all UTM campaigns?')}
        desc={t(
          'This permanently deletes all tracked UTM campaign rows and click counts.'
        )}
        confirmText={t('Clear all')}
        destructive
        isLoading={clearMutation.isPending}
        handleConfirm={() => clearMutation.mutate()}
      />
    </div>
  )
}
