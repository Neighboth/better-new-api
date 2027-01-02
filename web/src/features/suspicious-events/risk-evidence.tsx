import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Card, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { api } from '@/lib/api'
import { formatTimestamp } from '@/lib/format'

interface RiskEvent {
  id: number
  username: string
  event_type: string
  details: string
  details_data?: string
  created_at: number
}

export function RiskEvidenceDialog(props: {
  title?: string
  evidence: { label: string; value: string }[]
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button size='sm' variant='outline' onClick={() => setOpen(true)}>
        {t('Reasons and evidence')}
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className='max-h-[85vh] overflow-y-auto sm:max-w-2xl'>
          <DialogHeader>
            <DialogTitle>
              {props.title || t('Reasons and evidence')}
            </DialogTitle>
            <DialogDescription>
              {t(
                'Observed signals require review. Shared networks and repeated requests can be legitimate.'
              )}
            </DialogDescription>
          </DialogHeader>
          <ul className='list-disc space-y-3 ps-5 text-sm'>
            {props.evidence.map((entry) => (
              <li key={`${entry.label}-${entry.value}`}>
                <strong>{t(entry.label)}</strong>:{' '}
                <code className='break-all'>{entry.value}</code>
              </li>
            ))}
          </ul>
          <p className='text-muted-foreground text-xs'>
            {t(
              'VPN feed matches exempt IP signals only. ASN is never a risk signal.'
            )}
          </p>
        </DialogContent>
      </Dialog>
    </>
  )
}

export function BehavioralRiskCards(props: { search: string }) {
  const { t } = useTranslation()
  const query = useQuery({
    queryKey: ['admin-behavioral-evidence', props.search],
    queryFn: async () => {
      const response = await api.get('/api/admin/suspicious_events', {
        params: { status: 'open', search: props.search, p: 1, page_size: 100 },
      })
      if (!response.data.success) throw new Error(response.data.message)
      return (response.data.data.items ?? []) as RiskEvent[]
    },
    refetchInterval: 3000,
  })
  return (
    <>
      {(query.data ?? [])
        .filter(
          (event) =>
            ![
              'multi_account_ip',
              'banned_ip_evasion',
              'rapid_signup_ip',
            ].includes(event.event_type)
        )
        .map((event) => {
          const signal =
            event.event_type === 'repeated_model_request'
              ? t('Repeated identical model requests')
              : t(event.event_type)
          const evidence = [
            { label: t('Event ID'), value: `#${event.id}` },
            { label: t('Signal'), value: signal },
            {
              label: t('Observed at'),
              value: formatTimestamp(event.created_at),
            },
          ]
          try {
            const payload = JSON.parse(event.details_data || '{}') as {
              args?: Record<string, unknown>
            }
            for (const [key, value] of Object.entries(payload.args ?? {})) {
              const display =
                key === 'observed_at' && Array.isArray(value)
                  ? value
                      .map((timestamp) => formatTimestamp(Number(timestamp)))
                      .join(', ')
                  : JSON.stringify(value)
              evidence.push({ label: key, value: display })
            }
          } catch {
            evidence.push({ label: 'Details', value: event.details })
          }
          return (
            <Card key={event.id}>
              <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 py-3'>
                <CardTitle className='text-sm'>
                  {event.username} · {signal}
                </CardTitle>
                <RiskEvidenceDialog evidence={evidence} />
              </CardHeader>
            </Card>
          )
        })}
    </>
  )
}
