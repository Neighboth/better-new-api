import { createFileRoute, Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { ExternalLink, Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { api } from '@/lib/api'
import { buildArtifactPreviewHtml } from '@/features/playground/components/artifacts/artifact-preview-builder'

interface PublicArtifactPayload {
  title: string
  share_id: string
  files: Record<string, string>
  env: Record<string, string>
  updated_at: number
}

function PublicArtifactPage() {
  const { shareId } = Route.useParams()
  const { t } = useTranslation()

  const query = useQuery({
    queryKey: ['public-artifact', shareId],
    queryFn: async () => {
      const res = await api.get<{
        success: boolean
        message?: string
        data?: PublicArtifactPayload
      }>(`/api/public/artifacts/${encodeURIComponent(shareId)}`, {
        skipErrorHandler: true,
      })
      if (!res.data?.success || !res.data.data) {
        throw new Error(res.data?.message || 'Artifact not found')
      }
      return res.data.data
    },
    retry: false,
  })

  if (query.isLoading) {
    return (
      <div className='bg-background flex h-screen w-screen items-center justify-center'>
        <Loader2 className='text-muted-foreground size-6 animate-spin' />
      </div>
    )
  }

  if (query.isError || !query.data) {
    return (
      <div className='bg-background flex h-screen w-screen flex-col items-center justify-center gap-4 p-6 text-center'>
        <h1 className='text-xl font-semibold'>{t('Artifact unavailable')}</h1>
        <p className='text-muted-foreground max-w-md text-sm'>
          {t(
            'This shared artifact either does not exist or was automatically removed after 3 days of inactivity.'
          )}
        </p>
        <Button render={<Link to='/' />}>{t('Back to Home')}</Button>
      </div>
    )
  }

  const html = buildArtifactPreviewHtml(query.data.files, query.data.env)

  return (
    <div className='flex h-screen w-screen flex-col overflow-hidden'>
      <header className='bg-card flex h-11 shrink-0 items-center justify-between border-b px-4'>
        <div className='flex min-w-0 items-center gap-2'>
          <span className='truncate text-sm font-semibold'>
            {query.data.title || t('Shared Artifact')}
          </span>
        </div>
        <Button
          size='sm'
          variant='outline'
          className='h-7 gap-1.5 text-xs'
          render={<Link to='/playground' />}
        >
          <ExternalLink className='size-3.5' />
          {t('Open Playground')}
        </Button>
      </header>
      <iframe
        title={query.data.title || 'Shared Artifact'}
        sandbox='allow-scripts'
        srcDoc={html}
        className='min-h-0 w-full flex-1 border-0 bg-white'
      />
    </div>
  )
}

export const Route = createFileRoute('/artifacts/$shareId')({
  component: PublicArtifactPage,
})
