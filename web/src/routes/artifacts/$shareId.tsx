import { createFileRoute, Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { ArrowLeft, ArrowRight, ExternalLink, Home, Loader2 } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { api } from '@/lib/api'
import { renderPublicPlaygroundArtifact } from '@/features/playground/api'
import {
  buildArtifactPreviewHtml,
  buildServerRenderedArtifactHtml,
  getArtifactDefaultPage,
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
  const iframeRef = useRef<HTMLIFrameElement | null>(null)
  const [serverHtml, setServerHtml] = useState<string | null>(null)
  const [renderingServer, setRenderingServer] = useState(false)
  const [navState, setNavState] = useState<{
    history: string[]
    index: number
    hash: string
  }>({ history: [], index: -1, hash: '' })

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

  const files = query.data?.files ?? {}
  const defaultPage = useMemo(() => getArtifactDefaultPage(files) ?? '', [files])
  const pageFileCount = useMemo(
    () =>
      Object.keys(files).filter((f) => {
        const l = f.toLowerCase()
        return l.endsWith('.html') || l.endsWith('.htm') || l.endsWith('.php')
      }).length,
    [files]
  )

  const activePage = useMemo(() => {
    const current = navState.history[navState.index]
    if (current && current in files) {
      return current
    }
    return defaultPage
  }, [defaultPage, files, navState.history, navState.index])

  useEffect(() => {
    if (!defaultPage) {
      setNavState({ history: [], index: -1, hash: '' })
      return
    }
    setNavState((prev) => {
      const cur = prev.history[prev.index]
      if (cur && cur in files) return prev
      return { history: [defaultPage], index: 0, hash: '' }
    })
  }, [defaultPage, files])

  useEffect(() => {
    const handleMessage = (event: MessageEvent) => {
      if (
        iframeRef.current?.contentWindow &&
        event.source !== iframeRef.current.contentWindow
      ) {
        return
      }
      const data = event.data as
        | { type?: string; path?: string; hash?: string }
        | null
      if (!data || data.type !== 'artifact:navigate') return
      const target = typeof data.path === 'string' ? data.path : ''
      if (!target || !(target in files)) return
      const hash = typeof data.hash === 'string' ? data.hash : ''
      setNavState((prev) => {
        const base =
          prev.history.length > 0
            ? prev.history.slice(0, prev.index + 1)
            : defaultPage
              ? [defaultPage]
              : []
        if (base[base.length - 1] === target) {
          return { ...prev, hash }
        }
        const nextHistory = [...base, target]
        return { history: nextHistory, index: nextHistory.length - 1, hash }
      })
    }
    window.addEventListener('message', handleMessage)
    return () => window.removeEventListener('message', handleMessage)
  }, [defaultPage, files])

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
    void renderPublicPlaygroundArtifact(shareId, activePage || undefined)
      .then((res) => {
        if (!cancelled && query.data) {
          setServerHtml(
            buildServerRenderedArtifactHtml(
              res,
              query.data.files,
              query.data.env,
              activePage || undefined,
              navState.hash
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
  }, [activePage, navState.hash, needsServerRender, query.data, shareId])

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
      : buildArtifactPreviewHtml(
          query.data.files,
          query.data.env,
          activePage || undefined,
          navState.hash
        )

  const canGoBack = navState.index > 0
  const canGoForward =
    navState.index >= 0 && navState.index < navState.history.length - 1

  return (
    <div className='flex h-screen w-screen flex-col overflow-hidden'>
      <header className='bg-card flex h-11 shrink-0 items-center justify-between gap-2 border-b px-4'>
        <div className='flex min-w-0 items-center gap-2'>
          {pageFileCount > 1 && (
            <div className='flex shrink-0 items-center gap-0.5'>
              <Button
                type='button'
                size='icon'
                variant='ghost'
                className='size-7'
                disabled={!canGoBack}
                onClick={() =>
                  setNavState((p) =>
                    p.index > 0 ? { ...p, index: p.index - 1, hash: '' } : p
                  )
                }
                aria-label={t('Back')}
              >
                <ArrowLeft className='size-3.5' />
              </Button>
              <Button
                type='button'
                size='icon'
                variant='ghost'
                className='size-7'
                disabled={!canGoForward}
                onClick={() =>
                  setNavState((p) =>
                    p.index < p.history.length - 1
                      ? { ...p, index: p.index + 1, hash: '' }
                      : p
                  )
                }
                aria-label={t('Forward')}
              >
                <ArrowRight className='size-3.5' />
              </Button>
              <Button
                type='button'
                size='icon'
                variant='ghost'
                className='size-7'
                disabled={!defaultPage || activePage === defaultPage}
                onClick={() => {
                  if (!defaultPage) return
                  setNavState((p) => {
                    const base = p.history.slice(0, p.index + 1)
                    const nextHistory = [...base, defaultPage]
                    return {
                      history: nextHistory,
                      index: nextHistory.length - 1,
                      hash: '',
                    }
                  })
                }}
                aria-label={t('Home')}
              >
                <Home className='size-3.5' />
              </Button>
            </div>
          )}
          <span className='truncate text-sm font-semibold'>
            {query.data.title || t('Shared Artifact')}
          </span>
          {pageFileCount > 1 && activePage && (
            <span className='bg-muted text-muted-foreground hidden rounded px-1.5 py-0.5 font-mono text-[11px] sm:inline-block'>
              /{activePage}
            </span>
          )}
        </div>
        <Button
          size='sm'
          variant='outline'
          className='h-7 shrink-0 gap-1.5 text-xs'
          render={<Link to='/playground' />}
        >
          <ExternalLink className='size-3.5' />
          {t('Open Playground')}
        </Button>
      </header>
      <iframe
        ref={iframeRef}
        key={activePage}
        title={query.data.title || 'Shared Artifact'}
        sandbox='allow-scripts allow-forms allow-modals allow-popups'
        srcDoc={html}
        className='min-h-0 w-full flex-1 border-0 bg-white'
      />
    </div>
  )
}

export const Route = createFileRoute('/artifacts/$shareId')({
  component: PublicArtifactPage,
})
