/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  FileText,
  Folder,
  FolderPlus,
  KeyRound,
  Lock,
  Pencil,
  Shield,
  Trash2,
  Upload,
  Eye,
  Save,
  Download,
} from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ScopedApiDialog } from '@/components/scoped-api-dialog'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogFooter,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Textarea } from '@/components/ui/textarea'
import { VideoJsPlayer } from '@/features/studio/components/video-js-player'
import { api } from '@/lib/api'

import { SettingsSection } from '../components/settings-section'

function formatBytes(bytes: number, decimals = 2): string {
  if (bytes === 0) return '0 B'
  if (bytes < 0) return `-${formatBytes(-bytes, decimals)}`
  const k = 1024
  const dm = decimals < 0 ? 0 : decimals
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.floor(Math.log(bytes) / Math.log(k))
  return `${parseFloat((bytes / Math.pow(k, i)).toFixed(dm))} ${sizes[i]}`
}

export type ManagedFileItem = {
  id: number
  path: string
  name: string
  is_dir: boolean
  size: number
  has_password?: boolean
  enable_captcha?: boolean
  created_at: number
  updated_at: number
}

const TEXT_EXTENSIONS = new Set([
  'txt',
  'md',
  'markdown',
  'json',
  'yml',
  'yaml',
  'xml',
  'csv',
  'tsv',
  'html',
  'htm',
  'css',
  'js',
  'mjs',
  'cjs',
  'ts',
  'tsx',
  'jsx',
  'py',
  'go',
  'rb',
  'sh',
  'bash',
  'zsh',
  'ini',
  'cfg',
  'conf',
  'env',
  'log',
  'sql',
  'php',
  'c',
  'h',
  'cpp',
  'hpp',
  'java',
  'rs',
  'swift',
  'kt',
  'toml',
  'lock',
  'svg',
  'gitignore',
  'properties',
  'gradle',
])

const IMAGE_EXTENSIONS = new Set([
  'png',
  'jpg',
  'jpeg',
  'gif',
  'webp',
  'ico',
  'bmp',
  'avif',
])
const VIDEO_EXTENSIONS = new Set(['mp4', 'webm', 'mov', 'mkv', 'avi'])
const AUDIO_EXTENSIONS = new Set(['mp3', 'wav', 'ogg', 'flac', 'm4a', 'aac'])
const PDF_EXTENSIONS = new Set(['pdf'])

type PreviewKind = 'text' | 'image' | 'video' | 'audio' | 'pdf' | 'binary'

function extensionOf(path: string): string {
  const clean = path.split('?')[0]?.split('#')[0] ?? ''
  const dot = clean.lastIndexOf('.')
  if (dot < 0 || dot === clean.length - 1) return ''
  return clean.slice(dot + 1).toLowerCase()
}

function previewKindOf(path: string): PreviewKind {
  const ext = extensionOf(path)
  if (!ext) return 'binary'
  if (TEXT_EXTENSIONS.has(ext)) return 'text'
  if (IMAGE_EXTENSIONS.has(ext)) return 'image'
  if (VIDEO_EXTENSIONS.has(ext)) return 'video'
  if (AUDIO_EXTENSIONS.has(ext)) return 'audio'
  if (PDF_EXTENSIONS.has(ext)) return 'pdf'
  return 'binary'
}

