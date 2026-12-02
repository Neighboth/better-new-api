import {
  ArrowLeft,
  ArrowRight,
  Check,
  ChevronRight,
  Code2,
  Copy,
  Download,
  ExternalLink,
  Eye,
  FileCode2,
  Folder,
  FolderOpen,
  Globe,
  Home,
  KeyRound,
  Loader2,
  Plus,
  RefreshCw,
  Trash2,
  X,
} from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { cn } from '@/lib/utils'

import {
  downloadPlaygroundArtifactZip,
  renderPlaygroundArtifact,
} from '../../api'
import {
  buildArtifactPreviewHtml,
  buildServerRenderedArtifactHtml,
  getArtifactDefaultPage,
  isServerRenderedArtifact,
} from './artifact-preview-builder'

export interface ArtifactWorkspaceState {
  title: string
  files: Record<string, string>
  env: Record<string, string>
  shareId?: string
}

interface PlaygroundArtifactsPaneProps {
  workspace: ArtifactWorkspaceState
  chatUUID: string
  onUpdateEnv: (nextEnv: Record<string, string>) => void
  onClose: () => void
}

type ArtifactTreeNode = {
  name: string
  path: string
  dirs: ArtifactTreeNode[]
  files: string[]
}

function buildArtifactTree(paths: string[]): ArtifactTreeNode {
  const root: ArtifactTreeNode = { name: '', path: '', dirs: [], files: [] }
  for (const filePath of paths) {
    const parts = filePath.split('/').filter(Boolean)
    let node = root
    for (let i = 0; i < parts.length - 1; i += 1) {
      const name = parts[i]
      let child = node.dirs.find((dir) => dir.name === name)
      if (!child) {
        child = {
          name,
          path: parts.slice(0, i + 1).join('/'),
          dirs: [],
          files: [],
        }
        node.dirs.push(child)
      }
      node = child
    }
    node.files.push(filePath)
  }
  const sortNode = (node: ArtifactTreeNode) => {
    node.dirs.sort((a, b) => a.name.localeCompare(b.name))
    node.files.sort((a, b) => a.localeCompare(b))
    node.dirs.forEach(sortNode)
  }
  sortNode(root)
  return root
}

function ArtifactTreeDirectory({
  node,
  depth,
  activeFile,
  onSelect,
}: {
  node: ArtifactTreeNode
  depth: number
  activeFile: string
  onSelect: (path: string) => void
}) {
  const [open, setOpen] = useState(true)
  return (
    <div className='space-y-0.5'>
      <button
        type='button'
        onClick={() => setOpen((value) => !value)}
        className='text-muted-foreground hover:bg-muted hover:text-foreground flex w-full items-center gap-1 rounded-md px-2 py-1.5 text-left text-xs'
        style={{ paddingLeft: 8 + depth * 12 }}
      >
        <ChevronRight
          className={cn('size-3 shrink-0 transition-transform', open && 'rotate-90')}
        />
        {open ? (
          <FolderOpen className='text-amber-500 size-3.5 shrink-0' />
        ) : (
          <Folder className='text-amber-500 size-3.5 shrink-0' />
        )}
        <span className='truncate font-mono text-[11px]'>{node.name}</span>
      </button>
      {open && (
        <div className='space-y-0.5'>
          {node.dirs.map((dir) => (
            <ArtifactTreeDirectory
              key={dir.path}
              node={dir}
              depth={depth + 1}
              activeFile={activeFile}
              onSelect={onSelect}
            />
          ))}
          {node.files.map((file) => {
            const name = file.split('/').pop() ?? file
            return (
              <button
                key={file}
                type='button'
                onClick={() => onSelect(file)}
                className={cn(
                  'flex w-full items-center gap-1.5 rounded-md px-2 py-1.5 text-left text-xs',
                  activeFile === file
                    ? 'bg-primary/12 text-primary font-medium'
                    : 'text-muted-foreground hover:bg-muted hover:text-foreground'
                )}
                style={{ paddingLeft: 8 + (depth + 1) * 12 }}
                title={file}
              >
                <FileCode2 className='size-3.5 shrink-0' />
                <span className='truncate font-mono text-[11px]'>{name}</span>
              </button>
            )
          })}
        </div>
      )}
    </div>
  )
}

