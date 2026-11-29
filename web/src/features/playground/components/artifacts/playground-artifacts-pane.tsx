import {
  Check,
  Code2,
  Copy,
  Download,
  ExternalLink,
  Eye,
  FileCode2,
  Globe,
  KeyRound,
  Plus,
  RefreshCw,
  Trash2,
  X,
} from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { cn } from '@/lib/utils'

import { buildArtifactPreviewHtml } from './artifact-preview-builder'

export interface ArtifactWorkspaceState {
  title: string
  files: Record<string, string>
  env: Record<string, string>
  shareId?: string
}

interface PlaygroundArtifactsPaneProps {
  workspace: ArtifactWorkspaceState
  chatUUID: string
  onUpdateFile: (path: string, content: string) => void
  onDeleteFile: (path: string) => void
  onUpdateEnv: (nextEnv: Record<string, string>) => void
  onClose: () => void
}

export function PlaygroundArtifactsPane({
  workspace,
  chatUUID,
  onUpdateFile,
  onDeleteFile,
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
  const [newFilePath, setNewFilePath] = useState('')
  const [newEnvKey, setNewEnvKey] = useState('')
  const [newEnvVal, setNewEnvVal] = useState('')

  const effectiveFile =
    selectedFile && selectedFile in workspace.files
      ? selectedFile
      : fileNames[0] ?? ''

  const shareUrl = useMemo(() => {
    if (!workspace.shareId) return ''
    if (typeof window === 'undefined') return `/artifacts/${workspace.shareId}`
    return `${window.location.origin}/artifacts/${workspace.shareId}`
  }, [workspace.shareId])

  const previewHtml = useMemo(
    () => buildArtifactPreviewHtml(workspace.files, workspace.env),
    [workspace.files, workspace.env]
  )

  const handleCopyShareUrl = async () => {
    if (!shareUrl) return
    const ok = await copyToClipboard(shareUrl)
    if (ok) {
      setCopiedLink(true)
      toast.success(t('Share link copied'))
      window.setTimeout(() => setCopiedLink(false), 1500)
    }
  }

  const handleAddFile = () => {
    const clean = newFilePath.trim().replace(/^\/+/, '')
    if (!clean) return
    onUpdateFile(clean, '')
    setSelectedFile(clean)
    setNewFilePath('')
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
    <aside className='bg-card flex h-full min-h-0 flex-col border-l'>
      {/* Top header & browser-style address bar */}
      <div className='space-y-2 border-b px-3 py-2.5'>
        <div className='flex items-center justify-between gap-2'>
          <div className='min-w-0 flex items-center gap-2'>
            <span className='truncate text-sm font-semibold'>
              {workspace.title || t('Artifacts')}
            </span>
            <span className='bg-muted text-muted-foreground rounded-md px-1.5 py-0.5 font-mono text-[11px]'>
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

        {/* Browser-style preview bar with shareable link & ZIP download */}
        <div className='bg-muted/40 flex items-center gap-1.5 rounded-lg border px-2 py-1'>
          <Globe className='text-muted-foreground size-3.5 shrink-0' />
          <span className='text-muted-foreground min-w-0 flex-1 truncate font-mono text-[11px]'>
            {shareUrl || t('Save chat to generate shareable link')}
          </span>
          <Button
            type='button'
            size='icon'
            variant='ghost'
            className='size-6 shrink-0'
            onClick={() => setPreviewNonce((n) => n + 1)}
            title={t('Refresh preview')}
          >
            <RefreshCw className='size-3' />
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
            <a
              href={`/api/playground/chats/${encodeURIComponent(chatUUID)}/artifact.zip`}
              className='hover:bg-muted inline-flex h-6 shrink-0 items-center gap-1 rounded-md px-1.5 text-[11px] font-medium'
              title={t('Download ZIP')}
            >
              <Download className='size-3' />
              ZIP
            </a>
          )}
        </div>
      </div>

      {/* Main Content */}
      <div className='min-h-0 flex-1 overflow-hidden'>
        {activeTab === 'preview' && (
          <iframe
            key={previewNonce}
            title={workspace.title || 'Artifact Preview'}
            sandbox='allow-scripts'
            srcDoc={previewHtml}
            className='h-full w-full border-0 bg-white'
          />
        )}

        {activeTab === 'code' && (
          <div className='flex h-full min-h-0 flex-col sm:flex-row'>
            <div className='bg-muted/20 flex w-full shrink-0 flex-col border-b sm:w-48 sm:border-r sm:border-b-0'>
              <div className='flex-1 space-y-0.5 overflow-y-auto p-2'>
                {fileNames.map((name) => (
                  <div
                    key={name}
                    className={cn(
                      'group flex items-center justify-between gap-1 rounded-md px-2 py-1.5 text-xs',
                      effectiveFile === name
                        ? 'bg-primary/12 text-primary font-medium'
                        : 'text-muted-foreground hover:bg-muted hover:text-foreground'
                    )}
                  >
                    <button
                      type='button'
                      onClick={() => setSelectedFile(name)}
                      className='flex min-w-0 flex-1 cursor-pointer items-center gap-1.5 text-left'
                    >
                      <FileCode2 className='size-3.5 shrink-0' />
                      <span className='truncate font-mono text-[11px]'>
                        {name}
                      </span>
                    </button>
                    <button
                      type='button'
                      onClick={() => onDeleteFile(name)}
                      className='text-muted-foreground hover:text-destructive opacity-0 transition-opacity group-hover:opacity-100'
                      aria-label={t('Delete')}
                    >
                      <Trash2 className='size-3' />
                    </button>
                  </div>
                ))}
              </div>
              <div className='flex items-center gap-1 border-t p-2'>
                <Input
                  value={newFilePath}
                  onChange={(e) => setNewFilePath(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') handleAddFile()
                  }}
                  placeholder='app.js'
                  className='h-7 font-mono text-xs'
                />
                <Button
                  type='button'
                  size='icon'
                  variant='outline'
                  className='size-7 shrink-0'
                  onClick={handleAddFile}
                  aria-label={t('Add file')}
                >
                  <Plus className='size-3.5' />
                </Button>
              </div>
            </div>

            <div className='flex min-h-0 flex-1 flex-col'>
              {effectiveFile ? (
                <>
                  <div className='bg-muted/20 flex items-center justify-between border-b px-3 py-1.5 text-xs'>
                    <span className='font-mono font-medium'>
                      {effectiveFile}
                    </span>
                    <Button
                      type='button'
                      size='sm'
                      variant='ghost'
                      className='h-6 gap-1 px-2 text-xs'
                      onClick={() => {
                        void copyToClipboard(workspace.files[effectiveFile] ?? '')
                        toast.success(t('Copied!'))
                      }}
                    >
                      <Copy className='size-3' />
                      {t('Copy')}
                    </Button>
                  </div>
                  <Textarea
                    value={workspace.files[effectiveFile] ?? ''}
                    onChange={(e) => onUpdateFile(effectiveFile, e.target.value)}
                    spellCheck={false}
                    className='h-full min-h-0 flex-1 resize-none rounded-none border-0 font-mono text-xs leading-relaxed focus-visible:ring-0'
                  />
                </>
              ) : (
                <div className='text-muted-foreground flex flex-1 items-center justify-center text-xs'>
                  {t('Select or create a file to edit')}
                </div>
              )}
            </div>
          </div>
        )}

        {activeTab === 'env' && (
          <div className='h-full space-y-3 overflow-y-auto p-4'>
            <p className='text-muted-foreground text-xs'>
              {t(
                'Environment variables configured here are injected into both the live artifact preview (window.__ENV__) and the code execution sandbox (process.env).'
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
