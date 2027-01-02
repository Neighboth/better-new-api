import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { Card, CardHeader, CardTitle, CardContent } from '@/components/ui/card'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { api } from '@/lib/api'
import { formatCurrencyFromUSD } from '@/lib/currency'
import { useSystemConfigStore } from '@/stores/system-config-store'

export function DonationRankingCard() {
  const { t } = useTranslation()
  useSystemConfigStore((s) => s.config.currency)
  const query = useQuery({
    queryKey: ['statistics', 'donations'],
    queryFn: async () => {
      const response = await api.get<{
        success: boolean
        data: { user_id: number; name: string; amount_usd: string }[]
      }>('/api/statistics/donations')
      if (!response.data.success) {
        throw new Error('Donation ranking unavailable')
      }
      return response.data.data
    },
    refetchInterval: 30000,
  })
  return (
    <Card className='min-w-0'>
      <CardHeader>
        <CardTitle>{t('Top donors')}</CardTitle>
      </CardHeader>
      <CardContent>
        {query.isError ? (
          <p role='alert'>{t('Failed to load donation ranking')}</p>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('User')}</TableHead>
                <TableHead className='text-right'>
                  {t('Donation amount')}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {(query.data ?? []).map((row) => (
                <TableRow key={row.user_id}>
                  <TableCell>
                    {row.user_id === 0
                      ? t('Guest')
                      : row.name || `#${row.user_id}`}
                  </TableCell>
                  <TableCell className='text-right tabular-nums'>
                    {formatCurrencyFromUSD(Number(row.amount_usd))}
                  </TableCell>
                </TableRow>
              ))}
              {!query.isPending && !query.data?.length && (
                <TableRow>
                  <TableCell colSpan={2}>{t('No donations yet')}</TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        )}
      </CardContent>
    </Card>
  )
}
