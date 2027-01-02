import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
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
          <dl className='divide-y text-sm'>
            {props.evidence.map((entry) => (
              <div
                key={`${entry.label}-${entry.value}`}
                className='grid gap-1 py-3 sm:grid-cols-[10rem_minmax(0,1fr)] sm:gap-4'
              >
                <dt className='text-muted-foreground'>{t(entry.label)}</dt>
                <dd className='min-w-0 font-medium [overflow-wrap:anywhere] break-words whitespace-pre-wrap'>
                  {entry.value}
                </dd>
              </div>
            ))}
          </dl>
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
  const labels: Record<string, string> = {
    model: t('Model'),
    request_sha256: t('Request fingerprint (SHA-256)'),
    request_hash: t('Request fingerprint (SHA-256)'),
    count: t('Repeated request count'),
    observed_at: t('Recorded request times'),
    window_seconds: t('Observation window (seconds)'),
  }
  const eventLabels: Record<string, string> = {
    repeated_model_request: t('Repeated identical model requests'),
    similar_prompt_pattern: t('Repeated Prompt Pattern'),
    cross_ip_conversation_hopping: t('Cross-IP Conversation Hopping'),
    referral_abuse: t('Referral / Invite Farming'),
    credential_stuffing: t('Credential Stuffing / Brute Force'),
    token_ip_sharing: t('API Key Multi-IP Sharing'),
    rapid_ip_hopping: t('Rapid Multi-Subnet Hopping'),
    redemption_abuse: t('Redemption Code Brute Force'),
    error_burst_probing: t('High-Frequency Error Probing'),
  }
  const detailMessages: Record<string, string> = {
    cross_ip_conversation:
      'Account {{username}} (#{{user_id}}) continued an identical conversation started by {{peer_username}} (#{{peer_id}})',
    referral_farming:
      'Suspected referral farming between {{username}} (#{{user_id}}) and inviter {{inviter_username}} (#{{inviter_id}})',
    subnet_registration_burst:
      '{{count}} accounts registered from subnet {{subnet}}* within 24h (latest: {{username}} #{{user_id}})',
    credential_stuffing:
      'IP {{ip}} had {{attempts}} failed login attempts across {{distinct}} distinct username(s) in 15 minutes',
    token_multi_subnet_sharing:
      'API token #{{token_id}} for {{username}} (#{{user_id}}) was used from {{count}} distinct /24 subnets within 30 minutes (possible key leak or resale)',
    rapid_subnet_hopping:
      'Account {{username}} (#{{user_id}}) rotated across {{count}} distinct /24 subnets within 15 minutes (possible proxy farm or account sharing)',
    redemption_bruteforce:
      'Account {{username}} (#{{user_id}}) submitted {{count}} invalid redemption codes from IP {{ip}} within 15 minutes',
    client_error_burst:
      'Account {{username}} (#{{user_id}}) generated {{count}} HTTP 4xx/429 errors from IP {{ip}} in 5 minutes (possible scraping or automated probing)',
  }
  const signalMessages: Record<string, string> = {
    self_referral_same_ip: 'The inviter used the exact same IP address',
    self_referral_same_subnet: 'The inviter shares the same /24 subnet',
    self_referral_same_inbox:
      'The inviter shares the same canonical email inbox',
    similar_prompt_pattern:
      'Identical or similar prompts detected across accounts on this IP',
    model_handoff_pattern:
      'Continued using the same model immediately after a peer exhausted its quota',
    post_rate_limit_continuation:
      'The previous account hit a rate limit shortly before this request',
    post_quota_exhaustion_continuation:
      'The previous account had exhausted its quota',
    multi_turn_thread_match: 'A multi-turn thread matched exactly',
  }
  const events = (query.data ?? []).filter(
    (event) =>
      !['multi_account_ip', 'banned_ip_evasion', 'rapid_signup_ip'].includes(
        event.event_type
      )
  )
  if (query.isError) {
    return (
      <p role='alert' className='text-sm'>
        {t('Failed to load recorded evidence')}
      </p>
    )
  }
  if (!events.length) return null
  return (
    <div className='overflow-x-auto rounded-lg border'>
      <table className='w-full text-left text-sm'>
        <thead className='bg-muted/40'>
          <tr>
            <th className='px-3 py-2'>{t('User')}</th>
            <th className='px-3 py-2'>{t('Signal')}</th>
            <th className='px-3 py-2'>{t('Observed at')}</th>
            <th className='px-3 py-2'>{t('Actions')}</th>
          </tr>
        </thead>
        <tbody className='divide-y'>
          {events.map((event) => {
            const signal =
              eventLabels[event.event_type] ??
              t('Account activity requiring review')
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
                key?: string
                args?: Record<string, unknown>
                signals?: { key: string; args?: Record<string, unknown> }[]
              }
              const message = payload.key && detailMessages[payload.key]
              if (message) {
                evidence.push({
                  label: t('Details'),
                  value: t(message, {
                    ...payload.args,
                    count: Number(
                      payload.args?.count ?? payload.args?.subnet_count ?? 0
                    ),
                  }),
                })
              } else if (
                event.event_type !== 'repeated_model_request' &&
                event.details
              ) {
                evidence.push({ label: t('Details'), value: event.details })
              }
              for (const observation of payload.signals ?? []) {
                const text = signalMessages[observation.key]
                if (text) {
                  evidence.push({
                    label: t('Signal'),
                    value: t(text, observation.args ?? {}),
                  })
                }
              }
              for (const [key, value] of Object.entries(payload.args ?? {})) {
                let display =
                  typeof value === 'string' ? value : JSON.stringify(value)
                if (key === 'observed_at' && Array.isArray(value)) {
                  display = value
                    .map((timestamp) => formatTimestamp(Number(timestamp)))
                    .join('\n')
                }
                if (labels[key]) {
                  evidence.push({ label: labels[key], value: display })
                }
              }
            } catch {
              evidence.push({ label: 'Details', value: event.details })
            }
            return (
              <tr key={event.id}>
                <td className='px-3 py-2 font-medium'>{event.username}</td>
                <td className='px-3 py-2'>{signal}</td>
                <td className='text-muted-foreground px-3 py-2 whitespace-nowrap'>
                  {formatTimestamp(event.created_at)}
                </td>
                <td className='px-3 py-2'>
                  <RiskEvidenceDialog evidence={evidence} />
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