export function SystemFilesSection() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const fileInputRef = useRef<HTMLInputElement>(null)

  const [currentFolder, setCurrentFolder] = useState('')
  const isCurrentFolderReadOnly =
    currentFolder === 'uploads' || currentFolder.startsWith('uploads/')
  const [newFolderOpen, setNewFolderOpen] = useState(false)
  const [newFolderName, setNewFolderName] = useState('')
  const [apiDialogOpen, setApiDialogOpen] = useState(false)

  const [editorOpen, setEditorOpen] = useState(false)
  const [editorPath, setEditorPath] = useState('')
  const [editorKind, setEditorKind] = useState<PreviewKind>('text')
  const [editorSize, setEditorSize] = useState(0)
  const [editorContent, setEditorContent] = useState('')
  const [loadingContent, setLoadingContent] = useState(false)

  const [protOpen, setProtOpen] = useState(false)
  const [protPath, setProtPath] = useState('')
  const [protPassword, setProtPassword] = useState('')
  const [protCaptcha, setProtCaptcha] = useState(false)
  const [protHasPassword, setProtHasPassword] = useState(false)
  const [protRemovePassword, setProtRemovePassword] = useState(false)

  const [renameOpen, setRenameOpen] = useState(false)
  const [renameOldPath, setRenameOldPath] = useState('')
  const [renameNewName, setRenameNewName] = useState('')

  const [unlockOpen, setUnlockOpen] = useState(false)
  const [unlockPath, setUnlockPath] = useState('')
  const [unlockPassword, setUnlockPassword] = useState('')
  const [unlockHasPassword, setUnlockHasPassword] = useState(false)
  const [unlockEnableCaptcha, setUnlockEnableCaptcha] = useState(false)
  const [unlockCaptchaId, setUnlockCaptchaId] = useState('')
  const [unlockCaptchaImg, setUnlockCaptchaImg] = useState('')
  const [unlockCaptchaAns, setUnlockCaptchaAns] = useState('')
  const [unlockLoading, setUnlockLoading] = useState(false)
  const [unlockCallback, setUnlockCallback] = useState<(() => void) | null>(
    null
  )

  const [downloadUrlOpen, setDownloadUrlOpen] = useState(false)
  const [downloadUrl, setDownloadUrl] = useState('')
  const [downloadName, setDownloadName] = useState('')
  const [downloading, setDownloading] = useState(false)

  const [uploadConfirmOpen, setUploadConfirmOpen] = useState(false)
  const [pendingUploadFile, setPendingUploadFile] = useState<File | null>(null)
  const [pendingUploadName, setPendingUploadName] = useState('')
  const [pendingUploadPreviewUrl, setPendingUploadPreviewUrl] = useState('')
  const [pendingUploading, setPendingUploading] = useState(false)

  const filesQuery = useQuery({
    queryKey: ['admin-managed-files'],
    queryFn: async () => {
      const res = await api.get('/api/files/')
      if (!res.data?.success) {
        throw new Error(res.data?.message || 'Failed')
      }
      return res.data.data as ManagedFileItem[]
    },
  })

  const invalidate = () =>
    queryClient.invalidateQueries({ queryKey: ['admin-managed-files'] })

  const handleCreateFolder = async () => {
    const trimmed = newFolderName.trim()
    if (!trimmed) {
      toast.error(t('Enter a folder name first'))
      return
    }
    if (/[\\/]/.test(trimmed) || trimmed === '.' || trimmed === '..') {
      toast.error(t('Folder names cannot contain slashes or dot-dot segments'))
      return
    }
    const targetPath = currentFolder ? `${currentFolder}/${trimmed}` : trimmed
    const formData = new FormData()
    formData.append('path', targetPath)
    formData.append('is_dir', 'true')

    try {
      const res = await api.post('/api/files/upload', formData)
      if (res.data?.success) {
        toast.success(t('Folder created'))
        setNewFolderOpen(false)
        setNewFolderName('')
        invalidate()
      } else {
        toast.error(res.data?.message || t('Failed to create folder'))
      }
    } catch {
      toast.error(t('Failed to create folder'))
    }
  }

  const refreshUnlockCaptcha = async () => {
    try {
      const res = await api.get('/api/captcha/image')
      if (res.data?.success && res.data?.data) {
        setUnlockCaptchaImg(res.data.data.image)
        setUnlockCaptchaId(res.data.data.captcha_id)
        setUnlockCaptchaAns('')
      }
    } catch {
      // ignore
    }
  }

  const promptUnlock = (
    path: string,
    hasPassword: boolean,
    enableCaptcha: boolean,
    onUnlocked: () => void
  ) => {
    setUnlockPath(path)
    setUnlockPassword('')
    setUnlockHasPassword(hasPassword)
    setUnlockEnableCaptcha(enableCaptcha)
    setUnlockCaptchaAns('')
    setUnlockCallback(() => onUnlocked)
    setUnlockOpen(true)
    if (enableCaptcha) {
      void refreshUnlockCaptcha()
    }
  }

  const handleUnlockSubmit = async (e?: React.FormEvent) => {
    if (e) e.preventDefault()
    setUnlockLoading(true)
    try {
      const res = await api.post('/api/files/verify', {
        path: unlockPath,
        password: unlockPassword,
        captcha_id: unlockCaptchaId,
        captcha_ans: unlockCaptchaAns,
        captcha_provider: 'image',
      })
      if (res.data?.success) {
        toast.success(t('Unlocked successfully'))
        setUnlockOpen(false)
        if (unlockCallback) {
          unlockCallback()
        }
      } else {
        toast.error(res.data?.message || t('Authentication failed'))
      }
    } catch (err: any) {
      toast.error(err?.response?.data?.message || t('Authentication failed'))
    } finally {
      setUnlockLoading(false)
    }
  }

  const uploadFile = async (file: File) => {
    if (isCurrentFolderReadOnly) {
      toast.error(t('Uploads directory is read-only'))
      return
    }
    const targetPath = currentFolder
      ? `${currentFolder}/${file.name}`
      : file.name
    const formData = new FormData()
    formData.append('file', file)
    formData.append('path', targetPath)
    try {
      const res = await api.post('/api/files/upload', formData, {
        headers: { 'Content-Type': 'multipart/form-data' },
      })
      if (res.data?.success) {
        toast.success(t('Uploaded: {{name}}', { name: file.name }))
        invalidate()
      } else {
        toast.error(res.data?.message || t('Upload failed'))
      }
    } catch {
      toast.error(t('Upload failed'))
    }
  }

  const handleDownloadFromUrl = async (e?: React.FormEvent) => {
    if (e) e.preventDefault()
    if (!downloadUrl.trim()) {
      toast.error(t('URL is required'))
      return
    }
    setDownloading(true)
    try {
      const res = await api.post('/api/files/download-url', {
        url: downloadUrl.trim(),
        path: currentFolder,
        name: downloadName.trim(),
      })
      if (res.data?.success) {
        toast.success(t('File downloaded successfully'))
        setDownloadUrlOpen(false)
        setDownloadUrl('')
        setDownloadName('')
        invalidate()
      } else {
        toast.error(res.data?.message || t('Download failed'))
      }
    } catch (err: any) {
      toast.error(err?.response?.data?.message || t('Download failed'))
    } finally {
      setDownloading(false)
    }
  }

  const openUploadConfirm = useCallback(
    (file: File) => {
      if (isCurrentFolderReadOnly) {
        toast.error(t('Uploads directory is read-only'))
        return
      }
      if (pendingUploadPreviewUrl) {
        URL.revokeObjectURL(pendingUploadPreviewUrl)
      }
      const previewUrl =
        file.type.startsWith('image/') ||
        file.type.startsWith('video/') ||
        file.type.startsWith('audio/')
          ? URL.createObjectURL(file)
          : ''
      setPendingUploadFile(file)
      setPendingUploadName(file.name)
      setPendingUploadPreviewUrl(previewUrl)
      setUploadConfirmOpen(true)
    },
    [isCurrentFolderReadOnly, pendingUploadPreviewUrl, t]
  )

  const closeUploadConfirm = () => {
    if (pendingUploadPreviewUrl) {
      URL.revokeObjectURL(pendingUploadPreviewUrl)
    }
    setUploadConfirmOpen(false)
    setPendingUploadFile(null)
    setPendingUploadName('')
    setPendingUploadPreviewUrl('')
  }

  const handleConfirmUpload = async (e?: React.FormEvent) => {
    if (e) e.preventDefault()
    if (!pendingUploadFile) return
    const trimmedName = pendingUploadName.trim() || pendingUploadFile.name
    const fileToUpload =
      trimmedName === pendingUploadFile.name
        ? pendingUploadFile
        : new File([pendingUploadFile], trimmedName, {
            type: pendingUploadFile.type,
          })
    setPendingUploading(true)
    try {
      await uploadFile(fileToUpload)
      closeUploadConfirm()
    } finally {
      setPendingUploading(false)
    }
  }

  useEffect(() => {
    const handlePaste = (e: ClipboardEvent) => {
      const target = e.target as HTMLElement
      if (
        target &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.isContentEditable)
      ) {
        if (!e.clipboardData?.files || e.clipboardData.files.length === 0) {
          return
        }
      }
      const files = e.clipboardData?.files
      if (files && files.length > 0) {
        e.preventDefault()
        openUploadConfirm(files[0])
      }
    }
    window.addEventListener('paste', handlePaste)
    return () => window.removeEventListener('paste', handlePaste)
  }, [openUploadConfirm])

  const proceedOpenEdit = async (path: string, item?: ManagedFileItem) => {
    const kind = previewKindOf(path)
    setEditorPath(path)
    setEditorKind(kind)
    setEditorSize(item?.size ?? 0)
    setEditorOpen(true)
    if (kind !== 'text') {
      setLoadingContent(false)
      return
    }
    setLoadingContent(true)
    try {
      const res = await api.get(
        `/api/files/content?path=${encodeURIComponent(path)}`
      )
      if (res.data?.success) {
        setEditorContent(res.data.data)
      } else if (res.data?.auth_required) {
        setEditorOpen(false)
        promptUnlock(
          path,
          Boolean(res.data.has_password),
          Boolean(res.data.enable_captcha),
          () => {
            proceedOpenEdit(path, item)
          }
        )
      } else {
        toast.error(res.data?.message || t('Failed to load file content'))
      }
    } catch (err: any) {
      if (err?.response?.data?.auth_required) {
        setEditorOpen(false)
        promptUnlock(
          path,
          Boolean(err.response.data.has_password),
          Boolean(err.response.data.enable_captcha),
          () => {
            proceedOpenEdit(path, item)
          }
        )
      } else {
        toast.error(t('Failed to load file content'))
      }
    } finally {
      setLoadingContent(false)
    }
  }

  const handleOpenEdit = async (path: string, item?: ManagedFileItem) => {
    if (item?.has_password || item?.enable_captcha) {
      promptUnlock(
        path,
        Boolean(item.has_password),
        Boolean(item.enable_captcha),
        () => {
          proceedOpenEdit(path, item)
        }
      )
      return
    }
    proceedOpenEdit(path, item)
  }

  const handleFolderClick = (item: ManagedFileItem) => {
    if (item.has_password || item.enable_captcha) {
      promptUnlock(
        item.path,
        Boolean(item.has_password),
        Boolean(item.enable_captcha),
        () => {
          setCurrentFolder(item.path)
        }
      )
      return
    }
    setCurrentFolder(item.path)
  }

  const handleSaveContent = async () => {
    try {
      const res = await api.post('/api/files/content', {
        path: editorPath,
        content: editorContent,
      })
      if (res.data?.success) {
        toast.success(t('File saved'))
        setEditorOpen(false)
        invalidate()
      } else {
        toast.error(res.data?.message || t('Failed to save file'))
      }
    } catch {
      toast.error(t('Failed to save file'))
    }
  }

  const handleOpenProt = (item: ManagedFileItem) => {
    setProtPath(item.path)
    setProtPassword('')
    setProtCaptcha(Boolean(item.enable_captcha))
    setProtHasPassword(Boolean(item.has_password))
    setProtRemovePassword(false)
    setProtOpen(true)
  }

  const handleSaveProt = async () => {
    try {
      const res = await api.post('/api/files/settings', {
        path: protPath,
        password: protPassword,
        enable_captcha: protCaptcha,
        remove_password: protRemovePassword,
      })
      if (res.data?.success) {
        toast.success(t('Protection settings saved'))
        setProtOpen(false)
        invalidate()
      } else {
        toast.error(res.data?.message || t('Failed to update protection'))
      }
    } catch {
      toast.error(t('Failed to update protection'))
    }
  }

  const handleDelete = async (path: string) => {
    if (!window.confirm(t('Delete this file/folder?'))) return
    try {
      const res = await api.delete(
        `/api/files/?path=${encodeURIComponent(path)}`
      )
      if (res.data?.success) {
        toast.success(t('Deleted'))
        invalidate()
      } else {
        toast.error(res.data?.message || t('Delete failed'))
      }
    } catch {
      toast.error(t('Delete failed'))
    }
  }

  const handleRename = async () => {
    if (!renameNewName.trim()) {
      toast.error(t('Enter a name first'))
      return
    }
    if (/[\\/]/.test(renameNewName.trim())) {
      toast.error(t('File names cannot contain slashes'))
      return
    }
    const dir = renameOldPath.includes('/')
      ? renameOldPath.substring(0, renameOldPath.lastIndexOf('/'))
      : ''
    const newPath = dir
      ? `${dir}/${renameNewName.trim()}`
      : renameNewName.trim()

    try {
      const res = await api.post('/api/files/rename', {
        old_path: renameOldPath,
        new_path: newPath,
      })
      if (res.data?.success) {
        toast.success(t('Renamed'))
        setRenameOpen(false)
        invalidate()
      } else {
        toast.error(res.data?.message || t('Rename failed'))
      }
    } catch {
      toast.error(t('Rename failed'))
    }
  }

  const allItems = filesQuery.data ?? []

  // Filter items in current folder
  const currentItems = allItems.filter((item) => {
    if (!currentFolder) {
      return !item.path.includes('/')
    }
    if (!item.path.startsWith(`${currentFolder}/`)) return false
    const sub = item.path.substring(currentFolder.length + 1)
    return !sub.includes('/')
  })

  return (
    <SettingsSection title={t('System Files Manager')}>
      <div className='space-y-4'>
        <div className='flex items-center justify-between gap-3'>
          <div className='flex items-center gap-2 font-mono text-sm'>
            <Button
              type='button'
              variant='ghost'
              size='sm'
              onClick={() => setCurrentFolder('')}
            >
              /
            </Button>
            {currentFolder
              .split('/')
              .filter(Boolean)
              .map((part, idx, arr) => {
                const subPath = arr.slice(0, idx + 1).join('/')
                return (
                  <div key={subPath} className='flex items-center gap-1'>
                    <span>/</span>
                    <Button
                      type='button'
                      variant='ghost'
                      size='sm'
                      onClick={() => setCurrentFolder(subPath)}
                    >
                      {part}
                    </Button>
                  </div>
                )
              })}
            {isCurrentFolderReadOnly && (
              <span className='ml-2 rounded bg-amber-500/10 px-2 py-0.5 text-xs text-amber-600 dark:text-amber-400'>
                {t('Read-Only')}
              </span>
            )}
          </div>

          <div className='flex flex-wrap items-center gap-2'>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => setApiDialogOpen(true)}
            >
              <KeyRound className='me-1 h-4 w-4' />
              {t('File Manager API')}
            </Button>
            <Button
              type='button'
              variant='outline'
              size='sm'
              disabled={isCurrentFolderReadOnly}
              onClick={() => setDownloadUrlOpen(true)}
            >
              <Download className='me-1 h-4 w-4' />
              {t("URL'den İndir")}
            </Button>
            <Button
              type='button'
              variant='outline'
              size='sm'
              disabled={isCurrentFolderReadOnly}
              onClick={() => setNewFolderOpen(true)}
            >
              <FolderPlus className='me-1 h-4 w-4' />
              {t('New Folder')}
            </Button>
            <Button
              type='button'
              size='sm'
              disabled={isCurrentFolderReadOnly}
              onClick={() => fileInputRef.current?.click()}
            >
              <Upload className='me-1 h-4 w-4' />
              {t('Upload File')}
            </Button>
          </div>
        </div>

        <Card>
          <CardContent className='p-0'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('Name')}</TableHead>
                  <TableHead>{t('Path / Link')}</TableHead>
                  <TableHead>{t('Size')}</TableHead>
                  <TableHead>{t('Protection')}</TableHead>
                  <TableHead className='text-right'>{t('Actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {currentItems.length === 0 && (
                  <TableRow>
                    <TableCell
                      colSpan={5}
                      className='text-muted-foreground py-6 text-center'
                    >
                      {t('Folder is empty.')}
                    </TableCell>
                  </TableRow>
                )}
                {currentItems.map((item) => (
                  <TableRow key={item.path}>
                    <TableCell className='font-medium'>
                      <div className='flex items-center gap-2'>
                        {item.is_dir ? (
                          <Folder className='h-4 w-4 text-blue-500' />
                        ) : (
                          <FileText className='h-4 w-4 text-zinc-500' />
                        )}
                        {item.is_dir ? (
                          <button
                            type='button'
                            className='text-left font-semibold hover:underline'
                            onClick={() => handleFolderClick(item)}
                          >
                            {item.name}
                          </button>
                        ) : (
                          <button
                            type='button'
                            className='text-left font-medium hover:underline'
                            onClick={() => void handleOpenEdit(item.path, item)}
                          >
                            {item.name}
                          </button>
                        )}
                      </div>
                    </TableCell>
                    <TableCell className='font-mono text-xs'>
                      <a
                        href={`/${item.path}`}
                        target='_blank'
                        rel='noreferrer'
                        className='text-blue-600 hover:underline dark:text-blue-400'
                      >
                        /{item.path}
                      </a>
                    </TableCell>
                    <TableCell className='text-xs tabular-nums'>
                      {item.is_dir ? '-' : formatBytes(item.size)}
                    </TableCell>
                    <TableCell>
                      <div className='flex items-center gap-1.5 text-xs'>
                        {item.has_password && (
                          <span className='inline-flex items-center gap-1 rounded bg-amber-500/10 px-1.5 py-0.5 text-amber-600 dark:text-amber-400'>
                            <Lock className='h-3 w-3' />
                            {t('Password')}
                          </span>
                        )}
                        {item.enable_captcha && (
                          <span className='inline-flex items-center gap-1 rounded bg-indigo-500/10 px-1.5 py-0.5 text-indigo-600 dark:text-indigo-400'>
                            <Shield className='h-3 w-3' />
                            {t('Captcha')}
                          </span>
                        )}
                        {!item.has_password && !item.enable_captcha && (
                          <span className='text-muted-foreground'>
                            {t('Public')}
                          </span>
                        )}
                      </div>
                    </TableCell>
                    <TableCell className='text-right'>
                      <div className='flex items-center justify-end gap-1'>
                        {!item.is_dir && (
                          <Button
                            type='button'
                            variant='ghost'
                            size='icon'
                            onClick={() => void handleOpenEdit(item.path, item)}
                            title={
                              item.path.startsWith('uploads')
                                ? t('View Content')
                                : t('Edit / Preview Content')
                            }
                          >
                            <Eye className='h-4 w-4' />
                          </Button>
                        )}
                        {!item.path.startsWith('uploads') && (
                          <>
                            <Button
                              type='button'
                              variant='ghost'
                              size='icon'
                              onClick={() => handleOpenProt(item)}
                              title={t('Security & Password')}
                            >
                              <Lock className='h-4 w-4' />
                            </Button>
                            <Button
                              type='button'
                              variant='ghost'
                              size='icon'
                              onClick={() => {
                                setRenameOldPath(item.path)
                                setRenameNewName(item.name)
                                setRenameOpen(true)
                              }}
                              title={t('Rename')}
                            >
                              <Pencil className='h-4 w-4' />
                            </Button>
                            <Button
                              type='button'
                              variant='ghost'
                              size='icon'
                              onClick={() => void handleDelete(item.path)}
                              title={t('Delete')}
                            >
                              <Trash2 className='h-4 w-4' />
                            </Button>
                          </>
                        )}
                      </div>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </CardContent>
        </Card>
      </div>

      <input
        type='file'
        ref={fileInputRef}
        className='hidden'
        onChange={(e) => {
          const file = e.target.files?.[0]
          if (file) openUploadConfirm(file)
          e.target.value = ''
        }}
      />

      {/* Create Folder Dialog */}
      <Dialog open={newFolderOpen} onOpenChange={setNewFolderOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('Create Folder')}</DialogTitle>
          </DialogHeader>
          <div className='space-y-3 py-2'>
            <Label>{t('Folder Name')}</Label>
            <Input
              value={newFolderName}
              placeholder='documents'
              onChange={(e) => setNewFolderName(e.target.value)}
            />
          </div>
          <DialogFooter>
            <Button variant='outline' onClick={() => setNewFolderOpen(false)}>
              {t('Cancel')}
            </Button>
            <Button onClick={() => void handleCreateFolder()}>
              {t('Create')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Editor & Preview Dialog */}
      <Dialog open={editorOpen} onOpenChange={setEditorOpen}>
        <DialogContent className='flex max-w-4xl flex-col overflow-y-auto'>
          <DialogHeader className='shrink-0'>
            <div className='flex items-center justify-between pr-6'>
              <DialogTitle className='truncate'>
                {editorKind === 'text' ? t('Edit File') : t('File')} - /
                {editorPath}
              </DialogTitle>
              {editorSize > 0 ? (
                <span className='text-muted-foreground font-mono text-[11px]'>
                  {formatBytes(editorSize)}
                </span>
              ) : null}
            </div>
          </DialogHeader>
          <div
            className={
              editorKind === 'video'
                ? 'contents'
                : 'flex min-h-0 flex-1 flex-col overflow-y-auto py-2'
            }
          >
            {editorKind === 'text' && loadingContent && (
              <div className='flex h-48 items-center justify-center'>
                <p className='text-muted-foreground text-sm'>
                  {t('Loading...')}
                </p>
              </div>
            )}
            {editorKind === 'text' && !loadingContent && (
              <Textarea
                value={editorContent}
                onChange={(e) => setEditorContent(e.target.value)}
                className='max-h-[60vh] min-h-[350px] flex-1 resize-none overflow-y-auto font-mono text-xs leading-relaxed'
                spellCheck={false}
              />
            )}
            {editorKind === 'image' && (
              <div className='flex flex-1 items-center justify-center overflow-auto py-2'>
                <img
                  src={`/${editorPath}`}
                  alt={editorPath}
                  className='max-h-[60vh] max-w-full rounded-md border object-contain'
                />
              </div>
            )}
            {editorKind === 'video' && (
              <VideoJsPlayer
                direct
                preload='metadata'
                src={`/${editorPath}`}
                className='max-h-[60dvh] min-h-[var(--video-control-height)] rounded-md bg-black'
              />
            )}
            {editorKind === 'audio' && (
              <div className='flex flex-1 items-center justify-center py-6'>
                <audio controls src={`/${editorPath}`} className='w-full' />
              </div>
            )}
            {editorKind === 'pdf' && (
              // Browser PDF viewers cannot load in a sandboxed iframe.
              // eslint-disable-next-line react/iframe-missing-sandbox
              <iframe
                title={editorPath}
                src={`/${editorPath}`}
                className='min-h-[50vh] w-full flex-1 rounded-md border'
              />
            )}
            {editorKind === 'binary' && (
              <div className='flex flex-1 flex-col items-center justify-center gap-4 py-10 text-center'>
                <FileText className='text-muted-foreground h-12 w-12' />
                <div>
                  <p className='font-semibold'>
                    {t('This file type cannot be previewed here.')}
                  </p>
                  <p className='text-muted-foreground mt-1 text-xs'>
                    {t(
                      'Binary and compiled files are not editable as text. Open it in a new tab instead.'
                    )}
                  </p>
                </div>
                <Button
                  variant='outline'
                  onClick={() => window.open(`/${editorPath}`, '_blank')}
                >
                  <Eye className='me-1 h-4 w-4' />
                  {t('Open in new tab')}
                </Button>
              </div>
            )}
          </div>
          <DialogFooter className='flex w-full shrink-0 flex-col-reverse gap-2 border-t pt-2 sm:flex-row sm:items-center sm:justify-between'>
            <Button
              type='button'
              variant='outline'
              className='w-full sm:w-auto'
              onClick={() => window.open(`/${editorPath}`, '_blank')}
            >
              <Eye className='me-1 h-4 w-4' />
              {t('Preview in new tab')}
            </Button>
            <div className='flex w-full items-center justify-end gap-2 sm:w-auto'>
              <Button
                variant='outline'
                className='flex-1 sm:flex-none'
                onClick={() => setEditorOpen(false)}
              >
                {t('Cancel')}
              </Button>
              {editorKind === 'text' && (
                <Button
                  className='flex-1 sm:flex-none'
                  onClick={() => void handleSaveContent()}
                >
                  <Save className='me-1 h-4 w-4' />
                  {t('Save File')}
                </Button>
              )}
            </div>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Protection Settings Dialog */}
      <Dialog open={protOpen} onOpenChange={setProtOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>
              {t('Protection & Password')} - /{protPath}
            </DialogTitle>
          </DialogHeader>
          <div className='space-y-4 py-2'>
            <div className='space-y-2'>
              <Label>{t('Password Protection')}</Label>
              <Input
                type='password'
                value={protPassword}
                placeholder={
                  protHasPassword
                    ? t('Password set - enter a new one to replace it')
                    : t('Leave empty to store no password')
                }
                onChange={(e) => setProtPassword(e.target.value)}
                autoComplete='new-password'
              />
              {protHasPassword && (
                <label className='text-muted-foreground flex cursor-pointer items-center gap-2 pt-1 text-xs'>
                  <input
                    type='checkbox'
                    className='border-input accent-primary h-4 w-4 rounded'
                    checked={protRemovePassword}
                    onChange={(e) => setProtRemovePassword(e.target.checked)}
                  />
                  {t('Remove the password protection from this file')}
                </label>
              )}
            </div>
            <div className='flex items-center justify-between'>
              <div>
                <Label>{t('Enable Captcha Challenge')}</Label>
                <p className='text-muted-foreground text-xs'>
                  {t(
                    'Require captcha verification before serving this file or folder.'
                  )}
                </p>
              </div>
              <Switch checked={protCaptcha} onCheckedChange={setProtCaptcha} />
            </div>
          </div>
          <DialogFooter>
            <Button variant='outline' onClick={() => setProtOpen(false)}>
              {t('Cancel')}
            </Button>
            <Button onClick={() => void handleSaveProt()}>
              {t('Save Settings')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Rename Dialog */}
      <Dialog open={renameOpen} onOpenChange={setRenameOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>
              {t('Rename')} - {renameOldPath}
            </DialogTitle>
          </DialogHeader>
          <div className='space-y-3 py-2'>
            <Label>{t('New Name')}</Label>
            <Input
              value={renameNewName}
              onChange={(e) => setRenameNewName(e.target.value)}
            />
          </div>
          <DialogFooter>
            <Button variant='outline' onClick={() => setRenameOpen(false)}>
              {t('Cancel')}
            </Button>
            <Button onClick={() => void handleRename()}>{t('Rename')}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Upload Confirmation & Preview Dialog */}
      <Dialog
        open={uploadConfirmOpen}
        onOpenChange={(open) => {
          if (!open) closeUploadConfirm()
        }}
      >
        <DialogContent className='flex flex-col overflow-y-auto'>
          <DialogHeader>
            <DialogTitle>{t('Confirm File Upload')}</DialogTitle>
          </DialogHeader>
          <form
            onSubmit={handleConfirmUpload}
            className='flex min-h-0 flex-col gap-4 py-2 wrap-anywhere'
          >
            {pendingUploadFile && (
              <>
                {pendingUploadPreviewUrl &&
                  pendingUploadFile.type.startsWith('image/') && (
                    <div className='bg-muted/30 flex justify-center rounded-md border p-3'>
                      <img
                        src={pendingUploadPreviewUrl}
                        alt={pendingUploadName}
                        className='max-h-56 max-w-full rounded object-contain'
                      />
                    </div>
                  )}
                {pendingUploadPreviewUrl &&
                  pendingUploadFile.type.startsWith('video/') && (
                    <VideoJsPlayer
                      direct
                      preload='metadata'
                      src={pendingUploadPreviewUrl}
                      className='max-h-[min(14rem,50dvh)] shrink-0 rounded bg-black'
                    />
                  )}
                {pendingUploadPreviewUrl &&
                  pendingUploadFile.type.startsWith('audio/') && (
                    <div className='bg-muted/30 rounded-md border p-3'>
                      <audio
                        controls
                        src={pendingUploadPreviewUrl}
                        className='w-full'
                      />
                    </div>
                  )}
                <div className='space-y-2'>
                  <Label>{t('File Name')}</Label>
                  <Input
                    value={pendingUploadName}
                    onChange={(e) => setPendingUploadName(e.target.value)}
                    placeholder={pendingUploadFile.name}
                    autoFocus
                    required
                  />
                  <p className='text-muted-foreground text-xs'>
                    {t('Target')}: /{currentFolder ? `${currentFolder}/` : ''}
                    {pendingUploadName.trim() || pendingUploadFile.name} (
                    {formatBytes(pendingUploadFile.size)})
                  </p>
                </div>
              </>
            )}
            <DialogFooter>
              <Button
                type='button'
                variant='outline'
                onClick={closeUploadConfirm}
              >
                {t('Cancel')}
              </Button>
              <Button type='submit' disabled={pendingUploading}>
                {pendingUploading ? t('Uploading...') : t('Upload')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Download from URL Dialog */}
      <Dialog open={downloadUrlOpen} onOpenChange={setDownloadUrlOpen}>
        <DialogContent className='flex flex-col overflow-y-auto'>
          <DialogHeader>
            <DialogTitle>{t("URL'den Dosya İndir")}</DialogTitle>
          </DialogHeader>
          <form
            onSubmit={handleDownloadFromUrl}
            className='flex min-h-0 flex-col gap-4 py-2'
          >
            <div className='space-y-2'>
              <Label>{t('Dosya URL')}</Label>
              <Input
                type='url'
                autoFocus
                value={downloadUrl}
                placeholder='https://example.com/file.png'
                onChange={(e) => setDownloadUrl(e.target.value)}
                required
              />
            </div>
            <div className='space-y-2'>
              <Label>{t('Dosya Adı (İsteğe bağlı)')}</Label>
              <Input
                value={downloadName}
                placeholder='file.png'
                onChange={(e) => setDownloadName(e.target.value)}
              />
            </div>
            {downloadUrl.trim() &&
              previewKindOf(downloadUrl.trim()) === 'image' && (
                <div className='bg-muted/30 flex justify-center rounded-md border p-2'>
                  <img
                    src={downloadUrl.trim()}
                    alt='URL Preview'
                    className='max-h-48 max-w-full rounded object-contain'
                  />
                </div>
              )}
            {downloadUrl.trim() &&
              previewKindOf(downloadUrl.trim()) === 'video' && (
                <VideoJsPlayer
                  direct
                  preload='metadata'
                  src={downloadUrl.trim()}
                  className='max-h-[min(12rem,50dvh)] shrink-0 rounded bg-black'
                />
              )}
            <DialogFooter>
              <Button
                type='button'
                variant='outline'
                onClick={() => setDownloadUrlOpen(false)}
              >
                {t('Cancel')}
              </Button>
              <Button type='submit' disabled={downloading}>
                {downloading ? t('İndiriliyor...') : t('İndir')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Protection Unlock Dialog */}
      <Dialog open={unlockOpen} onOpenChange={setUnlockOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>
              {t('Protected Item')} - /{unlockPath}
            </DialogTitle>
          </DialogHeader>
          <form onSubmit={handleUnlockSubmit} className='space-y-4 py-2'>
            <p className='text-muted-foreground text-sm'>
              {t(
                'This item is password or captcha protected. Please provide credentials to proceed.'
              )}
            </p>
            {unlockHasPassword && (
              <div className='space-y-2'>
                <Label>{t('Password')}</Label>
                <Input
                  type='password'
                  autoFocus
                  value={unlockPassword}
                  placeholder={t('Enter password')}
                  onChange={(e) => setUnlockPassword(e.target.value)}
                />
              </div>
            )}
            {unlockEnableCaptcha && (
              <div className='space-y-2'>
                <Label>{t('Captcha Verification')}</Label>
                <div className='flex items-center gap-2'>
                  {unlockCaptchaImg ? (
                    <img
                      src={unlockCaptchaImg}
                      alt='Captcha'
                      className='h-10 cursor-pointer rounded border'
                      onClick={() => void refreshUnlockCaptcha()}
                      title={t('Click to refresh')}
                    />
                  ) : (
                    <div className='text-muted-foreground flex h-10 w-24 items-center justify-center rounded border text-xs'>
                      {t('Loading...')}
                    </div>
                  )}
                  <Button
                    type='button'
                    variant='outline'
                    size='sm'
                    onClick={() => void refreshUnlockCaptcha()}
                  >
                    {t('Refresh')}
                  </Button>
                </div>
                <Input
                  value={unlockCaptchaAns}
                  placeholder={t('Enter captcha code')}
                  onChange={(e) => setUnlockCaptchaAns(e.target.value)}
                />
              </div>
            )}
            <DialogFooter>
              <Button
                type='button'
                variant='outline'
                onClick={() => setUnlockOpen(false)}
              >
                {t('Cancel')}
              </Button>
              <Button type='submit' disabled={unlockLoading}>
                {unlockLoading ? t('Verifying...') : t('Unlock & Open')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <ScopedApiDialog
        scope='file_manager'
        open={apiDialogOpen}
        onOpenChange={setApiDialogOpen}
      />
    </SettingsSection>
  )
}
