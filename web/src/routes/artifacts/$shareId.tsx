import { createFileRoute, Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { ExternalLink, Loader2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { api } from '@/lib/api'
import { renderPublicPlaygroundArtifact } from '@/features/playground/api'
import {
  buildArtifactPreviewHtml,
  buildServerRenderedArtifactHtml,
  isServerRenderedArtifact,
} from '@/features/playground/components/artifacts/artifact-preview-builder'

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
  const [serverHtml, setServerHtml] = useState<string | null>(null)
  const [renderingServer, setRenderingServer] = useState(false)
  const iframeRef = useRef<HTMLIFrameElement>(null)

  const query = useQuery({
    queryKey: ['public-artifact', shareId],
    queryFn: async () => {
      const res = await api.get<{
        success: boolean
        message?: string
        data?: PublicArtifactPayload
      }>(`/api/public/artifacts/${encodeURIComponent(shareId)}?_t=${Date.now()}`, {
        skipErrorHandler: true,
      })
      if (!res.data?.success || !res.data.data) {
        throw new Error(res.data?.message || 'Artifact not found')
      }
      return res.data.data
    },
    staleTime: 0,
    gcTime: 0,
    refetchOnMount: 'always',
    retry: false,
  })

  const needsServerRender = query.data
    ? isServerRenderedArtifact(query.data.files)
    : false

  useEffect(() => {
    if (!query.data || !needsServerRender) {
      setServerHtml(null)
      return
    }
    let cancelled = false
    setRenderingServer(true)
    void renderPublicPlaygroundArtifact(shareId)
      .then((res) => {
        if (!cancelled && query.data) {
          setServerHtml(
            buildServerRenderedArtifactHtml(
              res,
              query.data.files,
              query.data.env
            )
          )
        }
      })
      .catch((err) => {
        if (!cancelled) {
          setServerHtml(
            `<!doctype html><html><body style="font-family:monospace;padding:20px;color:#b91c1c;">${String(err instanceof Error ? err.message : err)}</body></html>`
          )
        }
      })
      .finally(() => {
        if (!cancelled) setRenderingServer(false)
      })
    return () => {
      cancelled = true
    }
  }, [needsServerRender, query.data, shareId])

  // Replay PHP form posts / links from the sandboxed preview through the public
  // render endpoint instead of navigating the iframe to a blank app page.
  useEffect(() => {
    const handler = (event: MessageEvent) => {
      if (event.source !== iframeRef.current?.contentWindow) return
      const data = event.data as
        | {
            type?: string
            method?: string
            path?: string
            query?: Record<string, string>
            body?: Record<string, string>
          }
        | null
      if (!data || data.type !== 'artifact-request' || !query.data) return
      setRenderingServer(true)
      void renderPublicPlaygroundArtifact(shareId, undefined, data)
        .then((res) => {
          setServerHtml(
            buildServerRenderedArtifactHtml(
              res,
              query.data.files,
              query.data.env
            )
          )
        })
        .catch((err) => {
          setServerHtml(
            `<!doctype html><html><body style="font-family:monospace;padding:20px;color:#b91c1c;">${String(err instanceof Error ? err.message : err)}</body></html>`
          )
        })
        .finally(() => setRenderingServer(false))
    }
    window.addEventListener('message', handler)
    return () => window.removeEventListener('message', handler)
  }, [query.data, shareId])

  if (query.isLoading || renderingServer) {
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

  const html =
    needsServerRender && serverHtml
      ? serverHtml
      : buildArtifactPreviewHtml(query.data.files, query.data.env)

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
        ref={iframeRef}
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
