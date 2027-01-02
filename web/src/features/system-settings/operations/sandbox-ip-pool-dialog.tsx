import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
} from '@/components/ui/dialog'
import { api } from '@/lib/api'

type AddressPage = {
  items: { value: string; interface: string; kind: string }[]
  total: number
  page_size: number
}

export function SandboxIPPoolDialog(props: {
  value: string
  onChange: (value: string) => void
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [page, setPage] = useState(1)
  const [selection, setSelection] = useState<Set<string>>(new Set())
  const query = useQuery({
    queryKey: ['sandbox-source-addresses', page],
    enabled: open,
    queryFn: async ({ signal }) => {
      const response = await api.get('/api/playground/sandbox-addresses', {
        params: { p: page },
        signal,
      })
      if (!response.data.success) throw new Error(response.data.message)
      return response.data.data as AddressPage
    },
  })
  return (
    <>
      <Button
        variant='outline'
        type='button'
        onClick={() => {
          setSelection(new Set(props.value.split(/[\s,;]+/).filter(Boolean)))
          setPage(1)
          setOpen(true)
        }}
      >
        {t('Select server addresses')}
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className='sm:max-w-2xl'>
          <DialogHeader>
            <DialogTitle>{t('Sandbox source IP pool')}</DialogTitle>
            <DialogDescription>
              {t(
                'Routed prefixes appear once and are allocated on demand. Selecting a prefix does not configure routing on the server.'
              )}
            </DialogDescription>
          </DialogHeader>
          <div className='max-h-[50vh] overflow-auto'>
            {query.isPending && <p role='status'>{t('Loading...')}</p>}
            {query.isError && (
              <p role='alert'>{t('Server addresses are unavailable')}</p>
            )}
            {query.isSuccess && (
              <table className='w-full text-sm'>
                <thead>
                  <tr className='border-b text-left'>
                    <th className='p-2'>{t('Address or prefix')}</th>
                    <th className='p-2'>{t('Interface')}</th>
                  </tr>
                </thead>
                <tbody>
                  {query.data.items.map((entry) => (
                    <tr key={entry.value} className='border-b'>
                      <td className='p-2'>
                        <label className='flex items-center gap-2'>
                          <Checkbox
                            checked={selection.has(entry.value)}
                            onCheckedChange={(checked) =>
                              setSelection((previous) => {
                                const next = new Set(previous)
                                if (checked) next.add(entry.value)
                                else next.delete(entry.value)
                                return next
                              })
                            }
                          />
                          <span className='font-mono break-all'>
                            {entry.value}
                          </span>
                        </label>
                      </td>
                      <td className='p-2'>{entry.interface}</td>
                    </tr>
                  ))}
                  {!query.data.items.length && (
                    <tr>
                      <td colSpan={2} className='p-3'>
                        {t('No public addresses or routed prefixes found.')}
                      </td>
                    </tr>
                  )}
                </tbody>
              </table>
            )}
          </div>
          <div className='flex items-center justify-between gap-2'>
            <Button
              type='button'
              variant='outline'
              disabled={page <= 1}
              onClick={() => setPage(page - 1)}
            >
              {t('Previous')}
            </Button>
            <span className='text-muted-foreground text-sm'>
              {page} /{' '}
              {Math.max(
                1,
                Math.ceil(
                  (query.data?.total ?? 0) / (query.data?.page_size ?? 20)
                )
              )}
            </span>
            <Button
              type='button'
              variant='outline'
              disabled={
                !query.data || page * query.data.page_size >= query.data.total
              }
              onClick={() => setPage(page + 1)}
            >
              {t('Next')}
            </Button>
          </div>
          <Button
            type='button'
            onClick={() => {
              props.onChange([...selection].join('\n'))
              setOpen(false)
            }}
          >
            {t('Apply selection')}
          </Button>
        </DialogContent>
      </Dialog>
    </>
  )
}