export function PlaygroundArtifactsPane({
  workspace,
  chatUUID,
  onUpdateEnv,
  onClose,
}: PlaygroundArtifactsPaneProps) {
  const { t } = useTranslation()
  const { copyToClipboard } = useCopyToClipboard()
  const [activeTab, setActiveTab] = useState<'preview' | 'code' | 'env'>(
    'preview'
  )
  const fileNames = useMemo(
    () => Object.keys(workspace.files).sort((a, b) => a.localeCompare(b)),
    [workspace.files]
  )
  const [selectedFile, setSelectedFile] = useState<string>('')
  const [previewNonce, setPreviewNonce] = useState(0)
  const [copiedLink, setCopiedLink] = useState(false)
  const [downloadingZip, setDownloadingZip] = useState(false)
  const [serverHtml, setServerHtml] = useState<string | null>(null)
  const [renderingServer, setRenderingServer] = useState(false)
  const [newEnvKey, setNewEnvKey] = useState('')
  const [newEnvVal, setNewEnvVal] = useState('')
  const iframeRef = useRef<HTMLIFrameElement | null>(null)
  const artifactTree = useMemo(() => buildArtifactTree(fileNames), [fileNames])
  const defaultPage = useMemo(
    () => getArtifactDefaultPage(workspace.files) ?? '',
    [workspace.files]
  )
  const [navState, setNavState] = useState<{
    history: string[]
    index: number
    hash: string
  }>({ history: [], index: -1, hash: '' })

  const activePage = useMemo(() => {
    const current = navState.history[navState.index]
    if (current && current in workspace.files) {
      return current
    }
    return defaultPage
  }, [defaultPage, navState.history, navState.index, workspace.files])

  const pageFileCount = useMemo(
    () =>
      fileNames.filter((f) => {
        const l = f.toLowerCase()
        return l.endsWith('.html') || l.endsWith('.htm') || l.endsWith('.php')
      }).length,
    [fileNames]
  )

  useEffect(() => {
    if (!defaultPage) {
      setNavState({ history: [], index: -1, hash: '' })
      return
    }
    setNavState((prev) => {
      const cur = prev.history[prev.index]
      if (cur && cur in workspace.files) {
        return prev
      }
      return { history: [defaultPage], index: 0, hash: '' }
    })
  }, [defaultPage, workspace.files])

  useEffect(() => {
    const handleMessage = (event: MessageEvent) => {
      if (
        iframeRef.current?.contentWindow &&
        event.source !== iframeRef.current.contentWindow
      ) {
        return
      }
      const data = event.data as
        | {
            type?: string
            path?: string
            hash?: string
            method?: string
            query?: Record<string, string>
            body?: Record<string, string>
          }
        | null
      if (!data) return
      if (data.type === 'artifact:navigate') {
        const target = typeof data.path === 'string' ? data.path : ''
        if (!target || !(target in workspace.files)) return
        const hash = typeof data.hash === 'string' ? data.hash : ''
        setNavState((prev) => {
          const baseHistory =
            prev.history.length > 0
              ? prev.history.slice(0, prev.index + 1)
              : defaultPage
                ? [defaultPage]
                : []
          if (baseHistory[baseHistory.length - 1] === target) {
            return { ...prev, hash }
          }
          const nextHistory = [...baseHistory, target]
          return {
            history: nextHistory,
            index: nextHistory.length - 1,
            hash,
          }
        })
        return
      }
      if (data.type === 'artifact-request') {
        setRenderingServer(true)
        void renderPlaygroundArtifact({
          chat_uuid: chatUUID || 'default',
          files: workspace.files,
          env: workspace.env,
          method: data.method,
          path: data.path,
          query: data.query,
          body: data.body,
        })
          .then((res) => {
            setServerHtml(
              buildServerRenderedArtifactHtml(
                res,
                workspace.files,
                workspace.env,
                activePage
              )
            )
          })
          .catch((err) => {
            setServerHtml(
              `<!doctype html><html><body style="font-family:monospace;padding:20px;color:#b91c1c;background:#fef2f2;">${String(err instanceof Error ? err.message : err)}</body></html>`
            )
          })
          .finally(() => setRenderingServer(false))
      }
    }
    window.addEventListener('message', handleMessage)
    return () => window.removeEventListener('message', handleMessage)
  }, [activePage, chatUUID, defaultPage, workspace.env, workspace.files])

  const canGoBack = navState.index > 0
  const canGoForward =
    navState.index >= 0 && navState.index < navState.history.length - 1

  const handleGoBack = () => {
    setNavState((prev) =>
      prev.index > 0 ? { ...prev, index: prev.index - 1, hash: '' } : prev
    )
  }

  const handleGoForward = () => {
    setNavState((prev) =>
      prev.index < prev.history.length - 1
        ? { ...prev, index: prev.index + 1, hash: '' }
        : prev
    )
  }

  const handleGoHome = () => {
    if (!defaultPage || activePage === defaultPage) return
    setNavState((prev) => {
      const baseHistory = prev.history.slice(0, prev.index + 1)
      const nextHistory = [...baseHistory, defaultPage]
      return {
        history: nextHistory,
        index: nextHistory.length - 1,
        hash: '',
      }
    })
  }

  const effectiveFile =
    selectedFile && selectedFile in workspace.files
      ? selectedFile
      : fileNames[0] ?? ''

  const shareUrl = useMemo(() => {
    if (!workspace.shareId) return ''
    if (typeof window === 'undefined') return `/artifacts/${workspace.shareId}`
    return `${window.location.origin}/artifacts/${workspace.shareId}`
  }, [workspace.shareId])

  const needsServerRender = useMemo(
    () => isServerRenderedArtifact(workspace.files),
    [workspace.files]
  )

  useEffect(() => {
    if (!needsServerRender || fileNames.length === 0) {
      setServerHtml(null)
      return
    }
    let cancelled = false
    setRenderingServer(true)
    const timer = window.setTimeout(() => {
      void renderPlaygroundArtifact({
        chat_uuid: chatUUID || 'default',
        files: workspace.files,
        env: workspace.env,
        entry: activePage || undefined,
      })
        .then((res) => {
          if (!cancelled) {
            setServerHtml(
              buildServerRenderedArtifactHtml(
                res,
                workspace.files,
                workspace.env,
                activePage || undefined,
                navState.hash
              )
            )
          }
        })
        .catch((err) => {
          if (!cancelled) {
            setServerHtml(
              `<!doctype html><html><body style="font-family:monospace;padding:20px;color:#b91c1c;background:#fef2f2;">${String(err instanceof Error ? err.message : err)}</body></html>`
            )
          }
        })
        .finally(() => {
          if (!cancelled) setRenderingServer(false)
        })
    }, 150)

    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [
    activePage,
    chatUUID,
    fileNames.length,
    navState.hash,
    needsServerRender,
    previewNonce,
    workspace.env,
    workspace.files,
  ])

  const previewHtml = useMemo(
    () =>
      needsServerRender && serverHtml !== null
        ? serverHtml
        : buildArtifactPreviewHtml(
            workspace.files,
            workspace.env,
            activePage || undefined,
            navState.hash
          ),
    [
      activePage,
      navState.hash,
      needsServerRender,
      serverHtml,
      workspace.env,
      workspace.files,
    ]
  )

  const handleDownloadZip = async () => {
    if (!chatUUID || downloadingZip) return
    setDownloadingZip(true)
    try {
      await downloadPlaygroundArtifactZip(chatUUID, workspace.title)
    } catch {
      toast.error(t('Failed to download ZIP archive'))
    } finally {
      setDownloadingZip(false)
    }
  }

  const handleCopyShareUrl = async () => {
    if (!shareUrl) return
    const ok = await copyToClipboard(shareUrl)
    if (ok) {
      setCopiedLink(true)
      toast.success(t('Share link copied'))
      window.setTimeout(() => setCopiedLink(false), 1500)
    }
  }

  const handleAddEnv = () => {
    const k = newEnvKey.trim()
    if (!k) return
    onUpdateEnv({ ...workspace.env, [k]: newEnvVal })
    setNewEnvKey('')
    setNewEnvVal('')
  }

  const handleDeleteEnv = (key: string) => {
    const next = { ...workspace.env }
    delete next[key]
    onUpdateEnv(next)
  }

  const envEntries = Object.entries(workspace.env)

  return (
    <aside className='bg-card flex h-full min-h-0 min-w-0 flex-col overflow-hidden border-l'>
      {/* Top header & browser-style address bar */}
      <div className='space-y-2 border-b px-3 py-2.5'>
        <div className='flex min-w-0 items-center justify-between gap-2'>
          <div className='flex min-w-0 flex-1 items-center gap-2'>
            <span className='min-w-0 truncate text-sm font-semibold'>
              {workspace.title || t('Artifacts')}
            </span>
            <span className='bg-muted text-muted-foreground shrink-0 whitespace-nowrap rounded-md px-1.5 py-0.5 font-mono text-[11px]'>
              {fileNames.length} {t('files')}
            </span>
          </div>
          <div className='flex shrink-0 items-center gap-1'>
            <Button
              type='button'
              size='sm'
              variant={activeTab === 'preview' ? 'secondary' : 'ghost'}
              className='h-7 gap-1 px-2 text-xs'
              onClick={() => setActiveTab('preview')}
            >
              <Eye className='size-3.5' />
              {t('Preview')}
            </Button>
            <Button
              type='button'
              size='sm'
              variant={activeTab === 'code' ? 'secondary' : 'ghost'}
              className='h-7 gap-1 px-2 text-xs'
              onClick={() => setActiveTab('code')}
            >
              <Code2 className='size-3.5' />
              {t('Code')}
            </Button>
            <Button
              type='button'
              size='sm'
              variant={activeTab === 'env' ? 'secondary' : 'ghost'}
              className='h-7 gap-1 px-2 text-xs'
              onClick={() => setActiveTab('env')}
            >
              <KeyRound className='size-3.5' />
              {t('Env')}
              {envEntries.length > 0 && (
                <span className='bg-primary/15 text-primary rounded px-1 text-[10px]'>
                  {envEntries.length}
                </span>
              )}
            </Button>
            <Button
              type='button'
              size='icon'
              variant='ghost'
              className='size-7'
              onClick={onClose}
              aria-label={t('Close')}
            >
              <X className='size-4' />
            </Button>
          </div>
        </div>

        {/* Browser-style preview bar with multi-page nav, shareable link & ZIP download */}
        <div className='bg-muted/40 flex min-w-0 items-center gap-1.5 rounded-lg border px-2 py-1'>
          {pageFileCount > 1 && (
            <div className='flex shrink-0 items-center gap-0.5'>
              <Button
                type='button'
                size='icon'
                variant='ghost'
                className='size-6'
                disabled={!canGoBack}
                onClick={handleGoBack}
                title={t('Back')}
                aria-label={t('Back')}
              >
                <ArrowLeft className='size-3' />
              </Button>
              <Button
                type='button'
                size='icon'
                variant='ghost'
                className='size-6'
                disabled={!canGoForward}
                onClick={handleGoForward}
                title={t('Forward')}
                aria-label={t('Forward')}
              >
                <ArrowRight className='size-3' />
              </Button>
              <Button
                type='button'
                size='icon'
                variant='ghost'
                className='size-6'
                disabled={!defaultPage || activePage === defaultPage}
                onClick={handleGoHome}
                title={t('Home')}
                aria-label={t('Home')}
              >
                <Home className='size-3' />
              </Button>
            </div>
          )}
          <Globe className='text-muted-foreground size-3.5 shrink-0' />
          <span className='text-muted-foreground min-w-0 flex-1 truncate font-mono text-[11px]'>
            {pageFileCount > 1 && activePage
              ? `/${activePage}`
              : shareUrl || t('Save chat to generate shareable link')}
          </span>
          <Button
            type='button'
            size='icon'
            variant='ghost'
            className='size-6 shrink-0'
            onClick={() => setPreviewNonce((n) => n + 1)}
            title={t('Refresh preview')}
          >
            <RefreshCw
              className={cn('size-3', renderingServer && 'animate-spin')}
            />
          </Button>
          {shareUrl && (
            <>
              <Button
                type='button'
                size='icon'
                variant='ghost'
                className='size-6 shrink-0'
                onClick={() => void handleCopyShareUrl()}
                title={t('Copy share link')}
              >
                {copiedLink ? (
                  <Check className='text-emerald-500 size-3' />
                ) : (
                  <Copy className='size-3' />
                )}
              </Button>
              <a
                href={shareUrl}
                target='_blank'
                rel='noreferrer'
                className='hover:bg-muted inline-flex size-6 shrink-0 items-center justify-center rounded-md'
                title={t('Open in new tab')}
              >
                <ExternalLink className='size-3' />
              </a>
            </>
          )}
          {chatUUID && fileNames.length > 0 && (
            <Button
              type='button'
              variant='ghost'
              size='sm'
              disabled={downloadingZip}
              onClick={() => void handleDownloadZip()}
              className='h-6 shrink-0 gap-1 px-1.5 text-[11px] font-medium'
              title={t('Download ZIP')}
            >
              {downloadingZip ? (
                <Loader2 className='size-3 animate-spin' />
              ) : (
                <Download className='size-3' />
              )}
              ZIP
            </Button>
          )}
        </div>
      </div>

      {/* Main Content */}
      <div className='relative min-h-0 flex-1 overflow-hidden'>
        {activeTab === 'preview' && (
          <>
            {renderingServer && needsServerRender && serverHtml === null ? (
              <div className='text-muted-foreground flex h-full w-full items-center justify-center gap-2 text-xs'>
                <Loader2 className='size-4 animate-spin' />
                <span>{t('Running artifact in isolated sandbox...')}</span>
              </div>
            ) : (
              <iframe
                ref={iframeRef}
                key={`${previewNonce}:${activePage}`}
                title={workspace.title || 'Artifact Preview'}
                sandbox='allow-scripts allow-forms allow-modals allow-popups'
                srcDoc={previewHtml}
                className='h-full w-full border-0 bg-white'
              />
            )}
          </>
        )}

        {activeTab === 'code' && (
          <div className='flex h-full min-h-0 min-w-0 flex-col overflow-hidden sm:flex-row'>
            <div className='bg-muted/20 flex w-full shrink-0 flex-col border-b sm:w-48 sm:border-r sm:border-b-0'>
              <div className='min-h-0 flex-1 overflow-y-auto p-2'>
                {artifactTree.dirs.map((dir) => (
                  <ArtifactTreeDirectory
                    key={dir.path}
                    node={dir}
                    depth={0}
                    activeFile={effectiveFile}
                    onSelect={setSelectedFile}
                  />
                ))}
                {artifactTree.files.map((file) => {
                  const name = file.split('/').pop() ?? file
                  return (
                    <button
                      key={file}
                      type='button'
                      onClick={() => setSelectedFile(file)}
                      className={cn(
                        'flex w-full items-center gap-1.5 rounded-md px-2 py-1.5 text-left text-xs',
                        effectiveFile === file
                          ? 'bg-primary/12 text-primary font-medium'
                          : 'text-muted-foreground hover:bg-muted hover:text-foreground'
                      )}
                      title={file}
                    >
                      <FileCode2 className='size-3.5 shrink-0' />
                      <span className='truncate font-mono text-[11px]'>{name}</span>
                    </button>
                  )
                })}
              </div>
              <p className='text-muted-foreground border-t px-2.5 py-2 text-[10px] leading-snug'>
                {t(
                  'Artifact files are generated and edited by the assistant. Manual code and file changes are disabled.'
                )}
              </p>
            </div>

            <div className='flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden'>
              {effectiveFile ? (
                <>
                  <div className='bg-muted/20 flex min-w-0 items-center justify-between gap-2 border-b px-3 py-1.5 text-xs'>
                    <span className='min-w-0 flex-1 truncate font-mono font-medium'>
                      {effectiveFile}
                    </span>
                    <Button
                      type='button'
                      size='sm'
                      variant='ghost'
                      className='h-6 shrink-0 gap-1 px-2 text-xs'
                      onClick={() => {
                        void copyToClipboard(workspace.files[effectiveFile] ?? '')
                        toast.success(t('Copied!'))
                      }}
                    >
                      <Copy className='size-3' />
                      {t('Copy')}
                    </Button>
                  </div>
                  <pre className='min-h-0 flex-1 overflow-auto p-3 font-mono text-xs leading-relaxed whitespace-pre-wrap break-words'>
                    {workspace.files[effectiveFile] ?? ''}
                  </pre>
                </>
              ) : (
                <div className='text-muted-foreground flex flex-1 items-center justify-center text-xs'>
                  {t('Select a file to view its code')}
                </div>
              )}
            </div>
          </div>
        )}

        {activeTab === 'env' && (
          <div className='h-full space-y-3 overflow-y-auto p-4'>
            <p className='text-muted-foreground text-xs'>
              {t(
                'Only environment variable values can be edited here. They are injected into both the live artifact preview (window.__ENV__) and the code execution sandbox (process.env).'
              )}
            </p>
            <div className='space-y-2'>
              {envEntries.map(([k, v]) => (
                <div key={k} className='flex items-center gap-2'>
                  <Input
                    value={k}
                    readOnly
                    className='w-40 shrink-0 font-mono text-xs'
                  />
                  <Input
                    value={v}
                    onChange={(e) =>
                      onUpdateEnv({ ...workspace.env, [k]: e.target.value })
                    }
                    className='flex-1 font-mono text-xs'
                  />
                  <Button
                    type='button'
                    size='icon'
                    variant='ghost'
                    className='text-destructive size-8 shrink-0'
                    onClick={() => handleDeleteEnv(k)}
                    aria-label={t('Delete')}
                  >
                    <Trash2 className='size-3.5' />
                  </Button>
                </div>
              ))}
            </div>
            <div className='flex items-center gap-2 border-t pt-3'>
              <Input
                value={newEnvKey}
                onChange={(e) => setNewEnvKey(e.target.value)}
                placeholder='API_BASE_URL'
                className='w-40 shrink-0 font-mono text-xs'
              />
              <Input
                value={newEnvVal}
                onChange={(e) => setNewEnvVal(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') handleAddEnv()
                }}
                placeholder={t('Value')}
                className='flex-1 font-mono text-xs'
              />
              <Button
                type='button'
                size='sm'
                variant='outline'
                onClick={handleAddEnv}
              >
                <Plus className='mr-1 size-3.5' />
                {t('Add')}
              </Button>
            </div>
          </div>
        )}
      </div>
    </aside>
  )
}
