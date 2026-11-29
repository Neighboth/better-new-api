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
import {
  CameraIcon,
  FileIcon,
  ImageIcon,
  Loader2Icon,
  MonitorUpIcon,
  PaperclipIcon,
} from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  PromptInputButton,
  usePromptInputAttachments,
} from '@/components/ai-elements/prompt-input'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'

import { uploadPlaygroundFile } from '../../api'
import {
  buildTextFileSnippet,
  capturePageSnapshotFile,
  captureScreenshotFile,
  isCameraCaptureSupported,
  isImageFile,
  isScreenCaptureSupported,
  isTextLikeFile,
  readTextFile,
} from '../../lib'
import { PlaygroundCameraDialog } from './playground-camera-dialog'

const RICH_FILE_ACCEPT =
  'image/*,.pdf,.docx,.doc,.pptx,.ppt,.xlsx,.xls,.odt,.ods,.odp,.psd,.rtf,.epub,.csv,.tsv,.json,.jsonl,.log,.md,.markdown,.sql,.txt,.xml,.yaml,.yml,.html,.htm,.css,.js,.ts,.tsx,.jsx,.py,.go,.rs,.java,.c,.cpp,.sh,.wasm'

type PlaygroundAttachmentMenuProps = {
  disabled?: boolean
  chatUUID?: string
  /**
   * Appends extracted document/code content and workspace path reference into
   * the prompt so both the LLM and code execution sandbox can use the file.
   */
  onAppendText: (snippet: string) => void
}

export function PlaygroundAttachmentMenu(props: PlaygroundAttachmentMenuProps) {
  const { t } = useTranslation()
  const attachments = usePromptInputAttachments()
  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const [cameraOpen, setCameraOpen] = useState(false)
  const [uploading, setUploading] = useState(false)

  const handleScreenshot = async () => {
    try {
      const file = isScreenCaptureSupported()
        ? await captureScreenshotFile()
        : await capturePageSnapshotFile()
      attachments.add([file])
    } catch (error) {
      if (error instanceof DOMException && error.name === 'NotAllowedError') {
        return
      }
      toast.error(t('Could not take the screenshot, please try again'))
    }
  }

  const handleCamera = () => {
    if (!isCameraCaptureSupported()) {
      toast.error(t('Camera is not supported in this browser'))
      return
    }
    setCameraOpen(true)
  }

  const handleFilesSelected = async (fileList: FileList | null) => {
    if (!fileList?.length) return

    const files = [...fileList]
    const images = files.filter((file) => isImageFile(file))
    if (images.length > 0) {
      attachments.add(images)
    }

    const docs = files.filter((file) => !isImageFile(file))
    if (docs.length === 0) return

    setUploading(true)
    try {
      for (const file of docs) {
        try {
          const uploaded = await uploadPlaygroundFile(
            file,
            props.chatUUID || 'default'
          )
          const header = `[Uploaded file: ${uploaded.filename} | workspace path: ${uploaded.workspace_path} | type: ${uploaded.kind} | size: ${uploaded.size} bytes]`
          props.onAppendText(
            `${header}\n\`\`\`\n${uploaded.extracted_text.trim()}\n\`\`\``
          )
          toast.success(
            t('Uploaded and parsed {{filename}}', {
              filename: uploaded.filename,
            })
          )
        } catch (err) {
          // Graceful client-side fallback for plain text files if server upload is unavailable
          if (isTextLikeFile(file)) {
            const content = await readTextFile(file)
            props.onAppendText(buildTextFileSnippet(file.name, content))
          } else {
            toast.error(
              err instanceof Error
                ? err.message
                : t('Failed to process file {{filename}}', {
                    filename: file.name,
                  })
            )
          }
        }
      }
    } finally {
      setUploading(false)
    }
  }

  return (
    <>
      <input
        accept={RICH_FILE_ACCEPT}
        aria-label={t('Upload file')}
        className='hidden'
        multiple
        onChange={(event) => {
          void handleFilesSelected(event.target.files)
          event.target.value = ''
        }}
        ref={fileInputRef}
        type='file'
      />

      <DropdownMenu modal={false}>
        <Tooltip>
          <TooltipTrigger
            render={
              <DropdownMenuTrigger
                render={
                  <PromptInputButton
                    aria-label={t('Add attachment')}
                    className='text-muted-foreground hover:text-foreground hover:bg-muted/70 shrink-0 font-medium'
                    disabled={props.disabled || uploading}
                    variant='ghost'
                  />
                }
              >
                {uploading ? (
                  <Loader2Icon size={16} className='animate-spin' />
                ) : (
                  <PaperclipIcon size={16} />
                )}
              </DropdownMenuTrigger>
            }
          />
          <TooltipContent>
            <p>{t('Add attachment')}</p>
          </TooltipContent>
        </Tooltip>
        <DropdownMenuContent align='start' side='top'>
          <DropdownMenuItem onClick={() => attachments.openFileDialog()}>
            <ImageIcon className='size-4' />
            {t('Upload photo')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => fileInputRef.current?.click()}>
            <FileIcon className='size-4' />
            {t('Upload document / file')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => void handleScreenshot()}>
            <MonitorUpIcon className='size-4' />
            {t('Take screenshot')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={handleCamera}>
            <CameraIcon className='size-4' />
            {t('Take photo')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>

      <PlaygroundCameraDialog
        onCapture={(file) => attachments.add([file])}
        onOpenChange={setCameraOpen}
        open={cameraOpen}
      />
    </>
  )
}
