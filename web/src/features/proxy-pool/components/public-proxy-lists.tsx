import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { formatTimestampRelative } from '@/lib/format'

import type { PublicProxyObservationPage } from '../api'

export function PublicProxyLists(props: {
  data: PublicProxyObservationPage
  busy: boolean
  onPageChange: (page: number) => void
}) {
  const { t } = useTranslation()
  const pages = Math.max(1, Math.ceil(props.data.total / props.data.page_size))
  return (
    <section className='space-y-2' aria-label={t('Proxy Lists')}>
      <h3 className='text-muted-foreground text-xs font-semibold tracking-wide uppercase'>
        {t('Proxy Lists')}
      </h3>
      <p className='text-muted-foreground text-xs'>
        {t(
          'Egress checks only. Channel validation is pending; these are not confirmed active exits for this channel.'
        )}
      </p>
      <p className='text-muted-foreground text-xs'>
        {t(
          'Speed is measured application throughput, not line capacity. Unmeasured values are shown as —.'
        )}
      </p>
      {props.data.items.length === 0 ? (
        <p className='text-muted-foreground rounded-lg border border-dashed p-4 text-center text-xs'>
          {t('No recent successful public-proxy egress checks')}
        </p>
      ) : (
        <div
          className='overflow-x-auto rounded-lg border'
          aria-busy={props.busy}
        >
          <Table aria-label={t('Proxy Lists')}>
            <TableHeader>
              <TableRow>
                <TableHead>{t('Source')}</TableHead>
                <TableHead>{t('Type')}</TableHead>
                <TableHead>{t('IP address')}</TableHead>
                <TableHead>{t('Port')}</TableHead>
                <TableHead>{t('Exit IP')}</TableHead>
                <TableHead>{t('Latency')}</TableHead>
                <TableHead>{t('Speed')}</TableHead>
                <TableHead>{t('Last checked')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {props.data.items.map((row) => (
                <TableRow key={row.id}>
                  <TableCell className='max-w-44 text-xs break-words whitespace-normal'>
                    {row.source_name}
                  </TableCell>
                  <TableCell>
                    {row.protocol ? row.protocol.toUpperCase() : ''}
                  </TableCell>
                  <TableCell className='font-mono text-xs'>
                    {row.host}
                  </TableCell>
                  <TableCell>{row.port || '—'}</TableCell>
                  <TableCell className='font-mono text-xs'>
                    {row.egress_ip}
                  </TableCell>
                  <TableCell>
                    {row.latency_ms > 0 ? `${row.latency_ms} ms` : '—'}
                  </TableCell>
                  <TableCell
                    title={
                      row.speed_measured_at
                        ? formatTimestampRelative(row.speed_measured_at)
                        : undefined
                    }
                  >
                    {row.throughput_mbps !== null &&
                    Number.isFinite(row.throughput_mbps) &&
                    row.throughput_mbps > 0
                      ? formatThroughput(row.throughput_mbps)
                      : '—'}
                  </TableCell>
                  <TableCell>
                    {formatTimestampRelative(row.last_tested_at)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
      <nav
        className='flex flex-wrap items-center justify-between gap-2'
        aria-label={t('Proxy list pages')}
      >
        <span className='text-muted-foreground text-xs'>
          {t('Page {{page}} / {{total}} · {{count}} proxies', {
            page: props.data.page,
            total: pages,
            count: props.data.total,
          })}
        </span>
        <div className='flex gap-1'>
          <Button
            size='sm'
            variant='outline'
            disabled={props.busy || props.data.page <= 1}
            onClick={() => props.onPageChange(props.data.page - 1)}
          >
            {t('Previous')}
          </Button>
          <Button
            size='sm'
            variant='outline'
            disabled={props.busy || props.data.page >= pages}
            onClick={() => props.onPageChange(props.data.page + 1)}
          >
            {t('Next')}
          </Button>
        </div>
      </nav>
    </section>
  )
}

function formatThroughput(mbps: number): string {
  if (mbps >= 1000) return `${(mbps / 1000).toFixed(2)} Gbps`
  if (mbps < 1) return `${(mbps * 1000).toFixed(2)} kbps`
  return `${mbps.toFixed(2)} Mbps`
}
